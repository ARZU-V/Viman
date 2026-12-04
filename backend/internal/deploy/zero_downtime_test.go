package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
)

func deployOK(t *testing.T, s *Service, req Request) Deployment {
	t.Helper()
	d, err := s.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	d = waitDone(t, s, d.ID)
	if d.Status != StatusLive {
		t.Fatalf("deployment %s: status %s, error %q", d.ID, d.Status, d.Error)
	}
	s.Wait() // old container drained, images pruned
	d, _ = s.store.Deployment(d.ID)
	return d
}

func indexOf(ops []string, prefix string) int {
	for i, op := range ops {
		if strings.HasPrefix(op, prefix) {
			return i
		}
	}
	return -1
}

// The heart of zero-downtime: the new container starts and takes the route
// while the old one is still running; only then is the old one removed.
func TestRedeploySwapsWithoutDowntime(t *testing.T) {
	rt := newFakeRuntime()
	s, px := newTestService(t, rt)
	req := Request{Name: "web", CloneURL: "https://github.com/me/web.git", ContainerPort: "3000"}

	first := deployOK(t, s, req)
	oldName := runtimert.ContainerName("web", instance(first.ID))
	rt.ops = nil

	second := deployOK(t, s, req)
	newName := runtimert.ContainerName("web", instance(second.ID))
	if oldName == newName {
		t.Fatal("each deployment needs its own container name")
	}

	start, route, remove := indexOf(rt.ops, "start "+newName), indexOf(rt.ops, "route web.arjit.space"), indexOf(rt.ops, "remove "+oldName)
	if start < 0 || route < 0 || remove < 0 || !(start < route && route < remove) {
		t.Fatalf("want start new → switch route → remove old, got %v", rt.ops)
	}
	if px.routes["web.arjit.space"] != "127.0.0.1:"+rt.containers[newName] {
		t.Fatalf("route %v does not point at the new container", px.routes)
	}
	if len(rt.containers) != 1 {
		t.Fatalf("old container not cleaned up: %v", rt.containers)
	}
	app, _ := s.store.App("web")
	if app.Container != newName || app.LiveDeployID != second.ID || app.Image != runtimert.ImageTag("web", second.ID) {
		t.Fatalf("app = %+v", app)
	}
}

// A new version that never becomes healthy must not touch the live site.
func TestFailedHealthCheckKeepsOldVersionLive(t *testing.T) {
	rt := newFakeRuntime()
	s, px := newTestService(t, rt)
	req := Request{Name: "web", CloneURL: "u", ContainerPort: "3000"}
	first := deployOK(t, s, req)
	oldName := runtimert.ContainerName("web", instance(first.ID))
	liveRoute := px.routes["web.arjit.space"]

	s.ready = func(context.Context, string, string) error { return errors.New("connection refused") }
	d, err := s.Deploy(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	d = waitDone(t, s, d.ID)

	if d.Status != StatusFailed || !strings.Contains(d.Error, "did not answer") {
		t.Fatalf("want health-check failure, got %s %q", d.Status, d.Error)
	}
	if px.routes["web.arjit.space"] != liveRoute {
		t.Fatal("route moved to an unhealthy container")
	}
	if _, ok := rt.containers[oldName]; !ok || len(rt.containers) != 1 {
		t.Fatalf("old container must keep running and the new one be removed: %v", rt.containers)
	}
	app, _ := s.store.App("web")
	if app.Status != StatusLive || app.Container != oldName {
		t.Fatalf("app should still be live on the old container: %+v", app)
	}
}

func TestCrashingContainerShowsItsOutput(t *testing.T) {
	rt := newFakeRuntime()
	rt.crash = true
	s, px := newTestService(t, rt)
	d, _ := s.Deploy(context.Background(), Request{Name: "web", CloneURL: "u", ContainerPort: "3000"})
	d = waitDone(t, s, d.ID)
	if d.Status != StatusFailed || !strings.Contains(d.Error, "Cannot find module") {
		t.Fatalf("error should include container output, got %q", d.Error)
	}
	if len(px.routes) != 0 {
		t.Fatal("a crashed container must never be routed")
	}
}

func TestDeploySpecificCommit(t *testing.T) {
	rt := newFakeRuntime()
	s, _ := newTestService(t, rt)
	sha := "0123456789abcdef0123456789abcdef01234567"
	d := deployOK(t, s, Request{Name: "web", CloneURL: "u", ContainerPort: "3000", Commit: strings.ToUpper(sha)})

	if rt.lastBuild.Commit != sha || d.FullCommit != sha || d.Commit != "0123456" || d.Trigger != "commit" {
		t.Fatalf("build commit %q, deployment %+v", rt.lastBuild.Commit, d)
	}
	if _, err := s.Deploy(context.Background(), Request{Name: "web", CloneURL: "u", Commit: "abc123"}); err == nil {
		t.Fatal("short SHA must be rejected")
	}
}

func TestRollbackReusesImageWithoutBuilding(t *testing.T) {
	rt := newFakeRuntime()
	s, px := newTestService(t, rt)
	req := Request{Name: "web", CloneURL: "u", ContainerPort: "3000"}
	first := deployOK(t, s, req)
	deployOK(t, s, req)
	builds := rt.builds

	rb, err := s.Rollback(context.Background(), "web", first.ID)
	if err != nil {
		t.Fatal(err)
	}
	rb = waitDone(t, s, rb.ID)
	s.Wait()
	if rb.Status != StatusLive || rb.Trigger != "rollback" || rb.RollbackOf != first.ID {
		t.Fatalf("rollback = %+v", rb)
	}
	if rt.builds != builds {
		t.Fatal("rollback must not rebuild")
	}
	app, _ := s.store.App("web")
	if app.Image != first.Image || px.routes["web.arjit.space"] != "127.0.0.1:"+rt.containers[app.Container] {
		t.Fatalf("app not running the first image: %+v", app)
	}

	// Pruned images cannot be rolled back to.
	rt.RemoveImage(context.Background(), first.Image)
	var invalid ErrInvalid
	if _, err := s.Rollback(context.Background(), "web", first.ID); !errors.As(err, &invalid) {
		t.Fatalf("want ErrInvalid for a pruned image, got %v", err)
	}
}

func TestOldImagesArePruned(t *testing.T) {
	rt := newFakeRuntime()
	s, _ := newTestService(t, rt)
	s.keepImages = 2
	req := Request{Name: "web", CloneURL: "u", ContainerPort: "3000"}
	var ids []string
	for i := 0; i < 4; i++ {
		ids = append(ids, deployOK(t, s, req).ID)
	}
	for i, id := range ids {
		d, _ := s.store.Deployment(id)
		kept := rt.images[runtimert.ImageTag("web", id)]
		if want := i >= 2; kept != want || (d.Image != "") != want {
			t.Errorf("deployment %d: image kept=%v recorded=%q, want kept=%v", i, kept, d.Image, want)
		}
	}
}

func TestPushDeploysExactCommitAndQueuesWhenBusy(t *testing.T) {
	rt := newFakeRuntime()
	s, _ := newTestService(t, rt)
	deployOK(t, s, Request{Name: "web", Repo: "me/web", CloneURL: "u", Branch: "main", ContainerPort: "3000"})

	// Wrong branch: nothing happens.
	if out := s.OnPush(context.Background(), PushEvent{Repo: "me/web", Branch: "dev", SHA: strings.Repeat("a", 40)}); !strings.Contains(out[0], "no app") {
		t.Fatalf("dev push: %v", out)
	}

	// Two quick pushes: the second is queued and runs after the first.
	slow := make(chan struct{})
	s.ready = func(context.Context, string, string) error { <-slow; return nil }
	s.readyTimeout = 5 * time.Second
	sha1, sha2 := strings.Repeat("1", 40), strings.Repeat("2", 40)
	s.OnPush(context.Background(), PushEvent{Repo: "ME/web", Branch: "main", SHA: sha1})
	out := s.OnPush(context.Background(), PushEvent{Repo: "me/web", Branch: "main", SHA: sha2})
	if !strings.Contains(out[0], "queued") {
		t.Fatalf("second push should queue: %v", out)
	}
	close(slow)

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		app, _ := s.store.App("web")
		if d, _ := s.store.Deployment(app.LiveDeployID); d.FullCommit == sha2 && d.Trigger == "push" {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("queued push was not deployed")
}

func TestPullRequestPreviewLifecycle(t *testing.T) {
	rt := newFakeRuntime()
	s, px := newTestService(t, rt)
	deployOK(t, s, Request{Name: "web", Repo: "me/web", CloneURL: "u", Branch: "main", ContainerPort: "3000",
		Env: &[]EnvVar{{Key: "API_KEY", Value: "k", Secret: true}}})
	ctx := context.Background()
	pr := PullRequestEvent{Action: "opened", Number: 7, BaseRepo: "me/web", BaseBranch: "main",
		HeadRepo: "me/web", HeadBranch: "feature", HeadSHA: strings.Repeat("f", 40)}

	// Previews are off by default.
	if _, previews := s.OnPullRequest(ctx, pr); len(previews) != 0 {
		t.Fatal("previews must be opt-in")
	}
	if _, err := s.UpdateSettings("web", Settings{Previews: ptr(true)}); err != nil {
		t.Fatal(err)
	}

	// From a fork: skipped.
	fork := pr
	fork.HeadRepo = "stranger/web"
	if out, previews := s.OnPullRequest(ctx, fork); len(previews) != 0 || !strings.Contains(out[0], "fork") {
		t.Fatalf("fork PR: %v", out)
	}

	_, previews := s.OnPullRequest(ctx, pr)
	if len(previews) != 1 || previews[0].URL != "https://web-pr-7.arjit.space" {
		t.Fatalf("previews = %+v", previews)
	}
	preview, _ := s.store.App("web-pr-7")
	d := waitDone(t, s, preview.LastDeployID)
	if d.Status != StatusLive || d.Trigger != "preview" || preview.Parent != "web" || preview.PRNumber != 7 || preview.AutoDeploy {
		t.Fatalf("preview app %+v deployment %+v", preview, d)
	}
	if env, _ := s.store.Env("web-pr-7"); len(env) != 1 || env[0].Value != "k" {
		t.Fatalf("preview should inherit the parent's env: %+v", env)
	}
	if _, ok := px.routes["web-pr-7.arjit.space"]; !ok {
		t.Fatal("preview not routed")
	}

	pr.Action = "closed"
	s.OnPullRequest(ctx, pr)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := s.store.App("web-pr-7"); !ok {
			if _, routed := px.routes["web-pr-7.arjit.space"]; routed {
				t.Fatal("route left behind")
			}
			if _, parentOK := s.store.App("web"); !parentOK {
				t.Fatal("closing a PR must not touch the parent app")
			}
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal("preview was not deleted when the PR closed")
}

func TestReservedSubdomain(t *testing.T) {
	s, _ := newTestService(t, newFakeRuntime())
	s.Reserve("hooks")
	var invalid ErrInvalid
	if _, err := s.Deploy(context.Background(), Request{Name: "hooks", CloneURL: "u"}); !errors.As(err, &invalid) {
		t.Fatalf("want reserved error, got %v", err)
	}
}

func TestBuildArgsOnlyForBuildVars(t *testing.T) {
	rt := newFakeRuntime()
	s, _ := newTestService(t, rt)
	deployOK(t, s, Request{Name: "web", CloneURL: "u", ContainerPort: "3000", Env: &[]EnvVar{
		{Key: "VITE_API_URL", Value: "https://api", Build: true},
		{Key: "DB_PASSWORD", Value: "x", Secret: true},
	}})
	if len(rt.lastBuild.BuildArgs) != 1 || rt.lastBuild.BuildArgs["VITE_API_URL"] != "https://api" {
		t.Fatalf("build args = %v", rt.lastBuild.BuildArgs)
	}
}

func ptr[T any](v T) *T { return &v }
