// Package dockerfile makes sure a repository can be built as an image. When a
// repo has no Containerfile or Dockerfile, one is generated:
//
//  1. with `docker init` (Docker's own generator), driven through a
//     pseudo-terminal and accepting its detected defaults;
//  2. if docker init is missing or fails, with Viman's built-in templates.
//
// Generated files only exist in Viman's working copy of the repo; nothing is
// pushed back to GitHub.
package dockerfile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Result says which build file to use and where it came from.
type Result struct {
	File      string // "Containerfile" or "Dockerfile"
	Generated bool
	Method    string // "repository" | "docker init" | "built-in"
	Stack     string // e.g. "Node.js", "Python" (built-in only)
	Port      string // from EXPOSE, "" if none
}

// Find returns the repo's own build file, if it has one.
func Find(dir string) (string, bool) {
	for _, name := range []string{"Containerfile", "Dockerfile"} {
		if info, err := os.Stat(filepath.Join(dir, name)); err == nil && !info.IsDir() {
			return name, true
		}
	}
	return "", false
}

// Ensure returns the build file for dir, generating one when missing.
// portHint is the port the user asked for ("" = guess from the stack); it is
// used when docker init asks which port the app listens on.
func Ensure(ctx context.Context, dir, portHint string, log func(string)) (Result, error) {
	if log == nil {
		log = func(string) {}
	}

	if name, ok := Find(dir); ok {
		return Result{File: name, Method: "repository", Port: portOf(dir, name)}, nil
	}

	log("No Containerfile or Dockerfile in the repository; generating one")

	port := portHint
	if port == "" {
		port = guessPort(dir)
	}
	err := runDockerInit(ctx, dir, port, log)
	if err == nil {
		res := Result{File: "Dockerfile", Generated: true, Method: "docker init", Port: portOf(dir, "Dockerfile")}
		log(fmt.Sprintf("Generated Dockerfile with docker init (port %s)", orNone(res.Port)))
		logFile(dir, "Dockerfile", log)
		return res, nil
	}
	if errors.Is(err, ErrDockerInitUnavailable) {
		log("docker init is not installed here (it ships with Docker Desktop); using the built-in generator")
	} else {
		log(fmt.Sprintf("docker init did not succeed (%v); using the built-in generator", err))
	}
	return UseBuiltIn(dir, log)
}

// UseBuiltIn replaces any generated build files in dir with Viman's built-in
// Dockerfile for the detected stack. The engine also calls it when a
// docker-init Dockerfile fails to build (e.g. it expects a lockfile the repo
// does not have).
func UseBuiltIn(dir string, log func(string)) (Result, error) {
	if log == nil {
		log = func(string) {}
	}
	// Only the Dockerfile is replaced; a .dockerignore (the repo's own or
	// docker init's) is kept because it only makes the build context smaller.
	_ = os.Remove(filepath.Join(dir, "Dockerfile"))

	stack, content, err := builtIn(dir)
	if err != nil {
		return Result{}, err
	}
	if err := os.WriteFile(filepath.Join(dir, "Dockerfile"), []byte(content), 0o644); err != nil {
		return Result{}, fmt.Errorf("write Dockerfile: %w", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".dockerignore")); errors.Is(err, os.ErrNotExist) {
		_ = os.WriteFile(filepath.Join(dir, ".dockerignore"), []byte(dockerignore), 0o644)
	}

	res := Result{File: "Dockerfile", Generated: true, Method: "built-in", Stack: stack, Port: ExposedPort(content)}
	log(fmt.Sprintf("Generated Dockerfile for %s (port %s)", stack, orNone(res.Port)))
	logFile(dir, "Dockerfile", log)
	return res, nil
}

func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}

// logFile prints the generated file into the deploy log so you can see (and
// copy into your repo) exactly what was built.
func logFile(dir, name string, log func(string)) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return
	}
	log("----- " + name + " -----")
	for _, line := range strings.Split(strings.TrimRight(string(data), "\n"), "\n") {
		if t := strings.TrimSpace(line); t == "" || strings.HasPrefix(t, "#") {
			continue // docker init's files are mostly comments
		}
		log("  " + line)
	}
	log("-----")
}

func portOf(dir, name string) string {
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return ""
	}
	return ExposedPort(string(data))
}

var exposeRe = regexp.MustCompile(`(?im)^\s*EXPOSE\s+(\d+)`)

// ExposedPort returns the first port in an EXPOSE line, or "".
func ExposedPort(dockerfile string) string {
	if m := exposeRe.FindStringSubmatch(dockerfile); m != nil {
		return m[1]
	}
	return ""
}

// ---------------------------------------------------------------------------
// Built-in generator
// ---------------------------------------------------------------------------

const dockerignore = `.git
node_modules
**/__pycache__
.venv
venv
dist
target
.env
*.log
`

func exists(dir, name string) bool {
	_, err := os.Stat(filepath.Join(dir, name))
	return err == nil
}

func read(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, name))
	return string(b)
}

// guessPort is the conventional port for the detected stack.
func guessPort(dir string) string {
	if _, content, err := builtIn(dir); err == nil {
		if p := ExposedPort(content); p != "" {
			return p
		}
	}
	return "8080"
}

// builtIn detects the stack from well-known files and returns a Dockerfile.
func builtIn(dir string) (stack, dockerfile string, err error) {
	switch {
	case exists(dir, "package.json"):
		return node(dir)
	case exists(dir, "requirements.txt") || exists(dir, "pyproject.toml"):
		return "Python", python(dir), nil
	case exists(dir, "go.mod"):
		return "Go", goApp(dir), nil
	case exists(dir, "Cargo.toml"):
		return "Rust", rust(dir), nil
	case exists(dir, "index.html"):
		return "Static site", staticSite, nil
	}
	return "", "", errors.New("could not detect the project type (looked for package.json, requirements.txt, pyproject.toml, go.mod, Cargo.toml, index.html); add a Dockerfile to the repository")
}

// ---- Node.js ----

type packageJSON struct {
	Main            string            `json:"main"`
	Scripts         map[string]string `json:"scripts"`
	Dependencies    map[string]string `json:"dependencies"`
	DevDependencies map[string]string `json:"devDependencies"`
	Engines         struct {
		Node string `json:"node"`
	} `json:"engines"`
}

func (p packageJSON) has(dep string) bool {
	_, a := p.Dependencies[dep]
	_, b := p.DevDependencies[dep]
	return a || b
}

var majorRe = regexp.MustCompile(`\d+`)

func node(dir string) (string, string, error) {
	var pkg packageJSON
	if err := json.Unmarshal([]byte(read(dir, "package.json")), &pkg); err != nil {
		return "", "", fmt.Errorf("parse package.json: %w", err)
	}

	version := "22"
	if m := majorRe.FindString(pkg.Engines.Node); m != "" {
		version = m
	}

	install, run := "npm ci", "npm run"
	lock := "package-lock.json*"
	switch {
	case exists(dir, "pnpm-lock.yaml"):
		install, run, lock = "corepack enable && pnpm install --frozen-lockfile", "pnpm run", "pnpm-lock.yaml"
	case exists(dir, "yarn.lock"):
		install, run, lock = "corepack enable && yarn install --frozen-lockfile", "yarn run", "yarn.lock"
	case !exists(dir, "package-lock.json"):
		install = "npm install"
	}

	_, hasBuild := pkg.Scripts["build"]
	_, hasStart := pkg.Scripts["start"]

	// Front-end only app (Vite, CRA, ...): build it, serve the files with nginx.
	if !hasStart && hasBuild {
		out := "dist"
		if pkg.has("react-scripts") {
			out = "build"
		}
		return "Node.js (static build)", fmt.Sprintf(`# Generated by Viman: static front-end build served by nginx
FROM node:%[1]s-alpine AS build
WORKDIR /app
COPY package.json %[2]s ./
RUN %[3]s
COPY . .
RUN %[4]s build

FROM nginx:alpine
COPY --from=build /app/%[5]s /usr/share/nginx/html
EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
`, version, lock, install, run, out), nil
	}

	start := "npm start"
	switch {
	case hasStart:
		start = run + " start"
	case pkg.Main != "":
		start = "node " + pkg.Main
	case exists(dir, "server.js"):
		start = "node server.js"
	default:
		start = "node index.js"
	}
	buildStep := ""
	if hasBuild {
		buildStep = "RUN " + run + " build\n"
	}
	port := "3000"

	return "Node.js", fmt.Sprintf(`# Generated by Viman: Node.js service
FROM node:%[1]s-alpine
WORKDIR /app
COPY package.json %[2]s ./
# Install before NODE_ENV=production so build-time devDependencies exist.
RUN %[3]s
COPY . .
%[4]sENV NODE_ENV=production PORT=%[5]s
EXPOSE %[5]s
CMD %[6]s
`, version, lock, install, buildStep, port, shellCmd(start)), nil
}

// ---- Python ----

func python(dir string) string {
	reqs := strings.ToLower(read(dir, "requirements.txt") + read(dir, "pyproject.toml"))
	module := "app"
	if exists(dir, "main.py") {
		module = "main"
	}

	install := "pip install --no-cache-dir -r requirements.txt"
	if !exists(dir, "requirements.txt") {
		install = "pip install --no-cache-dir ."
	}

	var start string
	switch {
	case exists(dir, "manage.py"):
		start = "python manage.py runserver 0.0.0.0:8000"
	case strings.Contains(reqs, "fastapi"):
		install += " uvicorn"
		start = fmt.Sprintf("uvicorn %s:app --host 0.0.0.0 --port 8000", module)
	case strings.Contains(reqs, "flask"):
		install += " gunicorn"
		start = fmt.Sprintf("gunicorn --bind 0.0.0.0:8000 %s:app", module)
	default:
		start = "python " + module + ".py"
	}

	return fmt.Sprintf(`# Generated by Viman: Python service
FROM python:3.12-slim
WORKDIR /app
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PORT=8000
COPY . .
RUN %s
EXPOSE 8000
CMD %s
`, install, shellCmd(start))
}

// ---- Go ----

var goVersionRe = regexp.MustCompile(`(?m)^go\s+(\d+\.\d+)`)

func goApp(dir string) string {
	version := "1.23"
	if m := goVersionRe.FindStringSubmatch(read(dir, "go.mod")); m != nil {
		version = m[1]
	}
	// Main package: repo root, else the first cmd/<name> folder.
	pkg := "."
	if !exists(dir, "main.go") {
		if entries, err := os.ReadDir(filepath.Join(dir, "cmd")); err == nil {
			for _, e := range entries {
				if e.IsDir() {
					pkg = "./cmd/" + e.Name()
					break
				}
			}
		}
	}
	return fmt.Sprintf(`# Generated by Viman: Go service
FROM golang:%s-alpine AS build
WORKDIR /src
COPY go.* ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -o /out/app %s

FROM alpine:3.20
COPY --from=build /out/app /app
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/app"]
`, version, pkg)
}

// ---- Rust ----

var cargoNameRe = regexp.MustCompile(`(?m)^name\s*=\s*"([^"]+)"`)

func rust(dir string) string {
	name := "app"
	if m := cargoNameRe.FindStringSubmatch(read(dir, "Cargo.toml")); m != nil {
		name = m[1]
	}
	return fmt.Sprintf(`# Generated by Viman: Rust service
FROM rust:1-slim AS build
WORKDIR /src
COPY . .
RUN cargo build --release

FROM debian:bookworm-slim
COPY --from=build /src/target/release/%s /app
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/app"]
`, name)
}

// ---- Static ----

const staticSite = `# Generated by Viman: static site served by nginx
FROM nginx:alpine
COPY . /usr/share/nginx/html
EXPOSE 80
CMD ["nginx", "-g", "daemon off;"]
`

// shellCmd turns "npm run start" into the JSON (exec) form CMD ["npm","run","start"].
func shellCmd(s string) string {
	parts := strings.Fields(s)
	quoted := make([]string, len(parts))
	for i, p := range parts {
		b, _ := json.Marshal(p)
		quoted[i] = string(b)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}
