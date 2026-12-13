package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	linux "github.com/goccy/go-linux"
	linuxnet "github.com/goccy/go-linux/net"
	"github.com/goccy/go-linux/oci"
)

const (
	// loginMemory is enough for the CLI alone.
	loginMemory = 2 << 30
)

// loginHosts are what `claude setup-token` talks to. The user's browser, not
// the guest, opens the page of the authorization.
var loginHosts = append([]string{"claude.ai", "claude.com", "console.anthropic.com"}, claudeHosts...)

// setupTokenTerminal runs `claude setup-token` in a guest of its own, on a
// terminal of the guest, which the CLI needs.
func setupTokenTerminal(image, claudeDir string) func(context.Context, io.Reader, io.Writer) error {
	return func(ctx context.Context, in io.Reader, out io.Writer) error {
		img, err := oci.Pull(ctx, image, oci.Options{})
		if err != nil {
			return fmt.Errorf("pull %s: %w", image, err)
		}
		defer img.Close()
		empty, err := os.MkdirTemp("", "guardrake-login-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(empty)
		var network linux.NetworkConfig
		for _, host := range loginHosts {
			network.Allow = append(network.Allow, linuxnet.Allow(host).Port(443))
		}
		s, err := StartSandbox(ctx, SandboxConfig{
			Image: img, Workspace: empty, NoBaseline: true, Memory: loginMemory, Network: network,
			ReadOnly: []hostMount{{claudeDir, guestClaude}},
			Env: []string{
				"LD_LIBRARY_PATH=" + guestClaude + "/lib",
				"DISABLE_AUTOUPDATER=1",
				"BROWSER=/bin/true",
			},
		})
		if err != nil {
			return err
		}
		defer s.Close()
		cmd := s.vm.Command(guestClaude+"/bin/claude", "setup-token")
		cmd.User, cmd.Dir, cmd.Env = guestUser, guestWorkspace, s.env
		// Wide, so that neither the address nor the token is wrapped.
		cmd.Terminal = &linux.Terminal{Rows: 50, Cols: 1000}
		cmd.Stdin, cmd.Stdout = in, out
		err = cmd.Run(ctx)
		var exit *linux.ExitError
		if errors.As(err, &exit) {
			return fmt.Errorf("exit %d", exit.ExitCode())
		}
		return err
	}
}
