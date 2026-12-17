package main

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testGitHubApp(t *testing.T, handler http.HandlerFunc) *githubApp {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	pemKey := string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)}))
	return &githubApp{
		appID:      "1",
		apiURL:     server.URL,
		now:        time.Now,
		privateKey: func(context.Context) (string, error) { return pemKey, nil },
	}
}

func TestGitHubAppTokenScopesAreLeastPrivilegeAndSingleRepo(t *testing.T) {
	var got struct {
		Repositories []string          `json:"repositories"`
		Permissions  map[string]string `json:"permissions"`
	}
	app := testGitHubApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			io.WriteString(w, `{"id":5}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("unmarshal body: %v", err)
		}
		io.WriteString(w, `{"token":"tok"}`)
	})

	cases := []struct {
		name  string
		scope tokenScope
		want  map[string]string
	}{
		{"read contents", tokenReadContents, map[string]string{"contents": "read"}},
		{"write pr", tokenWritePR, map[string]string{"contents": "write", "pull_requests": "write"}},
		{"read autofix", tokenReadAutofix, map[string]string{"checks": "read", "actions": "read", "pull_requests": "read"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got.Repositories, got.Permissions = nil, nil
			tok, err := app.Token(context.Background(), "o-ga09/sample", tc.scope)
			if err != nil || tok != "tok" {
				t.Fatalf("token %q, err %v", tok, err)
			}
			if len(got.Repositories) != 1 || got.Repositories[0] != "sample" {
				t.Errorf("repositories %v, want [sample]", got.Repositories)
			}
			if len(got.Permissions) != len(tc.want) {
				t.Fatalf("permissions %v, want %v", got.Permissions, tc.want)
			}
			for k, v := range tc.want {
				if got.Permissions[k] != v {
					t.Errorf("permission %s = %q, want %q", k, got.Permissions[k], v)
				}
			}
		})
	}
}

func TestGitHubAppFailedChecksFiltersTruncatesAndMasks(t *testing.T) {
	var logAuthHeader string
	logServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		logAuthHeader = r.Header.Get("Authorization")
		head := "HEAD-START ghp_1234567890abcdef1234567890 " + strings.Repeat("a", checkLogHead)
		mid := strings.Repeat("m", 5000)
		tail := strings.Repeat("z", checkLogTail-40) + " AKIAIOSFODNN7EXAMPLE TAIL-END"
		io.WriteString(w, head+mid+tail)
	}))
	defer logServer.Close()

	app := testGitHubApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/repos/o-ga09/sample/commits/abc123/check-runs":
			io.WriteString(w, `{
				"check_runs": [
					{"id": 1, "name": "lint", "conclusion": "success"},
					{"id": 2, "name": "optional", "conclusion": "skipped"},
					{"id": 3, "name": "test", "conclusion": "failure"},
					{"id": 4, "name": "external", "conclusion": "failure", "output": {"title": "Build failed", "summary": "token sk-ant-abcdefghijklmnopqrstuvwxyz", "text": "exit 1"}}
				]
			}`)
		case "/repos/o-ga09/sample/actions/jobs/3/logs":
			http.Redirect(w, r, logServer.URL+"/job3.log", http.StatusFound)
		case "/repos/o-ga09/sample/actions/jobs/4/logs":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	checks, err := app.FailedChecks(context.Background(), "tok", "o-ga09/sample", "abc123")
	if err != nil {
		t.Fatal(err)
	}
	if len(checks) != 2 {
		t.Fatalf("len %d, got %+v", len(checks), checks)
	}
	if checks[0].Name != "test" || checks[0].Conclusion != "failure" {
		t.Errorf("check[0] = %+v", checks[0])
	}
	if !strings.HasPrefix(checks[0].Log, "HEAD-START *** ") || !strings.HasSuffix(checks[0].Log, " *** TAIL-END") {
		t.Errorf("log not trimmed/masked properly: %q ... %q", checks[0].Log[:min(40, len(checks[0].Log))], checks[0].Log[max(0, len(checks[0].Log)-40):])
	}
	if !strings.Contains(checks[0].Log, "...(省略)...") {
		t.Error("expected ellipsis in truncated log")
	}
	if strings.Contains(checks[0].Log, "ghp_") || strings.Contains(checks[0].Log, "AKIA") {
		t.Error("secret leaked into check log")
	}
	if logAuthHeader != "" {
		t.Errorf("Authorization header leaked to redirected log host: %q", logAuthHeader)
	}

	if checks[1].Name != "external" || !strings.Contains(checks[1].Log, "Build failed") || !strings.Contains(checks[1].Log, "exit 1") {
		t.Errorf("fallback output = %+v", checks[1])
	}
	if strings.Contains(checks[1].Log, "sk-ant-") {
		t.Error("secret leaked into fallback output")
	}
}

func TestGitHubAppFailedChecksErrorsOnLogForbidden(t *testing.T) {
	app := testGitHubApp(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o-ga09/sample/commits/abc123/check-runs":
			io.WriteString(w, `{"check_runs":[{"id":3,"name":"test","conclusion":"failure"}]}`)
		case "/repos/o-ga09/sample/actions/jobs/3/logs":
			w.WriteHeader(http.StatusForbidden)
			io.WriteString(w, `{"message":"Resource not accessible by integration"}`)
		}
	})
	if _, err := app.FailedChecks(context.Background(), "tok", "o-ga09/sample", "abc123"); err == nil {
		t.Fatal("expected error on 403 log fetch")
	}
}

func TestGitHubAppReviewCommentsReadsReviewsAndInlineComments(t *testing.T) {
	app := testGitHubApp(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/o-ga09/sample/pulls/42/reviews":
			io.WriteString(w, `[
				{"user":{"login":"owner","type":"User"},"body":"fix error handling ghp_1234567890abcdef1234567890","state":"CHANGES_REQUESTED","author_association":"OWNER"},
				{"user":{"login":"owner","type":"User"},"body":"   ","state":"COMMENTED","author_association":"OWNER"}
			]`)
		case "/repos/o-ga09/sample/pulls/42/comments":
			io.WriteString(w, `[
				{"user":{"login":"owner","type":"User"},"body":"off by one","path":"main.go","line":12,"author_association":"OWNER"},
				{"user":{"login":"guardrake[bot]","type":"Bot"},"body":"summary","path":"main.go","original_line":5,"author_association":"NONE"}
			]`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	comments, err := app.ReviewComments(context.Background(), "tok", "o-ga09/sample", 42)
	if err != nil {
		t.Fatal(err)
	}
	if len(comments) != 3 {
		t.Fatalf("len %d, got %+v", len(comments), comments)
	}
	if comments[0].Author != "owner" || comments[0].State != "CHANGES_REQUESTED" || comments[0].AuthorAssociation != "OWNER" || strings.Contains(comments[0].Body, "ghp_") {
		t.Errorf("comments[0] = %+v", comments[0])
	}
	if comments[1].Path != "main.go" || comments[1].Line != 12 || comments[1].Body != "off by one" {
		t.Errorf("comments[1] = %+v", comments[1])
	}
	if comments[2].AuthorType != "Bot" || comments[2].Line != 5 {
		t.Errorf("comments[2] = %+v", comments[2])
	}
}

func TestGitHubAppPullRequestHead(t *testing.T) {
	app := testGitHubApp(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/o-ga09/sample/pulls/42" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, `{"number":42,"head":{"sha":"deadbeef1234"}}`)
	})
	sha, err := app.PullRequestHead(context.Background(), "tok", "o-ga09/sample", 42)
	if err != nil || sha != "deadbeef1234" {
		t.Fatalf("sha %q, err %v", sha, err)
	}
}
