package podman

import (
	"os"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/moby/moby/client"
)

type Runtime struct {
	cli      *client.Client
	reposDir string
}

// Compile-time interface verification.
var _ runtimert.Runtime = (*Runtime)(nil)

func New(reposDir string) (*Runtime, error) {
	if err := os.MkdirAll(reposDir, 0755); err != nil {
		return nil, err
	}

	host := os.Getenv("PODMAN_HOST")

	if host == "" {
		host = "unix:///run/user/1000/podman/podman.sock"
	}

	cli, err := client.New(
		client.WithHost(host),
		client.WithAPIVersionFromEnv(),
		client.WithUserAgent("viman-runtime/0.1"),
	)

	if err != nil {
		return nil, err
	}

	return &Runtime{
		cli:      cli,
		reposDir: reposDir,
	}, nil
}

func (r *Runtime) Close() error {
	return r.cli.Close()
}
