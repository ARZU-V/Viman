import { THEMES } from "../theme/themes";
import { useTheme } from "../theme/ThemeContext";
import { usePlatform } from "../hooks/usePlatform";
import { Icon } from "../components/ui";
import { useAuth } from "../components/AuthGate";
import { useEffect, useState } from "preact/hooks";

export function Settings() {
  const { theme, setTheme } = useTheme();
  const { data: platform } = usePlatform();

  return (
    <main className="mx-auto max-w-[1000px] space-y-6 px-6 py-7">
      <div className="rise">
        <p className="eyebrow">// SETTINGS</p>
        <h1 className="mt-2 font-display text-[28px] font-semibold text-ink">Settings</h1>
      </div>

      <section className="rise panel p-6" style={{ "--i": 1 }}>
        <h2 className="font-display text-[16px] text-ink">Appearance</h2>
        <p className="mt-1 text-[12px] text-muted">Saved in this browser.</p>
        <div className="mt-5 flex flex-wrap gap-3">
          {THEMES.map((t) => (
            <button
              key={t.id}
              onClick={() => setTheme(t.id)}
              className={`flex items-center gap-2 border px-3 py-2 text-[12px] transition ${
                t.id === theme.id ? "border-accent text-ink" : "border-line text-muted hover:text-ink"
              }`}
            >
              <span className="h-3 w-3" style={{ background: t.accent }} />
              {t.name}
              {t.id === theme.id && <Icon.Check size={12} className="text-accent-text" />}
            </button>
          ))}
        </div>
      </section>

      <Account />
      <ApiTokens />

      <section className="rise panel p-6" style={{ "--i": 2 }}>
        <h2 className="font-display text-[16px] text-ink">Domains</h2>
        <p className="mt-1 text-[12px] text-muted">
          Set in <code className="text-ink">backend/configs/config.yaml</code> → <code className="text-ink">domain.base</code>.
        </p>
        <div className="mt-4 grid grid-cols-1 gap-3 text-[12px] md:grid-cols-2">
          <KV k="Base domain" v={platform?.baseDomain} />
          <KV k="App URL pattern" v={`https://<app>.${platform?.baseDomain || "…"}`} />
          <KV k="Caddy admin" v={platform?.proxy?.reachable ? "connected" : platform?.proxy?.error || "offline"} />
          <KV k="Docker" v={platform?.runtime?.reachable ? "connected" : platform?.runtime?.error || "offline"} />
        </div>
      </section>
    </main>
  );
}

function KV({ k, v }) {
  return (
    <div className="border border-line bg-panel-2 px-4 py-3">
      <p className="text-[10px] text-muted">{k}</p>
      <p className="mt-1 break-all text-ink">{v || "—"}</p>
    </div>
  );
}

const field = "w-full rounded-md border border-line bg-bg px-3 py-2 text-[13px] text-ink outline-none focus:border-accent";

async function send(method, path, body) {
  const res = await fetch(path, {
    method,
    headers: body ? { "Content-Type": "application/json" } : undefined,
    body: body ? JSON.stringify(body) : undefined,
  });
  if (res.status === 204) return null;
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

function Account() {
  const { username, logout } = useAuth();
  const [current, setCurrent] = useState("");
  const [next, setNext] = useState("");
  const [msg, setMsg] = useState(null); // {ok, text}

  const change = async (e) => {
    e.preventDefault();
    setMsg(null);
    try {
      await send("POST", "/api/v1/auth/password", { current, new: next });
      setCurrent("");
      setNext("");
      setMsg({ ok: true, text: "Password changed. Other devices were logged out." });
    } catch (err) {
      setMsg({ ok: false, text: err.message });
    }
  };

  return (
    <section className="rise panel p-6" style={{ "--i": 1 }}>
      <div className="flex items-start justify-between gap-4">
        <div>
          <h2 className="font-display text-[16px] text-ink">Account</h2>
          <p className="mt-1 text-[12px] text-muted">
            Logged in as <span className="text-ink">{username || "—"}</span>. Sessions last 30 days.
          </p>
        </div>
        <button className="btn-ghost px-3 py-1.5 text-[12px]" onClick={logout}>
          Log out
        </button>
      </div>
      <form className="mt-5 grid grid-cols-1 gap-3 md:grid-cols-[1fr_1fr_auto]" onSubmit={change}>
        <input className={field} type="password" placeholder="Current password" autoComplete="current-password"
          value={current} onInput={(e) => setCurrent(e.currentTarget.value)} />
        <input className={field} type="password" placeholder="New password (10+ characters)" autoComplete="new-password"
          value={next} onInput={(e) => setNext(e.currentTarget.value)} />
        <button className="btn-primary px-4 py-2 text-[12px]" disabled={!current || !next}>
          Change password
        </button>
      </form>
      {msg && <p className={`mt-3 text-[12px] ${msg.ok ? "text-ok" : "text-err"}`}>{msg.text}</p>}
    </section>
  );
}

function ago(unix) {
  if (!unix) return "never";
  const s = Math.max(0, Date.now() / 1000 - unix);
  if (s < 60) return "just now";
  if (s < 3600) return `${Math.floor(s / 60)} min ago`;
  if (s < 86400) return `${Math.floor(s / 3600)} h ago`;
  return `${Math.floor(s / 86400)} d ago`;
}

function ApiTokens() {
  const [tokens, setTokens] = useState([]);
  const [name, setName] = useState("");
  const [created, setCreated] = useState(null); // {name, value} shown once
  const [copied, setCopied] = useState(false);
  const [error, setError] = useState("");

  const load = () =>
    send("GET", "/api/v1/auth/tokens")
      .then((t) => setTokens(t || []))
      .catch((e) => setError(e.message));
  useEffect(() => {
    load();
  }, []);

  const create = async (e) => {
    e.preventDefault();
    setError("");
    try {
      const r = await send("POST", "/api/v1/auth/tokens", { name });
      setCreated({ name: r.token.name, value: r.value });
      setCopied(false);
      setName("");
      load();
    } catch (err) {
      setError(err.message);
    }
  };

  const revoke = async (t) => {
    if (!confirm(`Revoke "${t.name}"? Anything using it stops working.`)) return;
    try {
      await send("DELETE", `/api/v1/auth/tokens/${t.id}`);
      load();
    } catch (err) {
      setError(err.message);
    }
  };

  return (
    <section className="rise panel p-6" style={{ "--i": 1 }}>
      <h2 className="font-display text-[16px] text-ink">API tokens</h2>
      <p className="mt-1 text-[12px] text-muted">
        For programs that call Viman: <code className="text-ink">viman-mcp</code> and <code className="text-ink">viman-bench</code> read
        it from <code className="text-ink">VIMAN_TOKEN</code>. The dashboard chat needs none.
      </p>

      <form className="mt-4 flex gap-2" onSubmit={create}>
        <input className={field} placeholder='Name, e.g. "Claude Desktop on laptop"' value={name}
          onInput={(e) => setName(e.currentTarget.value)} />
        <button className="btn-primary shrink-0 px-4 text-[12px]" disabled={!name.trim()}>
          Create token
        </button>
      </form>

      {created && (
        <div className="mt-4 space-y-2 border border-accent/50 bg-panel-2 p-4 text-[12px]">
          <p className="text-ink">
            Token <b>{created.name}</b> created. Copy it now: it will not be shown again.
          </p>
          <div className="flex gap-2">
            <code className="flex-1 break-all rounded-md border border-line bg-bg px-3 py-2 text-ink">{created.value}</code>
            <button className="btn-ghost shrink-0 px-3" onClick={() => navigator.clipboard?.writeText(created.value).then(() => setCopied(true))}>
              {copied ? "Copied" : "Copy"}
            </button>
          </div>
          <button className="text-[11px] text-muted underline" onClick={() => setCreated(null)}>
            Done
          </button>
        </div>
      )}

      {error && <p className="mt-3 text-[12px] text-err">{error}</p>}

      <div className="mt-4 divide-y divide-line border border-line">
        {tokens.length === 0 && <p className="px-4 py-3 text-[12px] text-faint">No tokens yet.</p>}
        {tokens.map((t) => (
          <div key={t.id} className="flex items-center justify-between gap-3 px-4 py-3 text-[12px]">
            <div className="min-w-0">
              <p className="truncate text-ink">{t.name}</p>
              <p className="text-faint">
                <code>{t.prefix}…</code> · created {ago(t.createdAt)} · last used {ago(t.lastUsedAt)}
              </p>
            </div>
            <button className="btn-ghost shrink-0 px-3 py-1 text-[11px]" onClick={() => revoke(t)}>
              Revoke
            </button>
          </div>
        ))}
      </div>
    </section>
  );
}
