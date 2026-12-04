# Host your own Viman

This guide takes you from a fork of this repo to your own deploy platform at
`https://<app>.<your-domain>`, running on your own machine. It then shows how to change the code.

Plan on about an hour the first time. Most of it is one-time setup on Cloudflare and GitHub.

- [What you need](#what-you-need)
- [1. Fork and clone](#1-fork-and-clone)
- [2. Put your domain on Cloudflare](#2-put-your-domain-on-cloudflare)
- [3. Cloudflare Tunnel](#3-cloudflare-tunnel)
- [4. Caddy](#4-caddy)
- [5. Create your GitHub App](#5-create-your-github-app)
- [6. Configure Viman](#6-configure-viman)
- [7. Start it and log in](#7-start-it-and-log-in)
- [8. Deploy your first app](#8-deploy-your-first-app)
- [9. Optional extras](#9-optional-extras)
- [10. Keep it running](#10-keep-it-running)
- [Making changes](#making-changes)
- [Troubleshooting](#troubleshooting)

---

## What you need

| | Why |
|---|---|
| A machine that stays on: Windows 10/11, Linux or macOS | Your apps run here |
| [Docker](https://docs.docker.com/get-docker/) (Docker Desktop on Windows and macOS) | Builds and runs each app |
| [Caddy 2](https://caddyserver.com/docs/install) | Routes `app.your-domain` to the right container |
| [cloudflared](https://developers.cloudflare.com/cloudflare-one/connections/connect-networks/downloads/) | Brings traffic in without opening ports |
| [Go 1.26+](https://go.dev/dl/) and [Node 20+](https://nodejs.org/) | Run the backend and the dashboard |
| A domain you control, added to a free Cloudflare account | Public URLs and HTTPS |
| A GitHub account | Viman reads your repos through a GitHub App you create |

On Windows: `winget install Docker.DockerDesktop CaddyServer.Caddy Cloudflare.cloudflared GoLang.Go OpenJS.NodeJS.LTS`

Throughout this guide, replace **`example.com`** with your domain.

---

## 1. Fork and clone

Fork the repo on GitHub, then:

```bash
git clone https://github.com/<you>/Viman.git
cd Viman
```

## 2. Put your domain on Cloudflare

In the [Cloudflare dashboard](https://dash.cloudflare.com/), choose **Add a domain**, then change
the nameservers at your registrar to the two Cloudflare gives you. Wait until the domain shows as
**Active**.

Cloudflare's free certificate covers `example.com` and `*.example.com`. That is why app names are a
single label (`myapp.example.com`, not `my.app.example.com`).

## 3. Cloudflare Tunnel

The tunnel is an outbound connection from your machine to Cloudflare. Visitors reach your apps
through it, so you need no port forwarding and no static IP.

```bash
cloudflared tunnel login                        # pick example.com in the browser
cloudflared tunnel create viman                 # prints a tunnel UUID
cloudflared tunnel route dns viman "*.example.com"
```

If `route dns` refuses the wildcard, add the record by hand: **DNS → Add record → CNAME**, name
`*`, target `<UUID>.cfargotunnel.com`, **Proxied**.

Create the tunnel config:

- Windows: `C:\Users\<you>\.cloudflared\config.yml`
- Linux and macOS: `~/.cloudflared/config.yml`

```yaml
tunnel: <UUID>
credentials-file: /path/to/.cloudflared/<UUID>.json   # printed by `tunnel create`

ingress:
  - hostname: "*.example.com"
    service: http://localhost:80
  - service: http_status:404
```

Start it with `cloudflared tunnel run viman`.

## 4. Caddy

```bash
caddy run --resume
```

Caddy starts with only its admin API on `localhost:2019`. Viman adds a route for each app through
that API. Don't give Caddy a Caddyfile that also uses port 80, or the two will conflict.

Check that it's up: `curl http://localhost:2019/config/` prints `null` or JSON.

## 5. Create your GitHub App

Viman uses a GitHub App, not a personal token. It gets short-lived tokens for just the repos you
choose.

1. Go to GitHub → **Settings → Developer settings → GitHub Apps → New GitHub App**.
2. Fill in:
   - **Name:** anything unique, e.g. `viman-<you>`.
   - **Homepage URL:** your fork's URL.
   - **Webhook:** tick **Active**.
     - URL: `https://hooks.example.com/github`
     - Secret: a random string, made as shown below.
   - **Repository permissions:**
     - *Contents*: Read-only
     - *Metadata*: Read-only
     - *Pull requests*: Read and write (lets Viman comment the preview URL)
   - **Subscribe to events:** *Push*, *Pull request*.
   - **Where can this app be installed:** Only on this account.
3. Click **Create GitHub App**. On the app's page, note the **App ID** and **Client ID**.
4. Scroll to **Private keys → Generate a private key**. A `.pem` file downloads. Move it into
   `backend/`; `*.pem` files are git-ignored.
5. Click **Install App** in the left menu, install it on your account, and pick the repos Viman
   may deploy. The page you land on has a URL like
   `github.com/settings/installations/12345678`. That number is the **Installation ID**.

Make the webhook secret:

```bash
# Linux / macOS
openssl rand -hex 32
```

```powershell
# Windows PowerShell
-join ((1..32) | % { '{0:x2}' -f (Get-Random -Max 256) })
```

## 6. Configure Viman

**`backend/.env`** holds secrets and is git-ignored. Never commit it.

```dotenv
GITHUB_APP_ID=123456
GITHUB_CLIENT_ID=Iv1.abc123...
GITHUB_INSTALLATION_ID=12345678
GITHUB_PRIVATE_KEY=./your-app.private-key.pem
GITHUB_WEBHOOK_SECRET=<the secret from step 5>
```

**`backend/configs/config.yaml`** holds the rest. Set your domain:

```yaml
domain:
  base: example.com        # apps get https://<name>.example.com
```

You can leave the other settings as they are:

| Setting | Default | What it does |
|---|---|---|
| `server.port` | `3000` | API for the dashboard (bound to 127.0.0.1) |
| `proxy.enabled` | `true` | Set `false` to run without Caddy (apps get only a local port) |
| `proxy.caddy_admin` | `http://localhost:2019` | Caddy admin API |
| `webhooks.listen` | `127.0.0.1:3001` | GitHub webhook receiver |
| `webhooks.subdomain` | `hooks` | Webhooks arrive at `hooks.<base>` |

Any setting can also be overridden with an environment variable: `ENV_` plus the key in upper
case, with `_` in place of `.`. For example, `ENV_SERVER_PORT=3100`.

## 7. Start it and log in

Run each of these in its own terminal:

```bash
caddy run --resume                    # if not already running
cloudflared tunnel run viman          # if not already running

cd backend && go run ./cmd/server     # API on 127.0.0.1:3000

cd frontend && npm install && npm run dev   # dashboard on http://localhost:5173
```

Open **http://localhost:5173 on the same machine** and create your account. Setup is only
allowed from the host itself, so nobody on the internet can claim your instance first.

Forgot the password? Stop the backend, run `go run ./cmd/server -reset-login`, and set it up again.

## 8. Deploy your first app

The repo needs a **Dockerfile** at its root. Any language works.

1. Open **Build** in the dashboard.
2. Pick the repo, a branch and a commit.
3. Set the **container port**: the port your app listens on inside the container.
4. Set the **health check path**, e.g. `/` or `/health`.
5. Add env vars if the app needs them.
6. Click **Launch**.

When the health check passes, the app is live at `https://<name>.example.com`.

A quick test repo if you don't have one:

```dockerfile
FROM nginx:alpine
RUN echo "hello from viman" > /usr/share/nginx/html/index.html
```

Use container port `80` and health check path `/`.

## 9. Optional extras

- **Deploy on push and PR previews:** already enabled once `GITHUB_WEBHOOK_SECRET` is set and the
  app's webhook points at `https://hooks.example.com/github`. In the app's **Advanced** tab on
  GitHub, the first `ping` delivery should show `202`.
- **Astro, the AI assistant:** click the astronaut in the corner of the dashboard. Pick a provider
  (Claude, OpenAI, Gemini, Groq, OpenRouter, Mistral, Ollama or any OpenAI-compatible URL) and
  paste your own key. The key stays in your browser.
- **MCP for Claude Code, Claude Desktop or Cursor:** create an API token under **Settings → API
  tokens**, then follow [MCP.md](MCP.md).
- **Benchmark your setup:** see [BENCHMARKS.md](BENCHMARKS.md).

## 10. Keep it running

- **cloudflared:** `cloudflared service install` runs the tunnel as a system service.
- **Caddy:** on Linux, use the packaged `caddy` systemd service (`caddy run --resume` keeps the
  routes Viman added). On Windows, run it at login with Task Scheduler.
- **Backend:** build once with `cd backend && go build -o viman ./cmd/server`. Then run the binary
  from `backend/` (it reads `.env` and `configs/` from the working directory) with systemd, Task
  Scheduler or `pm2`.
- **Dashboard:** `npm run dev` is fine for a single owner. It's only reachable on your machine,
  which is what you want.

On startup Viman re-checks every app's container and re-adds its Caddy route, so a reboot brings
everything back.

---

## Making changes

### Layout

```
backend/                 Go
  cmd/server/            entry point: wires config, DB, Docker, Caddy, GitHub, auth, API
  cmd/viman-mcp/         MCP server (talks to the API with an API token)
  cmd/viman-bench/       deploy load tester
  internal/api/          HTTP handlers + router (router.go lists every route)
  internal/deploy/       deploy engine: blue-green swap, rollback, queue, previews, env vars
  internal/runtime/      Docker build/run and git source sync
  internal/proxy/caddy/  Caddy admin API client
  internal/github/       GitHub App auth, repos, commits, PR comments
  internal/webhook/      signed webhook receiver
  internal/auth/         owner account, sessions, API tokens
  internal/assistant/    AI assistant loop (Anthropic + OpenAI-compatible)
  internal/mcp/          MCP protocol + tool definitions
  internal/db/migrations SQL migrations, applied automatically in order
frontend/src/            Preact + Tailwind
  pages/                 one file per tab (Overview, Build, Deployments, …)
  components/            Assistant (Astro), AuthGate, deploy progress, env editor, …
  lib/api.js             every call to the backend
  theme/themes.js        color themes (the default is "Ember")
```

### Dev loop

```bash
cd backend
go run ./cmd/server          # restart after Go changes
go test -race ./...          # all tests; they use fakes, so Docker isn't needed
go vet ./...

cd frontend
npm run dev                  # hot reload
npm run build                # check that it compiles
```

To try changes without touching your live setup, run a second backend on a copy of the database
with Caddy routing off:

```bash
ENV_SERVER_PORT=3100 ENV_DATABASE_PATH=/tmp/viman-test.db ENV_PROXY_ENABLED=false \
ENV_WEBHOOKS_LISTEN=127.0.0.1:3101 go run ./cmd/server

VIMAN_API=http://127.0.0.1:3100 npx vite --port 5199   # dashboard for it
```

### Common changes

| You want to… | Change |
|---|---|
| Use another domain | `domain.base` in `backend/configs/config.yaml` |
| Change the look | `frontend/src/theme/themes.js`, `frontend/src/index.css` |
| Add an API endpoint | handler in `backend/internal/api/`, route in `router.go` (inside the `requireAuth` group unless it must be public) |
| Change how deploys work | `backend/internal/deploy/service.go` (the swap, drain time and image retention are there) |
| Store something new | add `backend/internal/db/migrations/000N_name.sql`; it runs on the next start |
| Add a tool for AI clients | `backend/internal/mcp/tools.go`. Astro picks it up too, because it shares the MCP tools |
| Add an AI provider preset | `PRESETS` in `frontend/src/components/Assistant.jsx` (any OpenAI-compatible API needs only a base URL) |

### Contributing back

Pull requests are welcome. Keep `go test -race ./...` passing and `npm run build` clean, and say in
the description what you changed and how you checked it.

---

## Troubleshooting

[DEPLOYING.md](DEPLOYING.md#troubleshooting) has a full table. The usual suspects:

| Symptom | Fix |
|---|---|
| Repo list is empty; the backend log says `GitHub integration disabled` | `backend/.env` is missing or incomplete, or the backend wasn't started from `backend/` |
| `https://app.example.com` shows a Cloudflare error | The tunnel isn't running, or the wildcard DNS record is missing |
| It shows a blank page or a 404 from Caddy | Caddy isn't running, or the app isn't live yet |
| Backend log says `Docker runtime disabled` | Start Docker (Docker Desktop on Windows and macOS) and restart the backend |
| Deploy fails at the health check | Wrong container port, or the app crashes. The deploy page shows the app's last output |
| Login screen says the first account can only be created on the machine running Viman | Open `http://localhost:5173` on that machine |
| Webhook deliveries show `401` | `GITHUB_WEBHOOK_SECRET` doesn't match the secret in the GitHub App |
| Push doesn't deploy | Accept the app's new permissions on the installation page; check **Recent deliveries** |
