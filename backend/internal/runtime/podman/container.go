package podman

import (
	"context"
	"fmt"
	"strings"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

func (r *Runtime) StartContainer(
	ctx context.Context,
	name, containerPort string,
) (runtimert.Result, error) {

	tag := slug(name) + ":latest"
	ctrName := "viman-" + slug(name)

	// Remove an existing container with the same name.
	_, _ = r.cli.ContainerRemove(
		ctx,
		ctrName,
		client.ContainerRemoveOptions{
			Force: true,
		},
	)

	if containerPort == "" {
		containerPort = "80"
	}

	created, err := r.cli.ContainerCreate(
		ctx,
		client.ContainerCreateOptions{
			Name: ctrName,
			Config: &container.Config{
				Image: tag,
			},
			HostConfig: &container.HostConfig{
				PublishAllPorts: true,
			},
		},
	)
	if err != nil {
		return runtimert.Result{}, fmt.Errorf(
			"podman container create: %w", err,
		)
	}

	if _, err := r.cli.ContainerStart(
		ctx,
		created.ID,
		client.ContainerStartOptions{},
	); err != nil {
		return runtimert.Result{}, fmt.Errorf(
			"podman container start: %w", err,
		)
	}

	inspected, err := r.cli.ContainerInspect(
		ctx,
		created.ID,
		client.ContainerInspectOptions{},
	)
	if err != nil {
		return runtimert.Result{}, fmt.Errorf(
			"podman container inspect: %w", err,
		)
	}

	hostPort := extractHostPort(
		inspected.Container.NetworkSettings.Ports,
		containerPort,
	)

	var url string
	if hostPort != "" {
		url = fmt.Sprintf("http://localhost:%s", hostPort)
	}

	return runtimert.Result{
		ContainerID: created.ID,
		URL:         url,
	}, nil
}

func (r *Runtime) StopContainer(
	ctx context.Context,
	name string,
) (runtimert.Result, error) {

	ctrName := "viman-" + slug(name)
	timeout := 10

	if _, err := r.cli.ContainerStop(
		ctx,
		ctrName,
		client.ContainerStopOptions{
			Timeout: &timeout,
		},
	); err != nil {
		return runtimert.Result{}, fmt.Errorf(
			"podman container stop: %w", err,
		)
	}

	return runtimert.Result{
		ContainerID: ctrName,
	}, nil
}

func extractHostPort(
	ports network.PortMap,
	targetPort string,
) string {

	targetNum := strings.TrimSuffix(targetPort, "/tcp")

	for port, bindings := range ports {
		if len(bindings) == 0 {
			continue
		}

		if strings.TrimSuffix(port.String(), "/tcp") == targetNum ||
			len(ports) == 1 {

			if !bindings[0].HostIP.IsValid() {
				continue
			}

			return bindings[0].HostPort
		}
	}

	return ""
}
