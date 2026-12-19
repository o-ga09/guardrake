package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-lambda-go/lambda"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/dynamodb"
	lambdaapi "github.com/aws/aws-sdk-go-v2/service/lambda"
	lambdatypes "github.com/aws/aws-sdk-go-v2/service/lambda/types"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/sfn"
	"github.com/aws/aws-sdk-go-v2/service/ssm"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/gollem-dev/gollem/llm/gemini"
)

const (
	// The token of the workload identity, and the credential configuration
	// that names it. Both stay on the host: the guest has a /tmp of its own.
	tokenFile       = "/tmp/guardrake-oidc-token"
	credentialsFile = "/tmp/guardrake-credentials.json"

	// logLimit bounds the log of a task that is saved.
	logLimit = 4 << 20
)

// env returns the variables named, all of which have to be set.
func env(names ...string) (map[string]string, error) {
	out := map[string]string{}
	for _, name := range names {
		if out[name] = os.Getenv(name); out[name] == "" {
			return nil, fmt.Errorf("%s is required", name)
		}
	}
	return out, nil
}

// serve runs the function that GUARDRAKE_ROLE names. Both functions are one
// image.
func serve(ctx context.Context) error {
	cfg, err := config.LoadDefaultConfig(ctx)
	if err != nil {
		return err
	}
	switch role := os.Getenv("GUARDRAKE_ROLE"); role {
	case "ingest":
		i, err := newLambdaIngest(cfg)
		if err != nil {
			return err
		}
		lambda.Start(i.handle)
	case "worker":
		w, err := newLambdaWorker(cfg)
		if err != nil {
			return err
		}
		lambda.Start(w.handle)
	case "api":
		a, err := newLambdaAPI(cfg)
		if err != nil {
			return err
		}
		lambda.Start(a.handle)
	case "repo":
		r, err := newLambdaRepo(cfg)
		if err != nil {
			return err
		}
		lambda.Start(r.handle)
	case "login":
		l, err := newLambdaLogin(cfg)
		if err != nil {
			return err
		}
		lambda.Start(l.handle)
	default:
		return fmt.Errorf("unknown GUARDRAKE_ROLE %q", role)
	}
	return nil
}

func newGitHubApp(parameters *ssm.Client, keyParameter string) *githubApp {
	return &githubApp{
		appID:  os.Getenv("GITHUB_APP_ID"),
		apiURL: "https://api.github.com",
		gitURL: "https://github.com",
		// Read on every use, so that a key registered or rotated later is
		// taken without a deploy.
		privateKey: func(ctx context.Context) (string, error) {
			out, err := parameters.GetParameter(ctx, &ssm.GetParameterInput{
				Name: aws.String(keyParameter), WithDecryption: aws.Bool(true),
			})
			if err != nil {
				return "", err
			}
			return aws.ToString(out.Parameter.Value), nil
		},
		now: time.Now,
	}
}

func newLambdaIngest(cfg aws.Config) (*ingest, error) {
	v, err := env("TABLE_NAME", "BUCKET_NAME", "STATE_MACHINE_ARN", "ALLOWED_REPOS",
		"GITHUB_SECRET_PARAMETER", "SLACK_SECRET_PARAMETER", "GITHUB_APP_KEY_PARAMETER")
	if err != nil {
		return nil, err
	}
	parameters := ssm.NewFromConfig(cfg)
	names := map[string]string{secretGitHub: v["GITHUB_SECRET_PARAMETER"], secretSlack: v["SLACK_SECRET_PARAMETER"]}
	var cache sync.Map
	store := &dynamoStore{client: dynamodb.NewFromConfig(cfg), table: v["TABLE_NAME"]}
	return &ingest{
		store:    store,
		settings: store,
		flow:     &sfnFlow{client: sfn.NewFromConfig(cfg), arn: v["STATE_MACHINE_ARN"]},
		blobs:    &s3Blobs{client: s3.NewFromConfig(cfg), bucket: v["BUCKET_NAME"]},
		host:     newGitHubApp(parameters, v["GITHUB_APP_KEY_PARAMETER"]),
		repos:    strings.Split(v["ALLOWED_REPOS"], ","),
		secret: func(ctx context.Context, source string) (string, error) {
			if s, ok := cache.Load(source); ok {
				return s.(string), nil
			}
			out, err := parameters.GetParameter(ctx, &ssm.GetParameterInput{
				Name: aws.String(names[source]), WithDecryption: aws.Bool(true),
			})
			if err != nil {
				return "", err
			}
			value := aws.ToString(out.Parameter.Value)
			cache.Store(source, value)
			return value, nil
		},
		now:               time.Now,
		triggerDailyLimit: defaultTriggerDailyLimit,
		dailyTokenLimit:   envInt64("DAILY_TOKEN_LIMIT", defaultDailyTokenLimit),
	}, nil
}

func newLambdaAPI(cfg aws.Config) (*api, error) {
	v, err := env("TABLE_NAME", "BUCKET_NAME", "STATE_MACHINE_ARN", "ALLOWED_REPOS", "MODEL_ID", "MODEL_LOCATION", "GUEST_IMAGE",
		"LOGIN_FUNCTION", "CLAUDE_TOKEN_PARAMETER")
	if err != nil {
		return nil, err
	}
	store := &dynamoStore{client: dynamodb.NewFromConfig(cfg), table: v["TABLE_NAME"]}
	sf := &sfnFlow{client: sfn.NewFromConfig(cfg), arn: v["STATE_MACHINE_ARN"]}
	repos := strings.Split(v["ALLOWED_REPOS"], ",")
	functions := lambdaapi.NewFromConfig(cfg)
	return &api{
		tokens: &ssmSecret{client: ssm.NewFromConfig(cfg), name: v["CLAUDE_TOKEN_PARAMETER"]},
		startLogin: func(ctx context.Context, e loginEvent) error {
			payload, err := json.Marshal(e)
			if err != nil {
				return err
			}
			// The login outlasts a request of the web UI.
			_, err = functions.Invoke(ctx, &lambdaapi.InvokeInput{
				FunctionName: aws.String(v["LOGIN_FUNCTION"]), InvocationType: lambdatypes.InvocationTypeEvent, Payload: payload,
			})
			return err
		},
		ingest: &ingest{store: store, settings: store, flow: sf, repos: repos, now: time.Now},
		store:  store,
		blobs:  &s3Blobs{client: s3.NewFromConfig(cfg), bucket: v["BUCKET_NAME"]},
		config: apiConfig{
			region: cfg.Region, model: v["MODEL_ID"], modelLocation: v["MODEL_LOCATION"],
			guestImage: v["GUEST_IMAGE"],
			// Empty until the GitHub App is registered.
			githubAppID: os.Getenv("GITHUB_APP_ID"),
		},
	}, nil
}

func newLambdaRepo(cfg aws.Config) (*repoWorker, error) {
	v, err := env("TABLE_NAME", "BUCKET_NAME", "GITHUB_APP_KEY_PARAMETER", "ALLOWED_REPOS")
	if err != nil {
		return nil, err
	}
	parameters := ssm.NewFromConfig(cfg)
	return &repoWorker{
		store: &dynamoStore{client: dynamodb.NewFromConfig(cfg), table: v["TABLE_NAME"]},
		blobs: &s3Blobs{client: s3.NewFromConfig(cfg), bucket: v["BUCKET_NAME"]},
		repos: strings.Split(v["ALLOWED_REPOS"], ","),
		host:  newGitHubApp(parameters, v["GITHUB_APP_KEY_PARAMETER"]),
	}, nil
}

func envInt64(name string, fallback int64) int64 {
	raw := strings.TrimSpace(os.Getenv(name))
	if raw == "" {
		return fallback
	}
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v < 0 {
		return fallback
	}
	return v
}

func newLambdaWorker(cfg aws.Config) (*worker, error) {
	v, err := env("TABLE_NAME", "BUCKET_NAME", "GOOGLE_CLOUD_PROJECT", "GOOGLE_CREDENTIALS_CONFIG",
		"GOOGLE_TOKEN_AUDIENCE", "MODEL_ID", "MODEL_LOCATION", "GUEST_IMAGE", "CLAUDE_DIR", "CLAUDE_TOKEN_PARAMETER")
	if err != nil {
		return nil, err
	}
	taskTokenLimit := envInt64("TASK_TOKEN_LIMIT", defaultTaskTokenLimit)
	dailyTokenLimit := envInt64("DAILY_TOKEN_LIMIT", defaultDailyTokenLimit)
	pricing, err := parsePricingJSON(os.Getenv("TOKEN_PRICING_JSON"))
	if err != nil {
		return nil, fmt.Errorf("TOKEN_PRICING_JSON: %w", err)
	}
	if err := os.WriteFile(credentialsFile, []byte(v["GOOGLE_CREDENTIALS_CONFIG"]), 0o600); err != nil {
		return nil, err
	}
	if err := os.Setenv("GOOGLE_APPLICATION_CREDENTIALS", credentialsFile); err != nil {
		return nil, err
	}
	tokens := sts.NewFromConfig(cfg, func(o *sts.Options) {
		// GetWebIdentityToken is not offered by the global endpoint.
		o.Region = cfg.Region
	})
	store := &dynamoStore{client: dynamodb.NewFromConfig(cfg), table: v["TABLE_NAME"]}
	claudeToken := &ssmSecret{client: ssm.NewFromConfig(cfg), name: v["CLAUDE_TOKEN_PARAMETER"]}
	return &worker{
		store:           store,
		blobs:           &s3Blobs{client: s3.NewFromConfig(cfg), bucket: v["BUCKET_NAME"]},
		flow:            &sfnFlow{client: sfn.NewFromConfig(cfg)},
		dailyTokenLimit: dailyTokenLimit,
		now:             time.Now,
		run: func(ctx context.Context, workspace, prompt string, seed []byte, timeout time.Duration, req Request) (taskResult, error) {
			// Read for each task, so that a new login is taken without a deploy.
			token, err := claudeToken.Get(ctx)
			if err != nil {
				return taskResult{}, err
			}
			security := defaultSecuritySettings()
			if err := store.Setting(ctx, settingSecurity, &security); err != nil {
				return taskResult{}, err
			}
			if err := writeToken(ctx, tokens, v["GOOGLE_TOKEN_AUDIENCE"]); err != nil {
				return taskResult{}, fmt.Errorf("get the identity token: %w", err)
			}
			llm, err := gemini.New(ctx, v["GOOGLE_CLOUD_PROJECT"], v["MODEL_LOCATION"], gemini.WithModel(v["MODEL_ID"]))
			if err != nil {
				return taskResult{}, err
			}
			var patch bytes.Buffer
			logs := &tailBuffer{limit: logLimit}
			var summary string
			var egress []egressEntry
			meter := newUsageMeter(taskTokenLimit, pricing)
			code, err := run(ctx, options{
				workspace: workspace, image: v["GUEST_IMAGE"], timeout: timeout,
				command: []string{"go", "test", "./..."}, task: prompt, model: v["MODEL_ID"], llm: llm,
				seed: seed, summary: &summary, egress: &egress, meter: meter,
				claude: claudeConfig{
					Dir: v["CLAUDE_DIR"], Token: token, Model: os.Getenv("CLAUDE_MODEL"),
					WebSearch:    security.WebSearch,
					FetchDomains: resolveAllowedDomains(security, req.SourceMetadata.Repo, req.AllowedDomains),
				},
			}, &patch, logs)
			result := taskResult{
				patch: patch.Bytes(), log: []byte(logs.String()), passed: err == nil && code == 0,
				summary: summary, egress: egress, usage: meter.Snapshot(), tokenLimitExceeded: meter.Exceeded(),
			}
			result, held := withoutToken(result, token)
			return result, errors.Join(err, held)
		},
	}, nil
}

func newLambdaLogin(cfg aws.Config) (*claudeLogin, error) {
	v, err := env("TABLE_NAME", "GUEST_IMAGE", "CLAUDE_DIR", "CLAUDE_TOKEN_PARAMETER")
	if err != nil {
		return nil, err
	}
	return &claudeLogin{
		store:    &dynamoStore{client: dynamodb.NewFromConfig(cfg), table: v["TABLE_NAME"]},
		tokens:   &ssmSecret{client: ssm.NewFromConfig(cfg), name: v["CLAUDE_TOKEN_PARAMETER"]},
		terminal: setupTokenTerminal(v["GUEST_IMAGE"], v["CLAUDE_DIR"]),
		poll:     time.Second, keyDelay: time.Second,
	}, nil
}

// writeToken writes a JWT of the function's role, which Google Cloud exchanges
// for an access token.
func writeToken(ctx context.Context, client *sts.Client, audience string) error {
	out, err := client.GetWebIdentityToken(ctx, &sts.GetWebIdentityTokenInput{
		Audience:         []string{audience},
		SigningAlgorithm: aws.String("RS256"),
		// Longer than a task may run.
		DurationSeconds: aws.Int32(3600),
	})
	if err != nil {
		return err
	}
	return os.WriteFile(tokenFile, []byte(aws.ToString(out.WebIdentityToken)), 0o600)
}
