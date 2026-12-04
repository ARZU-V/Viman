// Package docker connects Viman to a Docker Engine.
package docker

import (
	"fmt"

	"github.com/ARZU-V/viman/internal/runtime/engine"
	"github.com/moby/moby/client"
)

// New connects using the standard DOCKER_HOST / DOCKER_* environment, falling
// back to the platform default (named pipe on Windows, socket on Linux).
func New(reposDir string) (*engine.Engine, error) {
	cli, err := client.New(client.FromEnv, client.WithUserAgent("viman-runtime/0.1"))
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}
	return engine.New("docker", cli, reposDir)
}
