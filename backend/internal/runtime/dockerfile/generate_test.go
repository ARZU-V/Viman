package dockerfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuiltInDetection(t *testing.T) {
	cases := []struct {
		name     string
		files    map[string]string
		stack    string
		port     string
		contains []string
	}{
		{
			name:     "node service",
			files:    map[string]string{"package.json": `{"scripts":{"start":"node server.js"},"engines":{"node":">=20"}}`, "package-lock.json": "{}"},
			stack:    "Node.js",
			port:     "3000",
			contains: []string{"FROM node:20-alpine", "RUN npm ci", `CMD ["npm", "run", "start"]`},
		},
		{
			name:     "vite static build",
			files:    map[string]string{"package.json": `{"scripts":{"dev":"vite","build":"vite build"},"devDependencies":{"vite":"5"}}`, "pnpm-lock.yaml": ""},
			stack:    "Node.js (static build)",
			port:     "80",
			contains: []string{"pnpm install", "COPY --from=build /app/dist /usr/share/nginx/html"},
		},
		{
			name:     "fastapi",
			files:    map[string]string{"requirements.txt": "fastapi\n", "main.py": ""},
			stack:    "Python",
			port:     "8000",
			contains: []string{`"uvicorn", "main:app"`},
		},
		{
			name:     "go cmd layout",
			files:    map[string]string{"go.mod": "module x\n\ngo 1.22\n", "cmd/api/main.go": "package main"},
			stack:    "Go",
			port:     "8080",
			contains: []string{"golang:1.22-alpine", "go build -o /out/app ./cmd/api"},
		},
		{
			name:  "static html",
			files: map[string]string{"index.html": "<h1>hi</h1>"},
			stack: "Static site",
			port:  "80",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for name, content := range tc.files {
				write(t, dir, name, content)
			}
			stack, df, err := builtIn(dir)
			if err != nil {
				t.Fatal(err)
			}
			if stack != tc.stack {
				t.Errorf("stack = %q, want %q", stack, tc.stack)
			}
			if p := ExposedPort(df); p != tc.port {
				t.Errorf("port = %q, want %q", p, tc.port)
			}
			for _, want := range tc.contains {
				if !strings.Contains(df, want) {
					t.Errorf("Dockerfile missing %q:\n%s", want, df)
				}
			}
		})
	}
}

func TestUnknownProject(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "README.md", "hi")
	if _, _, err := builtIn(dir); err == nil {
		t.Fatal("expected an error for an undetectable project")
	}
}

func TestEnsureKeepsRepoDockerfile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "Dockerfile", "FROM nginx\nEXPOSE 8081\n")
	res, err := Ensure(t.Context(), dir, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Generated || res.Method != "repository" || res.Port != "8081" {
		t.Errorf("got %+v", res)
	}
}

func TestUseBuiltInWritesFile(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "index.html", "<h1>hi</h1>")
	write(t, dir, "Dockerfile", "broken docker init output")
	res, err := UseBuiltIn(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "Dockerfile"))
	if res.Method != "built-in" || !strings.Contains(string(data), "nginx") {
		t.Errorf("res=%+v file=%s", res, data)
	}
	if _, err := os.Stat(filepath.Join(dir, ".dockerignore")); err != nil {
		t.Error(".dockerignore not written")
	}
}

func TestCurrentQuestion(t *testing.T) {
	screen := "\x1b[32m?\x1b[0m What port does your server listen on? \r\n" +
		"X Sorry, your reply was invalid: Value is required\r\n" +
		"? What port does your server listen on? "
	q, rejected := currentQuestion(screen)
	if q != "What port does your server listen on?" || rejected != 1 {
		t.Errorf("q=%q rejected=%d", q, rejected)
	}
}
