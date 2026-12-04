# Use Viman from an AI assistant (MCP)

`viman-mcp` is a small [Model Context Protocol](https://modelcontextprotocol.io) server. Connect it
to any MCP-capable AI client and ask things like *"deploy me/shop"*, *"why did the last deploy
fail?"* or *"roll shop back"*.

**Bring your own AI key.** Viman never calls an AI model and stores no API key. Your AI client
(Claude Desktop, Claude Code, Cursor, …) runs the model with *your* key or subscription and
launches `viman-mcp` on your machine; `viman-mcp` only talks to the Viman backend.

## 1. Build it

```powershell
cd backend
go build -o viman-mcp.exe ./cmd/viman-mcp
```

It talks to `http://127.0.0.1:3000` by default; set `VIMAN_URL` if the backend runs elsewhere.

It needs an **API token**: in the dashboard go to **Settings → API tokens → Create token** and copy
the `vmn_…` value into `VIMAN_TOKEN` below.

## 2. Connect your AI client

Use the full path to `viman-mcp.exe`.

**Claude Code**
```powershell
claude mcp add viman --env VIMAN_URL=http://127.0.0.1:3000 --env VIMAN_TOKEN=vmn_... -- C:\path\to\backend\viman-mcp.exe
```

**Claude Desktop**: Settings → Developer → Edit Config, then add:
```json
{
  "mcpServers": {
    "viman": {
      "command": "C:\\path\\to\\backend\\viman-mcp.exe",
      "env": { "VIMAN_URL": "http://127.0.0.1:3000", "VIMAN_TOKEN": "vmn_..." }
    }
  }
}
```

**Cursor and others**: same `command` + `env` in the client's MCP config (`.cursor/mcp.json` for Cursor).

Restart the client, then ask: *"check viman status"*.

## Or: the chat in the dashboard (Astro)

The pixel astronaut in the bottom-right corner of the dashboard is a chat that uses the **same
9 tools**, with **any AI provider and your own key**. Click it, then pick:

| Provider | Base URL (filled in for you) | Key |
|---|---|---|
| Anthropic (Claude) | official SDK | `sk-ant-…` |
| OpenAI | `https://api.openai.com/v1` | `sk-…` |
| Google Gemini | `https://generativelanguage.googleapis.com/v1beta/openai` | `AIza…` |
| Groq | `https://api.groq.com/openai/v1` | `gsk_…` |
| OpenRouter (hundreds of models) | `https://openrouter.ai/api/v1` | `sk-or-…` |
| Mistral | `https://api.mistral.ai/v1` | yes |
| Ollama (local, free) | `http://localhost:11434/v1` | none |
| Anything else OpenAI-compatible (LM Studio, vLLM, DeepSeek, Together, …) | your URL | if needed |

**Load models** asks the provider which models your key can use. Pick one that supports
**tool calling**; models without it can chat but cannot run Viman tools.

- The key stays in your browser (localStorage) and is sent to your local Viman backend with each
  message; the backend uses it for that call only and never stores or logs it. Settings → Forget
  removes it.
- It asks before deploying, rolling back or stopping unless you clearly asked for that.
- Errors are explained: wrong key, no credit, rate limit, wrong base URL, local server not running.

API: `POST /api/v1/assistant/chat` with `{provider, baseUrl, apiKey, model, messages:[{role,text}]}`
streams NDJSON events (`tool`, `text`, `error`, `done`); `POST /api/v1/assistant/models` with the
same connection fields lists models.

## Tools

| Tool | What it does |
|---|---|
| `viman_status` | Checks backend, Docker, Caddy, GitHub App, webhooks; says how to fix what is down |
| `viman_list_apps` | Apps with status, URL, branch, live commit |
| `viman_list_repositories` | Repos Viman can deploy |
| `viman_deploy` | Deploy a repo (optionally an exact `commit`) with a zero-downtime swap |
| `viman_deployment_status` | Step-by-step ✓/✗ of a deployment, the error, last log lines; can wait for it to finish |
| `viman_list_deployments` | An app's history, marking what can be rolled back to |
| `viman_app_logs` | The running container's output |
| `viman_rollback` | Go back to an earlier version (default: the previous one), no rebuild |
| `viman_stop_app` | Take an app offline (images and history kept) |

Every answer has the same shape, so the assistant can always tell you what happened:

```
RESULT: FAILED

Deployment 20261204-… of shop (main@abc1234, trigger manual): FAILED

✓ clone
✓ build
✗ start + health check
· switch traffic
· live

Error: the new container stopped during the health check … Cannot find module 'express'
⚠ The site was not touched: it is still serving the previous version.

HOW TO CHECK:
- The new container crashed or never answered its health check. …
```

There is deliberately no "delete app" or "edit secrets" tool: do those in the dashboard.

## Troubleshooting

| Symptom | Fix |
|---|---|
| Client shows the server as failed / no tools | Check the path to `viman-mcp.exe`; run it by hand: it should print `using Viman API at …` and wait |
| Tools answer `invalid API token` or `login required` | Set `VIMAN_TOKEN` to a token from Settings → API tokens (it may have been revoked) |
| Every tool says "backend is not reachable" | Start the backend (`go run ./cmd/server`) or fix `VIMAN_URL` |
| `viman_status` shows ✗ lines | Follow its HOW TO CHECK lines (start Docker / Caddy, set `GITHUB_*`) |

Test it without an AI client:
```powershell
'{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"viman_status","arguments":{}}}' | .\viman-mcp.exe
```
