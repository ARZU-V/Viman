package runtime

// source.go holds the parts of a deploy that are the same for every container
// engine: getting the code onto disk, packing it as a build context, and
// reading the engine's build output. Docker and Podman both call these.

import (
	"archive/tar"
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

// BuildOptions describes what to build.
type BuildOptions struct {
	// Name of the app. It is slugged before it is used for paths, image tags
	// and container names.
	Name     string
	CloneURL string
	Branch   string
	// Commit, when set, is the full 40-character SHA to build instead of
	// the tip of Branch.
	Commit string
	// Tag is the image tag to build. <slug>:latest is always tagged too.
	Tag string
	// BuildArgs are passed as --build-arg; the Dockerfile has to declare a
	// matching ARG to see them.
	BuildArgs map[string]string
	// Token is an optional GitHub installation token. When set it is used to
	// clone private repositories. It is never written to disk.
	Token string
	// PortHint is the port the app listens on, if the user said so. It is
	// used to answer docker init when a Dockerfile has to be generated.
	PortHint string
	// Log, when set, receives build output one line at a time.
	Log func(line string)
}

func (o BuildOptions) log(line string) {
	if o.Log != nil {
		o.Log(line)
	}
}

var nonDNS = regexp.MustCompile(`[^a-z0-9-]+`)
var dashes = regexp.MustCompile(`-{2,}`)
var fullSHA = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// Slug turns any name into a lowercase DNS label: a-z, 0-9 and '-', at most
// 63 characters. The same value is used for the repo folder, the image tag,
// the container name and the subdomain, so it must be safe for all four.
// Returns "" when nothing usable is left.
func Slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = nonDNS.ReplaceAllString(s, "-")
	s = dashes.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 63 {
		s = strings.TrimRight(s[:63], "-")
	}
	return s
}

// SourceInfo describes the commit that was checked out.
type SourceInfo struct {
	Path          string
	Commit        string // short SHA
	FullCommit    string
	CommitMessage string
}

// SyncRepo makes reposDir/<slug> an exact copy of a branch tip or of one
// commit. It shallow-fetches and hard-resets every time, so local edits and
// leftover build files never leak into the next build.
func SyncRepo(ctx context.Context, reposDir string, opts BuildOptions) (SourceInfo, error) {
	name := Slug(opts.Name)
	if name == "" {
		return SourceInfo{}, errors.New("app name is empty after slugging")
	}
	if opts.CloneURL == "" {
		return SourceInfo{}, errors.New("clone URL is required")
	}
	branch := opts.Branch
	if branch == "" {
		branch = "main"
	}

	authURL, err := withToken(opts.CloneURL, opts.Token)
	if err != nil {
		return SourceInfo{}, err
	}

	ref := branch
	if opts.Commit != "" {
		if !fullSHA.MatchString(opts.Commit) {
			return SourceInfo{}, fmt.Errorf("commit must be a full 40-character SHA, got %q", opts.Commit)
		}
		ref = strings.ToLower(opts.Commit)
	}

	dst := filepath.Join(reposDir, name)
	git := gitRunner{ctx: ctx, secret: opts.Token}

	if _, err := os.Stat(filepath.Join(dst, ".git")); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(dst, 0o755); err != nil {
			return SourceInfo{}, err
		}
		if err := git.run(dst, "init", "-q"); err != nil {
			return SourceInfo{}, err
		}
		// The URL without the token, so it never sits in .git/config.
		if err := git.run(dst, "remote", "add", "origin", opts.CloneURL); err != nil {
			return SourceInfo{}, err
		}
	}

	if opts.Commit != "" {
		opts.log(fmt.Sprintf("Fetching commit %s from %s", ref[:7], opts.CloneURL))
	} else {
		opts.log(fmt.Sprintf("Fetching latest %s from %s", branch, opts.CloneURL))
	}
	// Fetch from the URL directly (not "origin") so a fresh token is used
	// every time; installation tokens expire after an hour. GitHub serves
	// any commit by SHA, so the same shallow fetch works for exact commits.
	if err := git.run(dst, "fetch", "--depth", "1", authURL, ref); err != nil {
		return SourceInfo{}, err
	}
	if err := git.run(dst, "reset", "--hard", "FETCH_HEAD"); err != nil {
		return SourceInfo{}, err
	}
	if err := git.run(dst, "clean", "-fdx"); err != nil {
		return SourceInfo{}, err
	}

	commit, _ := git.output(dst, "rev-parse", "--short", "HEAD")
	message, _ := git.output(dst, "log", "-1", "--pretty=%s")
	opts.log(fmt.Sprintf("Checked out %s @ %s", branch, commit))
	full, _ := git.output(dst, "rev-parse", "HEAD")

	return SourceInfo{Path: dst, Commit: commit, FullCommit: full, CommitMessage: message}, nil
}

// withToken puts the token into an https clone URL as GitHub expects:
// https://x-access-token:<token>@github.com/owner/repo.git
func withToken(cloneURL, token string) (string, error) {
	if token == "" {
		return cloneURL, nil
	}
	u, err := url.Parse(cloneURL)
	if err != nil {
		return "", fmt.Errorf("parse clone URL: %w", err)
	}
	if u.Scheme != "https" {
		return cloneURL, nil
	}
	u.User = url.UserPassword("x-access-token", token)
	return u.String(), nil
}

type gitRunner struct {
	ctx    context.Context
	secret string
}

func (g gitRunner) cmd(dir string, args ...string) *exec.Cmd {
	// -c credential.helper= stops Git Credential Manager from opening a login
	// window on the server; GIT_TERMINAL_PROMPT=0 makes git fail instead of
	// waiting for a password that will never be typed.
	full := append([]string{"-c", "credential.helper="}, args...)
	c := exec.CommandContext(g.ctx, "git", full...)
	if dir != "" {
		c.Dir = dir
	}
	c.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	return c
}

func (g gitRunner) run(dir string, args ...string) error {
	out, err := g.cmd(dir, args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("git %s: %s: %w", args[0], g.mask(strings.TrimSpace(string(out))), err)
	}
	return nil
}

func (g gitRunner) output(dir string, args ...string) (string, error) {
	out, err := g.cmd(dir, args...).Output()
	return strings.TrimSpace(string(out)), err
}

// mask removes the token from git output before it reaches logs or the UI.
func (g gitRunner) mask(s string) string {
	if g.secret == "" {
		return s
	}
	return strings.ReplaceAll(s, g.secret, "***")
}

// TarDir streams dir as a tar archive (the "build context"), skipping .git.
func TarDir(src string) io.ReadCloser {
	pr, pw := io.Pipe()

	go func() {
		tw := tar.NewWriter(pw)

		err := filepath.Walk(src, func(path string, info os.FileInfo, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			rel, err := filepath.Rel(src, path)
			if err != nil {
				return err
			}
			if rel == "." {
				return nil
			}
			if rel == ".git" || strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
				if info.IsDir() {
					return filepath.SkipDir
				}
				return nil
			}

			header, err := tar.FileInfoHeader(info, "")
			if err != nil {
				return err
			}
			header.Name = filepath.ToSlash(rel)
			if err := tw.WriteHeader(header); err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return nil
			}

			file, err := os.Open(path)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(tw, file)
			closeErr := file.Close()
			if copyErr != nil {
				return copyErr
			}
			return closeErr
		})

		if closeErr := tw.Close(); err == nil {
			err = closeErr
		}
		if err != nil {
			_ = pw.CloseWithError(err)
			return
		}
		_ = pw.Close()
	}()

	return pr
}

// buildMessage is one JSON object from the Docker/Podman build stream.
type buildMessage struct {
	Stream      string `json:"stream"`
	Status      string `json:"status"`
	Error       string `json:"error"`
	ErrorDetail struct {
		Message string `json:"message"`
	} `json:"errorDetail"`
}

// ReadBuildStream reads the engine's build output to the end. A failed build
// does NOT make ImageBuild return an error: the failure only appears as an
// "error" field inside this stream. So the stream has to be read and checked,
// not just discarded.
func ReadBuildStream(r io.Reader, log func(string)) error {
	dec := json.NewDecoder(bufio.NewReader(r))
	for {
		var msg buildMessage
		if err := dec.Decode(&msg); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return fmt.Errorf("read build output: %w", err)
		}
		if msg.Error != "" || msg.ErrorDetail.Message != "" {
			text := msg.ErrorDetail.Message
			if text == "" {
				text = msg.Error
			}
			return fmt.Errorf("build failed: %s", strings.TrimSpace(text))
		}
		if log == nil {
			continue
		}
		text := msg.Stream
		if text == "" {
			text = msg.Status
		}
		for _, line := range strings.Split(text, "\n") {
			if line = strings.TrimRight(line, "\r "); line != "" {
				log(line)
			}
		}
	}
}
