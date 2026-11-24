package docker

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

type Runtime struct {
	cli      *client.Client
	reposDir string
}

type Result struct {
	ImageTag    string `json:"imageTag,omitempty"`
	ContainerID string `json:"containerId,omitempty"`
	URL         string `json:"url,omitempty"`
}

func New(reposDir string) (*Runtime, error) {
	if err := os.MkdirAll(reposDir, 0o755); err != nil {
		return nil, fmt.Errorf("mkdir repos: %w", err)
	}
	cli, err := client.New(client.FromEnv, client.WithUserAgent("viman-runtime/0.1"))
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}
	return &Runtime{cli: cli, reposDir: reposDir}, nil
}

func (r *Runtime) Close() error {
	return r.cli.Close()
}

func (r *Runtime) BuildImage(ctx context.Context, name, cloneURL, branch string) (Result, error) {
	repoPath, err := r.syncRepo(ctx, name, cloneURL, branch)
	if err != nil {
		return Result{}, err
	}

	tarReader, err := tarDir(repoPath)
	if err != nil {
		return Result{}, fmt.Errorf("tar context: %w", err)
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
		return Result{}, fmt.Errorf("image build: %w", err)
	}
	defer resp.Body.Close()

	if _, err := io.Copy(io.Discard, resp.Body); err != nil {
		return Result{}, fmt.Errorf("drain build stream: %w", err)
	}

	return Result{ImageTag: tag}, nil
}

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

func (r *Runtime) syncRepo(ctx context.Context, name, cloneURL, branch string) (string, error) {
	if branch == "" {
		branch = "main"
	}
	dst := filepath.Join(r.reposDir, slug(name))

	if _, err := os.Stat(filepath.Join(dst, ".git")); os.IsNotExist(err) {
		out, err := exec.CommandContext(ctx, "git", "clone", "--branch", branch, "--single-branch", cloneURL, dst).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("git clone: %s: %w", strings.TrimSpace(string(out)), err)
		}
		return dst, nil
	}

	if out, err := exec.CommandContext(ctx, "git", "-C", dst, "fetch", "origin", branch).CombinedOutput(); err != nil {
		return "", fmt.Errorf("git fetch: %s: %w", strings.TrimSpace(string(out)), err)
	}
	if out, err := exec.CommandContext(ctx, "git", "-C", dst, "reset", "--hard", "origin/"+branch).CombinedOutput(); err != nil {
		return "", fmt.Errorf("git reset: %s: %w", strings.TrimSpace(string(out)), err)
	}
	return dst, nil
}

func extractHostPort(ports network.PortMap, targetPort string) string {
	targetNum := strings.TrimSuffix(targetPort, "/tcp")
	for p, bindings := range ports {
		if len(bindings) == 0 {
			continue
		}
		if strings.TrimSuffix(p.String(), "/tcp") == targetNum || len(ports) == 1 {
			if !bindings[0].HostIP.IsValid() {
				continue
			}
			return bindings[0].HostPort
		}
	}
	return ""
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	return strings.NewReplacer("/", "-", "_", "-", " ", "-").Replace(s)
}

func tarDir(src string) (io.ReadCloser, error) {
	pr, pw := io.Pipe()
	go func() {
		tw := tar.NewWriter(pw)
		err := filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(src, path)
			if err != nil || rel == "." {
				return err
			}
			if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}
			hdr, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			hdr.Name = filepath.ToSlash(rel)
			if err := tw.WriteHeader(hdr); err != nil {
				return err
			}
			if !info.IsDir() {
				f, err := os.Open(path)
				if err != nil {
					return err
				}
				defer f.Close()
				if _, err := io.Copy(tw, f); err != nil {
					return err
				}
			}
			return nil
		})
		if closeErr := tw.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = pw.CloseWithError(err)
		} else {
			_ = pw.Close()
		}
	}()
	return pr, nil
}
