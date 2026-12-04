import { createContext } from "preact";
import { useContext, useEffect, useState } from "preact/hooks";
import { Astronaut } from "./Assistant";

// Login for the dashboard. Shows first-run setup, the login form, or the app.
// Any API answer of 401 (session expired, logged out elsewhere) brings the
// login form back.

const UNAUTHORIZED = "viman:unauthorized";
const AuthContext = createContext({ username: "", logout: () => {} });
export const useAuth = () => useContext(AuthContext);

// Watch every API call for 401s, once.
if (typeof window !== "undefined" && !window.__vimanFetchWatch) {
  window.__vimanFetchWatch = true;
  const original = window.fetch.bind(window);
  window.fetch = async (input, init) => {
    const res = await original(input, init);
    const url = typeof input === "string" ? input : input?.url || "";
    if (res.status === 401 && url.includes("/api/v1/") && !url.includes("/api/v1/auth/")) {
      window.dispatchEvent(new CustomEvent(UNAUTHORIZED));
    }
    return res;
  };
}

// Cached API responses (useApi) must not outlive the session.
function clearApiCache() {
  Object.keys(localStorage)
    .filter((k) => k.startsWith("/api/"))
    .forEach((k) => localStorage.removeItem(k));
}

async function postJSON(path, body) {
  const res = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

function AuthScreen({ mode, setupAllowed, onDone }) {
  const setup = mode === "setup";
  const [username, setUsername] = useState(setup ? "admin" : "");
  const [password, setPassword] = useState("");
  const [confirm, setConfirm] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  const submit = async (e) => {
    e.preventDefault();
    setError("");
    if (setup && password !== confirm) {
      setError("The passwords do not match.");
      return;
    }
    setBusy(true);
    try {
      const data = await postJSON(setup ? "/api/v1/auth/setup" : "/api/v1/auth/login", { username, password });
      clearApiCache();
      onDone(data.username);
    } catch (err) {
      setError(err.message);
      setPassword("");
      setConfirm("");
    } finally {
      setBusy(false);
    }
  };

  const field =
    "w-full rounded-md border border-line bg-bg px-3 py-2.5 text-[13px] text-ink outline-none focus:border-accent";

  return (
    <main className="grid min-h-screen place-items-center bg-bg px-4">
      <div className="rise panel w-full max-w-[380px] p-7">
        <div className="mb-5 flex items-center gap-3">
          <span className="astro astro-float">
            <Astronaut pose="base" />
          </span>
          <div>
            <p className="eyebrow">// VIMAN</p>
            <h1 className="font-display text-[22px] text-ink">{setup ? "Create your account" : "Welcome back"}</h1>
          </div>
        </div>

        {setup && !setupAllowed ? (
          <p className="text-[13px] text-muted">
            No account exists yet. For safety, the first account can only be created on the machine running Viman: open{" "}
            <code className="text-ink">http://localhost:5173</code> there.
          </p>
        ) : (
          <form className="space-y-3" onSubmit={submit}>
            {setup && (
              <p className="text-[12px] text-muted">
                This is the only account. It protects the dashboard and API. Use at least 10 characters.
              </p>
            )}
            <label className="block space-y-1 text-[12px] text-muted">
              Username
              <input className={field} value={username} autoComplete="username" autoFocus={!setup}
                onInput={(e) => setUsername(e.currentTarget.value)} />
            </label>
            <label className="block space-y-1 text-[12px] text-muted">
              Password
              <input className={field} type="password" value={password} autoFocus={setup}
                autoComplete={setup ? "new-password" : "current-password"}
                onInput={(e) => setPassword(e.currentTarget.value)} />
            </label>
            {setup && (
              <label className="block space-y-1 text-[12px] text-muted">
                Repeat password
                <input className={field} type="password" value={confirm} autoComplete="new-password"
                  onInput={(e) => setConfirm(e.currentTarget.value)} />
              </label>
            )}
            {error && <p className="rounded-md border border-err/40 bg-err/10 px-3 py-2 text-[12px] text-err">{error}</p>}
            <button className="btn-primary w-full py-2.5" disabled={busy || !username.trim() || !password}>
              {busy ? "…" : setup ? "Create account" : "Log in"}
            </button>
            {!setup && (
              <p className="pt-1 text-[11px] text-faint">
                Forgot it? On the Viman machine run <code>go run ./cmd/server -reset-login</code>, then create a new account.
              </p>
            )}
          </form>
        )}
      </div>
    </main>
  );
}

export function AuthGate({ children }) {
  const [status, setStatus] = useState(null); // from /auth/status
  const [error, setError] = useState("");

  const check = () =>
    fetch("/api/v1/auth/status")
      .then((r) => (r.ok ? r.json() : Promise.reject(new Error(`HTTP ${r.status}`))))
      .then((s) => {
        setStatus(s);
        setError("");
      })
      .catch(() => setError("Cannot reach the Viman backend. Is it running (go run ./cmd/server)?"));

  useEffect(() => {
    check();
    const onUnauthorized = () => setStatus((s) => (s ? { ...s, authenticated: false } : s));
    window.addEventListener(UNAUTHORIZED, onUnauthorized);
    return () => window.removeEventListener(UNAUTHORIZED, onUnauthorized);
  }, []);

  const logout = async () => {
    await fetch("/api/v1/auth/logout", { method: "POST" }).catch(() => {});
    clearApiCache();
    setStatus((s) => ({ ...s, authenticated: false, username: "" }));
  };

  if (error && !status) {
    return (
      <main className="grid min-h-screen place-items-center bg-bg px-4">
        <div className="panel max-w-[420px] space-y-3 p-6 text-[13px] text-muted">
          <p className="text-ink">{error}</p>
          <button className="btn-ghost px-3 py-1.5" onClick={check}>
            Try again
          </button>
        </div>
      </main>
    );
  }
  if (!status) return <main className="min-h-screen bg-bg" />;

  if (status.enabled && !status.authenticated) {
    return (
      <AuthScreen
        key={status.setupNeeded ? "setup" : "login"}
        mode={status.setupNeeded ? "setup" : "login"}
        setupAllowed={status.setupAllowed}
        onDone={(username) => setStatus({ ...status, setupNeeded: false, authenticated: true, username })}
      />
    );
  }
  return <AuthContext.Provider value={{ username: status.username || "", logout }}>{children}</AuthContext.Provider>;
}
