package runtime

import (
	"context"
)

type Result struct {
	ImageTag    string `json:"imageTag,omitempty"`
	ContainerID string `json:"containerID,omitempty"`
	URL         string `json:"url,omitempty"`
}

type Runtime interface {
	BuildImage(ctx context.Context, name string, cloneURL string, branch string) (Result, error)
	StartContainer(ctx context.Context, name string, containerPort string) (Result, error)
	StopContainer(ctx context.Context, name string) (Result, error)
	Close() error
}
