// Package engine implements runtime.Runtime on top of the Docker Engine API.
// Podman serves the same API on its socket, so the docker and podman packages
// only differ in how they connect; everything else lives here.
package engine

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

type Engine struct {
	kind     string // "docker" or "podman", used in error messages
	cli      *client.Client
	reposDir string
}

var _ runtimert.Runtime = (*Engine)(nil)

func New(kind string, cli *client.Client, reposDir string) (*Engine, error) {
	if err := os.MkdirAll(reposDir, 0o755); err != nil {
		return nil, fmt.Errorf("create repos dir: %w", err)
	}
	return &Engine{kind: kind, cli: cli, reposDir: reposDir}, nil
}

func (e *Engine) Close() error { return e.cli.Close() }

// Ping checks that the engine is reachable.
func (e *Engine) Ping(ctx context.Context) error {
	_, err := e.cli.Ping(ctx, client.PingOptions{})
	return err
}

func (e *Engine) StartContainer(ctx context.Context, name, containerPort string) (runtimert.Result, error) {
	tag := runtimert.ImageTag(name)
	ctrName := runtimert.ContainerName(name)

	port, err := runtimert.ParseContainerPort(containerPort)
	if err != nil {
		return runtimert.Result{}, err
	}

	// Replace any previous container of this app.
	_, _ = e.cli.ContainerRemove(ctx, ctrName, client.ContainerRemoveOptions{Force: true})

	// Bind to localhost only: the app is reached from outside through
	// Caddy + the Cloudflare tunnel, never directly.
	hostIP := netip.MustParseAddr("127.0.0.1")

	created, err := e.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: ctrName,
		Config: &container.Config{
			Image:        tag,
			ExposedPorts: network.PortSet{port: struct{}{}},
			Labels:       map[string]string{"viman.app": runtimert.Slug(name)},
		},
		HostConfig: &container.HostConfig{
			PortBindings: network.PortMap{
				// Empty HostPort asks the engine for any free port.
				port: []network.PortBinding{{HostIP: hostIP, HostPort: ""}},
			},
			// Keep apps running across engine/host restarts even when the
			// Viman control plane is down.
			RestartPolicy: container.RestartPolicy{Name: container.RestartPolicyUnlessStopped},
		},
	})
	if err != nil {
		return runtimert.Result{}, fmt.Errorf("%s container create: %w", e.kind, err)
	}

	if _, err := e.cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		e.remove(ctx, created.ID)
		return runtimert.Result{}, fmt.Errorf("%s container start: %w", e.kind, err)
	}

	res, err := e.Inspect(ctx, name, containerPort)
	if err != nil {
		e.remove(ctx, created.ID)
		return runtimert.Result{}, err
	}
	if !res.Running {
		return runtimert.Result{}, fmt.Errorf("container exited right after starting; check that the app listens on port %s", port)
	}
	return res, nil
}

func (e *Engine) Inspect(ctx context.Context, name, containerPort string) (runtimert.Result, error) {
	port, err := runtimert.ParseContainerPort(containerPort)
	if err != nil {
		return runtimert.Result{}, err
	}

	inspected, err := e.cli.ContainerInspect(ctx, runtimert.ContainerName(name), client.ContainerInspectOptions{})
	if err != nil {
		return runtimert.Result{}, fmt.Errorf("%s container inspect: %w", e.kind, err)
	}
	c := inspected.Container

	res := runtimert.Result{
		ContainerID:   c.ID,
		ContainerPort: port.String(),
		ImageTag:      runtimert.ImageTag(name),
		Running:       c.State != nil && c.State.Running,
	}
	if c.NetworkSettings == nil {
		return res, nil
	}

	bindings := c.NetworkSettings.Ports[port]
	if len(bindings) == 0 || bindings[0].HostPort == "" {
		if res.Running {
			return res, fmt.Errorf("no host port allocated for container port %s", port)
		}
		return res, nil
	}

	res.HostIP = "127.0.0.1"
	res.HostPort = bindings[0].HostPort
	res.URL = "http://127.0.0.1:" + res.HostPort
	return res, nil
}

func (e *Engine) StopContainer(ctx context.Context, name string) (runtimert.Result, error) {
	ctrName := runtimert.ContainerName(name)
	timeout := 10

	if _, err := e.cli.ContainerStop(ctx, ctrName, client.ContainerStopOptions{Timeout: &timeout}); err != nil {
		if errors.Is(err, context.Canceled) {
			return runtimert.Result{}, err
		}
		return runtimert.Result{}, fmt.Errorf("%s container stop: %w", e.kind, err)
	}
	return runtimert.Result{ContainerID: ctrName}, nil
}

func (e *Engine) remove(ctx context.Context, id string) {
	_, _ = e.cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
}
