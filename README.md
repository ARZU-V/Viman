# Viman

**A self-hosted deployment platform: push code to GitHub and it goes live on your own machine at `https://<app>.your-domain`, with zero downtime, instant rollbacks, PR previews and an AI assistant.**

Think of a small, personal Vercel/Heroku that runs on hardware you already own, even a Windows laptop on home Wi-Fi, with no open ports, no static IP and no monthly bill.

## Demo

[![Viman demo: a zero-downtime deploy, with live request counter](docs/demo/viman-teaser.gif)](docs/demo/viman-demo.mp4)

▶ **[Watch the full demo (1:37, with sound)](docs/demo/viman-demo.mp4)**: dashboard, build any commit, blue-green deploy, broken-release protection, rollback, push-to-deploy and PR previews, architecture, the Astro assistant, MCP, security and measured numbers.

![Viman dashboard](docs/images/overview.png)

---

## Contents

- [Demo](#demo)
- [What it gives you](#what-it-gives-you)
- [Architecture](#architecture)
- [How a zero-downtime deploy works](#how-a-zero-downtime-deploy-works)
- [Performance (measured)](#performance-measured)
- [How it compares](#how-it-compares)
- [Screenshots](#screenshots)
- [Tech stack](#tech-stack)
- [Project layout](#project-layout)
- [Quick start](#quick-start)
- [Security](#security)
- [Limitations and roadmap](#limitations-and-roadmap)
- [Documentation](#documentation)

---

## What it gives you

| | Feature | What it means |
|---|---|---|
| 🚀 | **Deploy any GitHub repo** | Pick a repo (public or private, through a GitHub App), branch or exact commit. Viman clones it, builds the Dockerfile and runs it. |
| 🌐 | **Public HTTPS URL per app** | `https://myapp.arjit.space` through Cloudflare Tunnel and Caddy. Works behind home NAT and CGNAT; nothing is exposed except the tunnel. |
| ♻️ | **Zero-downtime updates** | The new version starts *next to* the old one and must pass a health check before traffic moves. A broken release never gets traffic. |
| ⏪ | **One-click rollback** | The last 5 images per app are kept; going back is a container swap, with no rebuild. |
| 🔁 | **Push-to-deploy** | A push to the app's branch redeploys automatically (signed GitHub webhooks). Pushes that arrive during a deploy are queued. |
| 🔍 | **PR preview sites** | Each pull request gets `app-pr-<n>.your-domain`, linked in a PR comment, updated on new commits and deleted when the PR closes. Fork PRs are skipped. |
| 🔐 | **Env vars and secrets** | Per app, build-time or runtime, secrets are write-only from the API; paste a whole `.env`. |
| 📈 | **Live progress and logs** | Step-by-step deploy progress with plain-language failure reasons, runtime logs and deploy history. |
| 🧑‍🚀 | **Astro, the AI assistant** | A pixel astronaut chat in the dashboard that deploys, debugs and rolls back for you, with **any** provider (Claude, OpenAI, Gemini, Groq, OpenRouter, local Ollama) and **your own key**. |
| 🤖 | **MCP server** | Lets Claude Desktop, Claude Code or Cursor operate Viman through 9 tools. |
| 🔑 | **Login and API tokens** | Owner account, hashed sessions, revocable API tokens for programs. |
| 📊 | **Built-in benchmark** | `viman-bench` measures real downtime during deploys, on Viman or on any other platform. |

---

## Architecture

![Architecture](docs/images/architecture.svg)

**Request path (a visitor):** `browser → Cloudflare edge (TLS) → tunnel → cloudflared → Caddy :80 → the app's container on 127.0.0.1:<port>`.
Cloudflare holds a wildcard DNS record and certificate for `*.your-domain`, so a new app needs **no DNS or certificate changes**: Viman only tells Caddy "this hostname goes to that port".

**Control path (a deploy):** the dashboard calls the REST API → the deploy engine fetches the commit with a short-lived GitHub App token → builds the image through the Docker Engine API → starts the new container → health-checks it → updates Caddy's routes through its admin API → removes the old container.

| Component | Role |
|---|---|
| **Viman backend** (Go) | One binary: REST API, deploy engine, builder, auth, webhook receiver, AI assistant, SQLite state. |
| **Docker Engine** | Builds images and runs each app as a container bound to `127.0.0.1` only. |
| **Caddy** | The single entry point; Viman edits its routes live (`host → port`), with no restarts. |
| **cloudflared** | Outbound-only tunnel from the machine to Cloudflare; no port forwarding. |
| **GitHub App** | Repo access (clone tokens, commits, branches) and webhooks (push, pull_request). |
| **Dashboard** | Preact single-page app; talks only to the REST API. |
| **viman-mcp** | MCP server over stdio for AI clients; calls the REST API with an API token. |
| **viman-bench** | Load tester that measures what visitors see during deploys. |

---

## How a zero-downtime deploy works

![Zero-downtime deploy](docs/images/deploy-flow.svg)

1. **Build:** fetch exactly the requested commit, `docker build`, and tag the image `app:<deployment-id>` (kept for rollback).
2. **Start next to the old one:** v2 gets its own container and port; v1 keeps serving every request.
3. **Health check:** poll the app until it answers with a status below 500. If it crashes or times out, v2 is removed and **nothing changes for visitors**. The deploy shows the app's last output so you can see why.
4. **Switch:** one Caddy config reload (~9 ms) points the hostname at v2.
5. **Drain and clean up:** v1 gets 5 s to finish in-flight requests, then it is removed. Its image stays for instant rollback.

Rollbacks use the same flow without step 1, which is why they take under 5 seconds.

---

## Performance (measured)

Measured with `viman-bench` on a Windows 11 laptop (Docker Desktop, Caddy 2). The bench requests the app **every 50 ms** while it is redeployed; the test app deliberately takes **4 s to boot**, so any gap in serving would show up as failed requests.

| Scenario | Requests | Failed | Longest outage | p50 | p99 | Time to new version |
|---|---:|---:|---:|---:|---:|---:|
| Redeploy v1 → v2 | 251 | **0** | **0 ms** | 2 ms | 10 ms | 7.3 s |
| Rollback v2 → v1 (no rebuild) | 201 | **0** | **0 ms** | 3 ms | 16 ms | 4.8 s |
| Broken release (crashes on start) | 251 | **0** | **0 ms** | 3 ms | 11 ms | never served ✔ |

**703 of 703 requests served across all three scenarios.** Switching traffic takes about 9 ms. A cold first deploy took 7.4 s (2.9 s build with cached base image + 4.5 s boot and health check).

**Footprint**

| | |
|---|---|
| Memory while running | backend ~80 MB · Caddy ~35 MB · cloudflared ~40 MB, so **~155 MB total** |
| Extra containers the platform needs | **0** (only your apps run in Docker) |
| Server binary | 22 MB, single file |
| Dashboard bundle | 68 KB JS + 9 KB CSS (gzipped) |

**Codebase**

| | |
|---|---|
| Backend | ~7,900 lines of Go (+2,100 lines of tests) in 23 packages, 26 API routes |
| Frontend | ~4,500 lines (Preact) in 32 files |
| Tests | 59 test functions, all passing under the race detector (`go test -race ./...`) |

Reproduce these numbers, or run the same probe against another platform, with [docs/BENCHMARKS.md](docs/BENCHMARKS.md).

---

## How it compares

Feature-level comparison with other self-hosted platforms, based on their public documentation as of December 2026 (corrections welcome). Only Viman's performance was measured here; use `viman-bench probe` to measure the others the same way.

| | **Viman** | Coolify | Dokploy | CapRover | Dokku |
|---|---|---|---|---|---|
| Platform itself | 1 Go binary | several containers | several containers | Docker Swarm | shell + Docker |
| Runs on a Windows laptop | ✅ | ❌ | ❌ | ❌ | ❌ |
| Behind home NAT, no static IP | ✅ built in | manual | manual | manual | manual |
| Zero-downtime with health check | ✅ verified 0 failures | ✅ | ✅ | ✅ | ✅ |
| Rollback without rebuild | ✅ | ✅ | ✅ | ✅ | ✅ |
| PR previews | ✅ | ✅ | ✅ | ❌ | plugin |
| MCP server for AI clients | ✅ 9 tools | ✅ built in | ✅ official `@dokploy/mcp` | community only | community only |
| AI chat inside the dashboard that deploys, debugs and rolls back | ✅ any provider, your key | ❌ | ❌ | ❌ | ❌ |
| One-click databases and services | ❌ | ✅ | ✅ | ✅ | plugins |
| Docker Compose, multi-server | ❌ | ✅ | ✅ | ✅ | ❌ |
| Backups, teams | ❌ | ✅ | ✅ | ✅ | partial |

**Where Viman wins:** a much smaller footprint, it runs anywhere (including Windows behind home internet), every deploy is health-checked and the swap is measured, and it has an AI assistant built into the dashboard (MCP servers are common now: Coolify and Dokploy have official ones too).
**Where the others win:** they are mature, multi-user products with database templates, Compose stacks and multi-server setups.

---

## Screenshots

**Build any commit:** pick a repo, branch and commit; the live version stays up until the new one is healthy.
![Build page](docs/images/build.png)

**Deployments:** every deploy with status, commit, duration and time.
![Deployments](docs/images/deployments.png)

**Astro:** the assistant, with your choice of AI provider and your own key.
![Assistant](docs/images/assistant.png)

**Login:** the owner account is created on first run, from the host machine only.

<img src="docs/images/login.png" alt="Login" width="640">

---

## Tech stack

| Layer | Technology |
|---|---|
| Backend | Go 1.26, chi router, SQLite (`modernc.org/sqlite`, pure Go, embedded migrations) |
| Containers | Docker Engine API (moby client), per-deploy image tags |
| Routing | Caddy 2 admin API (live config, graceful reload) |
| Ingress | Cloudflare Tunnel (`cloudflared`), wildcard DNS and TLS |
| Source | GitHub App (JWT → installation tokens), HMAC-SHA256 webhooks |
| Auth | bcrypt, HttpOnly session cookies, SHA-256-hashed sessions and API tokens |
| AI | Anthropic Go SDK + any OpenAI-compatible API; Model Context Protocol over stdio |
| Frontend | Preact, Vite, Tailwind CSS 4, React Router; SVG pixel art |

---

## Project layout

```
backend/
  cmd/
    server/         the Viman backend (API, deploys, webhooks)
    viman-mcp/      MCP server for AI clients
    viman-bench/    deploy load tester
  internal/
    api/            HTTP handlers, router, auth middleware
    auth/           owner account, sessions, API tokens, login throttling
    deploy/         deploy engine: blue-green swap, rollback, queue, previews, env
    runtime/        Docker build/run/inspect, git source sync
    proxy/caddy/    Caddy admin API client
    github/         GitHub App auth, repos, commits, PR comments
    webhook/        signed webhook receiver (push, pull_request)
    assistant/      provider-neutral LLM tool loop (Anthropic + OpenAI-compatible)
    mcp/            MCP protocol + the 9 Viman tools
    bench/          probing and statistics for viman-bench
    db/             SQLite + migrations
frontend/
  src/pages/        Overview, Projects, Build, Deployments, Infrastructure, Settings
  src/components/   Assistant (Astro), AuthGate, deploy tracker, env editor, …
docs/               setup guides, benchmarks, MCP, images, demo video
```

---

## Quick start

**You need:** Docker, Caddy 2, Go 1.26+, Node 20+, a domain on Cloudflare, and a GitHub App.

```powershell
# 1. Caddy (Viman manages its routes through the admin API)
caddy run --resume

# 2. Cloudflare Tunnel: wildcard *.your-domain → http://localhost:80
cloudflared tunnel run viman

# 3. Backend (reads backend/.env for GITHUB_* and GITHUB_WEBHOOK_SECRET)
cd backend
go run ./cmd/server

# 4. Dashboard
cd frontend
npm install
npm run dev        # http://localhost:5173
```

Open the dashboard **on the same machine**, create your account, pick a repo and click **Deploy**.

**Hosting your own copy?** [docs/SELF_HOSTING.md](docs/SELF_HOSTING.md) walks through everything from a fork: your domain on Cloudflare, the tunnel, Caddy, creating your own GitHub App, configuration, keeping it running, and how to change the code.

---

## Security

- **One owner account,** created on first run from the host machine only. Remote setup attempts are refused, even with forged `X-Forwarded-For` / `X-Real-IP` headers.
- **Passwords** are stored as bcrypt; **session ids and API tokens** only as SHA-256 hashes, so a copy of the database cannot log anyone in.
- **Sessions** are HttpOnly, SameSite=Lax cookies. Cookie-authenticated writes must be same-origin (`Sec-Fetch-Site`), which also blocks your own deployed apps and PR previews (sibling subdomains) from making requests with your session.
- **Login throttling:** 5 failures from one address means a 15-minute lockout; unknown usernames take as long to reject as wrong passwords.
- **Webhooks** are verified with HMAC-SHA256 and served on a separate listener that only answers `POST /github`.
- **Containers** listen on `127.0.0.1` only; Caddy is the single way in.
- **AI keys** are never stored or logged on the server; they stay in the user's browser and are used per request.

---

## Limitations and roadmap

Viman is deliberately small. Not yet supported:

- [ ] One-click databases (Postgres, Redis) with volumes and backups
- [ ] Docker Compose apps, and buildpacks for repos without a Dockerfile
- [ ] Multiple servers
- [ ] Multiple users and roles
- [ ] Resource limits per app, and metrics history

---

## Documentation

| Doc | What's inside |
|---|---|
| [docs/SELF_HOSTING.md](docs/SELF_HOSTING.md) | Host your own copy from a fork, step by step, and how to make changes |
| [docs/DEPLOYING.md](docs/DEPLOYING.md) | Setup, how routing works, env vars, webhooks, login, API reference, troubleshooting |
| [docs/BENCHMARKS.md](docs/BENCHMARKS.md) | Benchmark method, full results, how to compare with Coolify and others |
| [docs/MCP.md](docs/MCP.md) | Connecting AI clients over MCP, the Astro assistant, providers and tools |
