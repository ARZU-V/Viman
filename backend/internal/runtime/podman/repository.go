package podman

import (
	"archive/tar"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func (r *Runtime) syncRepo(
	ctx context.Context,
	name string,
	cloneURL string,
	branch string,
) (string, error) {

	if branch == "" {
		branch = "main"
	}

	dst := filepath.Join(r.reposDir, slug(name))

	if _, err := os.Stat(filepath.Join(dst, ".git")); os.IsNotExist(err) {
		out, err := exec.CommandContext(
			ctx,
			"git",
			"clone",
			"--branch", branch,
			"--single-branch",
			cloneURL,
			dst,
		).CombinedOutput()

		if err != nil {
			return "", fmt.Errorf(
				"git clone: %s: %w",
				strings.TrimSpace(string(out)),
				err,
			)
		}

		return dst, nil
	}

	out, err := exec.CommandContext(
		ctx,
		"git",
		"-C", dst,
		"fetch",
		"origin",
		branch,
	).CombinedOutput()

	if err != nil {
		return "", fmt.Errorf(
			"git fetch: %s: %w",
			strings.TrimSpace(string(out)),
			err,
		)
	}

	out, err = exec.CommandContext(
		ctx,
		"git",
		"-C", dst,
		"reset",
		"--hard",
		"origin/"+branch,
	).CombinedOutput()

	if err != nil {
		return "", fmt.Errorf(
			"git reset: %s: %w",
			strings.TrimSpace(string(out)),
			err,
		)
	}

	return dst, nil
}

func tarDir(src string) (io.ReadCloser, error) {
	pr, pw := io.Pipe()

	go func() {
		tw := tar.NewWriter(pw)

		err := filepath.Walk(src, func(
			path string,
			info os.FileInfo,
			walkErr error,
		) error {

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

			if rel == ".git" ||
				strings.HasPrefix(rel, ".git"+string(filepath.Separator)) {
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

			if !info.IsDir() {
				file, err := os.Open(path)
				if err != nil {
					return err
				}

				_, copyErr := io.Copy(tw, file)
				closeErr := file.Close()

				if copyErr != nil {
					return copyErr
				}

				if closeErr != nil {
					return closeErr
				}
			}

			return nil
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

	return pr, nil
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))

	return strings.NewReplacer(
		"/", "-",
		"_", "-",
		" ", "-",
	).Replace(s)
}
