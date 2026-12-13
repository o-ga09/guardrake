package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// The login of Claude Code runs the CLI's own `setup-token` on a terminal of a
// guest. The web UI shows the address it prints and hands back the code the
// user was given; this service takes part in the authorization no further.

const (
	// Two items, so that neither function overwrites what the other wrote.
	settingLogin     = "claude-login"
	settingLoginCode = "claude-code"

	loginStarting  = "starting"
	loginWaiting   = "waiting_code"
	loginVerifying = "verifying"
	loginDone      = "done"
	loginFailed    = "failed"
	loginLoggedOut = "logged_out"

	// loginTimeout is how long the user has to authorize.
	loginTimeout = 10 * time.Minute
)

// loginState is how far a login is.
type loginState struct {
	ID         string `json:"id"`
	Status     string `json:"status"`
	URL        string `json:"url,omitempty"`
	Error      string `json:"error,omitempty"`
	LoggedInAt string `json:"loggedInAt,omitempty"`
}

type loginCode struct {
	ID   string `json:"id"`
	Code string `json:"code"`
}

// secretStore keeps the one token of Claude.
type secretStore interface {
	// Get returns an error that is errNoToken when nobody has logged in.
	Get(ctx context.Context) (string, error)
	Put(ctx context.Context, value string) error
	Delete(ctx context.Context) error
}

var errNoToken = errors.New("Claude にログインしていません。連携の画面からログインしてください")

type settingStore interface {
	Setting(ctx context.Context, name string, out any) error
	PutSetting(ctx context.Context, name string, value any) error
}

// claudeLogin is the function that logs in.
type claudeLogin struct {
	store  settingStore
	tokens secretStore
	// terminal runs `claude setup-token` until ctx ends, reading what is typed
	// from in and writing the screen to out.
	terminal func(ctx context.Context, in io.Reader, out io.Writer) error
	poll     time.Duration
	// keyDelay is between the code and the Enter that follows it: the CLI
	// takes what arrives at once for a paste.
	keyDelay time.Duration
}

type loginEvent struct {
	ID string `json:"id"`
}

var (
	// Each ends at what cannot be part of it, so that a half printed one is
	// not taken.
	loginURL    = regexp.MustCompile(`(https://(?:claude\.ai|claude\.com|platform\.claude\.com|console\.anthropic\.com)/[^\s\x00-\x1f\x7f]*oauth/authorize[^\s\x00-\x1f\x7f]*)[\s\x00-\x1f\x7f]`)
	loginToken  = regexp.MustCompile(`(sk-ant-oat\d\d-[A-Za-z0-9_-]{20,})[^A-Za-z0-9_-]`)
	loginErrors = regexp.MustCompile(`OAuth\s*error`)
	// A code holds nothing that a terminal would take as a key.
	validCode = regexp.MustCompile(`^[A-Za-z0-9_#.~=+/-]+$`)
)

// screen keeps the end of what the terminal printed.
type screen struct {
	mu  sync.Mutex
	buf tailBuffer
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.buf.Write(p)
}

func (s *screen) find(re *regexp.Regexp) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := re.FindStringSubmatch(s.buf.String())
	switch len(m) {
	case 0:
		return ""
	case 1:
		return m[0]
	}
	return m[1]
}

func (l *claudeLogin) handle(ctx context.Context, e loginEvent) error {
	var state loginState
	if err := l.store.Setting(ctx, settingLogin, &state); err != nil {
		return err
	}
	// Superseded before it began.
	if state.ID != e.ID || state.Status != loginStarting {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, loginTimeout)
	defer cancel()
	err := l.login(ctx, state)
	if err == nil {
		return nil
	}
	slog.Error("login", "error", err)
	state.Status, state.URL, state.Error = loginFailed, "", err.Error()
	save, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	return l.store.PutSetting(save, settingLogin, state)
}

func (l *claudeLogin) login(ctx context.Context, state loginState) error {
	ctx, cancel := context.WithCancel(ctx)
	in, keys := io.Pipe()
	out := &screen{buf: tailBuffer{limit: 64 << 10}}
	exited := make(chan error, 1)
	go func() { exited <- l.terminal(ctx, in, out) }()
	// The terminal is over before this returns.
	running := true
	defer func() {
		cancel()
		keys.Close()
		in.Close()
		if running {
			<-exited
		}
	}()

	ticker := time.NewTicker(l.poll)
	defer ticker.Stop()
	for {
		var terminalErr error
		select {
		case <-ctx.Done():
			return errors.New("時間内に認可されませんでした。もう一度ログインしてください")
		case terminalErr = <-exited:
			running = false
		case <-ticker.C:
		}
		if token := out.find(loginToken); token != "" {
			if err := l.tokens.Put(ctx, token); err != nil {
				return fmt.Errorf("save the token: %w", err)
			}
			state.Status, state.URL, state.LoggedInAt = loginDone, "", time.Now().UTC().Format(time.RFC3339)
			return l.store.PutSetting(ctx, settingLogin, state)
		}
		if !running {
			return fmt.Errorf("claude setup-token ended without a token: %w", terminalErr)
		}
		if out.find(loginErrors) != "" {
			return errors.New("認可コードが受け付けられませんでした。もう一度ログインしてください")
		}
		var current loginState
		if err := l.store.Setting(ctx, settingLogin, &current); err != nil {
			return err
		}
		if current.ID != state.ID {
			return nil // another login has taken over
		}
		switch state.Status {
		case loginStarting:
			url := out.find(loginURL)
			if url == "" {
				continue
			}
			state.Status, state.URL = loginWaiting, url
			if err := l.store.PutSetting(ctx, settingLogin, state); err != nil {
				return err
			}
		case loginWaiting:
			var code loginCode
			if err := l.store.Setting(ctx, settingLoginCode, &code); err != nil {
				return err
			}
			if code.ID != state.ID {
				continue
			}
			if err := l.store.PutSetting(ctx, settingLoginCode, loginCode{}); err != nil {
				return err
			}
			if err := typeLine(ctx, keys, code.Code, l.keyDelay); err != nil {
				return fmt.Errorf("type the code: %w", err)
			}
			state.Status, state.URL = loginVerifying, ""
			if err := l.store.PutSetting(ctx, settingLogin, state); err != nil {
				return err
			}
		}
	}
}

// typeLine writes a line and Enter. A terminal that does not read must not hold
// the login past ctx.
func typeLine(ctx context.Context, keys *io.PipeWriter, line string, delay time.Duration) error {
	stop := context.AfterFunc(ctx, func() { keys.CloseWithError(ctx.Err()) })
	defer stop()
	if _, err := io.WriteString(keys, line); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
	}
	_, err := io.WriteString(keys, "\r")
	return err
}

// claudeAccount answers the web UI about the login.
func (a *api) claudeAccount(ctx context.Context) (httpResponse, error) {
	var state loginState
	if err := a.store.Setting(ctx, settingLogin, &state); err != nil {
		return httpResponse{}, err
	}
	status := state.Status
	if status == "" {
		status = loginLoggedOut
	}
	return respondJSON(map[string]any{
		"status": status, "url": state.URL, "error": state.Error,
		"loggedIn": state.LoggedInAt != "", "loggedInAt": state.LoggedInAt,
	})
}

// claudeAction is what an administrator does about the login.
func (a *api) claudeAction(ctx context.Context, c caller, action string, body []byte) (httpResponse, error) {
	var state loginState
	if err := a.store.Setting(ctx, settingLogin, &state); err != nil {
		return httpResponse{}, err
	}
	switch action {
	case "login":
		// The time of an earlier login stays: its token works until replaced.
		state = loginState{ID: rand.Text(), Status: loginStarting, LoggedInAt: state.LoggedInAt}
		if err := a.store.PutSetting(ctx, settingLogin, state); err != nil {
			return httpResponse{}, err
		}
		if err := a.startLogin(ctx, loginEvent{ID: state.ID}); err != nil {
			return httpResponse{}, fmt.Errorf("start the login: %w", err)
		}
		return done, a.audit(ctx, c, "Claude のログインを開始", "claude")
	case "code":
		var in struct {
			Code string `json:"code"`
		}
		if err := json.Unmarshal(body, &in); err != nil || len(in.Code) > 2048 || len(in.Code) < 8 || !validCode.MatchString(strings.TrimSpace(in.Code)) {
			return httpResponse{}, failure(http.StatusBadRequest, "認可コードの形式が正しくありません")
		}
		if state.Status != loginWaiting {
			return httpResponse{}, errState
		}
		return done, a.store.PutSetting(ctx, settingLoginCode, loginCode{ID: state.ID, Code: strings.TrimSpace(in.Code)})
	case "logout":
		if err := a.tokens.Delete(ctx); err != nil {
			return httpResponse{}, err
		}
		if err := a.store.PutSetting(ctx, settingLogin, loginState{}); err != nil {
			return httpResponse{}, err
		}
		return done, a.audit(ctx, c, "Claude からログアウト", "claude")
	}
	return httpResponse{}, failure(http.StatusNotFound, "見つかりません")
}
