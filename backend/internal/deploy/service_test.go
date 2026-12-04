package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/ARZU-V/viman/internal/db"
	runtimert "github.com/ARZU-V/viman/internal/runtime"
)

type fakeRuntime struct{ buildErr error }

func (f *fakeRuntime) BuildImage(ctx context.Context, o runtimert.BuildOptions) (runtimert.Result, error) {
	o.Log("Cloning ...")
	o.Log("Building image " + runtimert.ImageTag(o.Name))
	if f.buildErr != nil {
		return runtimert.Result{}, f.buildErr
	}
	return runtimert.Result{ImageTag: runtimert.ImageTag(o.Name), Commit: "abc1234", CommitMessage: "init", ExposedPort: "8080", Dockerfile: "docker init"}, nil
}
func (f *fakeRuntime) StartContainer(ctx context.Context, name, port string) (runtimert.Result, error) {
	return runtimert.Result{HostIP: "127.0.0.1", HostPort: "49153", URL: "http://127.0.0.1:49153", Running: true, ContainerPort: port + "/tcp"}, nil
}
func (f *fakeRuntime) StopContainer(ctx context.Context, name string) (runtimert.Result, error) {
	return runtimert.Result{}, nil
}
func (f *fakeRuntime) Inspect(ctx context.Context, name, port string) (runtimert.Result, error) {
	return runtimert.Result{HostIP: "127.0.0.1", HostPort: "49999", URL: "http://127.0.0.1:49999", Running: true}, nil
}
func (f *fakeRuntime) Close() error { return nil }

type fakeProxy struct {
	mu     sync.Mutex
	routes map[string]string
	down   bool
}

func (p *fakeProxy) AddRoute(ctx context.Context, d, u string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.routes[d] = u
	return nil
}
func (p *fakeProxy) RemoveRoute(ctx context.Context, d string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.routes, d)
	return nil
}
func (p *fakeProxy) Ping(ctx context.Context) error {
	if p.down {
		return errors.New("connection refused")
	}
	return nil
}

func newTestService(t *testing.T, rt runtimert.Runtime) (*Service, *fakeProxy) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	px := &fakeProxy{routes: map[string]string{}}
	s := NewService(rt, px, nil, NewStore(database), "arjit.space")
	s.checkPublic = nil // no network in unit tests
	return s, px
}

func waitDone(t *testing.T, s *Service, id string) Deployment {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if d, _ := s.store.Deployment(id); d.Status.Done() {
			return d
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("deployment did not finish")
	return Deployment{}
}

func TestDeployGoesLiveAndRoutesDomain(t *testing.T) {
	s, px := newTestService(t, &fakeRuntime{})

	d, err := s.Deploy(context.Background(), Request{Name: "My_App", Repo: "me/my-app", CloneURL: "https://github.com/me/my-app.git", ContainerPort: "3000"})
	if err != nil {
		t.Fatal(err)
	}
	if d.Domain != "my-app.arjit.space" {
		t.Errorf("domain = %q", d.Domain)
	}

	d = waitDone(t, s, d.ID)
	if d.Status != StatusLive {
		t.Fatalf("status = %s, error = %s", d.Status, d.Error)
	}
	if px.routes["my-app.arjit.space"] != "127.0.0.1:49153" {
		t.Errorf("routes = %v", px.routes)
	}
	app, _ := s.store.App("my-app")
	if app.PublicURL != "https://my-app.arjit.space" || app.Commit != "abc1234" {
		t.Errorf("app = %+v", app)
	}
}

func TestBuildFailureMarksFailed(t *testing.T) {
	s, px := newTestService(t, &fakeRuntime{buildErr: errors.New("build failed: boom")})

	d, err := s.Deploy(context.Background(), Request{Name: "x", CloneURL: "https://e/x.git", ContainerPort: "80"})
	if err != nil {
		t.Fatal(err)
	}
	d = waitDone(t, s, d.ID)
	if d.Status != StatusFailed || d.Error == "" {
		t.Fatalf("want failed with error, got %s %q", d.Status, d.Error)
	}
	if len(px.routes) != 0 {
		t.Error("failed build must not add a route")
	}
}

func TestValidation(t *testing.T) {
	s, _ := newTestService(t, &fakeRuntime{})

	var invalid ErrInvalid
	if _, err := s.Deploy(context.Background(), Request{Name: "", CloneURL: "u"}); !errors.As(err, &invalid) {
		t.Errorf("empty name: %v", err)
	}
	if _, err := s.Deploy(context.Background(), Request{Name: "a", CloneURL: "u", ContainerPort: "abc"}); !errors.As(err, &invalid) {
		t.Errorf("bad port: %v", err)
	}

	d, _ := s.Deploy(context.Background(), Request{Name: "one", CloneURL: "u", Subdomain: "shared"})
	waitDone(t, s, d.ID)
	if _, err := s.Deploy(context.Background(), Request{Name: "two", CloneURL: "u", Subdomain: "shared"}); !errors.As(err, &invalid) {
		t.Errorf("subdomain clash: %v", err)
	}
}

func TestStopRemovesRoute(t *testing.T) {
	s, px := newTestService(t, &fakeRuntime{})
	d, _ := s.Deploy(context.Background(), Request{Name: "web", CloneURL: "u"})
	waitDone(t, s, d.ID)

	app, err := s.Stop(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if app.Status != StatusStopped || len(px.routes) != 0 {
		t.Errorf("app=%+v routes=%v", app, px.routes)
	}
}

func TestEmptyPortUsesDockerfileExpose(t *testing.T) {
	s, _ := newTestService(t, &fakeRuntime{})
	d, err := s.Deploy(context.Background(), Request{Name: "auto", CloneURL: "u"})
	if err != nil {
		t.Fatal(err)
	}
	d = waitDone(t, s, d.ID)
	app, _ := s.store.App("auto")
	if app.ContainerPort != "8080" || d.Dockerfile != "docker init" {
		t.Errorf("port=%q dockerfile=%q", app.ContainerPort, d.Dockerfile)
	}
}

func TestPreflightRejectsWhenCaddyDown(t *testing.T) {
	s, px := newTestService(t, &fakeRuntime{})
	px.down = true

	_, err := s.Deploy(context.Background(), Request{Name: "x", CloneURL: "u"})
	var unavailable ErrUnavailable
	if !errors.As(err, &unavailable) {
		t.Fatalf("want ErrUnavailable, got %v", err)
	}
	if len(s.store.Deployments()) != 0 {
		t.Error("a rejected deploy must not be recorded")
	}
}

func TestLogsPersistAndPage(t *testing.T) {
	s, _ := newTestService(t, &fakeRuntime{})
	d, _ := s.Deploy(context.Background(), Request{Name: "web", CloneURL: "u"})
	waitDone(t, s, d.ID)

	all, _ := s.store.DeploymentWithLogs(d.ID, 0)
	if len(all.Logs) < 4 {
		t.Fatalf("expected several log lines, got %d", len(all.Logs))
	}
	// Asking for lines after the 2nd one returns only the rest.
	rest, _ := s.store.DeploymentWithLogs(d.ID, all.Logs[1].ID)
	if len(rest.Logs) != len(all.Logs)-2 || rest.Logs[0].ID != all.Logs[2].ID {
		t.Errorf("paging: got %d lines starting at %d", len(rest.Logs), rest.Logs[0].ID)
	}
}
