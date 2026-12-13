package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/goccy/go-linux/oci"
)

func claudeDirForTest(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GUARDRAKE_CLAUDE_DIR")
	if dir == "" {
		t.Skip("set GUARDRAKE_CLAUDE_DIR to boot a machine with Claude Code")
	}
	return dir
}

func pullForTest(t *testing.T) *oci.Image {
	t.Helper()
	image, err := oci.Pull(context.Background(), "golang:1.27-alpine", oci.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { image.Close() })
	return image
}

type fakeSecret struct {
	mu    sync.Mutex
	value string
}

func (s *fakeSecret) Get(context.Context) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.value == "" {
		return "", errNoToken
	}
	return s.value, nil
}

func (s *fakeSecret) Put(_ context.Context, v string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.value = v
	return nil
}

func (s *fakeSecret) Delete(ctx context.Context) error { return s.Put(ctx, "") }

// lockedStore lets the login and the test use the settings at once.
type lockedStore struct {
	mu sync.Mutex
	s  *fakeStore
}

func (l *lockedStore) Setting(ctx context.Context, name string, out any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.s.Setting(ctx, name, out)
}

func (l *lockedStore) PutSetting(ctx context.Context, name string, value any) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.s.PutSetting(ctx, name, value)
}

// fakeSetupToken prints what the CLI prints, and reads the code.
func fakeSetupToken(typed *string) func(context.Context, io.Reader, io.Writer) error {
	return func(ctx context.Context, in io.Reader, out io.Writer) error {
		url := "https://claude.ai/oauth/authorize?code=true&state=s"
		io.WriteString(out, "\x1b]8;id=1;"+url+"\x07"+url+"\x1b]8;;\x07\r\nPaste code here > ")
		var got []byte
		buf := make([]byte, 64)
		for !strings.HasSuffix(string(got), "\r") {
			n, err := in.Read(buf)
			if err != nil {
				return err
			}
			got = append(got, buf[:n]...)
		}
		*typed = string(got)
		if *typed == "wrong-code\r" {
			io.WriteString(out, "\x1b[31mOAuth error: Invalid code\x1b[0m")
		} else {
			io.WriteString(out, "Your token:\r\n\x1b[33m"+testToken+"\x1b[0m\r\n")
		}
		<-ctx.Done()
		return ctx.Err()
	}
}

func TestLogin(t *testing.T) {
	for _, tt := range []struct {
		code, status, token string
	}{
		{"right-code#state", loginDone, testToken},
		{"wrong-code", loginFailed, ""},
	} {
		t.Run(tt.status, func(t *testing.T) {
			ctx := context.Background()
			store := &lockedStore{s: newFakeStore()}
			tokens := &fakeSecret{}
			var typed string
			l := &claudeLogin{store: store, tokens: tokens, terminal: fakeSetupToken(&typed), poll: time.Millisecond, keyDelay: time.Millisecond}
			a, _, _, _ := newAPI()
			a.store = &apiLoginStore{a.store, store}
			a.tokens = tokens
			finished := make(chan error, 1)
			a.startLogin = func(_ context.Context, e loginEvent) error {
				go func() { finished <- l.handle(ctx, e) }()
				return nil
			}
			if res := call(t, a, apiRequest("POST", "/claude/login", "admin", "")); res.StatusCode != 204 {
				t.Fatalf("login: %d %s", res.StatusCode, res.Body)
			}
			var state struct{ Status, URL string }
			for deadline := time.Now().Add(5 * time.Second); state.Status != loginWaiting; {
				if time.Now().After(deadline) {
					t.Fatalf("no address: %+v", state)
				}
				json.Unmarshal([]byte(call(t, a, apiRequest("GET", "/claude", "viewer", "")).Body), &state)
			}
			if state.URL != "https://claude.ai/oauth/authorize?code=true&state=s" {
				t.Errorf("url = %q", state.URL)
			}
			if res := call(t, a, apiRequest("POST", "/claude/code", "admin", `{"code":"`+tt.code+`"}`)); res.StatusCode != 204 {
				t.Fatalf("code: %d %s", res.StatusCode, res.Body)
			}
			select {
			case err := <-finished:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("the login did not end")
			}
			var end loginState
			if err := store.Setting(ctx, settingLogin, &end); err != nil {
				t.Fatal(err)
			}
			token, err := tokens.Get(ctx)
			if end.Status != tt.status || token != tt.token || (tt.token == "") != errors.Is(err, errNoToken) {
				t.Errorf("state = %+v, token %q", end, token)
			}
			if typed != tt.code+"\r" {
				t.Errorf("typed %q", typed)
			}
			res := call(t, a, apiRequest("GET", "/claude", "admin", ""))
			if strings.Contains(res.Body, testToken) {
				t.Errorf("the answer holds the token: %s", res.Body)
			}
		})
	}
}

// apiLoginStore is the store of the API with its settings behind the lock.
type apiLoginStore struct {
	appStore
	settings *lockedStore
}

func (s *apiLoginStore) Setting(ctx context.Context, name string, out any) error {
	return s.settings.Setting(ctx, name, out)
}

func (s *apiLoginStore) PutSetting(ctx context.Context, name string, value any) error {
	return s.settings.PutSetting(ctx, name, value)
}

func TestClaudeLoginIsForAdministrators(t *testing.T) {
	a, _, _, _ := newAPI()
	for _, action := range []string{"login", "code", "logout"} {
		if res := call(t, a, apiRequest("POST", "/claude/"+action, "approver", `{"code":"abcdefgh"}`)); res.StatusCode != 403 {
			t.Errorf("%s: %d", action, res.StatusCode)
		}
	}
	// A key of the terminal is not part of a code.
	if res := call(t, a, apiRequest("POST", "/claude/code", "admin", `{"code":"abcdefgh\u0003"}`)); res.StatusCode != 400 {
		t.Errorf("a control character: %d", res.StatusCode)
	}
}

// TestSetupTokenTerminal runs the CLI's login in a machine up to the address it
// asks the user to open.
func TestSetupTokenTerminal(t *testing.T) {
	dir := claudeDirForTest(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	out := &screen{buf: tailBuffer{limit: 64 << 10}}
	in, keys := io.Pipe()
	defer keys.Close()
	finished := make(chan error, 1)
	go func() { finished <- setupTokenTerminal("golang:1.27-alpine", dir)(ctx, in, out) }()
	started := time.Now()
	for out.find(loginURL) == "" {
		select {
		case err := <-finished:
			t.Fatalf("ended without an address: %v\n%q", err, out.buf.String())
		case <-time.After(time.Second):
		}
	}
	t.Logf("address after %s", time.Since(started).Round(time.Second))
	cancel()
	<-finished
}
