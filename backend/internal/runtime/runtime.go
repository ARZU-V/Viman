package runtime

import (
	"context"
	"strings"
)

type Result struct {
	ImageTag      string `json:"imageTag,omitempty"`
	ContainerID   string `json:"containerId,omitempty"`
	ContainerPort string `json:"containerPort,omitempty"`
	HostIP        string `json:"hostIp,omitempty"`
	HostPort      string `json:"hostPort,omitempty"`
	URL           string `json:"url,omitempty"`
	Running       bool   `json:"running,omitempty"`
	// ExitInfo explains why a container that should run has stopped.
	ExitInfo      string `json:"exitInfo,omitempty"`
	Commit        string `json:"commit,omitempty"`
	FullCommit    string `json:"fullCommit,omitempty"`
	CommitMessage string `json:"commitMessage,omitempty"`
	// ExposedPort is the first EXPOSE port of the Dockerfile that was built.
	ExposedPort string `json:"exposedPort,omitempty"`
	// Dockerfile says where the build file came from:
	// "repository", "docker init" or "built-in".
	Dockerfile string `json:"dockerfile,omitempty"`
}

// Runtime is a container engine (Docker, Podman, ...).
//
// Containers are addressed by their full engine-side name. An app can have
// two containers at once during a deploy (the live one and its replacement),
// which is what makes zero-downtime swaps possible.
type Runtime interface {
	// BuildImage syncs the repository (a branch tip or an exact commit) and
	// builds opts.Tag from its Containerfile or Dockerfile, generating a
	// Dockerfile when it has none.
	BuildImage(ctx context.Context, opts BuildOptions) (Result, error)
	// StartContainer creates and starts a new container next to any existing
	// ones, publishing the container port on a random 127.0.0.1 port.
	StartContainer(ctx context.Context, opts StartOptions) (Result, error)
	// RemoveContainer stops (with a grace period) and deletes a container.
	// A container that does not exist is not an error.
	RemoveContainer(ctx context.Context, container string) error
	// Inspect reports whether a container is running and on which host port.
	Inspect(ctx context.Context, container, containerPort string) (Result, error)
	// Logs returns the last tail lines a container wrote to stdout/stderr.
	Logs(ctx context.Context, container string, tail int) ([]string, error)
	// ImageExists reports whether an image tag is present locally.
	ImageExists(ctx context.Context, tag string) bool
	// RemoveImage deletes an image tag. A missing tag is not an error.
	RemoveImage(ctx context.Context, tag string) error
	Close() error
}

// StartOptions describes a container to start.
type StartOptions struct {
	App           string   // app name, stored as the viman.app label
	Container     string   // engine-side name, see ContainerName
	Image         string   // image tag to run
	ContainerPort string   // port the app listens on inside the container
	Env           []string // "KEY=value" entries
}

// ContainerName is the engine-side name of one of an app's containers.
// Each deployment gets its own instance suffix so the next version can start
// while the current one still serves traffic. An empty instance gives the
// name used before zero-downtime deploys existed.
func ContainerName(name, instance string) string {
	if instance == "" {
		return "viman-" + Slug(name)
	}
	return "viman-" + Slug(name) + "-" + instance
}

// ImageTag is the image a deployment builds: <slug>:<deployment id>, so
// earlier images stay around for rollbacks. An empty id gives <slug>:latest.
func ImageTag(name, deploymentID string) string {
	if deploymentID == "" {
		return Slug(name) + ":latest"
	}
	return Slug(name) + ":" + strings.ToLower(deploymentID)
}
