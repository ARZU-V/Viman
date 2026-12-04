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
	mu          sync.Mutex // makes "check nothing is running, then start" atomic
}

func NewService(rt runtimert.Runtime, px proxy.Proxy, tokens TokenSource, store *Store, baseDomain string) *Service {
	return &Service{
		runtime:     rt,
		proxy:       px,
		tokens:      tokens,
		store:       store,
		baseDomain:  strings.Trim(strings.ToLower(baseDomain), "."),
		timeout:     15 * time.Minute,
		checkPublic: CheckPublic,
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
func (s *Service) Store() *Store      { return s.store }

// Request is what the dashboard sends when Deploy is clicked.
type Request struct {
	Name          string `json:"name"`
	Repo          string `json:"repo"` // owner/name, for display
	CloneURL      string `json:"cloneUrl"`
	Branch        string `json:"branch"`
	ContainerPort string `json:"containerPort"`
	Subdomain     string `json:"subdomain"` // defaults to the app name
}

// Deploy validates the request, records a queued deployment and starts the
// pipeline in the background.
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

	sub := runtimert.Slug(req.Subdomain)
	if sub == "" {
		sub = name
	}
	if owner, ok := s.store.AppBySubdomain(sub); ok && owner.Name != name {
		return Deployment{}, ErrInvalid{fmt.Sprintf("subdomain %q is already used by %s", sub, owner.Name)}
	}
	if _, busy := s.store.ActiveDeployment(name); busy {
		return Deployment{}, ErrInProgress
	}
	if err := s.Preflight(ctx); err != nil {
		return Deployment{}, err
	}

	branch := req.Branch
	if branch == "" {
		branch = "main"
	}
	domain := sub + "." + s.baseDomain

	app, exists := s.store.App(name)
	oldDomain := ""
	if exists {
		oldDomain = app.Domain
	}
	app.Name = name
	app.Repo = req.Repo
	app.CloneURL = req.CloneURL
	app.Branch = branch
	app.ContainerPort = req.ContainerPort
	app.Subdomain = sub
	app.Domain = domain
	app.Status = StatusQueued

	d := Deployment{
		ID:        newID(),
		App:       name,
		Repo:      req.Repo,
		Branch:    branch,
		Domain:    domain,
		Status:    StatusQueued,
		StartedAt: time.Now(),
	}
	app.LastDeployID = d.ID

	if err := s.store.PutApp(app); err != nil {
		return Deployment{}, err
	}
	if err := s.store.AddDeployment(d); err != nil {
		return Deployment{}, err
	}
	s.store.AppendLog(d.ID, "queue", "info", fmt.Sprintf("Deployment %s queued for %s", d.ID, domain))

	go s.run(d.ID, app, oldDomain)
	return d, nil
}

func (s *Service) run(id string, app App, oldDomain string) {
	ctx, cancel := context.WithTimeout(context.Background(), s.timeout)
	defer cancel()

	logf := func(step, level, format string, args ...any) {
		s.store.AppendLog(id, step, level, fmt.Sprintf(format, args...))
	}
	setStatus := func(st Status) {
		s.store.UpdateDeployment(id, func(d *Deployment) { d.Status = st })
		s.store.UpdateApp(app.Name, func(a *App) { a.Status = st })
	}
	fail := func(step string, err error) {
		logf(step, "error", "%v", err)
		now := time.Now()
		s.store.UpdateDeployment(id, func(d *Deployment) {
			d.Status = StatusFailed
			d.Error = err.Error()
			d.FinishedAt = &now
		})
		s.store.UpdateApp(app.Name, func(a *App) { a.Status = StatusFailed })
		log.Printf("deploy %s (%s) failed at %s: %v", id, app.Name, step, err)
	}

	// 1. Clone + build.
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
	build, err := s.runtime.BuildImage(ctx, runtimert.BuildOptions{
		Name:     app.Name,
		CloneURL: app.CloneURL,
		Branch:   app.Branch,
		Token:    token,
		PortHint: app.ContainerPort,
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
	if err != nil {
		fail("build", err)
		return
	}
	s.store.UpdateDeployment(id, func(d *Deployment) {
		d.Commit = build.Commit
		d.CommitMessage = build.CommitMessage
		d.Dockerfile = build.Dockerfile
	})
	logf("build", "success", "Image %s built", build.ImageTag)

	// No port given: use the Dockerfile's EXPOSE (from the repo, docker init
	// or the built-in generator), else 80.
	if app.ContainerPort == "" {
		app.ContainerPort = build.ExposedPort
		if app.ContainerPort == "" {
			app.ContainerPort = "80"
		}
		logf("start", "info", "Using container port %s (from the Dockerfile)", app.ContainerPort)
		s.store.UpdateApp(app.Name, func(a *App) { a.ContainerPort = app.ContainerPort })
	}

	// 2. Start the container on a random localhost port.
	setStatus(StatusStarting)
	started, err := s.runtime.StartContainer(ctx, app.Name, app.ContainerPort)
	if err != nil {
		fail("start", err)
		return
	}
	logf("start", "success", "Container running at %s (container port %s)", started.URL, started.ContainerPort)

	// 3. Point the domain at it.
	setStatus(StatusRouting)
	publicURL := ""
	if s.proxy == nil {
		logf("route", "info", "Domain routing is disabled; app is only reachable at %s", started.URL)
	} else {
		if oldDomain != "" && oldDomain != app.Domain {
			if err := s.proxy.RemoveRoute(ctx, oldDomain); err != nil {
				logf("route", "info", "Could not remove old route %s: %v", oldDomain, err)
			}
		}
		upstream := started.HostIP + ":" + started.HostPort
		if err := s.proxy.AddRoute(ctx, app.Domain, upstream); err != nil {
			fail("route", fmt.Errorf("container is running at %s but routing %s failed: %w", started.URL, app.Domain, err))
			s.store.UpdateApp(app.Name, func(a *App) {
				a.LocalURL = started.URL
				a.HostPort = started.HostPort
			})
			return
		}
		publicURL = "https://" + app.Domain
		logf("route", "success", "Routed %s → %s", app.Domain, upstream)
		if s.checkPublic != nil {
			if err := s.checkPublic(ctx, app.Domain); err != nil {
				logf("route", "warn", "%v. Caddy is routing it, so the app works locally at %s; see docs/DEPLOYING.md step 3 (Cloudflare Tunnel).", err, started.URL)
			} else {
				logf("route", "success", "%s answers from the internet", publicURL)
			}
		}
	}

	// 4. Live.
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
		a.Commit = build.Commit
		a.CommitMessage = build.CommitMessage
	})
	if publicURL != "" {
		logf("live", "success", "Deployment is live at %s", publicURL)
	} else {
		logf("live", "success", "Deployment is live at %s", started.URL)
	}
}

// Stop stops an app's container and removes its route.
func (s *Service) Stop(ctx context.Context, name string) (App, error) {
	if s.runtime == nil {
		return App{}, ErrNoRuntime
	}
	app, ok := s.store.App(runtimert.Slug(name))
	if !ok {
		return App{}, ErrNotFound
	}
	if _, err := s.runtime.StopContainer(ctx, app.Name); err != nil {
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
	})
	app, _ = s.store.App(app.Name)
	return app, nil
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
		if app.Status.Done() && app.Status != StatusLive {
			continue
		}
		res, err := s.runtime.Inspect(ctx, app.Name, app.ContainerPort)
		if err != nil || !res.Running {
			log.Printf("reconcile %s: container not running (%v)", app.Name, err)
			s.store.UpdateApp(app.Name, func(a *App) { a.Status = StatusStopped })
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
