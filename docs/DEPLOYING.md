# Deploying apps to `<name>.arjit.space`

How a click on **Deploy** becomes a public HTTPS URL, and how to set up and
check each piece.

```
Browser ──HTTPS──▶ Cloudflare edge (*.arjit.space, TLS ends here)
                        │  outbound-only tunnel, no open ports
                        ▼
                  cloudflared (on this PC)
                        │  http://localhost:80, Host: myapp.arjit.space
                        ▼
                  Caddy :80 ── route "myapp.arjit.space" ──▶ 127.0.0.1:49153
                        ▲                                        │
     Viman adds/removes │ routes via admin API :2019             ▼
                        │                               container viman-myapp
                  Viman backend :3000  ◀── dashboard :5173
```

| Piece | Set up | Changes per deploy? |
|---|---|---|
| Cloudflare DNS `*.arjit.space` → tunnel | once | no |
| cloudflared ingress `*.arjit.space` → `localhost:80` | once | no |
| Caddy route `myapp.arjit.space` → `127.0.0.1:<port>` | by Viman | **yes** |
| Container on random `127.0.0.1` port | by Viman | **yes** |

Because the DNS record and tunnel are wildcards, a new app needs **no
Cloudflare API calls**. Viman only tells Caddy "this hostname goes to that port".

---

## One-time setup

### 1. Docker
Start Docker Desktop and check `docker info` prints a server version.

### 2. Caddy (already installed via winget)
```powershell
caddy run --resume
```
* Starts with only the admin API on `localhost:2019`; Viman creates the `viman`
  server on `:80` the first time it adds a route.
* `--resume` reloads the last config Viman pushed after a restart (Caddy
  autosaves it). Viman also re-adds every live app's route at startup.
* Do **not** start Caddy with the old `backend/internal/proxy/caddy/Caddyfile`;
  it also binds `:80` and would conflict.

Check: `curl http://localhost:2019/config/` prints JSON (or `null`).

### 3. Cloudflare Tunnel
`arjit.space` must be a zone in your Cloudflare account.

```powershell
winget install --id Cloudflare.cloudflared
cloudflared tunnel login                       # browser: pick arjit.space
cloudflared tunnel create viman                # prints the tunnel UUID
cloudflared tunnel route dns viman "*.arjit.space"
```
If `route dns` refuses the wildcard, add it in the dashboard instead:
DNS → Add record → CNAME, name `*`, target `<UUID>.cfargotunnel.com`, Proxied.

Create `C:\Users\<you>\.cloudflared\config.yml`:
```yaml
tunnel: <UUID>
credentials-file: C:\Users\<you>\.cloudflared\<UUID>.json

ingress:
  - hostname: "*.arjit.space"
    service: http://localhost:80
  - service: http_status:404
```
Run it:
```powershell
cloudflared tunnel run viman
# later, as a background service:  cloudflared service install
```
Cloudflare's free Universal SSL covers `arjit.space` and `*.arjit.space`, so
every app gets HTTPS automatically. (It does **not** cover two levels deep such
as `a.b.arjit.space`, which is why subdomains are a single label.)

### 4. Viman
```powershell
cd backend;  go run ./cmd/server        # API on 127.0.0.1:3000
cd frontend; npm run dev                # dashboard on http://localhost:5173
```
`backend/configs/config.yaml`:
```yaml
domain:
  base: arjit.space
proxy:
  enabled: true
  caddy_admin: http://localhost:2019
  listen: ":80"
```

---

## Checking it phase by phase

| # | What | How to check |
|---|---|---|
| 1 | Unit tests | `cd backend; go test ./...` |
| 2 | Real Caddy routing | `$env:CADDY_ADMIN="localhost:2999"; caddy run` in one terminal, then `$env:CADDY_IT_ADMIN="http://localhost:2999"; go test ./internal/proxy/caddy -run TestRealCaddy -v` in another |
| 3 | Platform status | `curl http://localhost:3000/api/v1/platform`; `runtime.reachable` and `proxy.reachable` should be `true` |
| 4 | Deploy via API | see below |
| 5 | Local routing | `curl -H "Host: myapp.arjit.space" http://localhost/` returns your app |
| 6 | Public URL | open `https://myapp.arjit.space` |
| 7 | Dashboard | Projects → Deploy → watch the rail and logs → rocket launches on Overview |

Deploy via the API (PowerShell):
```powershell
$body = '{"name":"welcome","repo":"docker/welcome-to-docker","cloneUrl":"https://github.com/docker/welcome-to-docker.git","branch":"main","containerPort":"3000"}'
$d = Invoke-RestMethod -Method Post http://localhost:3000/api/v1/deploy -ContentType application/json -Body $body
Invoke-RestMethod http://localhost:3000/api/v1/deployments/$($d.id) | Select status, error, domain
```

## Repos without a Dockerfile

If the repo root has no `Containerfile` or `Dockerfile`, Viman generates one
(in its working copy only; nothing is pushed to GitHub):

1. **`docker init`** (ships with Docker Desktop). It is interactive and refuses
   to run without a terminal, so Viman runs it inside a pseudo-terminal,
   presses Enter to accept every detected default, and types the port when
   asked ("What port does your server listen on?" has no default). It uses
   the port from the deploy form, or the stack's usual port.
2. **Built-in templates** when docker init is missing (e.g. a Linux server
   without Docker Desktop), stops on a question it can't answer, or produces a
   Dockerfile that fails to build (its Node template expects a
   `package-lock.json`). It detects:

   | Found | Image | Port |
   |---|---|---|
   | `package.json` with `start` | Node (npm / yarn / pnpm by lockfile) | 3000 |
   | `package.json` with only `build` (Vite, CRA) | build → nginx | 80 |
   | `requirements.txt` / `pyproject.toml` | Python 3.12 (Django / FastAPI / Flask / plain) | 8000 |
   | `go.mod` | Go multi-stage (root or `cmd/*`) | 8080 |
   | `Cargo.toml` | Rust multi-stage | 8080 |
   | `index.html` | nginx static | 80 |

The deploy log shows each docker init question and answer and the final
Dockerfile, so you can copy it into your repo. The deploy view labels it
`generated · docker init` or `generated · built-in`.

Leave **Container port** empty to use the Dockerfile's `EXPOSE` port.

Images are built with `docker build` (BuildKit), which docker init's
`RUN --mount=...` lines need. Without the CLI, Viman falls back to the API's
classic builder.

Check docker init on its own:
```powershell
$env:VIMAN_DOCKER_INIT_IT="1"; go test ./internal/runtime/dockerfile -run Real -v
```

## API

| Method | Path | Purpose |
|---|---|---|
| POST | `/api/v1/deploy` | start a deployment → `202` + deployment |
| GET | `/api/v1/deployments` | history, newest first (no logs) |
| GET | `/api/v1/deployments/{id}` | one deployment with logs (poll while running) |
| GET | `/api/v1/apps` | deployed apps with domain, status, URLs |
| POST | `/api/v1/apps/{name}/stop` | stop the container and remove its route |
| GET | `/api/v1/platform` | base domain + Docker/Caddy/GitHub health |

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| Fails at **Route** with "caddy admin API unreachable" | Caddy not running: `caddy run --resume`. The container is still running; redeploy afterwards. |
| `caddy rejected config … address already in use` | Something else holds :80 (IIS, another Caddy, Skype). Free it or set `proxy.listen: ":8080"` and point cloudflared at `http://localhost:8080`. |
| Live, but `https://x.arjit.space` shows Cloudflare error 1033 | cloudflared isn't running. |
| 404 from Cloudflare for the hostname | The wildcard DNS record is missing, or ingress `hostname` doesn't match. |
| Build fails with "no Containerfile or Dockerfile" | Add one to the repo root. |
| "container exited right after starting" | The app crashed or listens on a different port than **Container port**. Check `docker logs viman-<name>`. |
| Private repo: `git clone … Authentication failed` | The GitHub App must be installed on that repo, and `GITHUB_*` must be set in `backend/.env`. |

## State: SQLite database

Viman keeps apps, deployments and build logs in SQLite at `database.path`
(`backend/data/platform.db` by default, relative to where the backend runs).

- Created automatically on first start; schema migrations in
  `backend/internal/db/migrations/` run on every start (tracked in `schema_migrations`).
- WAL mode: you will also see `platform.db-wal` / `platform.db-shm` next to it. Back up all three, or stop Viman first.
- Inspect it: `sqlite3 backend/data/platform.db "select app,status,domain from deployments order by started_at desc limit 10"`.
- Reset everything: stop Viman and delete the three files.

## Pre-flight checks and feedback in the UI

`POST /api/v1/deploy` first pings Docker and Caddy (4s budget). If either is down it
returns **503** with a readable reason and records nothing; the Deploy popup shows it
under "Launch aborted".

Once accepted (202) the UI shows:

- the step rail, an elapsed timer and the build log (streamed incrementally through `GET /api/v1/deployments/{id}?after=<lastLogId>`);
- a floating tracker at the bottom-right on every page, even after the popup is closed;
- toasts when a deploy starts or fails, with a link to its logs;
- a **Liftoff** popup when it goes live, which opens `https://<subdomain>.arjit.space` in a new tab after 5s. If the browser blocks the automatic tab, click **Open now**.
