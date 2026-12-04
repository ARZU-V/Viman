package deploy

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	runtimert "github.com/ARZU-V/viman/internal/runtime"
)

// PushEvent is a GitHub push, reduced to what deploys need.
type PushEvent struct {
	Repo   string // "owner/name"
	Branch string
	SHA    string // full SHA of the new head
}

// OnPush redeploys every app that follows the pushed branch (auto-deploy
// on), at exactly the pushed commit. A push that arrives while the app is
// deploying is queued and runs right after; newer pushes replace older
// queued ones. It returns one line per app for the webhook response.
func (s *Service) OnPush(ctx context.Context, ev PushEvent) []string {
	var out []string
	for _, app := range s.store.AppsByRepo(ev.Repo) {
		if app.Parent != "" || !app.AutoDeploy || app.Branch != ev.Branch {
			continue
		}
		d, err := s.Deploy(ctx, Request{
			Name:          app.Name,
			Repo:          app.Repo,
			CloneURL:      app.CloneURL,
			Branch:        app.Branch,
			ContainerPort: app.ContainerPort,
			Subdomain:     app.Subdomain,
			Commit:        ev.SHA,
			trigger:       "push",
			queue:         true,
		})
		out = append(out, result(app.Name, d, err))
	}
	if len(out) == 0 {
		out = append(out, fmt.Sprintf("no app follows %s@%s with auto-deploy on", ev.Repo, ev.Branch))
	}
	return out
}

// PullRequestEvent is a GitHub pull_request event, reduced.
type PullRequestEvent struct {
	Action     string // opened | reopened | synchronize | closed | ...
	Number     int
	BaseRepo   string
	BaseBranch string
	HeadRepo   string
	HeadBranch string
	HeadSHA    string
}

// Preview is a preview deployment started for a pull request.
type Preview struct {
	App string
	URL string
}

// OnPullRequest keeps one preview app per pull request for every app that
// has previews on and deploys the PR's base branch:
// <subdomain>-pr-<n>.<base>. It is rebuilt on every push to the PR and
// deleted when the PR is closed or merged.
//
// Pull requests from forks are skipped: their code would run on this
// machine with the app's environment variables.
func (s *Service) OnPullRequest(ctx context.Context, ev PullRequestEvent) ([]string, []Preview) {
	var out []string
	var previews []Preview
	n := strconv.Itoa(ev.Number)

	switch ev.Action {
	case "opened", "reopened", "synchronize":
		for _, app := range s.store.AppsByRepo(ev.BaseRepo) {
			if app.Parent != "" || !app.Previews || app.Branch != ev.BaseBranch {
				continue
			}
			if !strings.EqualFold(ev.HeadRepo, ev.BaseRepo) {
				out = append(out, fmt.Sprintf("%s: skipped, PR #%d comes from a fork (%s)", app.Name, ev.Number, ev.HeadRepo))
				continue
			}
			env, err := s.store.Env(app.Name)
			if err != nil {
				out = append(out, fmt.Sprintf("%s: %v", app.Name, err))
				continue
			}
			if env == nil {
				env = []EnvVar{}
			}
			name := runtimert.Slug(app.Name + "-pr-" + n)
			sub := runtimert.Slug(app.Subdomain + "-pr-" + n)
			health := app.HealthPath
			d, err := s.Deploy(ctx, Request{
				Name:          name,
				Repo:          app.Repo,
				CloneURL:      app.CloneURL,
				Branch:        ev.HeadBranch,
				Commit:        ev.HeadSHA,
				ContainerPort: app.ContainerPort,
				Subdomain:     sub,
				HealthPath:    &health,
				trigger:       "preview",
				parent:        app.Name,
				prNumber:      ev.Number,
				rawEnv:        env,
				queue:         true,
			})
			out = append(out, result(name, d, err))
			if err == nil || errors.Is(err, ErrQueued) {
				previews = append(previews, Preview{App: name, URL: "https://" + sub + "." + s.baseDomain})
			}
		}
	case "closed":
		for _, app := range s.store.AppsByRepo(ev.BaseRepo) {
			if app.Parent == "" || app.PRNumber != ev.Number {
				continue
			}
			s.bg.Add(1)
			go s.deleteWhenIdle(app.Name)
			out = append(out, fmt.Sprintf("%s: preview removed", app.Name))
		}
	}
	if len(out) == 0 {
		out = append(out, fmt.Sprintf("no preview for %s #%d (%s)", ev.BaseRepo, ev.Number, ev.Action))
	}
	return out, previews
}

// deleteWhenIdle deletes an app as soon as no deployment of it is running,
// giving up after 30 minutes.
func (s *Service) deleteWhenIdle(name string) {
	defer s.bg.Done()
	s.mu.Lock()
	delete(s.pending, name) // a queued rebuild of a closed PR is moot
	s.mu.Unlock()

	for i := 0; i < 360; i++ {
		err := s.Delete(context.Background(), name)
		if !errors.Is(err, ErrInProgress) {
			if err != nil && !errors.Is(err, ErrNotFound) {
				log.Printf("delete preview %s: %v", name, err)
			}
			return
		}
		time.Sleep(5 * time.Second)
	}
	log.Printf("delete preview %s: still deploying after 30 minutes, giving up", name)
}

func result(app string, d Deployment, err error) string {
	switch {
	case err == nil:
		return fmt.Sprintf("%s: deployment %s started", app, d.ID)
	case errors.Is(err, ErrQueued):
		return fmt.Sprintf("%s: queued behind the running deployment", app)
	default:
		return fmt.Sprintf("%s: %v", app, err)
	}
}
