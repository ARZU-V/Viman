package deploy

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/ARZU-V/viman/internal/db"
	runtimert "github.com/ARZU-V/viman/internal/runtime"
)

// fakeRuntime is an in-memory engine. It records every operation in order,
// so tests can check that the old container outlives the switch.
type fakeRuntime struct {
	mu         sync.Mutex
	buildErr   error
	crash      bool // new containers exit right away
	env        []string
	builds     int
	lastBuild  runtimert.BuildOptions
	nextPort   int
	containers map[string]string // name -> host port (running)
	images     map[string]bool
	ops        []string
	px         *fakeProxy // to record route switches in ops
}

func newFakeRuntime() *fakeRuntime {
	return &fakeRuntime{nextPort: 49152, containers: map[string]string{}, images: map[string]bool{}}
}

func (f *fakeRuntime) op(s string) {
	f.ops = append(f.ops, s)
}

func (f *fakeRuntime) BuildImage(ctx context.Context, o runtimert.BuildOptions) (runtimert.Result, error) {
	o.Log("Cloning ...")
	o.Log("Building image " + o.Tag)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.builds++
	f.lastBuild = o
	if f.buildErr != nil {
		return runtimert.Result{}, f.buildErr
	}
	f.images[o.Tag] = true
	commit := "abc1234"
	if o.Commit != "" {
		commit = o.Commit[:7]
	}
	return runtimert.Result{ImageTag: o.Tag, Commit: commit, FullCommit: o.Commit, CommitMessage: "init", ExposedPort: "8080", Dockerfile: "docker init"}, nil
}
func (f *fakeRuntime) StartContainer(ctx context.Context, o runtimert.StartOptions) (runtimert.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.images[o.Image] {
		return runtimert.Result{}, errors.New("no such image " + o.Image)
	}
	f.env = o.Env
	f.nextPort++
	port := strconv.Itoa(f.nextPort)
	f.containers[o.Container] = port
	f.op("start " + o.Container)
	return runtimert.Result{HostIP: "127.0.0.1", HostPort: port, URL: "http://127.0.0.1:" + port, Running: true, ContainerPort: o.ContainerPort + "/tcp"}, nil
}
func (f *fakeRuntime) RemoveContainer(ctx context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.containers[name]; ok {
		delete(f.containers, name)
		f.op("remove " + name)
	}
	return nil
}
func (f *fakeRuntime) Inspect(ctx context.Context, name, port string) (runtimert.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	hp, ok := f.containers[name]
	if !ok {
		return runtimert.Result{}, errors.New("no such container " + name)
	}
	if f.crash {
		return runtimert.Result{Running: false, ExitInfo: "exited with code 1"}, nil
	}
	return runtimert.Result{HostIP: "127.0.0.1", HostPort: hp, URL: "http://127.0.0.1:" + hp, Running: true}, nil
}
func (f *fakeRuntime) Logs(ctx context.Context, name string, tail int) ([]string, error) {
	return []string{"Error: Cannot find module 'express'"}, nil
}
func (f *fakeRuntime) ImageExists(ctx context.Context, tag string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.images[tag]
}
func (f *fakeRuntime) RemoveImage(ctx context.Context, tag string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.images, tag)
	return nil
}
func (f *fakeRuntime) Close() error { return nil }

type fakeProxy struct {
	mu     sync.Mutex
	routes map[string]string
	down   bool
	rt     *fakeRuntime
}

func (p *fakeProxy) AddRoute(ctx context.Context, d, u string) error {
	p.mu.Lock()
	p.routes[d] = u
	p.mu.Unlock()
	if p.rt != nil {
		p.rt.mu.Lock()
		p.rt.op("route " + d + " -> " + u)
		p.rt.mu.Unlock()
	}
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

func newTestService(t *testing.T, rt *fakeRuntime) (*Service, *fakeProxy) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "platform.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	px := &fakeProxy{routes: map[string]string{}}
	s := NewService(rt, px, nil, NewStore(database), "arjit.space")
	s.checkPublic = nil // no network in unit tests
	s.ready = func(context.Context, string, string) error { return nil }
	s.readyTimeout = 300 * time.Millisecond
	s.drain = 0
	rt.px = px
	px.rt = rt
	t.Cleanup(s.Wait) // runs before the database is closed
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
	s, px := newTestService(t, newFakeRuntime())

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
	if px.routes["my-app.arjit.space"] != "127.0.0.1:49153" { // first port the fake hands out
		t.Errorf("routes = %v", px.routes)
	}
	app, _ := s.store.App("my-app")
	if app.PublicURL != "https://my-app.arjit.space" || app.Commit != "abc1234" {
		t.Errorf("app = %+v", app)
	}
}

func TestBuildFailureMarksFailed(t *testing.T) {
	s, px := newTestService(t, func() *fakeRuntime { r := newFakeRuntime(); r.buildErr = errors.New("build failed: boom"); return r }())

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
	s, _ := newTestService(t, newFakeRuntime())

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
	s, px := newTestService(t, newFakeRuntime())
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
	s, _ := newTestService(t, newFakeRuntime())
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
	s, px := newTestService(t, newFakeRuntime())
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
	s, _ := newTestService(t, newFakeRuntime())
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
