// Package deploy turns "deploy this repo" into a running, publicly routed app:
//
//	clone → build image → start container → add proxy route → live
//
// Deploys run in the background. The API returns immediately with a
// deployment ID and the dashboard polls it for status and logs, so a
// five-minute build never hits an HTTP timeout.
package deploy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/ARZU-V/viman/internal/proxy"
	runtimert "github.com/ARZU-V/viman/internal/runtime"
)

// TokenSource supplies a GitHub token for cloning private repos.
type TokenSource interface {
	InstallationToken(ctx context.Context) (string, error)
}

var (
	ErrNoRuntime  = errors.New("container runtime is not available")
	ErrInProgress = errors.New("a deployment for this app is already running")
	ErrNotFound   = errors.New("app not found")
	// ErrQueued means the app was busy and the request will run right after
	// the current deployment (only for webhook pushes).
	ErrQueued = errors.New("a deployment is running; this one is queued after it")
)

// ErrUnavailable means a component the deploy needs is down (HTTP 503).
type ErrUnavailable struct{ msg string }

func (e ErrUnavailable) Error() string { return e.msg }

// pinger is implemented by the Docker engine and the Caddy proxy.
type pinger interface {
	Ping(ctx context.Context) error
}

// ErrInvalid wraps request validation errors (HTTP 400).
type ErrInvalid struct{ msg string }

func (e ErrInvalid) Error() string { return e.msg }

type Service struct {
	runtime    runtimert.Runtime // nil when no engine is reachable
	proxy      proxy.Proxy       // nil disables domain routing
	tokens     TokenSource       // nil means public repos only
	store      *Store
	baseDomain string
	timeout    time.Duration
	// checkPublic reports whether a routed domain is reachable from the
	// internet (DNS + Cloudflare Tunnel). Nil skips the check (tests).
	checkPublic func(ctx context.Context, domain string) error
	// ready reports whether a freshly started container answers HTTP. It
	// runs before any traffic is switched to it.
	ready        func(ctx context.Context, hostPort, path string) error
	readyTimeout time.Duration
	// drain is how long the old container keeps running after traffic has
	// moved, so requests it is still answering can finish.
	drain time.Duration
	// keepImages is how many recent images per app are kept for rollbacks.
	keepImages int
	// pending holds the newest push that arrived while the app was busy;
	// it is deployed as soon as the running deployment ends.
	pending map[string]Request
	// reserved subdomains belong to Viman itself (e.g. the webhook host).
	reserved map[string]bool
	// bg tracks pipelines and cleanups still running in the background
	// (a deployment is live before its old container is drained).
	bg sync.WaitGroup
	mu sync.Mutex // makes "check nothing is running, then start" atomic
}

func NewService(rt runtimert.Runtime, px proxy.Proxy, tokens TokenSource, store *Store, baseDomain string) *Service {
	return &Service{
		runtime:      rt,
		proxy:        px,
		tokens:       tokens,
		store:        store,
		baseDomain:   strings.Trim(strings.ToLower(baseDomain), "."),
		timeout:      15 * time.Minute,
		checkPublic:  CheckPublic,
		ready:        httpReady,
		readyTimeout: 2 * time.Minute,
		drain:        5 * time.Second,
		keepImages:   5,
		pending:      map[string]Request{},
		reserved:     map[string]bool{},
	}
}

// CheckPublic checks the path a visitor takes: the name must resolve in
// public DNS (the *.<base> CNAME to the tunnel) and an HTTPS request must get
// an answer through Cloudflare. Any HTTP status counts as reachable except
// Cloudflare's 502/530/1033 family, which mean the tunnel is not connected.
func CheckPublic(ctx context.Context, domain string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := net.DefaultResolver.LookupHost(ctx, domain); err != nil {
		return fmt.Errorf("%s does not resolve in DNS (no *.%s record pointing at a Cloudflare Tunnel?)", domain, parent(domain))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+domain+"/", nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("%s resolves but HTTPS failed (%v)", domain, err)
	}
	resp.Body.Close()
	if resp.StatusCode == http.StatusBadGateway || resp.StatusCode == 530 {
		if resp.Header.Get("Server") == "cloudflare" {
			return fmt.Errorf("Cloudflare answered %d for %s: the tunnel is not connected (is `cloudflared tunnel run` running?)", resp.StatusCode, domain)
		}
	}
	return nil
}

func parent(domain string) string {
	if i := strings.Index(domain, "."); i >= 0 {
		return domain[i+1:]
	}
	return domain
}

func (s *Service) BaseDomain() string { return s.baseDomain }

// Wait blocks until background pipelines and cleanups have finished.
func (s *Service) Wait() { s.bg.Wait() }

// Reserve keeps apps from claiming a subdomain Viman uses itself.
func (s *Service) Reserve(sub string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.reserved[runtimert.Slug(sub)] = true
}
func (s *Service) Store() *Store { return s.store }

// Request is what the dashboard sends when Deploy is clicked.
type Request struct {
	Name          string `json:"name"`
	Repo          string `json:"repo"` // owner/name, for display
	CloneURL      string `json:"cloneUrl"`
	Branch        string `json:"branch"`
	ContainerPort string `json:"containerPort"`
	Subdomain     string `json:"subdomain"` // defaults to the app name
	// Commit, when set, deploys this exact commit (full SHA) instead of the
	// tip of Branch.
	Commit string `json:"commit,omitempty"`
	// HealthPath is requested to decide that a new container is ready
	// before traffic moves to it. Nil keeps the app's current setting.
	HealthPath *string `json:"healthPath,omitempty"`
	// Env replaces the app's environment variables. Nil leaves them as they
	// are, so a redeploy that does not mention env keeps it.
	Env *[]EnvVar `json:"env,omitempty"`

	// Set by webhooks, never by the API.
	trigger  string
	parent   string
	prNumber int
	rawEnv   []EnvVar // replaces env as-is (preview copies of the parent's)
	queue    bool     // queue behind a running deployment instead of failing
}

var fullSHARE = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// Preflight checks that Docker and Caddy answer, so a deploy fails in a
// second with a clear message instead of after a long clone and build.
func (s *Service) Preflight(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	if s.runtime == nil {
		return ErrNoRuntime
	}
	if p, ok := s.runtime.(pinger); ok {
		if err := p.Ping(ctx); err != nil {
			return ErrUnavailable{fmt.Sprintf("Docker is not responding (%v). Start Docker Desktop and try again.", err)}
		}
	}
	if s.proxy != nil {
		if err := s.proxy.Ping(ctx); err != nil {
			return ErrUnavailable{"Caddy is not running, so the domain cannot be routed. Start it with `caddy run --resume` and try again."}
		}
	}
	return nil
}

// Deploy validates the request, records a queued deployment and starts the
// pipeline in the background.
func (s *Service) Deploy(ctx context.Context, req Request) (Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.runtime == nil {
		return Deployment{}, ErrNoRuntime
	}

	name := runtimert.Slug(req.Name)
	if name == "" {
		return Deployment{}, ErrInvalid{"name is required"}
	}
	if req.CloneURL == "" {
		return Deployment{}, ErrInvalid{"cloneUrl is required"}
	}
	if _, err := runtimert.ParseContainerPort(req.ContainerPort); err != nil {
		return Deployment{}, ErrInvalid{err.Error()}
	}
	req.Commit = strings.ToLower(strings.TrimSpace(req.Commit))
	if req.Commit != "" && !fullSHARE.MatchString(req.Commit) {
		return Deployment{}, ErrInvalid{"commit must be a full 40-character SHA"}
	}
	if req.HealthPath != nil {
		p := strings.TrimSpace(*req.HealthPath)
		if p != "" && !strings.HasPrefix(p, "/") {
			return Deployment{}, ErrInvalid{"health check path must start with /"}
		}
		req.HealthPath = &p
	}

	sub := runtimert.Slug(req.Subdomain)
	if sub == "" {
		sub = name
	}
	if s.reserved[sub] {
		return Deployment{}, ErrInvalid{fmt.Sprintf("subdomain %q is reserved by Viman", sub)}
	}
	if owner, ok := s.store.AppBySubdomain(sub); ok && owner.Name != name {
		return Deployment{}, ErrInvalid{fmt.Sprintf("subdomain %q is already used by %s", sub, owner.Name)}
	}
	if _, busy := s.store.ActiveDeployment(name); busy {
		if req.queue {
			s.pending[name] = req
			return Deployment{}, ErrQueued
		}
		return Deployment{}, ErrInProgress
	}

	var env []EnvVar
	switch {
	case req.rawEnv != nil:
		env = req.rawEnv
	case req.Env != nil:
		stored, err := s.store.Env(name)
		if err != nil {
			return Deployment{}, err
		}
		if env, err = mergeEnv(*req.Env, stored); err != nil {
			return Deployment{}, err
		}
	}
	if err := s.Preflight(ctx); err != nil {
		return Deployment{}, err
	}

	branch := req.Branch
	if branch == "" {
		branch = "main"
	}
	domain := sub + "." + s.baseDomain
	trigger := req.trigger
	if trigger == "" {
		trigger = "manual"
		if req.Commit != "" {
			trigger = "commit"
		}
	}

	app, exists := s.store.App(name)
	oldDomain := ""
	if exists {
		oldDomain = app.Domain
	} else {
		app.AutoDeploy = req.parent == "" // previews follow their PR instead
		app.Parent = req.parent
		app.PRNumber = req.prNumber
	}
	app.Name = name
	app.Repo = req.Repo
	app.CloneURL = req.CloneURL
	app.Branch = branch
	app.ContainerPort = req.ContainerPort
	app.Subdomain = sub
	app.Domain = domain
	app.Status = StatusQueued
	if req.HealthPath != nil {
		app.HealthPath = *req.HealthPath
	}

	d := Deployment{
		ID:         newID(),
		App:        name,
		Repo:       req.Repo,
		Branch:     branch,
		Domain:     domain,
		FullCommit: req.Commit,
		Status:     StatusQueued,
		Trigger:    trigger,
		StartedAt:  time.Now(),
	}
	app.LastDeployID = d.ID

	if err := s.store.PutApp(app); err != nil {
		return Deployment{}, err
	}
	if req.rawEnv != nil || req.Env != nil {
		if err := s.store.SetEnv(name, env); err != nil {
			return Deployment{}, err
		}
	}
	if err := s.store.AddDeployment(d); err != nil {
		return Deployment{}, err
	}
	what := "latest " + branch
	if req.Commit != "" {
		what = "commit " + req.Commit[:7]
	}
	s.store.AppendLog(d.ID, "queue", "info", fmt.Sprintf("Deployment %s queued for %s (%s, %s)", d.ID, domain, what, trigger))

	s.bg.Add(1)
	go s.run(d.ID, app, oldDomain, req.Commit, nil)
	return d, nil
}

// Rollback puts an earlier deployment's image back live through the same
// zero-downtime swap as a deploy, without cloning or building.
func (s *Service) Rollback(ctx context.Context, name, deploymentID string) (Deployment, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.runtime == nil {
		return Deployment{}, ErrNoRuntime
	}
	app, ok := s.store.App(runtimert.Slug(name))
	if !ok {
		return Deployment{}, ErrNotFound
	}
	target, ok := s.store.Deployment(deploymentID)
	if !ok || target.App != app.Name {
		return Deployment{}, ErrInvalid{"that deployment does not belong to " + app.Name}
	}
	if target.Image == "" || !s.runtime.ImageExists(ctx, target.Image) {
		return Deployment{}, ErrInvalid{"the image of that deployment was pruned; deploy its commit again instead"}
	}
	if _, busy := s.store.ActiveDeployment(app.Name); busy {
		return Deployment{}, ErrInProgress
	}
	if err := s.Preflight(ctx); err != nil {
		return Deployment{}, err
	}

	d := Deployment{
		ID:            newID(),
		App:           app.Name,
		Repo:          app.Repo,
		Branch:        target.Branch,
		Domain:        app.Domain,
		Commit:        target.Commit,
		FullCommit:    target.FullCommit,
		CommitMessage: target.CommitMessage,
		Dockerfile:    target.Dockerfile,
		Image:         target.Image,
		Status:        StatusQueued,
		Trigger:       "rollback",
		RollbackOf:    target.ID,
		StartedAt:     time.Now(),
	}
	app.LastDeployID = d.ID
	app.Status = StatusQueued
	if err := s.store.PutApp(app); err != nil {
		return Deployment{}, err
	}
	if err := s.store.AddDeployment(d); err != nil {
		return Deployment{}, err
	}
	s.store.AppendLog(d.ID, "queue", "info", fmt.Sprintf("Rollback to %s (%s) queued", target.Commit, target.ID))

	s.bg.Add(1)
	go s.run(d.ID, app, app.Domain, "", &target)
	return d, nil
}

// run is the pipeline. The app's current container keeps serving traffic
// the whole time; it is only replaced once the new one answers requests:
//
//	build image → start new container → wait until ready → switch route
//	→ drain and remove old container
//
// If anything fails before the switch, the new container is removed and the
// site keeps running the previous version. rollback, when set, skips the
// build and runs that deployment's image.
func (s *Service) run(id string, app App, oldDomain, commit string, rollback *Deployment) {
	defer s.bg.Done()
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()
	defer s.startPending(app.Name)

	logf := func(step, level, format string, args ...any) {
		s.store.AppendLog(id, step, level, fmt.Sprintf(format, args...))
	}
	setStatus := func(st Status) {
		s.store.UpdateDeployment(id, func(d *Deployment) { d.Status = st })
		s.store.UpdateApp(app.Name, func(a *App) { a.Status = st })
	}
	// The app goes back to the status it had: a failed deploy does not
	// make a site that is still serving its previous version look down.
	// LocalURL is set whenever a container went live and cleared by Stop.
	prevStatus := StatusFailed
	if app.LocalURL != "" {
		prevStatus = StatusLive
	}
	fail := func(step string, err error) {
		logf(step, "error", "%v", err)
		now := time.Now()
		s.store.UpdateDeployment(id, func(d *Deployment) {
			d.Status = StatusFailed
			d.Error = err.Error()
			d.FinishedAt = &now
		})
		s.store.UpdateApp(app.Name, func(a *App) { a.Status = prevStatus })
		if prevStatus == StatusLive {
			logf(step, "warn", "The site was not touched: it is still serving the previous version.")
		}
		log.Printf("deploy %s (%s) failed at %s: %v", id, app.Name, step, err)
	}

	env, err := s.store.Env(app.Name)
	if err != nil {
		fail("start", err)
		return
	}

	image := ""
	if rollback != nil {
		image = rollback.Image
		logf("build", "success", "Rolling back to %s (%s): reusing image %s, nothing to build", rollback.Commit, rollback.CommitMessage, image)
	} else {
		build, err := s.build(ctx, id, app, commit, env, logf, setStatus)
		if err != nil {
			fail("build", err)
			return
		}
		image = build.ImageTag
		s.store.UpdateDeployment(id, func(d *Deployment) {
			d.Commit = build.Commit
			d.FullCommit = build.FullCommit
			d.CommitMessage = build.CommitMessage
			d.Dockerfile = build.Dockerfile
			d.Image = image
		})
		app.Commit, app.CommitMessage = build.Commit, build.CommitMessage
		logf("build", "success", "Image %s built", image)

		// No port given: use the Dockerfile's EXPOSE (from the repo, docker
		// init or the built-in generator), else 80.
		if app.ContainerPort == "" {
			app.ContainerPort = build.ExposedPort
			if app.ContainerPort == "" {
				app.ContainerPort = "80"
			}
			logf("start", "info", "Using container port %s (from the Dockerfile)", app.ContainerPort)
			s.store.UpdateApp(app.Name, func(a *App) { a.ContainerPort = app.ContainerPort })
		}
	}
	if rollback != nil {
		app.Commit, app.CommitMessage = rollback.Commit, rollback.CommitMessage
	}

	// 2. Start the new container next to the current one.
	setStatus(StatusStarting)
	if len(env) > 0 {
		// Names only: values (secrets included) never go into the log.
		logf("start", "info", "Injecting %d environment variable(s): %s", len(env), envKeys(env))
	}
	newName := runtimert.ContainerName(app.Name, instance(id))
	started, err := s.runtime.StartContainer(ctx, runtimert.StartOptions{
		App:           app.Name,
		Container:     newName,
		Image:         image,
		ContainerPort: app.ContainerPort,
		Env:           envList(env),
	})
	if err != nil {
		fail("start", err)
		return
	}
	logf("start", "info", "New container %s started; the current version keeps serving traffic", newName)

	// 3. Wait until it answers before any visitor is sent to it.
	// started is replaced by the inspection that passed the health check:
	// only then is the host port certain.
	started, err = s.waitReady(ctx, newName, app, logf)
	if err != nil {
		_ = s.runtime.RemoveContainer(context.Background(), newName)
		fail("start", err)
		return
	}

	// 4. Switch traffic. Caddy applies the new config gracefully: requests
	// in flight finish on the old container, new ones go to the new one.
	setStatus(StatusRouting)
	upstream := started.HostIP + ":" + started.HostPort
	publicURL := ""
	if s.proxy == nil {
		logf("route", "info", "Domain routing is disabled; app is only reachable at %s", started.URL)
	} else {
		if err := s.proxy.AddRoute(ctx, app.Domain, upstream); err != nil {
			_ = s.runtime.RemoveContainer(context.Background(), newName)
			fail("route", fmt.Errorf("routing %s failed: %w", app.Domain, err))
			return
		}
		publicURL = "https://" + app.Domain
		logf("route", "success", "Switched %s → %s with no downtime", app.Domain, upstream)
		if oldDomain != "" && oldDomain != app.Domain {
			if err := s.proxy.RemoveRoute(ctx, oldDomain); err != nil {
				logf("route", "info", "Could not remove old route %s: %v", oldDomain, err)
			}
		}
	}

	// 5. Live.
	oldContainer := app.Container
	if oldContainer == "" {
		oldContainer = runtimert.ContainerName(app.Name, "") // pre-zero-downtime name
	}
	now := time.Now()
	s.store.UpdateDeployment(id, func(d *Deployment) {
		d.Status = StatusLive
		d.FinishedAt = &now
	})
	s.store.UpdateApp(app.Name, func(a *App) {
		a.Status = StatusLive
		a.PublicURL = publicURL
		a.LocalURL = started.URL
		a.HostPort = started.HostPort
		a.Commit = app.Commit
		a.CommitMessage = app.CommitMessage
		a.Container = newName
		a.Image = image
		a.LiveDeployID = id
	})
	if publicURL != "" {
		logf("live", "success", "Deployment is live at %s", publicURL)
	} else {
		logf("live", "success", "Deployment is live at %s", started.URL)
	}

	// 6. Retire the old container once its in-flight requests are done.
	if oldContainer != newName {
		if s.drain > 0 {
			time.Sleep(s.drain)
		}
		if err := s.runtime.RemoveContainer(context.Background(), oldContainer); err != nil {
			logf("live", "warn", "Could not remove the previous container %s: %v", oldContainer, err)
		} else if app.Container != "" || app.LiveDeployID != "" {
			logf("live", "info", "Previous container %s drained and removed", oldContainer)
		}
	}
	s.pruneImages(app.Name)

	if publicURL != "" && s.checkPublic != nil {
		if err := s.checkPublic(ctx, app.Domain); err != nil {
			logf("live", "warn", "%v. Caddy is routing it, so the app works locally at %s; see docs/DEPLOYING.md step 3 (Cloudflare Tunnel).", err, started.URL)
		} else {
			logf("live", "success", "%s answers from the internet", publicURL)
		}
	}
}

func (s *Service) build(ctx context.Context, id string, app App, commit string, env []EnvVar,
	logf func(step, level, format string, args ...any), setStatus func(Status)) (runtimert.Result, error) {
	setStatus(StatusCloning)
	token := ""
	if s.tokens != nil {
		t, err := s.tokens.InstallationToken(ctx)
		if err != nil {
			logf("clone", "info", "No GitHub token (%v); cloning as a public repo", err)
		} else {
			token = t
		}
	}

	built := false
	return s.runtime.BuildImage(ctx, runtimert.BuildOptions{
		Name:      app.Name,
		CloneURL:  app.CloneURL,
		Branch:    app.Branch,
		Commit:    commit,
		Tag:       runtimert.ImageTag(app.Name, id),
		BuildArgs: buildArgs(env),
		Token:     token,
		PortHint:  app.ContainerPort,
		Log: func(line string) {
			if !built && strings.HasPrefix(line, "Building image") {
				built = true
				setStatus(StatusBuilding)
			}
			step := "build"
			if !built {
				step = "clone"
				if strings.Contains(line, "Dockerfile") || strings.HasPrefix(line, "docker init") || strings.HasPrefix(line, "  ") || line == "-----" {
					step = "setup"
				}
			}
			logf(step, "info", "%s", line)
		},
	})
}

// waitReady polls a new container until it answers HTTP on its health path.
// It fails fast if the container exits, showing its last log lines.
func (s *Service) waitReady(ctx context.Context, container string, app App,
	logf func(step, level, format string, args ...any)) (runtimert.Result, error) {
	path := app.HealthPath
	if path == "" {
		path = "/"
	}
	logf("start", "info", "Health check: waiting for GET %s to answer (up to %s)", path, s.readyTimeout)

	ctx, cancel := context.WithTimeout(ctx, s.readyTimeout)
	defer cancel()
	begin := time.Now()
	nextNote := 15 * time.Second
	var lastErr error
	for {
		res, err := s.runtime.Inspect(ctx, container, app.ContainerPort)
		if err == nil && !res.Running {
			return res, fmt.Errorf("the new container stopped during the health check (%s); is the app listening on port %s?%s",
				res.ExitInfo, app.ContainerPort, s.logTail(container))
		}
		if err == nil && res.HostPort != "" {
			if lastErr = s.ready(ctx, res.HostPort, path); lastErr == nil {
				logf("start", "success", "Health check passed after %s", time.Since(begin).Round(100*time.Millisecond))
				return res, nil
			}
		}
		if time.Since(begin) > nextNote {
			logf("start", "info", "Still waiting for the app to answer (%v)", lastErr)
			nextNote += 15 * time.Second
		}
		select {
		case <-ctx.Done():
			return res, fmt.Errorf("the new container did not answer GET %s within %s (last error: %v); traffic stayed on the previous version%s",
				path, s.readyTimeout, lastErr, s.logTail(container))
		case <-time.After(500 * time.Millisecond):
		}
	}
}

func (s *Service) logTail(container string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	lines, err := s.runtime.Logs(ctx, container, 15)
	if err != nil || len(lines) == 0 {
		return ""
	}
	return "\nLast container output:\n" + strings.Join(lines, "\n")
}

// httpReady treats any HTTP answer below 500 as ready: a 404 or a login
// redirect still means the server is up. Redirects are not followed.
func httpReady(ctx context.Context, hostPort, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:"+hostPort+path, nil)
	if err != nil {
		return err
	}
	c := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	resp.Body.Close()
	if resp.StatusCode >= 500 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

// pruneImages keeps the live image and the images of the newest
// keepImages successful deployments for rollbacks, and deletes the rest
// (including images of deployments that failed).
func (s *Service) pruneImages(app string) {
	a, _ := s.store.App(app)
	keep := map[string]bool{}
	if a.Image != "" {
		keep[a.Image] = true
	}
	for _, d := range s.store.AppDeployments(app, listLimit) {
		if d.Image == "" || keep[d.Image] {
			continue
		}
		if d.Status == StatusLive && len(keep) < s.keepImages {
			keep[d.Image] = true
			continue
		}
		if err := s.runtime.RemoveImage(context.Background(), d.Image); err != nil {
			log.Printf("prune %s: %v", d.Image, err)
			continue
		}
		s.store.UpdateDeployment(d.ID, func(x *Deployment) { x.Image = "" })
	}
}

func (s *Service) startPending(app string) {
	s.mu.Lock()
	req, ok := s.pending[app]
	delete(s.pending, app)
	s.mu.Unlock()
	if !ok {
		return
	}
	if _, err := s.Deploy(context.Background(), req); err != nil {
		log.Printf("queued deploy of %s: %v", app, err)
	}
}

// instance is the per-deployment container suffix: the random part of the
// deployment ID.
func instance(id string) string {
	if i := strings.LastIndex(id, "-"); i >= 0 {
		return id[i+1:]
	}
	return id
}

// Stop removes an app's container and route. Its images stay, so it can be
// brought back with a rollback or a redeploy.
func (s *Service) Stop(ctx context.Context, name string) (App, error) {
	if s.runtime == nil {
		return App{}, ErrNoRuntime
	}
	app, ok := s.store.App(runtimert.Slug(name))
	if !ok {
		return App{}, ErrNotFound
	}
	if err := s.runtime.RemoveContainer(ctx, currentContainer(app)); err != nil {
		return App{}, err
	}
	if s.proxy != nil && app.Domain != "" {
		if err := s.proxy.RemoveRoute(ctx, app.Domain); err != nil {
			log.Printf("remove route %s: %v", app.Domain, err)
		}
	}
	s.store.UpdateApp(app.Name, func(a *App) {
		a.Status = StatusStopped
		a.PublicURL = ""
		a.LocalURL = ""
		a.HostPort = ""
		a.Container = ""
		a.LiveDeployID = ""
	})
	app, _ = s.store.App(app.Name)
	return app, nil
}

// Delete stops an app and removes everything Viman keeps for it: container,
// route, images, deployments, logs and environment variables.
func (s *Service) Delete(ctx context.Context, name string) error {
	app, ok := s.store.App(runtimert.Slug(name))
	if !ok {
		return ErrNotFound
	}
	if _, busy := s.store.ActiveDeployment(app.Name); busy {
		return ErrInProgress
	}
	if _, err := s.Stop(ctx, app.Name); err != nil && !errors.Is(err, ErrNoRuntime) {
		return err
	}
	if s.runtime != nil {
		for _, d := range s.store.AppDeployments(app.Name, listLimit) {
			if d.Image != "" {
				_ = s.runtime.RemoveImage(ctx, d.Image)
			}
		}
		_ = s.runtime.RemoveImage(ctx, runtimert.ImageTag(app.Name, ""))
	}
	return s.store.DeleteApp(app.Name)
}

// Settings are the per-app options changed outside a deploy.
type Settings struct {
	AutoDeploy *bool   `json:"autoDeploy,omitempty"`
	Previews   *bool   `json:"previews,omitempty"`
	HealthPath *string `json:"healthPath,omitempty"`
}

func (s *Service) UpdateSettings(name string, in Settings) (App, error) {
	app, ok := s.store.App(runtimert.Slug(name))
	if !ok {
		return App{}, ErrNotFound
	}
	if in.HealthPath != nil {
		p := strings.TrimSpace(*in.HealthPath)
		if p != "" && !strings.HasPrefix(p, "/") {
			return App{}, ErrInvalid{"health check path must start with /"}
		}
		in.HealthPath = &p
	}
	s.store.UpdateApp(app.Name, func(a *App) {
		if in.AutoDeploy != nil {
			a.AutoDeploy = *in.AutoDeploy
		}
		if in.Previews != nil {
			a.Previews = *in.Previews && a.Parent == ""
		}
		if in.HealthPath != nil {
			a.HealthPath = *in.HealthPath
		}
	})
	app, _ = s.store.App(app.Name)
	return app, nil
}

// Logs returns the last lines the app's live container wrote.
func (s *Service) Logs(ctx context.Context, name string, tail int) (string, []string, error) {
	if s.runtime == nil {
		return "", nil, ErrNoRuntime
	}
	app, ok := s.store.App(runtimert.Slug(name))
	if !ok {
		return "", nil, ErrNotFound
	}
	c := currentContainer(app)
	lines, err := s.runtime.Logs(ctx, c, tail)
	return c, lines, err
}

func currentContainer(a App) string {
	if a.Container != "" {
		return a.Container
	}
	return runtimert.ContainerName(a.Name, "")
}

// Reconcile runs once at startup. Docker restarts containers itself
// (restart policy unless-stopped) but may give them a new host port, and
// Caddy may have been restarted without its config, so every live app's
// route is re-pointed at wherever its container is now.
func (s *Service) Reconcile(ctx context.Context) {
	for _, d := range s.store.Deployments() {
		if !d.Status.Done() {
			now := time.Now()
			s.store.UpdateDeployment(d.ID, func(x *Deployment) {
				x.Status = StatusFailed
				x.Error = "interrupted: Viman restarted during this deployment"
				x.FinishedAt = &now
			})
		}
	}

	if s.runtime == nil {
		return
	}
	for _, app := range s.store.Apps() {
		if app.Status == StatusStopped {
			continue
		}
		res, err := s.runtime.Inspect(ctx, currentContainer(app), app.ContainerPort)
		if err != nil || !res.Running {
			if app.Status == StatusLive {
				log.Printf("reconcile %s: container not running (%v)", app.Name, err)
				s.store.UpdateApp(app.Name, func(a *App) { a.Status = StatusStopped })
			} else if app.Status != StatusFailed {
				s.store.UpdateApp(app.Name, func(a *App) { a.Status = StatusFailed })
			}
			continue
		}
		if s.proxy != nil {
			if err := s.proxy.AddRoute(ctx, app.Domain, res.HostIP+":"+res.HostPort); err != nil {
				log.Printf("reconcile %s: route: %v", app.Name, err)
				continue
			}
		}
		s.store.UpdateApp(app.Name, func(a *App) {
			a.Status = StatusLive
			a.HostPort = res.HostPort
			a.LocalURL = res.URL
		})
		log.Printf("reconcile %s: live at %s → %s", app.Name, app.Domain, res.URL)
	}
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return time.Now().UTC().Format("20060102-150405") + "-" + hex.EncodeToString(b)
}
