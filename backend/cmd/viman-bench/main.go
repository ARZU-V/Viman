// viman-bench measures deploys the way a visitor experiences them.
//
//	viman-bench run   [flags]   full Viman scenario: cold deploy, redeploy,
//	                            rollback and a broken release, each under load
//	viman-bench probe [flags]   load-probe any URL while you redeploy it by
//	                            hand (e.g. in Coolify) for a fair comparison
//
// Both print a Markdown report and can write the raw numbers as JSON (-out).
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"time"

	"github.com/ARZU-V/viman/internal/bench"
)

func main() {
	if len(os.Args) < 2 || (os.Args[1] != "run" && os.Args[1] != "probe") {
		fmt.Fprintln(os.Stderr, "usage: viman-bench run|probe [flags]   (-h for flags)")
		os.Exit(2)
	}
	var err error
	if os.Args[1] == "run" {
		err = runScenario(os.Args[2:])
	} else {
		err = runProbe(os.Args[2:])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "FAILED:", err)
		os.Exit(1)
	}
}

/* ---------------- probe: any URL ---------------- */

func runProbe(args []string) error {
	fs := flag.NewFlagSet("probe", flag.ExitOnError)
	url := fs.String("url", "", "URL to request, e.g. https://myapp.example.com/")
	host := fs.String("host", "", "optional Host header (to hit a proxy directly)")
	dur := fs.Duration("duration", 90*time.Second, "how long to probe; press Ctrl+C to stop early")
	every := fs.Duration("interval", 50*time.Millisecond, "time between requests")
	out := fs.String("out", "", "write raw stats as JSON to this file")
	fs.Parse(args)
	if *url == "" {
		return fmt.Errorf("-url is required")
	}

	ctx, cancel := context.WithTimeout(context.Background(), *dur)
	defer cancel()
	ctx, stop := signal.NotifyContext(ctx, os.Interrupt)
	defer stop()
	fmt.Fprintf(os.Stderr, "Probing %s every %s for %s. Trigger the redeploy now; Ctrl+C to stop.\n", *url, *every, *dur)
	st := bench.Summarize(bench.Probe(ctx, bench.Target{URL: *url, Host: *host}, *every))

	report := []row{{"redeploy (manual)", st, 0, nil}}
	printReport("Probe of "+*url, nil, report)
	return writeJSON(*out, map[string]any{"url": *url, "stats": st})
}

/* ---------------- run: full Viman scenario ---------------- */

type row struct {
	name   string
	stats  bench.Stats
	toLive time.Duration // API call → new version first answered
	phases map[string]time.Duration
}

func runScenario(args []string) error {
	fs := flag.NewFlagSet("run", flag.ExitOnError)
	api := fs.String("api", "http://127.0.0.1:3000", "Viman backend")
	proxy := fs.String("proxy", "http://127.0.0.1:80", "Caddy address requests go through")
	boot := fs.Duration("boot", 4*time.Second, "how slowly the test app starts (makes downtime visible if there is any)")
	every := fs.Duration("interval", 50*time.Millisecond, "time between probe requests")
	out := fs.String("out", "", "write raw numbers as JSON to this file")
	fs.Parse(args)

	c := &client{base: strings.TrimRight(*api, "/"), token: os.Getenv("VIMAN_TOKEN")}
	var platform struct {
		BaseDomain string `json:"baseDomain"`
	}
	if err := c.get("/api/v1/platform", &platform); err != nil {
		return fmt.Errorf("Viman backend not reachable at %s (%v). Start it first: cd backend; go run ./cmd/server", *api, err)
	}

	// A throwaway app name so nothing real is touched.
	suffix := randHex(3)
	app := "viman-bench-" + suffix
	host := app + "." + platform.BaseDomain
	repo, err := os.MkdirTemp("", "viman-bench-repo-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(repo)
	g := gitRepo{dir: repo}
	cloneURL := "file:///" + filepath.ToSlash(repo)
	fmt.Fprintf(os.Stderr, "Test app %s (http://%s via %s), repo %s\n", app, host, *proxy, repo)

	defer func() {
		// Always clean up: container, route, images, history.
		if err := c.do(http.MethodDelete, "/api/v1/apps/"+app, nil, nil); err != nil {
			fmt.Fprintf(os.Stderr, "cleanup: could not delete %s: %v (delete it on the Projects page)\n", app, err)
		} else {
			fmt.Fprintf(os.Stderr, "Cleaned up %s\n", app)
		}
	}()

	if err := g.init(*boot); err != nil {
		return err
	}
	sha1, _ := g.commit("v1", "v1")
	sha2, _ := g.commit("v2", "v2")
	sha3, _ := g.broken()

	target := bench.Target{URL: strings.TrimRight(*proxy, "/") + "/", Host: host}
	var rows []row

	// 1. Cold deploy: nothing to keep up yet; measures build + start time.
	fmt.Fprintln(os.Stderr, "1/4 cold deploy of v1…")
	d, err := c.deploy(app, cloneURL, sha1)
	if err != nil {
		return err
	}
	d, err = c.wait(d.ID)
	if err != nil {
		return err
	}
	if d.Status != "live" {
		return fmt.Errorf("cold deploy failed: %s (is nginx:alpine pullable?)", d.Error)
	}
	rows = append(rows, row{name: "cold deploy (first build)", toLive: d.duration(), phases: d.phases()})

	// 2-4 run under load.
	var v1ID = d.ID
	measure := func(name, want string, start func() (deployment, error)) error {
		fmt.Fprintf(os.Stderr, "%s under load…\n", name)
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan []bench.Sample)
		go func() { done <- bench.Probe(ctx, target, *every) }()
		time.Sleep(2 * time.Second) // baseline before the change
		t0 := time.Now()
		d, err := start()
		if err == nil {
			d, err = c.wait(d.ID)
		}
		time.Sleep(3 * time.Second) // settle after it ends
		cancel()
		samples := <-done
		if err != nil {
			return err
		}
		st := bench.Summarize(samples)
		r := row{name: name, stats: st, phases: d.phases()}
		if at, ok := st.FirstSeen[want]; ok && want != "" {
			r.toLive = at.Sub(t0)
		}
		rows = append(rows, r)
		return nil
	}

	if err := measure("2/4 redeploy v1 → v2", "v2", func() (deployment, error) { return c.deploy(app, cloneURL, sha2) }); err != nil {
		return err
	}
	if err := measure("3/4 rollback v2 → v1", "v1", func() (deployment, error) { return c.rollback(app, v1ID) }); err != nil {
		return err
	}
	if err := measure("4/4 broken release (must not go live)", "", func() (deployment, error) { return c.deploy(app, cloneURL, sha3) }); err != nil {
		return err
	}
	rows[1].name, rows[2].name, rows[3].name = "redeploy v1 → v2", "rollback v2 → v1 (no rebuild)", "broken release (crashes)"

	printReport("Viman deploy benchmark", map[string]string{
		"app":      host,
		"interval": every.String(),
		"app boot": boot.String(),
	}, rows)
	return writeJSON(*out, rows2json(rows))
}

/* ---------------- report ---------------- */

func ms(d time.Duration) string {
	if d == 0 {
		return "0"
	}
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}
	return fmt.Sprintf("%.1fs", d.Seconds())
}

func printReport(title string, meta map[string]string, rows []row) {
	fmt.Printf("\n## %s\n\n", title)
	for k, v := range meta {
		fmt.Printf("- %s: %s\n", k, v)
	}
	fmt.Println()
	fmt.Println("| Scenario | Requests | Failed | Longest outage | p50 | p99 | Versions seen | Clean swap | Time to new version |")
	fmt.Println("|---|---|---|---|---|---|---|---|---|")
	for _, r := range rows {
		st := r.stats
		if st.Requests == 0 {
			fmt.Printf("| %s | — | — | — | — | — | — | — | %s |\n", r.name, ms(r.toLive))
			continue
		}
		clean := "yes"
		if !st.CleanSwap() {
			clean = "**NO**"
		}
		toLive := ms(r.toLive)
		if r.toLive == 0 {
			toLive = "never" // correct for a broken release
		}
		fmt.Printf("| %s | %d | %d | %s | %s | %s | %s | %s | %s |\n", r.name, st.Requests, st.Failed,
			ms(st.LongestOutage), ms(st.P50), ms(st.P99), strings.Join(st.Versions, " → "), clean, toLive)
	}
	fmt.Println()
	for _, r := range rows {
		if len(r.phases) > 0 {
			fmt.Printf("- %s phases: clone+build %s · health check %s · switch %s · total %s\n", r.name,
				ms(r.phases["build"]), ms(r.phases["health"]), ms(r.phases["switch"]), ms(r.phases["total"]))
		}
		for reason, n := range r.stats.Errors {
			fmt.Printf("- %s: %d× %s\n", r.name, n, reason)
		}
	}
	fmt.Println("\nPass criteria: Failed = 0, Longest outage = 0, Clean swap = yes, and the broken release never shows a new version.")
}

func rows2json(rows []row) []map[string]any {
	out := []map[string]any{}
	for _, r := range rows {
		ph := map[string]int64{}
		for k, v := range r.phases {
			ph[k] = v.Milliseconds()
		}
		out = append(out, map[string]any{"scenario": r.name, "stats": r.stats, "timeToNewVersionMs": r.toLive.Milliseconds(), "phasesMs": ph})
	}
	return out
}

func writeJSON(path string, v any) error {
	if path == "" {
		return nil
	}
	b, _ := json.MarshalIndent(v, "", "  ")
	if err := os.WriteFile(path, b, 0o644); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Raw numbers written to", path)
	return nil
}

/* ---------------- Viman API ---------------- */

type client struct{ base, token string } // token: VIMAN_TOKEN (Settings → API tokens)

type logLine struct {
	Time  time.Time `json:"time"`
	Step  string    `json:"step"`
	Level string    `json:"level"`
	Text  string    `json:"text"`
}

type deployment struct {
	ID         string     `json:"id"`
	Status     string     `json:"status"`
	Error      string     `json:"error"`
	StartedAt  time.Time  `json:"startedAt"`
	FinishedAt *time.Time `json:"finishedAt"`
	Logs       []logLine  `json:"logs"`
}

func (d deployment) duration() time.Duration {
	if d.FinishedAt == nil {
		return 0
	}
	return d.FinishedAt.Sub(d.StartedAt)
}

// phases splits a deployment by its log lines: until the image is built,
// until the health check passes, until traffic is switched.
func (d deployment) phases() map[string]time.Duration {
	var built, healthy, switched time.Time
	for _, l := range d.Logs {
		switch {
		case l.Step == "build" && l.Level == "success" && built.IsZero():
			built = l.Time
		case strings.HasPrefix(l.Text, "Health check passed"):
			healthy = l.Time
		case strings.HasPrefix(l.Text, "Switched "):
			switched = l.Time
		}
	}
	if built.IsZero() || healthy.IsZero() || switched.IsZero() {
		return nil
	}
	return map[string]time.Duration{
		"build":  built.Sub(d.StartedAt),
		"health": healthy.Sub(built),
		"switch": switched.Sub(healthy),
		"total":  d.duration(),
	}
}

func (c *client) do(method, path string, body, out any) error {
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	req.Header.Set("Content-Type", "application/json")
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := http.DefaultClient.Do(req)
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
		return fmt.Errorf("%s %s: HTTP %d %s", method, path, resp.StatusCode, e.Error)
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

func (c *client) get(path string, out any) error { return c.do(http.MethodGet, path, nil, out) }

func (c *client) deploy(app, cloneURL, sha string) (deployment, error) {
	var d deployment
	err := c.do(http.MethodPost, "/api/v1/deploy", map[string]any{
		"name": app, "cloneUrl": cloneURL, "branch": "main", "commit": sha, "env": []any{},
	}, &d)
	return d, err
}

func (c *client) rollback(app, id string) (deployment, error) {
	var d deployment
	err := c.do(http.MethodPost, "/api/v1/apps/"+app+"/rollback", map[string]any{"deploymentId": id}, &d)
	return d, err
}

func (c *client) wait(id string) (deployment, error) {
	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		var d deployment
		if err := c.get("/api/v1/deployments/"+id, &d); err != nil {
			return d, err
		}
		if d.Status == "live" || d.Status == "failed" || d.Status == "stopped" {
			return d, nil
		}
		time.Sleep(500 * time.Millisecond)
	}
	return deployment{}, fmt.Errorf("deployment %s did not finish in 15 minutes", id)
}

/* ---------------- test repository ---------------- */

type gitRepo struct{ dir string }

func (g gitRepo) git(args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-c", "user.name=viman-bench", "-c", "user.email=bench@localhost"}, args...)...)
	cmd.Dir = g.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(out)))
	}
	return strings.TrimSpace(string(out)), nil
}

func (g gitRepo) init(boot time.Duration) error {
	if _, err := g.git("init", "-q", "-b", "main"); err != nil {
		return err
	}
	df := fmt.Sprintf(`FROM nginx:alpine
COPY index.html /usr/share/nginx/html/index.html
EXPOSE 80
# Slow start on purpose: a naive deploy would be down for this long.
CMD ["sh", "-c", "sleep %d && exec nginx -g 'daemon off;'"]
`, int(boot.Seconds()))
	return os.WriteFile(filepath.Join(g.dir, "Dockerfile"), []byte(df), 0o644)
}

func (g gitRepo) commit(body, msg string) (string, error) {
	if err := os.WriteFile(filepath.Join(g.dir, "index.html"), []byte(body+"\n"), 0o644); err != nil {
		return "", err
	}
	if _, err := g.git("add", "-A"); err != nil {
		return "", err
	}
	if _, err := g.git("commit", "-qm", msg); err != nil {
		return "", err
	}
	return g.git("rev-parse", "HEAD")
}

// broken commits an app that crashes on start.
func (g gitRepo) broken() (string, error) {
	df := "FROM nginx:alpine\nCMD [\"sh\", \"-c\", \"echo 'fatal: DATABASE_URL is not set' >&2; exit 1\"]\n"
	if err := os.WriteFile(filepath.Join(g.dir, "Dockerfile"), []byte(df), 0o644); err != nil {
		return "", err
	}
	return g.commit("v3-broken", "v3 broken")
}

func randHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
