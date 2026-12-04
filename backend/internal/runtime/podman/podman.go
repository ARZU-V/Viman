// Package podman connects Viman to Podman's Docker-compatible API socket.
package podman

import (
	"fmt"
	"os"

	"github.com/ARZU-V/viman/internal/runtime/engine"
	"github.com/moby/moby/client"
)

// New connects to $PODMAN_HOST, or the rootless socket of the current user.
func New(reposDir string) (*engine.Engine, error) {
	host := os.Getenv("PODMAN_HOST")
	if host == "" {
		dir := os.Getenv("XDG_RUNTIME_DIR")
		if dir == "" {
			dir = fmt.Sprintf("/run/user/%d", os.Getuid())
		}
		host = "unix://" + dir + "/podman/podman.sock"
	}

	cli, err := client.New(
		client.WithHost(host),
		client.WithAPIVersionFromEnv(),
		client.WithUserAgent("viman-runtime/0.1"),
	)
	if err != nil {
		return nil, fmt.Errorf("podman client: %w", err)
	}
	return engine.New("podman", cli, reposDir)
}
