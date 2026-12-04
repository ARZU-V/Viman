package podman

import (
	"context"
	"fmt"
	"io"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/moby/moby/client"
)

func (r *Runtime) BuildImage(
	ctx context.Context,
	name, cloneURL, branch string,
) (runtimert.Result, error) {

	repoPath, err := r.syncRepo(ctx, name, cloneURL, branch)
	if err != nil {
		return runtimert.Result{}, fmt.Errorf("sync repository: %w", err)
	}

	tarReader, err := tarDir(repoPath)
	if err != nil {
		return runtimert.Result{}, fmt.Errorf("tar context: %w", err)
	}
	defer tarReader.Close()

	tag := slug(name) + ":latest"

	resp, err := r.cli.ImageBuild(ctx, tarReader, client.ImageBuildOptions{
		Tags:        []string{tag},
		Dockerfile:  "Containerfile",
		Remove:      true,
		ForceRemove: true,
	})
	if err != nil {
		return runtimert.Result{}, fmt.Errorf("podman image build: %w", err)
	}
	defer resp.Body.Close()

	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return runtimert.Result{}, fmt.Errorf("drain build stream: %w", err)
	}

	return runtimert.Result{
		ImageTag: tag,
	}, nil
}
