package dockerfile

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestDockerInitReal drives the real `docker init` in a temp Node project.
// Opt in with: $env:VIMAN_DOCKER_INIT_IT="1"; go test ./internal/runtime/dockerfile -run Real -v
func TestDockerInitReal(t *testing.T) {
	if os.Getenv("VIMAN_DOCKER_INIT_IT") == "" {
		t.Skip("set VIMAN_DOCKER_INIT_IT=1 to run docker init for real")
	}
	dir := t.TempDir()
	write(t, dir, "package.json", `{"name":"demo","version":"1.0.0","scripts":{"start":"node index.js"}}`)
	write(t, dir, "index.js", `require("http").createServer((q,s)=>s.end("hi")).listen(3000)`)

	if err := runDockerInit(context.Background(), dir, "3000", func(l string) { t.Log(l) }); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "Dockerfile"))
	t.Logf("Dockerfile:\n%s", data)
	if port := ExposedPort(string(data)); port == "" {
		t.Error("expected an EXPOSE line")
	}
}

func write(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}
