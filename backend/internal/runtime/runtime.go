package runtime

import (
	"context"
)

type Result struct {
	ImageTag      string `json:"imageTag,omitempty"`
	ContainerID   string `json:"containerId,omitempty"`
	ContainerPort string `json:"containerPort,omitempty"`
	HostIP        string `json:"hostIp,omitempty"`
	HostPort      string `json:"hostPort,omitempty"`
	URL           string `json:"url,omitempty"`
	Running       bool   `json:"running,omitempty"`
	Commit        string `json:"commit,omitempty"`
	CommitMessage string `json:"commitMessage,omitempty"`
	// ExposedPort is the first EXPOSE port of the Dockerfile that was built.
	ExposedPort string `json:"exposedPort,omitempty"`
	// Dockerfile says where the build file came from:
	// "repository", "docker init" or "built-in".
	Dockerfile string `json:"dockerfile,omitempty"`
}

// Runtime is a container engine (Docker, Podman, ...).
type Runtime interface {
	// BuildImage syncs the repository and builds <slug>:latest from its
	// Containerfile or Dockerfile, generating a Dockerfile when it has none.
	BuildImage(ctx context.Context, opts BuildOptions) (Result, error)
	// StartContainer replaces viman-<slug> with a fresh container from
	// <slug>:latest, publishing containerPort on a random 127.0.0.1 port.
	StartContainer(ctx context.Context, name string, containerPort string) (Result, error)
	StopContainer(ctx context.Context, name string) (Result, error)
	// Inspect reports whether viman-<slug> is running and on which host port.
	Inspect(ctx context.Context, name string, containerPort string) (Result, error)
	Close() error
}

// ContainerName is the engine-side name of an app's container.
func ContainerName(name string) string { return "viman-" + Slug(name) }

// ImageTag is the image an app's container runs.
func ImageTag(name string) string { return Slug(name) + ":latest" }
