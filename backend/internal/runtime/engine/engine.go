// Package engine implements runtime.Runtime on top of the Docker Engine API.
// Podman serves the same API on its socket, so the docker and podman packages
// only differ in how they connect; everything else lives here.
package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"
	"strings"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/containerd/errdefs"
	"github.com/moby/moby/api/pkg/stdcopy"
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

func (e *Engine) StartContainer(ctx context.Context, opts runtimert.StartOptions) (runtimert.Result, error) {
	port, err := runtimert.ParseContainerPort(opts.ContainerPort)
	if err != nil {
		return runtimert.Result{}, err
	}

	// A leftover container with this exact name can only be a failed earlier
	// attempt of the same deployment; it never serves traffic.
	e.remove(ctx, opts.Container)

	// Bind to localhost only: the app is reached from outside through
	// Caddy + the Cloudflare tunnel, never directly.
	hostIP := netip.MustParseAddr("127.0.0.1")

	created, err := e.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: opts.Container,
		Config: &container.Config{
			Image:        opts.Image,
			Env:          opts.Env,
			ExposedPorts: network.PortSet{port: struct{}{}},
			Labels:       map[string]string{"viman.app": runtimert.Slug(opts.App), "viman.image": opts.Image},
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

	res, err := e.Inspect(ctx, opts.Container, opts.ContainerPort)
	if err != nil {
		e.remove(ctx, created.ID)
		return runtimert.Result{}, err
	}
	// The health check that follows polls until the app answers, and
	// reports crashes with the container's own output.
	return res, nil
}

func (e *Engine) Inspect(ctx context.Context, name, containerPort string) (runtimert.Result, error) {
	port, err := runtimert.ParseContainerPort(containerPort)
	if err != nil {
		return runtimert.Result{}, err
	}

	inspected, err := e.cli.ContainerInspect(ctx, name, client.ContainerInspectOptions{})
	if err != nil {
		return runtimert.Result{}, fmt.Errorf("%s container inspect: %w", e.kind, err)
	}
	c := inspected.Container

	res := runtimert.Result{
		ContainerID:   c.ID,
		ContainerPort: port.String(),
		Running:       c.State != nil && c.State.Running,
	}
	// With restart policy unless-stopped a crashing app is restarted over
	// and over and can look "running" between attempts. Any restart of a
	// container Viman just started means it crashed.
	if c.State != nil && (c.State.Restarting || c.RestartCount > 0) {
		res.Running = false
	}
	if c.Config != nil {
		res.ImageTag = c.Config.Image
	}
	if c.State != nil && !res.Running {
		res.ExitInfo = fmt.Sprintf("exited with code %d", c.State.ExitCode)
		if c.State.Restarting || c.RestartCount > 0 {
			res.ExitInfo = "keeps crashing and restarting"
		}
		if c.State.OOMKilled {
			res.ExitInfo += " (out of memory)"
		}
		if c.State.Error != "" {
			res.ExitInfo += ": " + c.State.Error
		}
	}
	if c.NetworkSettings == nil {
		return res, nil
	}

	// No binding yet (or the process just exited): report what we know and
	// let the caller's health check decide.
	bindings := c.NetworkSettings.Ports[port]
	if len(bindings) == 0 || bindings[0].HostPort == "" {
		return res, nil
	}

	res.HostIP = "127.0.0.1"
	res.HostPort = bindings[0].HostPort
	res.URL = "http://127.0.0.1:" + res.HostPort
	return res, nil
}

func (e *Engine) RemoveContainer(ctx context.Context, name string) error {
	timeout := 10
	if _, err := e.cli.ContainerStop(ctx, name, client.ContainerStopOptions{Timeout: &timeout}); err != nil {
		if errdefs.IsNotFound(err) {
			return nil
		}
		if errors.Is(err, context.Canceled) {
			return err
		}
		// Not running is fine; anything else is reported after removal.
	}
	if _, err := e.cli.ContainerRemove(ctx, name, client.ContainerRemoveOptions{Force: true}); err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("%s container remove: %w", e.kind, err)
	}
	return nil
}

func (e *Engine) Logs(ctx context.Context, name string, tail int) ([]string, error) {
	if tail <= 0 || tail > 5000 {
		tail = 300
	}
	rc, err := e.cli.ContainerLogs(ctx, name, client.ContainerLogsOptions{
		ShowStdout: true,
		ShowStderr: true,
		Timestamps: true,
		Tail:       strconv.Itoa(tail),
	})
	if err != nil {
		return nil, fmt.Errorf("%s container logs: %w", e.kind, err)
	}
	defer rc.Close()

	// Without a TTY the engine multiplexes stdout and stderr with 8-byte
	// frame headers; stdcopy strips them. Both go to one buffer, so lines
	// stay in the order they were written.
	var buf bytes.Buffer
	if _, err := stdcopy.StdCopy(&buf, &buf, rc); err != nil {
		return nil, fmt.Errorf("read container logs: %w", err)
	}
	text := strings.TrimRight(buf.String(), "\n")
	if text == "" {
		return []string{}, nil
	}
	return strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n"), nil
}

func (e *Engine) ImageExists(ctx context.Context, tag string) bool {
	_, err := e.cli.ImageInspect(ctx, tag)
	return err == nil
}

func (e *Engine) RemoveImage(ctx context.Context, tag string) error {
	if _, err := e.cli.ImageRemove(ctx, tag, client.ImageRemoveOptions{}); err != nil && !errdefs.IsNotFound(err) {
		return fmt.Errorf("%s image remove %s: %w", e.kind, tag, err)
	}
	return nil
}

func (e *Engine) remove(ctx context.Context, id string) {
	_, _ = e.cli.ContainerRemove(ctx, id, client.ContainerRemoveOptions{Force: true})
}
