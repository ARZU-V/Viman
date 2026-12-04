package mcp

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Tools calls the Viman HTTP API.
type Tools struct {
	API   string // e.g. http://127.0.0.1:3000
	Token string // API token (VIMAN_TOKEN); sent as a Bearer token
	HTTP  *http.Client
	// Poll is how often deployment_status re-checks while waiting.
	Poll time.Duration
}

func NewTools(api string) *Tools {
	return &Tools{API: strings.TrimRight(api, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}, Poll: 2 * time.Second}
}

type schema = map[string]any

func obj(props schema, required ...string) schema {
	s := schema{"type": "object", "properties": props}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func str(desc string) schema { return schema{"type": "string", "description": desc} }
func num(desc string) schema { return schema{"type": "integer", "description": desc} }

func toolList() []schema {
	ro := schema{"readOnlyHint": true}
	return []schema{
		{"name": "viman_status", "annotations": ro,
			"description": "Check that Viman and everything it needs (Docker, Caddy, GitHub App, webhooks) is working. Start here when anything fails.",
			"inputSchema": obj(schema{})},
		{"name": "viman_list_apps", "annotations": ro,
			"description": "List deployed apps with status, public URL, branch and live commit.",
			"inputSchema": obj(schema{})},
		{"name": "viman_list_repositories", "annotations": ro,
			"description": "List GitHub repositories Viman can deploy (those the Viman GitHub App is installed on).",
			"inputSchema": obj(schema{})},
		{"name": "viman_deploy",
			"description": "Deploy a GitHub repository (new app or update of an existing one) with a zero-downtime swap. Returns a deployment id at once; then call viman_deployment_status with wait_seconds.",
			"inputSchema": obj(schema{
				"repo":           str("owner/name, as in viman_list_repositories"),
				"app":            str("app name; defaults to the existing app for this repo, else the repo name"),
				"branch":         str("branch; defaults to the app's branch or the repo's default branch"),
				"commit":         str("optional full 40-character SHA to deploy exactly that commit"),
				"subdomain":      str("for a new app: subdomain (defaults to the app name)"),
				"container_port": str("port the app listens on in the container; empty = Dockerfile EXPOSE"),
			}, "repo")},
		{"name": "viman_deployment_status", "annotations": ro,
			"description": "Show a deployment's progress: which steps passed, which failed and why, the last log lines, and how to check. With wait_seconds it waits (up to 300) until the deployment finishes.",
			"inputSchema": obj(schema{
				"deployment_id": str("id returned by viman_deploy or viman_rollback"),
				"wait_seconds":  num("wait up to this long for it to finish (0-300, default 0)"),
			}, "deployment_id")},
		{"name": "viman_list_deployments", "annotations": ro,
			"description": "An app's recent deployments: status, trigger, commit, and whether it can be rolled back to.",
			"inputSchema": obj(schema{"app": str("app name")}, "app")},
		{"name": "viman_app_logs", "annotations": ro,
			"description": "The live container's recent output (stdout and stderr). Use it when an app is up but misbehaving.",
			"inputSchema": obj(schema{"app": str("app name"), "tail": num("number of lines, default 100")}, "app")},
		{"name": "viman_rollback",
			"description": "Put an earlier version back live with a zero-downtime swap and no rebuild. Without deployment_id it goes back to the previous version.",
			"inputSchema": obj(schema{"app": str("app name"), "deployment_id": str("optional: the deployment to go back to")}, "app")},
		{"name": "viman_stop_app", "annotations": schema{"destructiveHint": true},
			"description": "Take an app offline: removes its container and route. Images and history are kept, so it can be redeployed or rolled back.",
			"inputSchema": obj(schema{"app": str("app name")}, "app")},
	}
}

// Call runs a tool and returns its text, whether it failed, and whether the
// tool exists.
func (t *Tools) Call(name string, raw json.RawMessage) (string, bool, bool) {
	var args map[string]any
	if len(raw) > 0 && string(raw) != "null" {
		if err := json.Unmarshal(raw, &args); err != nil {
			return failed("The arguments are not valid JSON: "+err.Error(), "Send the arguments as a JSON object."), true, true
		}
	}
	a := argReader(args)
	var r result
	switch name {
	case "viman_status":
		r = t.status()
	case "viman_list_apps":
		r = t.listApps()
	case "viman_list_repositories":
		r = t.listRepos()
	case "viman_deploy":
		r = t.deploy(a)
	case "viman_deployment_status":
		r = t.deploymentStatus(a.str("deployment_id"), a.int("wait_seconds"))
	case "viman_list_deployments":
		r = t.listDeployments(a.str("app"))
	case "viman_app_logs":
		r = t.appLogs(a.str("app"), a.int("tail"))
	case "viman_rollback":
		r = t.rollback(a.str("app"), a.str("deployment_id"))
	case "viman_stop_app":
		r = t.stop(a.str("app"))
	default:
		return "", false, false
	}
	return r.text, r.failed, true
}

/* ---------------- answer format ---------------- */

type result struct {
	text   string
	failed bool
}

func ok(body, check string) result      { return result{format("OK", body, check), false} }
func failedR(body, check string) result { return result{failed(body, check), true} }
func progress(body, check string) result {
	return result{format("IN PROGRESS", body, check), false}
}

func failed(body, check string) string { return format("FAILED", body, check) }

func format(status, body, check string) string {
	var b strings.Builder
	b.WriteString("RESULT: " + status + "\n\n")
	b.WriteString(strings.TrimSpace(body))
	if check != "" {
		b.WriteString("\n\nHOW TO CHECK:\n" + strings.TrimSpace(check))
	}
	return b.String()
}

/* ---------------- tools ---------------- */

type component struct {
	Enabled   bool   `json:"enabled"`
	Reachable bool   `json:"reachable"`
	Error     string `json:"error"`
	URL       string `json:"url"`
}

func (t *Tools) status() result {
	var p struct {
		BaseDomain string    `json:"baseDomain"`
		Runtime    component `json:"runtime"`
		Proxy      component `json:"proxy"`
		GitHub     component `json:"github"`
		Webhooks   component `json:"webhooks"`
	}
	if err := t.get("/api/v1/platform", &p); err != nil {
		return t.apiDown(err)
	}
	var lines []string
	var fixes []string
	bad := false
	line := func(good bool, okText, badText, fix string) {
		if good {
			lines = append(lines, "✓ "+okText)
		} else {
			lines = append(lines, "✗ "+badText)
			fixes = append(fixes, "- "+fix)
			bad = true
		}
	}
	lines = append(lines, "✓ Viman backend answering at "+t.API)
	line(p.Runtime.Reachable, "Docker reachable",
		"Docker not reachable"+detail(p.Runtime.Error), "Start Docker Desktop, then run viman_status again.")
	if p.Proxy.Enabled {
		line(p.Proxy.Reachable, "Caddy reachable (domains can be routed)",
			"Caddy not reachable"+detail(p.Proxy.Error), "Start Caddy: `caddy run --resume`.")
	} else {
		lines = append(lines, "· Domain routing is disabled (proxy.enabled: false): apps are only reachable on localhost")
	}
	line(p.GitHub.Enabled, "GitHub App configured",
		"GitHub App not configured", "Set GITHUB_APP_ID, GITHUB_INSTALLATION_ID and GITHUB_PRIVATE_KEY in backend/.env, then restart the backend.")
	if p.Webhooks.Enabled {
		lines = append(lines, "✓ Webhooks on: GitHub should send to "+p.Webhooks.URL)
	} else {
		lines = append(lines, "· Webhooks off (deploy-on-push and PR previews unavailable). Optional: set GITHUB_WEBHOOK_SECRET in backend/.env")
	}
	lines = append(lines, "Apps are published at https://<subdomain>."+p.BaseDomain)

	check := "- Public URLs also need the Cloudflare tunnel: `cloudflared tunnel info viman` should list a connector."
	if bad {
		return failedR(strings.Join(lines, "\n"), strings.Join(fixes, "\n")+"\n"+check)
	}
	return ok(strings.Join(lines, "\n"), check)
}

type app struct {
	Name         string `json:"name"`
	Repo         string `json:"repo"`
	CloneURL     string `json:"cloneUrl"`
	Branch       string `json:"branch"`
	Subdomain    string `json:"subdomain"`
	Domain       string `json:"domain"`
	PublicURL    string `json:"publicUrl"`
	Status       string `json:"status"`
	Commit       string `json:"commit"`
	CommitMsg    string `json:"commitMessage"`
	Port         string `json:"containerPort"`
	LiveDeployID string `json:"liveDeploymentId"`
	AutoDeploy   bool   `json:"autoDeploy"`
	Parent       string `json:"parent"`
	PRNumber     int    `json:"prNumber"`
}

func (t *Tools) apps() ([]app, error) {
	var out []app
	err := t.get("/api/v1/apps", &out)
	return out, err
}

func (t *Tools) listApps() result {
	apps, err := t.apps()
	if err != nil {
		return t.apiDown(err)
	}
	if len(apps) == 0 {
		return ok("No apps deployed yet.", "- Deploy one with viman_deploy (see viman_list_repositories for what can be deployed).")
	}
	var b strings.Builder
	for _, a := range apps {
		url := a.PublicURL
		if url == "" {
			url = a.Domain + " (not routed)"
		}
		fmt.Fprintf(&b, "- %s [%s] %s · %s@%s", a.Name, a.Status, url, a.Repo, a.Branch)
		if a.Commit != "" {
			fmt.Fprintf(&b, " · commit %s %q", a.Commit, firstLine(a.CommitMsg))
		}
		if a.PRNumber > 0 {
			fmt.Fprintf(&b, " · preview of %s for PR #%d", a.Parent, a.PRNumber)
		}
		b.WriteString("\n")
	}
	return ok(b.String(), "- Open a public URL in a browser.\n- viman_app_logs shows an app's own output.")
}

type repo struct {
	FullName      string `json:"fullName"`
	CloneURL      string `json:"cloneUrl"`
	DefaultBranch string `json:"defaultBranch"`
	Private       bool   `json:"private"`
}

func (t *Tools) listRepos() result {
	var repos []repo
	if err := t.get("/api/v1/repositories", &repos); err != nil {
		var he httpErr
		if errors.As(err, &he) {
			return failedR("Could not list repositories: "+he.msg,
				"- Run viman_status: the GitHub App may not be configured.\n- The app must be installed on the repositories (GitHub → Settings → Applications).")
		}
		return t.apiDown(err)
	}
	var b strings.Builder
	for _, r := range repos {
		vis := "public"
		if r.Private {
			vis = "private"
		}
		fmt.Fprintf(&b, "- %s (%s, default branch %s)\n", r.FullName, vis, r.DefaultBranch)
	}
	if len(repos) == 0 {
		return ok("The GitHub App can see no repositories.", "- Install the Viman GitHub App on the repositories you want to deploy.")
	}
	return ok(b.String(), "- Deploy one with viman_deploy repo=<owner/name>.")
}

func (t *Tools) deploy(a args) result {
	repoName := a.str("repo")
	if repoName == "" {
		return failedR("`repo` is required (owner/name).", "- viman_list_repositories lists what can be deployed.")
	}
	var repos []repo
	if err := t.get("/api/v1/repositories", &repos); err != nil {
		var he httpErr
		if !errors.As(err, &he) {
			return t.apiDown(err)
		}
	}
	var r *repo
	for i := range repos {
		if strings.EqualFold(repos[i].FullName, repoName) {
			r = &repos[i]
		}
	}
	apps, err := t.apps()
	if err != nil {
		return t.apiDown(err)
	}

	// Reuse the existing app's settings when there is one.
	name := a.str("app")
	var existing *app
	for i := range apps {
		if apps[i].Parent != "" {
			continue
		}
		if (name != "" && apps[i].Name == name) || (name == "" && strings.EqualFold(apps[i].Repo, repoName)) {
			existing = &apps[i]
			break
		}
	}
	req := map[string]any{"repo": repoName}
	switch {
	case existing != nil:
		req["name"], req["branch"], req["subdomain"], req["containerPort"] = existing.Name, existing.Branch, existing.Subdomain, existing.Port
		req["cloneUrl"] = existing.CloneURL
	case r == nil:
		return failedR(fmt.Sprintf("Repository %s is not visible to the Viman GitHub App.", repoName),
			"- viman_list_repositories shows the repositories Viman can deploy.\n- Install the GitHub App on this repository and try again.")
	default:
		if name == "" {
			name = strings.ToLower(repoName[strings.LastIndex(repoName, "/")+1:])
		}
		req["name"], req["branch"] = name, r.DefaultBranch
	}
	if r != nil {
		req["cloneUrl"] = r.CloneURL
	}
	for arg, field := range map[string]string{"branch": "branch", "commit": "commit", "subdomain": "subdomain", "container_port": "containerPort"} {
		if v := a.str(arg); v != "" {
			req[field] = v
		}
	}

	var d deployment
	if err := t.post("/api/v1/deploy", req, &d); err != nil {
		var he httpErr
		if errors.As(err, &he) {
			hint := "- viman_status checks Docker and Caddy."
			switch he.code {
			case http.StatusConflict:
				hint = "- A deployment of this app is already running: follow it with viman_list_deployments and viman_deployment_status."
			case http.StatusBadRequest:
				hint = "- Fix the argument named in the message and call viman_deploy again."
			}
			return failedR("Viman refused the deploy: "+he.msg+"\nNothing was changed; any live version keeps running.", hint)
		}
		return t.apiDown(err)
	}
	what := "latest " + fmt.Sprint(req["branch"])
	if c := a.str("commit"); c != "" {
		what = "commit " + c[:min(7, len(c))]
	}
	return progress(
		fmt.Sprintf("Deployment %s started for app %s (%s), to go live at https://%s.\nIf the app is already live it keeps serving until the new version passes its health check.",
			d.ID, req["name"], what, d.Domain),
		fmt.Sprintf("- Call viman_deployment_status deployment_id=%s wait_seconds=180 to follow it.", d.ID))
}

type logLine struct {
	Time  time.Time `json:"time"`
	Step  string    `json:"step"`
	Level string    `json:"level"`
	Text  string    `json:"text"`
}

type deployment struct {
	ID            string    `json:"id"`
	App           string    `json:"app"`
	Branch        string    `json:"branch"`
	Domain        string    `json:"domain"`
	Commit        string    `json:"commit"`
	CommitMessage string    `json:"commitMessage"`
	Status        string    `json:"status"`
	Error         string    `json:"error"`
	Trigger       string    `json:"trigger"`
	Image         string    `json:"image"`
	StartedAt     time.Time `json:"startedAt"`
	Logs          []logLine `json:"logs"`
}

func done(status string) bool { return status == "live" || status == "failed" || status == "stopped" }

// The pipeline, in order, with the log steps that belong to each.
var steps = []struct{ name, status string }{
	{"clone", "cloning"}, {"build", "building"}, {"start + health check", "starting"}, {"switch traffic", "routing"}, {"live", "live"},
}

var failHints = map[string]string{
	"clone": "- The repository could not be fetched: is the GitHub App installed on it, and does the branch/commit exist?",
	"setup": "- No usable Dockerfile could be found or generated: add a Dockerfile to the repo root.",
	"build": "- The image build failed: the log lines above show the failing Dockerfile step. Reproduce locally with `docker build .` in the repo.",
	"start": "- The new container crashed or never answered its health check. The error includes its last output; check the container port and the app's health check path.\n- The previous version (if any) is still live.",
	"route": "- Caddy could not be updated: run viman_status and start Caddy with `caddy run --resume`.",
	"queue": "- Run viman_status.",
	"live":  "- The deployment is live; warnings above are about public reachability (Cloudflare tunnel / DNS).",
}

func (t *Tools) deploymentStatus(id string, wait int) result {
	if id == "" {
		return failedR("`deployment_id` is required.", "- viman_list_deployments app=<name> lists ids.")
	}
	if wait > 300 {
		wait = 300
	}
	deadline := time.Now().Add(time.Duration(wait) * time.Second)
	var d deployment
	for {
		if err := t.get("/api/v1/deployments/"+url.PathEscape(id), &d); err != nil {
			var he httpErr
			if errors.As(err, &he) && he.code == http.StatusNotFound {
				return failedR("No deployment with id "+id+".", "- viman_list_deployments app=<name> lists ids.")
			}
			return t.apiDown(err)
		}
		if done(d.Status) || time.Now().After(deadline) {
			break
		}
		time.Sleep(t.Poll)
	}

	// Which step failed: the step of the last error line.
	failedStep := ""
	for i := len(d.Logs) - 1; i >= 0; i-- {
		if d.Logs[i].Level == "error" {
			failedStep = d.Logs[i].Step
			break
		}
	}
	failedIdx := map[string]int{"queue": 0, "clone": 0, "setup": 0, "build": 1, "start": 2, "route": 3}[failedStep]
	current := len(steps) - 1
	for i, s := range steps {
		if s.status == d.Status {
			current = i
		}
	}

	var b strings.Builder
	fmt.Fprintf(&b, "Deployment %s of %s (%s@%s", d.ID, d.App, d.Branch, orDash(d.Commit))
	if d.CommitMessage != "" {
		fmt.Fprintf(&b, " %q", firstLine(d.CommitMessage))
	}
	fmt.Fprintf(&b, ", trigger %s): %s\n\n", d.Trigger, strings.ToUpper(d.Status))
	for i, s := range steps {
		mark := "·"
		switch d.Status {
		case "live":
			mark = "✓"
		case "failed":
			if i < failedIdx {
				mark = "✓"
			} else if i == failedIdx {
				mark = "✗"
			}
		default:
			if i < current {
				mark = "✓"
			} else if i == current {
				mark = "…"
			}
		}
		fmt.Fprintf(&b, "%s %s\n", mark, s.name)
	}
	if d.Error != "" {
		fmt.Fprintf(&b, "\nError: %s\n", d.Error)
	}
	var warns []string
	for _, l := range d.Logs {
		if l.Level == "warn" {
			warns = append(warns, "⚠ "+l.Text)
		}
	}
	if len(warns) > 0 {
		b.WriteString("\n" + strings.Join(warns, "\n") + "\n")
	}
	b.WriteString("\nLast log lines:\n")
	for _, l := range tailLogs(d.Logs, 12) {
		fmt.Fprintf(&b, "  [%s] %s\n", l.Step, truncate(l.Text, 300))
	}

	switch d.Status {
	case "live":
		return ok(b.String(), fmt.Sprintf("- Open https://%s\n- viman_app_logs app=%s shows the app's output.", d.Domain, d.App))
	case "failed":
		hint := failHints[failedStep]
		if hint == "" {
			hint = failHints["queue"]
		}
		return failedR(b.String(), hint+fmt.Sprintf("\n- Full log: Viman dashboard → Deployments → %s.", d.ID))
	default:
		return progress(b.String(), fmt.Sprintf("- Still running. Call viman_deployment_status deployment_id=%s wait_seconds=120 again.", d.ID))
	}
}

func (t *Tools) listDeployments(appName string) result {
	if appName == "" {
		return failedR("`app` is required.", "- viman_list_apps lists app names.")
	}
	var ds []deployment
	if err := t.get("/api/v1/apps/"+url.PathEscape(appName)+"/deployments", &ds); err != nil {
		return t.apiDown(err)
	}
	if len(ds) == 0 {
		return ok("No deployments for "+appName+".", "- Check the name with viman_list_apps.")
	}
	live := ""
	if apps, err := t.apps(); err == nil {
		for _, a := range apps {
			if a.Name == appName {
				live = a.LiveDeployID
			}
		}
	}
	var b strings.Builder
	for i, d := range ds {
		if i == 10 {
			break
		}
		note := ""
		switch {
		case d.ID == live:
			note = " ← serving now"
		case d.Status == "live" && d.Image != "":
			note = " (can roll back to this)"
		}
		fmt.Fprintf(&b, "- %s %s %s@%s %q via %s, %s%s\n", d.ID, strings.ToUpper(d.Status), d.Branch, orDash(d.Commit),
			firstLine(d.CommitMessage), d.Trigger, d.StartedAt.Local().Format("Jan 2 15:04"), note)
		if d.Status == "failed" && d.Error != "" {
			fmt.Fprintf(&b, "    error: %s\n", truncate(firstLine(d.Error), 200))
		}
	}
	return ok(b.String(), "- viman_deployment_status deployment_id=<id> shows any one in detail.\n- viman_rollback app="+appName+" deployment_id=<id> goes back to one marked 'can roll back'.")
}

func (t *Tools) appLogs(appName string, tail int) result {
	if appName == "" {
		return failedR("`app` is required.", "- viman_list_apps lists app names.")
	}
	if tail <= 0 {
		tail = 100
	}
	var out struct {
		Container string   `json:"container"`
		Lines     []string `json:"lines"`
	}
	if err := t.get(fmt.Sprintf("/api/v1/apps/%s/logs?tail=%d", url.PathEscape(appName), tail), &out); err != nil {
		var he httpErr
		if errors.As(err, &he) {
			return failedR("Could not read logs of "+appName+": "+he.msg,
				"- The app may be stopped: viman_list_apps shows its status.\n- viman_list_deployments app="+appName+" shows whether the last deploy failed.")
		}
		return t.apiDown(err)
	}
	if len(out.Lines) == 0 {
		return ok(fmt.Sprintf("Container %s has written no output yet.", out.Container), "- Try again after the app has served some requests.")
	}
	return ok(fmt.Sprintf("Last %d lines of %s:\n%s", len(out.Lines), out.Container, strings.Join(out.Lines, "\n")),
		"- Lines mentioning error, exception or panic are the place to start.")
}

func (t *Tools) rollback(appName, id string) result {
	if appName == "" {
		return failedR("`app` is required.", "- viman_list_apps lists app names.")
	}
	if id == "" {
		// The newest earlier version that still has its image.
		var ds []deployment
		if err := t.get("/api/v1/apps/"+url.PathEscape(appName)+"/deployments", &ds); err != nil {
			return t.apiDown(err)
		}
		live := ""
		if apps, err := t.apps(); err == nil {
			for _, a := range apps {
				if a.Name == appName {
					live = a.LiveDeployID
				}
			}
		}
		var liveImage string
		for _, d := range ds {
			if d.ID == live {
				liveImage = d.Image
			}
		}
		for _, d := range ds {
			if d.ID != live && d.Status == "live" && d.Image != "" && d.Image != liveImage {
				id = d.ID
				break
			}
		}
		if id == "" {
			return failedR("There is no earlier version of "+appName+" to roll back to (its images may have been pruned).",
				"- viman_list_deployments app="+appName+" shows which versions can be rolled back to.\n- Or deploy an old commit with viman_deploy commit=<sha>.")
		}
	}
	var d deployment
	if err := t.post("/api/v1/apps/"+url.PathEscape(appName)+"/rollback", map[string]any{"deploymentId": id}, &d); err != nil {
		var he httpErr
		if errors.As(err, &he) {
			return failedR("Viman refused the rollback: "+he.msg+"\nNothing was changed.", "- viman_list_deployments app="+appName+" shows which versions can be rolled back to.")
		}
		return t.apiDown(err)
	}
	return progress(fmt.Sprintf("Rollback %s started: %s goes back to deployment %s (%s) with no rebuild and no downtime.", d.ID, appName, id, orDash(d.Commit)),
		fmt.Sprintf("- Call viman_deployment_status deployment_id=%s wait_seconds=120.", d.ID))
}

func (t *Tools) stop(appName string) result {
	if appName == "" {
		return failedR("`app` is required.", "- viman_list_apps lists app names.")
	}
	var a app
	if err := t.post("/api/v1/apps/"+url.PathEscape(appName)+"/stop", nil, &a); err != nil {
		var he httpErr
		if errors.As(err, &he) {
			return failedR("Could not stop "+appName+": "+he.msg, "- viman_list_apps shows the app's current status.")
		}
		return t.apiDown(err)
	}
	return ok(fmt.Sprintf("%s is stopped and its route removed (%s no longer answers). Images and history are kept.", a.Name, a.Domain),
		"- viman_list_apps should show it as stopped.\n- Bring it back with viman_deploy or viman_rollback.")
}

/* ---------------- HTTP ---------------- */

type httpErr struct {
	code int
	msg  string
}

func (e httpErr) Error() string { return fmt.Sprintf("HTTP %d: %s", e.code, e.msg) }

func (t *Tools) get(path string, out any) error { return t.do(http.MethodGet, path, nil, out) }
func (t *Tools) post(path string, body, out any) error {
	return t.do(http.MethodPost, path, body, out)
}

func (t *Tools) do(method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, t.API+path, r)
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if t.Token != "" {
		req.Header.Set("Authorization", "Bearer "+t.Token)
	}
	resp, err := t.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		if e.Error == "" {
			e.Error = strings.TrimSpace(string(data))
		}
		return httpErr{resp.StatusCode, e.Error}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (t *Tools) apiDown(err error) result {
	var he httpErr
	if errors.As(err, &he) && he.code == http.StatusUnauthorized {
		return failedR("Viman refused the request: "+he.msg+".",
			"- Create an API token in the dashboard: Settings → API tokens → Create token.\n- Put it in VIMAN_TOKEN in this MCP server's configuration and restart the AI client.\n- If it worked before, the token may have been revoked.")
	}
	if errors.As(err, &he) {
		return failedR("Viman answered with an error: "+he.Error(), "- Run viman_status.\n- The backend's console shows the full error.")
	}
	return failedR("The Viman backend is not reachable at "+t.API+" ("+err.Error()+").",
		"- Start it: `cd backend; go run ./cmd/server` (it listens on 127.0.0.1:3000 by default).\n- If it runs elsewhere, set VIMAN_URL in this MCP server's configuration.")
}

/* ---------------- helpers ---------------- */

type args map[string]any

func argReader(m map[string]any) args { return args(m) }

func (a args) str(k string) string {
	if v, ok := a[k]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprint(v))
	}
	return ""
}

func (a args) int(k string) int {
	switch v := a[k].(type) {
	case float64:
		return int(v)
	case string:
		var n int
		fmt.Sscan(v, &n)
		return n
	}
	return 0
}

func detail(s string) string {
	if s == "" {
		return ""
	}
	return ": " + s
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return s
}

func truncate(s string, n int) string {
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

func tailLogs(l []logLine, n int) []logLine {
	if len(l) > n {
		return l[len(l)-n:]
	}
	return l
}

// ToolList returns the tool definitions (name, description, inputSchema) for
// other front ends, such as the dashboard chat.
func ToolList() []map[string]any { return toolList() }
