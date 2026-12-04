import { useState } from "preact/hooks";
import { Icon } from "./ui";

let nextId = 1;
export const envRow = (v = {}) => ({ id: nextId++, key: "", value: "", secret: false, build: false, keep: false, ...v });

// What the API expects for Request.env.
export const envPayload = (rows) =>
  rows.map(({ key, value, secret, build, keep }) => ({ key: key.trim(), value, secret, build, keep }));

// Loads an app's stored variables as editor rows. Stored secrets come back
// blank and are kept unless retyped.
export async function loadEnvRows(app) {
  const res = await fetch(`/api/v1/apps/${encodeURIComponent(app)}/env`);
  const body = await res.json().catch(() => null);
  if (!res.ok) throw new Error(body?.error || `HTTP ${res.status}`);
  return (body || []).map((v) => envRow({ ...v, keep: v.secret }));
}

const KEY_RE = /^[A-Za-z_][A-Za-z0-9_]*$/;

// Parses .env text: KEY=value lines, `export ` prefixes, # comments, quotes.
export function parseDotenv(text) {
  const out = [];
  for (const raw of text.split(/\r?\n/)) {
    const line = raw.trim();
    if (!line || line.startsWith("#")) continue;
    const eq = line.indexOf("=");
    if (eq < 1) continue;
    const key = line.slice(0, eq).replace(/^export\s+/, "").trim();
    let value = line.slice(eq + 1).trim();
    const q = value[0];
    if ((q === '"' || q === "'") && value.endsWith(q) && value.length >= 2) {
      value = value.slice(1, -1);
      if (q === '"') value = value.replace(/\\n/g, "\n");
    } else {
      value = value.replace(/\s+#.*$/, ""); // trailing comment
    }
    out.push({ key, value });
  }
  return out;
}

// Names that front-end bundlers read at build time.
const looksBuild = (key) => /^(VITE_|NEXT_PUBLIC_|REACT_APP_|PUBLIC_|NUXT_PUBLIC_|GATSBY_)/.test(key);

// Names that are usually credentials start out as secrets.
const looksSecret = (key) => /SECRET|TOKEN|PASSWORD|PASSWD|PRIVATE|API_KEY|_KEY$|DATABASE_URL|DSN/i.test(key);

/**
 * Edits an app's environment variables. Secret values loaded from the server
 * are never shown: those rows carry keep=true until the user types a new
 * value, and the backend reuses the stored one.
 */
export function EnvEditor({ rows, onChange, loading }) {
  const [open, setOpen] = useState(rows.length > 0);

  const set = (id, patch) => onChange(rows.map((r) => (r.id === id ? { ...r, ...patch } : r)));
  const remove = (id) => onChange(rows.filter((r) => r.id !== id));
  const add = () => {
    setOpen(true);
    onChange([...rows, envRow()]);
  };

  // Pasting a whole .env into a name box fills in every line, replacing
  // rows with the same name.
  const onPaste = (id) => (e) => {
    const text = e.clipboardData?.getData("text") || "";
    if (!text.includes("=")) return;
    const parsed = parseDotenv(text);
    if (parsed.length === 0) return;
    e.preventDefault();
    const byKey = new Map(parsed.map((p) => [p.key, p]));
    const kept = rows.filter((r) => r.id !== id && !byKey.has(r.key) && (r.key || r.value));
    onChange([...kept, ...parsed.map((p) => envRow({ ...p, secret: looksSecret(p.key), build: looksBuild(p.key) }))]);
  };

  const keys = rows.map((r) => r.key.trim()).filter(Boolean);
  const dupes = new Set(keys.filter((k, i) => keys.indexOf(k) !== i));
  const count = rows.filter((r) => r.key.trim()).length;

  return (
    <div className="border border-line">
      <button
        type="button"
        onClick={() => setOpen(!open)}
        className="flex w-full items-center justify-between px-4 py-3 text-left text-[12px]"
      >
        <span className="flex items-center gap-2 text-ink">
          <Icon.Lock size={13} className="text-accent-text" />
          Environment variables
          <span className="text-muted">{loading ? "(loading…)" : `(${count})`}</span>
        </span>
        <Icon.Chevron size={13} className={`text-muted transition-transform ${open ? "rotate-90" : ""}`} />
      </button>

      {open && (
        <div className="space-y-2 border-t border-line px-4 py-3">
          {rows.length === 0 && (
            <p className="text-[11px] text-faint">
              None yet. Add one, or paste a whole <code className="text-muted">.env</code> file into a name box.
            </p>
          )}
          {rows.map((r) => {
            const key = r.key.trim();
            const bad = key && (!KEY_RE.test(key) || dupes.has(key));
            return (
              <div key={r.id} className="flex items-center gap-2">
                <input
                  value={r.key}
                  placeholder="NAME"
                  spellcheck={false}
                  onInput={(e) => {
                    const k = e.currentTarget.value;
                    set(r.id, { key: k, secret: r.secret || (!r.keep && looksSecret(k)), build: r.build || looksBuild(k) });
                  }}
                  onPaste={onPaste(r.id)}
                  className={`field w-[38%] font-mono text-[12px] ${bad ? "!border-err" : ""}`}
                  title={bad ? (dupes.has(key) ? "Set twice" : "Letters, digits and _, not starting with a digit") : ""}
                />
                <input
                  value={r.value}
                  type={r.secret ? "password" : "text"}
                  autocomplete="off"
                  spellcheck={false}
                  placeholder={r.keep ? "•••••• unchanged" : "value"}
                  onInput={(e) => set(r.id, { value: e.currentTarget.value, keep: false })}
                  className="field flex-1 font-mono text-[12px]"
                />
                <button
                  type="button"
                  title={r.secret ? "Secret: hidden after saving" : "Mark as secret"}
                  // Un-marking a kept secret would need its value, which the
                  // browser never had.
                  disabled={r.keep}
                  onClick={() => set(r.id, { secret: !r.secret })}
                  className={`btn-ghost h-8 w-8 ${r.secret ? "text-warn" : "text-faint"}`}
                >
                  <Icon.Lock size={12} />
                </button>
                <button
                  type="button"
                  title={r.build ? "Build-time: also passed to the image build as --build-arg" : "Runtime only. Click to also pass it to the build"}
                  onClick={() => set(r.id, { build: !r.build })}
                  className={`h-8 shrink-0 border px-1.5 text-[9px] uppercase tracking-wider transition ${r.build ? "border-accent/50 bg-accent/10 text-accent-text" : "border-line text-faint hover:text-muted"}`}
                >
                  build
                </button>
                <button type="button" title="Remove" onClick={() => remove(r.id)} className="btn-ghost h-8 w-8 text-muted hover:text-err">
                  <Icon.Close size={12} />
                </button>
              </div>
            );
          })}
          <div className="flex items-center justify-between pt-1">
            <button type="button" onClick={add} className="btn-ghost px-3 py-1.5 text-[11px]">
              <Icon.Plus size={12} /> Add variable
            </button>
            <span className="text-right text-[11px] text-faint">
              Runtime by default; <span className="text-accent-text">build</span> also passes it as a --build-arg. Secrets are write-only.
            </span>
          </div>
        </div>
      )}
      {!open && rows.length === 0 && !loading && (
        <div className="px-4 pb-3">
          <button type="button" onClick={add} className="btn-ghost px-3 py-1.5 text-[11px]">
            <Icon.Plus size={12} /> Add variable
          </button>
        </div>
      )}
    </div>
  );
}
