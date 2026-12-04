# Benchmarks

`viman-bench` measures deploys the way a **visitor** experiences them: it requests the app every
50 ms while it is being changed, and counts failed requests, the longest outage, latency, and which
version answered when.

## Run it on Viman

With the backend, Docker and Caddy running:

```powershell
cd backend
$env:VIMAN_TOKEN = "vmn_..."   # Settings → API tokens in the dashboard
go run ./cmd/viman-bench run -out bench.json
```

It creates a throwaway app (`viman-bench-<random>`) from a local test repo, so none of your
apps are touched, and deletes it at the end. The test app is nginx that **waits 4 s before
answering** (`-boot`), so any deploy that is not truly zero-downtime shows up as failures.

Scenarios:

1. **cold deploy**: first build and start (nothing to keep up yet)
2. **redeploy v1 → v2** under load
3. **rollback v2 → v1** under load (reuses the old image, no build)
4. **broken release** under load: the new version crashes on start; it must never get traffic

Pass criteria: **Failed = 0, Longest outage = 0, Clean swap = yes**, and the broken release never
shows a new version.

## Results (2026-12-04, Windows 11, Docker Desktop, Caddy 2, 50 ms interval)

| Scenario | Requests | Failed | Longest outage | p50 | p99 | Versions seen | Clean swap | Time to new version |
|---|---|---|---|---|---|---|---|---|
| cold deploy (first build) | — | — | — | — | — | — | — | 7.4s |
| redeploy v1 → v2 | 251 | 0 | 0 | 2ms | 10ms | v1 → v2 | yes | 7.3s |
| rollback v2 → v1 (no rebuild) | 201 | 0 | 0 | 3ms | 16ms | v2 → v1 | yes | 4.8s |
| broken release (crashes) | 251 | 0 | 0 | 3ms | 11ms | v1 | yes | never |

Phases (from the deployment log):

| | clone + build | health check | switch traffic | total |
|---|---|---|---|---|
| cold deploy | 2.9s | 4.5s | 8ms | 7.4s |
| redeploy | 2.6s | 4.7s | 9ms | 7.3s |
| rollback | 2ms (no build) | 4.7s | 9ms | 4.7s |

The health-check time is the test app's deliberate 4 s boot; a real app's own startup time goes
here. Building is fast because the base image was cached; a first build that pulls images is slower.
Switching traffic is a Caddy config reload: ~9 ms, with no dropped request.

## Comparing with Coolify (or anything else)

Run the **same** probe against an app hosted elsewhere and redeploy it there by hand:

1. Deploy the same test app on Coolify: a repo with this `Dockerfile` and an `index.html`
   containing `v1`:
   ```dockerfile
   FROM nginx:alpine
   COPY index.html /usr/share/nginx/html/index.html
   EXPOSE 80
   CMD ["sh", "-c", "sleep 4 && exec nginx -g 'daemon off;'"]
   ```
2. Change `index.html` to `v2`, push, then start the probe and click **Redeploy** in Coolify:
   ```powershell
   go run ./cmd/viman-bench probe -url https://your-coolify-app.example.com/ -duration 120s -out coolify.json
   ```
3. Compare the table with Viman's row "redeploy v1 → v2". Run it twice on Coolify: once with
   default settings and once with its health check enabled, since that changes how it swaps.

For a fair comparison keep the interval (50 ms), the app (4 s boot) and the network path (both
through their proxy) the same. Coolify needs a Linux server, so these numbers were not measured
here; nothing in this file is a Coolify result.

Things worth recording side by side, besides the probe table:

| | How to measure |
|---|---|
| Control plane memory | Task Manager (Viman: the backend process) / `docker stats` on the Coolify host |
| Containers the platform itself needs | Viman: 0 (one Go binary + Caddy + cloudflared); Coolify: `docker ps` on a fresh install |
| Time to first deploy from a fresh install | stopwatch |
