package engine

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"strings"
	"sync"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
	"github.com/ARZU-V/viman/internal/runtime/dockerfile"
	"github.com/moby/moby/client"
)

// BuildImage: sync the repo → make sure it has a Dockerfile (generate one if
// not) → build <slug>:latest. If a docker-init Dockerfile fails to build, it
// is swapped for the built-in one and the build is retried once.
func (e *Engine) BuildImage(ctx context.Context, opts runtimert.BuildOptions) (runtimert.Result, error) {
	log := opts.Log
	if log == nil {
		log = func(string) {}
	}

	src, err := runtimert.SyncRepo(ctx, e.reposDir, opts)
	if err != nil {
		return runtimert.Result{}, fmt.Errorf("sync repository: %w", err)
	}

	file, err := dockerfile.Ensure(ctx, src.Path, opts.PortHint, log)
	if err != nil {
		return runtimert.Result{}, err
	}

	tag := runtimert.ImageTag(opts.Name)
	err = e.build(ctx, src.Path, file.File, tag, log)

	if err != nil && file.Method == "docker init" && ctx.Err() == nil {
		log(fmt.Sprintf("The docker init Dockerfile did not build (%v); retrying with the built-in generator", err))
		file, err = dockerfile.UseBuiltIn(src.Path, log)
		if err != nil {
			return runtimert.Result{}, err
		}
		err = e.build(ctx, src.Path, file.File, tag, log)
	}
	if err != nil {
		return runtimert.Result{}, err
	}

	return runtimert.Result{
		ImageTag:      tag,
		Commit:        src.Commit,
		CommitMessage: src.CommitMessage,
		ExposedPort:   file.Port,
		Dockerfile:    file.Method,
	}, nil
}

// build prefers the engine's CLI (`docker build` / `podman build`): it uses
// BuildKit, which modern Dockerfiles need for `RUN --mount=...` (docker init
// generates those), and prints plain, readable progress. Without the CLI it
// falls back to the classic builder over the API.
func (e *Engine) build(ctx context.Context, dir, file, tag string, log func(string)) error {
	log(fmt.Sprintf("Building image %s from %s", tag, file))
	if bin, err := exec.LookPath(e.kind); err == nil {
		return buildWithCLI(ctx, bin, e.kind, dir, file, tag, log)
	}
	log(fmt.Sprintf("%s CLI not found; building through the API (classic builder, no BuildKit)", e.kind))
	return e.buildWithAPI(ctx, dir, file, tag, log)
}

func buildWithCLI(ctx context.Context, bin, kind, dir, file, tag string, log func(string)) error {
	args := []string{"build", "-f", file, "-t", tag}
	if kind == "docker" {
		args = append(args, "--progress=plain")
	}
	args = append(args, ".")

	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "DOCKER_BUILDKIT=1")

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout // BuildKit writes progress to stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("start %s build: %w", kind, err)
	}

	tail := newTail(6)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r ")
		if line == "" {
			continue
		}
		tail.add(line)
		log(line)
	}

	if err := cmd.Wait(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("build failed: %s", tail.String())
	}
	return nil
}

func (e *Engine) buildWithAPI(ctx context.Context, dir, file, tag string, log func(string)) error {
	buildCtx := runtimert.TarDir(dir)
	defer buildCtx.Close()

	resp, err := e.cli.ImageBuild(ctx, buildCtx, client.ImageBuildOptions{
		Tags:        []string{tag},
		Dockerfile:  file,
		Remove:      true,
		ForceRemove: true,
	})
	if err != nil {
		return fmt.Errorf("%s image build: %w", e.kind, err)
	}
	defer resp.Body.Close()
	return runtimert.ReadBuildStream(resp.Body, log)
}

// tail keeps the last n lines, to explain a failed build in one message.
type tail struct {
	mu    sync.Mutex
	n     int
	lines []string
}

func newTail(n int) *tail { return &tail{n: n} }

func (t *tail) add(s string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, s)
	if len(t.lines) > t.n {
		t.lines = t.lines[1:]
	}
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if len(t.lines) == 0 {
		return "no output"
	}
	return strings.Join(t.lines, " | ")
}
