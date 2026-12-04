package deploy

import (
	"database/sql"
	"errors"
	"fmt"
	"log"
	"time"
)

// Status is where an app or deployment is in its life.
type Status string

const (
	StatusQueued   Status = "queued"
	StatusCloning  Status = "cloning"
	StatusBuilding Status = "building"
	StatusStarting Status = "starting"
	StatusRouting  Status = "routing"
	StatusLive     Status = "live"
	StatusFailed   Status = "failed"
	StatusStopped  Status = "stopped"
)

// Done reports whether a deployment with this status has finished.
func (s Status) Done() bool {
	return s == StatusLive || s == StatusFailed || s == StatusStopped
}

type LogLine struct {
	ID    int64     `json:"id"`
	Time  time.Time `json:"time"`
	Step  string    `json:"step"`
	Level string    `json:"level"` // info | success | warn | error
	Text  string    `json:"text"`
}

// Deployment is one attempt to put a commit of an app live.
type Deployment struct {
	ID            string `json:"id"`
	App           string `json:"app"`
	Repo          string `json:"repo"`
	Branch        string `json:"branch"`
	Domain        string `json:"domain,omitempty"`
	Commit        string `json:"commit,omitempty"`
	CommitMessage string `json:"commitMessage,omitempty"`
	Dockerfile    string `json:"dockerfile,omitempty"` // repository | docker init | built-in
	FullCommit    string `json:"fullCommit,omitempty"`
	// Image is the image this deployment built or ran; empty once pruned,
	// and only deployments that still have one can be rolled back to.
	Image      string     `json:"image,omitempty"`
	Trigger    string     `json:"trigger"` // manual | commit | push | preview | rollback
	RollbackOf string     `json:"rollbackOf,omitempty"`
	Status     Status     `json:"status"`
	Error      string     `json:"error,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
	Logs       []LogLine  `json:"logs,omitempty"`
}

// App is a deployed (or deploying) repository and how to reach it.
type App struct {
	Name          string `json:"name"`
	Repo          string `json:"repo"`
	CloneURL      string `json:"cloneUrl"`
	Branch        string `json:"branch"`
	ContainerPort string `json:"containerPort"`
	Subdomain     string `json:"subdomain"`
	Domain        string `json:"domain"`
	PublicURL     string `json:"publicUrl,omitempty"`
	LocalURL      string `json:"localUrl,omitempty"`
	HostPort      string `json:"hostPort,omitempty"`
	Status        Status `json:"status"`
	Commit        string `json:"commit,omitempty"`
	CommitMessage string `json:"commitMessage,omitempty"`
	LastDeployID  string `json:"lastDeploymentId,omitempty"`
	// LiveDeployID is the deployment whose container serves traffic now.
	LiveDeployID string    `json:"liveDeploymentId,omitempty"`
	Container    string    `json:"container,omitempty"`
	Image        string    `json:"image,omitempty"`
	HealthPath   string    `json:"healthPath"`
	AutoDeploy   bool      `json:"autoDeploy"`
	Previews     bool      `json:"previews"`
	Parent       string    `json:"parent,omitempty"`   // preview apps: the app they preview
	PRNumber     int       `json:"prNumber,omitempty"` // preview apps: the pull request
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
}

const listLimit = 200

// Store persists apps, deployments and their logs in SQLite (see
// internal/db/migrations). Reads go straight to the database, so every API
// call sees the latest state and nothing is lost on restart.
type Store struct {
	db *sql.DB
}

func NewStore(db *sql.DB) *Store { return &Store{db: db} }

// logErr reports write failures. The pipeline keeps going (a missing log line
// should not fail a deploy) but the problem is never silent.
func logErr(what string, err error) {
	if err != nil {
		log.Printf("store: %s: %v", what, err)
	}
}

func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMS(v int64) time.Time { return time.UnixMilli(v) }

// ---- apps ----

const appColumns = `name, repo, clone_url, branch, container_port, subdomain, domain,
	public_url, local_url, host_port, status, commit_sha, commit_message,
	last_deployment_id, created_at, updated_at, container, image, live_deployment_id,
	health_path, auto_deploy, previews, parent, pr_number`

type scanner interface{ Scan(...any) error }

func scanApp(row scanner) (App, error) {
	var a App
	var created, updated int64
	err := row.Scan(&a.Name, &a.Repo, &a.CloneURL, &a.Branch, &a.ContainerPort, &a.Subdomain, &a.Domain,
		&a.PublicURL, &a.LocalURL, &a.HostPort, &a.Status, &a.Commit, &a.CommitMessage,
		&a.LastDeployID, &created, &updated, &a.Container, &a.Image, &a.LiveDeployID,
		&a.HealthPath, &a.AutoDeploy, &a.Previews, &a.Parent, &a.PRNumber)
	a.CreatedAt, a.UpdatedAt = fromMS(created), fromMS(updated)
	return a, err
}

func (s *Store) App(name string) (App, bool) {
	a, err := scanApp(s.db.QueryRow(`SELECT `+appColumns+` FROM apps WHERE name = ?`, name))
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logErr("get app", err)
		}
		return App{}, false
	}
	return a, true
}

func (s *Store) Apps() []App {
	return s.queryApps(`SELECT `+appColumns+` FROM apps ORDER BY updated_at DESC LIMIT ?`, listLimit)
}

// AppBySubdomain finds the app that owns a subdomain, if any.
func (s *Store) AppBySubdomain(sub string) (App, bool) {
	a, err := scanApp(s.db.QueryRow(`SELECT `+appColumns+` FROM apps WHERE subdomain = ?`, sub))
	if err != nil {
		return App{}, false
	}
	return a, true
}

func (s *Store) queryApps(q string, args ...any) []App {
	rows, err := s.db.Query(q, args...)
	if err != nil {
		logErr("list apps", err)
		return []App{}
	}
	defer rows.Close()
	out := []App{}
	for rows.Next() {
		a, err := scanApp(rows)
		if err != nil {
			logErr("scan app", err)
			continue
		}
		out = append(out, a)
	}
	return out
}

// PutApp inserts or replaces an app.
func (s *Store) PutApp(a App) error {
	return s.putApp(s.db, a)
}

type execer interface {
	Exec(string, ...any) (sql.Result, error)
}

func (s *Store) putApp(x execer, a App) error {
	now := time.Now()
	if a.CreatedAt.IsZero() {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	_, err := x.Exec(`INSERT INTO apps (`+appColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(name) DO UPDATE SET
			repo=excluded.repo, clone_url=excluded.clone_url, branch=excluded.branch,
			container_port=excluded.container_port, subdomain=excluded.subdomain, domain=excluded.domain,
			public_url=excluded.public_url, local_url=excluded.local_url, host_port=excluded.host_port,
			status=excluded.status, commit_sha=excluded.commit_sha, commit_message=excluded.commit_message,
			last_deployment_id=excluded.last_deployment_id, updated_at=excluded.updated_at,
			container=excluded.container, image=excluded.image, live_deployment_id=excluded.live_deployment_id,
			health_path=excluded.health_path, auto_deploy=excluded.auto_deploy, previews=excluded.previews,
			parent=excluded.parent, pr_number=excluded.pr_number`,
		a.Name, a.Repo, a.CloneURL, a.Branch, a.ContainerPort, a.Subdomain, a.Domain,
		a.PublicURL, a.LocalURL, a.HostPort, string(a.Status), a.Commit, a.CommitMessage,
		a.LastDeployID, ms(a.CreatedAt), ms(a.UpdatedAt), a.Container, a.Image, a.LiveDeployID,
		a.HealthPath, a.AutoDeploy, a.Previews, a.Parent, a.PRNumber)
	if err != nil {
		return fmt.Errorf("save app %s: %w", a.Name, err)
	}
	return nil
}

// UpdateApp reads an app, lets fn change it, and writes it back in one
// transaction.
func (s *Store) UpdateApp(name string, fn func(*App)) {
	tx, err := s.db.Begin()
	if err != nil {
		logErr("update app", err)
		return
	}
	defer tx.Rollback()

	a, err := scanApp(tx.QueryRow(`SELECT `+appColumns+` FROM apps WHERE name = ?`, name))
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logErr("update app", err)
		}
		return
	}
	fn(&a)
	if err := s.putApp(tx, a); err != nil {
		logErr("update app", err)
		return
	}
	logErr("update app commit", tx.Commit())
}

// ---- deployments ----

const deploymentColumns = `id, app, repo, branch, domain, commit_sha, commit_message,
	dockerfile, status, error, started_at, finished_at, image, full_commit, trigger, rollback_of`

func scanDeployment(row scanner) (Deployment, error) {
	var d Deployment
	var started int64
	var finished sql.NullInt64
	err := row.Scan(&d.ID, &d.App, &d.Repo, &d.Branch, &d.Domain, &d.Commit, &d.CommitMessage,
		&d.Dockerfile, &d.Status, &d.Error, &started, &finished, &d.Image, &d.FullCommit, &d.Trigger, &d.RollbackOf)
	d.StartedAt = fromMS(started)
	if finished.Valid {
		t := fromMS(finished.Int64)
		d.FinishedAt = &t
	}
	return d, err
}

func (s *Store) AddDeployment(d Deployment) error {
	return s.putDeployment(s.db, d)
}

func (s *Store) putDeployment(x execer, d Deployment) error {
	var finished any
	if d.FinishedAt != nil {
		finished = ms(*d.FinishedAt)
	}
	_, err := x.Exec(`INSERT INTO deployments (`+deploymentColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)
		ON CONFLICT(id) DO UPDATE SET
			domain=excluded.domain, commit_sha=excluded.commit_sha, commit_message=excluded.commit_message,
			dockerfile=excluded.dockerfile, status=excluded.status, error=excluded.error,
			finished_at=excluded.finished_at, image=excluded.image, full_commit=excluded.full_commit`,
		d.ID, d.App, d.Repo, d.Branch, d.Domain, d.Commit, d.CommitMessage,
		d.Dockerfile, string(d.Status), d.Error, ms(d.StartedAt), finished, d.Image, d.FullCommit, d.Trigger, d.RollbackOf)
	if err != nil {
		return fmt.Errorf("save deployment %s: %w", d.ID, err)
	}
	return nil
}

// Deployment returns one deployment without logs.
func (s *Store) Deployment(id string) (Deployment, bool) {
	d, err := scanDeployment(s.db.QueryRow(`SELECT `+deploymentColumns+` FROM deployments WHERE id = ?`, id))
	if err != nil {
		if !errors.Is(err, sql.ErrNoRows) {
			logErr("get deployment", err)
		}
		return Deployment{}, false
	}
	return d, true
}

// DeploymentWithLogs returns a deployment with the log lines whose id is
// greater than afterLogID (0 = all), so pollers only download new lines.
func (s *Store) DeploymentWithLogs(id string, afterLogID int64) (Deployment, bool) {
	d, ok := s.Deployment(id)
	if !ok {
		return d, false
	}
	d.Logs = s.Logs(id, afterLogID)
	return d, true
}

func (s *Store) Logs(id string, afterLogID int64) []LogLine {
	rows, err := s.db.Query(`SELECT id, time, step, level, text FROM deployment_logs
		WHERE deployment_id = ? AND id > ? ORDER BY id LIMIT 5000`, id, afterLogID)
	if err != nil {
		logErr("list logs", err)
		return []LogLine{}
	}
	defer rows.Close()
	out := []LogLine{}
	for rows.Next() {
		var l LogLine
		var t int64
		if err := rows.Scan(&l.ID, &t, &l.Step, &l.Level, &l.Text); err != nil {
			logErr("scan log", err)
			continue
		}
		l.Time = fromMS(t)
		out = append(out, l)
	}
	return out
}

// Deployments returns the newest deployments first, without logs.
func (s *Store) Deployments() []Deployment {
	rows, err := s.db.Query(`SELECT `+deploymentColumns+` FROM deployments ORDER BY started_at DESC LIMIT ?`, listLimit)
	if err != nil {
		logErr("list deployments", err)
		return []Deployment{}
	}
	defer rows.Close()
	out := []Deployment{}
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			logErr("scan deployment", err)
			continue
		}
		out = append(out, d)
	}
	return out
}

// ActiveDeployment returns the unfinished deployment of an app, if any.
func (s *Store) ActiveDeployment(app string) (Deployment, bool) {
	d, err := scanDeployment(s.db.QueryRow(`SELECT `+deploymentColumns+` FROM deployments
		WHERE app = ? AND status NOT IN ('live','failed','stopped')
		ORDER BY started_at DESC LIMIT 1`, app))
	if err != nil {
		return Deployment{}, false
	}
	return d, true
}

func (s *Store) UpdateDeployment(id string, fn func(*Deployment)) {
	tx, err := s.db.Begin()
	if err != nil {
		logErr("update deployment", err)
		return
	}
	defer tx.Rollback()

	d, err := scanDeployment(tx.QueryRow(`SELECT `+deploymentColumns+` FROM deployments WHERE id = ?`, id))
	if err != nil {
		logErr("update deployment", err)
		return
	}
	fn(&d)
	if err := s.putDeployment(tx, d); err != nil {
		logErr("update deployment", err)
		return
	}
	logErr("update deployment commit", tx.Commit())
}

// AppendLog adds one log line to a deployment.
func (s *Store) AppendLog(id, step, level, text string) {
	_, err := s.db.Exec(`INSERT INTO deployment_logs (deployment_id, time, step, level, text) VALUES (?,?,?,?,?)`,
		id, ms(time.Now()), step, level, text)
	logErr("append log", err)
}

// AppDeployments returns an app's deployments, newest first, without logs.
func (s *Store) AppDeployments(app string, limit int) []Deployment {
	rows, err := s.db.Query(`SELECT `+deploymentColumns+` FROM deployments WHERE app = ?
		ORDER BY started_at DESC LIMIT ?`, app, limit)
	if err != nil {
		logErr("list app deployments", err)
		return []Deployment{}
	}
	defer rows.Close()
	out := []Deployment{}
	for rows.Next() {
		d, err := scanDeployment(rows)
		if err != nil {
			logErr("scan deployment", err)
			continue
		}
		out = append(out, d)
	}
	return out
}

// AppsByRepo returns the apps deployed from a repository ("owner/name").
func (s *Store) AppsByRepo(repo string) []App {
	return s.queryApps(`SELECT `+appColumns+` FROM apps WHERE lower(repo) = lower(?)`, repo)
}

// DeleteApp removes an app with its deployments, logs and env (cascade).
func (s *Store) DeleteApp(name string) error {
	_, err := s.db.Exec(`DELETE FROM apps WHERE name = ?`, name)
	return err
}
