package docker

import (
	"context"
	"fmt"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

func (r *Runtime) StartContainer(ctx context.Context, name, containerPort string) (Result, error) {
	tag := slug(name) + ":latest"
	ctrName := "viman-" + slug(name)

	_, _ = r.cli.ContainerRemove(ctx, ctrName, client.ContainerRemoveOptions{Force: true})

	if containerPort == "" {
		containerPort = "80"
	}

	created, err := r.cli.ContainerCreate(ctx, client.ContainerCreateOptions{
		Name: ctrName,
		Config: &container.Config{
			Image: tag,
		},
		HostConfig: &container.HostConfig{
			PublishAllPorts: true,
		},
	})
	if err != nil {
		return Result{}, fmt.Errorf("container create: %w", err)
	}

	if _, err := r.cli.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return Result{}, fmt.Errorf("container start: %w", err)
	}

	inspected, err := r.cli.ContainerInspect(ctx, created.ID, client.ContainerInspectOptions{})
	if err != nil {
		return Result{}, fmt.Errorf("container inspect: %w", err)
	}

	hostPort := extractHostPort(inspected.Container.NetworkSettings.Ports, containerPort)
	var url string
	if hostPort != "" {
		url = fmt.Sprintf("http://localhost:%s", hostPort)
	}

	return Result{
		ContainerID: created.ID,
		URL:         url,
	}, nil
}

func (r *Runtime) StopContainer(ctx context.Context, name string) (Result, error) {
	ctrName := "viman-" + slug(name)
	timeout := 10

	if _, err := r.cli.ContainerStop(ctx, ctrName, client.ContainerStopOptions{
		Timeout: &timeout,
	}); err != nil {
		return Result{}, fmt.Errorf("container stop: %w", err)
	}

	return Result{ContainerID: ctrName}, nil
}
