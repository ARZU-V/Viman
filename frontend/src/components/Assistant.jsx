import { useEffect, useRef, useState } from "preact/hooks";
import { createPortal } from "preact/compat";

// "Astro": the chat assistant in the bottom-right corner.
//
// Any AI provider, bring your own key: Anthropic (Claude) or any
// OpenAI-compatible API (OpenAI, Gemini, Groq, OpenRouter, Mistral, local
// Ollama, custom URL). The key is kept in this browser (localStorage) and sent
// to the local Viman backend with each message; the backend uses it for that
// request only and never stores it.

/* ---------------- pixel astronaut ---------------- */

const P = 3; // one pixel, in SVG units

// 16 x 13. W suit, G trim, V visor, L glint, C chest light.
const BASE = [
  ".....WWWWWW.....",
  "....WWWWWWWW....",
  "...WWVVVVVVWW...",
  "...WWVLVVVVWW...",
  "...WWVVVVVVWW...",
  "....WWWWWWWW....",
  "...GWWWWWWWWG...",
  "..WWWWWCCWWWWW..",
  "..WW.WWWWWW.WW..",
  "..GG.WWWWWW.GG..",
  ".....WW..WW.....",
  ".....WW..WW.....",
  "....GGG..GGG....",
];

// Right arm raised: hand high, then hand low. Alternating them is the wave.
const ARM_UP = {
  1: "....WWWWWWWW..GG",
  2: "...WWVVVVVVWW.GG",
  3: "...WWVLVVVVWW.WW",
  4: "...WWVVVVVVWW.WW",
  5: "....WWWWWWWW.WW.",
  6: "...GWWWWWWWWGWW.",
  8: "..WW.WWWWWW.....",
  9: "..GG.WWWWWW.....",
};
const ARM_MID = { ...ARM_UP, 1: BASE[1], 2: "...WWVVVVVVWW.GG", 3: "...WWVLVVVVWW.GG" };
const frame = (patch) => BASE.map((row, i) => patch[i] ?? row);
const FRAMES = { base: BASE, up: frame(ARM_UP), mid: frame(ARM_MID) };

const COLORS = {
  W: "var(--text)",
  G: "var(--muted)",
  V: "var(--accent)",
  L: "#ffffff",
  C: "#ffd76a",
};

export function Astronaut({ pose }) {
  const rows = FRAMES[pose] || BASE;
  const rects = [];
  rows.forEach((row, y) =>
    [...row].forEach((c, x) => {
      if (c !== ".") rects.push(<rect key={`${x}-${y}`} x={x * P} y={y * P} width={P} height={P} fill={COLORS[c]} />);
    }),
  );
  return (
    <svg viewBox={`0 0 ${16 * P} ${13 * P}`} width="56" height="46" shape-rendering="crispEdges" aria-hidden="true">
      {rects}
    </svg>
  );
}

// Picks a random little animation every few seconds; "think" while busy.
function useAstroMood(busy, greet) {
  const [move, setMove] = useState("float");
  const [pose, setPose] = useState("base");

  const wave = () => {
    setMove("float");
    let i = 0;
    const t = setInterval(() => {
      setPose(i % 2 ? "mid" : "up");
      if (++i > 7) {
        clearInterval(t);
        setPose("base");
      }
    }, 180);
    return () => clearInterval(t);
  };

  useEffect(() => {
    if (busy) {
      setPose("base");
      setMove("think");
      return;
    }
    setMove("float");
    let stopWave = null;
    const tick = () => {
      const pick = ["wave", "jump", "flip", "wave", "float", "jump"][Math.floor(Math.random() * 6)];
      if (pick === "wave") stopWave = wave();
      else {
        setMove(pick);
        setTimeout(() => setMove("float"), 1100);
      }
    };
    const id = setInterval(tick, 4500 + Math.random() * 2500);
    return () => {
      clearInterval(id);
      stopWave?.();
    };
  }, [busy]);

  useEffect(() => (greet ? wave() : undefined), [greet]);
  return { move, pose };
}

/* ---------------- chat ---------------- */

const STORE = "viman.assistant";

// Provider presets. "openai" means any OpenAI-compatible API, chosen by base URL.
const PRESETS = {
  anthropic: { label: "Anthropic (Claude)", provider: "anthropic", baseUrl: "", keyHint: "sk-ant-...", keyUrl: "https://console.anthropic.com/settings/keys" },
  openai: { label: "OpenAI", provider: "openai", baseUrl: "https://api.openai.com/v1", keyHint: "sk-...", keyUrl: "https://platform.openai.com/api-keys" },
  gemini: { label: "Google Gemini", provider: "openai", baseUrl: "https://generativelanguage.googleapis.com/v1beta/openai", keyHint: "AIza...", keyUrl: "https://aistudio.google.com/apikey" },
  groq: { label: "Groq", provider: "openai", baseUrl: "https://api.groq.com/openai/v1", keyHint: "gsk_...", keyUrl: "https://console.groq.com/keys" },
  openrouter: { label: "OpenRouter", provider: "openai", baseUrl: "https://openrouter.ai/api/v1", keyHint: "sk-or-...", keyUrl: "https://openrouter.ai/keys" },
  mistral: { label: "Mistral", provider: "openai", baseUrl: "https://api.mistral.ai/v1", keyHint: "your key", keyUrl: "https://console.mistral.ai/api-keys" },
  ollama: { label: "Ollama (local, no key)", provider: "openai", baseUrl: "http://localhost:11434/v1", keyHint: "not needed", noKey: true },
  custom: { label: "Other OpenAI-compatible", provider: "openai", baseUrl: "", keyHint: "if the server needs one", noKey: true, editUrl: true },
};

function loadConfig() {
  try {
    const c = JSON.parse(localStorage.getItem(STORE) || "null");
    if (c && PRESETS[c.preset]) return c;
  } catch {}
  // Earlier versions stored only an Anthropic key.
  const oldKey = localStorage.getItem("viman.anthropicKey");
  if (oldKey) {
    return { preset: "anthropic", baseUrl: "", apiKey: oldKey, model: localStorage.getItem("viman.assistantModel") || "" };
  }
  return null;
}

function saveConfig(c) {
  localStorage.removeItem("viman.anthropicKey");
  localStorage.removeItem("viman.assistantModel");
  c ? localStorage.setItem(STORE, JSON.stringify(c)) : localStorage.removeItem(STORE);
}

// What the backend needs to reach the provider.
function conn(c) {
  return { provider: PRESETS[c.preset].provider, baseUrl: c.baseUrl, apiKey: c.apiKey, model: c.model };
}

const HELLO = {
  role: "assistant",
  text: "Hi, I'm Astro. Ask me to deploy a repo, check why a deploy failed, show logs or roll an app back.",
};

async function streamChat({ config, messages, onEvent, signal }) {
  const res = await fetch("/api/v1/assistant/chat", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ ...conn(config), messages }),
    signal,
  });
  if (!res.ok || !res.body) {
    const data = await res.json().catch(() => ({}));
    throw new Error(data.error || `Viman backend answered HTTP ${res.status}`);
  }
  const reader = res.body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  for (;;) {
    const { value, done } = await reader.read();
    if (done) break;
    buf += dec.decode(value, { stream: true });
    let nl;
    while ((nl = buf.indexOf("\n")) >= 0) {
      const line = buf.slice(0, nl).trim();
      buf = buf.slice(nl + 1);
      if (line) onEvent(JSON.parse(line));
    }
  }
}

const TOOL_LABEL = {
  viman_status: "checked platform status",
  viman_list_apps: "listed apps",
  viman_list_repositories: "listed repositories",
  viman_deploy: "started a deploy",
  viman_deployment_status: "followed the deployment",
  viman_list_deployments: "read deploy history",
  viman_app_logs: "read app logs",
  viman_rollback: "started a rollback",
  viman_stop_app: "stopped the app",
};

function Setup({ initial, defaultModel, onSave, onCancel }) {
  const [c, setC] = useState(initial || { preset: "anthropic", baseUrl: "", apiKey: "", model: "" });
  const [models, setModels] = useState([]);
  const [loading, setLoading] = useState(false);
  const [note, setNote] = useState("");
  const p = PRESETS[c.preset];
  const set = (patch) => setC((x) => ({ ...x, ...patch }));

  const pick = (preset) => {
    set({ preset, baseUrl: PRESETS[preset].baseUrl, model: "", apiKey: preset === c.preset ? c.apiKey : "" });
    setModels([]);
    setNote("");
  };

  const loadModels = async () => {
    setLoading(true);
    setNote("");
    try {
      const res = await fetch("/api/v1/assistant/models", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(conn(c)),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
      setModels(data.models || []);
      setNote(`${(data.models || []).length} models available. Pick one that supports tool calling.`);
      // Claude lists only chat models; elsewhere the list mixes in embedding and image models.
      if (!c.model && p.provider === "anthropic" && data.models?.length) set({ model: data.models[0] });
    } catch (err) {
      setNote(err.message);
    } finally {
      setLoading(false);
    }
  };

  const model = c.model || (p.provider === "anthropic" ? defaultModel : "");
  const ready = (p.noKey || c.apiKey.trim()) && model && (p.provider === "anthropic" || c.baseUrl.trim());
  const field = "w-full rounded-md border border-line bg-bg px-3 py-2 font-mono text-[12px] text-ink outline-none focus:border-accent";

  return (
    <div className="space-y-3 overflow-y-auto p-4 text-[13px]">
      <p className="text-ink">
        Astro works with <b>your own</b> AI provider and key.
      </p>
      <p className="text-[12px] text-muted">
        The key stays in this browser and is sent to your local Viman backend with each message; it is never saved on the server.
        Usage is billed by your provider.
      </p>

      <label className="block space-y-1 text-muted">
        Provider
        <select className={field} value={c.preset} onChange={(e) => pick(e.currentTarget.value)}>
          {Object.entries(PRESETS).map(([k, v]) => (
            <option key={k} value={k}>
              {v.label}
            </option>
          ))}
        </select>
      </label>

      {p.provider === "openai" && (
        <label className="block space-y-1 text-muted">
          API base URL
          <input
            className={field}
            value={c.baseUrl}
            placeholder="https://your-server/v1"
            onInput={(e) => set({ baseUrl: e.currentTarget.value })}
            readOnly={!p.editUrl && c.preset !== "ollama"}
          />
        </label>
      )}

      <label className="block space-y-1 text-muted">
        <span className="flex justify-between">
          API key {p.noKey && <span className="text-faint">(optional)</span>}
          {p.keyUrl && (
            <a className="text-accent-text underline" href={p.keyUrl} target="_blank" rel="noreferrer">
              get a key
            </a>
          )}
        </span>
        <input type="password" className={field} placeholder={p.keyHint} value={c.apiKey} onInput={(e) => set({ apiKey: e.currentTarget.value })} />
      </label>

      <label className="block space-y-1 text-muted">
        <span className="flex justify-between">
          Model
          <button type="button" className="text-accent-text underline disabled:opacity-50" disabled={loading} onClick={loadModels}>
            {loading ? "loading…" : "Load models"}
          </button>
        </span>
        <input
          className={field}
          list="astro-models"
          value={c.model}
          placeholder={p.provider === "anthropic" ? defaultModel : "click Load models, or type a model id"}
          onInput={(e) => set({ model: e.currentTarget.value })}
        />
        <datalist id="astro-models">
          {models.map((m) => (
            <option key={m} value={m} />
          ))}
        </datalist>
      </label>
      {note && <p className="text-[12px] text-faint">{note}</p>}

      <div className="flex justify-end gap-2 pt-1">
        {initial && (
          <button className="btn-ghost px-3 py-1.5" onClick={() => onSave(null)}>
            Forget
          </button>
        )}
        {onCancel && (
          <button className="btn-ghost px-3 py-1.5" onClick={onCancel}>
            Cancel
          </button>
        )}
        <button className="btn-primary px-3 py-1.5" disabled={!ready} onClick={() => onSave({ ...c, apiKey: c.apiKey.trim(), model })}>
          Save
        </button>
      </div>
    </div>
  );
}

function Message({ m }) {
  if (m.role === "tool") {
    return (
      <div className={`text-[11px] ${m.failed ? "text-err" : "text-faint"}`}>
        {m.failed ? "✗" : "✓"} {TOOL_LABEL[m.tool] || m.tool}
      </div>
    );
  }
  if (m.role === "error") {
    return <div className="rounded-md border border-err/40 bg-err/10 px-3 py-2 text-[12px] text-err">{m.text}</div>;
  }
  const mine = m.role === "user";
  return (
    <div className={`flex ${mine ? "justify-end" : "justify-start"}`}>
      <div
        className={`max-w-[85%] whitespace-pre-wrap break-words rounded-lg px-3 py-2 text-[13px] leading-relaxed ${
          mine ? "bg-accent text-accent-ink" : "border border-line bg-panel-2 text-ink"
        }`}
      >
        {m.text}
      </div>
    </div>
  );
}

export function Assistant() {
  const [open, setOpen] = useState(false);
  const [defaultModel, setDefaultModel] = useState("");
  const [config, setConfig] = useState(loadConfig);
  const [settings, setSettings] = useState(false);
  const [items, setItems] = useState([HELLO]);
  const [draft, setDraft] = useState("");
  const [busy, setBusy] = useState(false);
  const [greet, setGreet] = useState(0);
  const abort = useRef(null);
  const scroller = useRef(null);
  const { move, pose } = useAstroMood(busy, greet);

  useEffect(() => {
    fetch("/api/v1/assistant")
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => d?.defaultModel && setDefaultModel(d.defaultModel))
      .catch(() => {});
  }, []);

  useEffect(() => {
    scroller.current?.scrollTo({ top: scroller.current.scrollHeight, behavior: "smooth" });
  }, [items, open]);

  const save = (c) => {
    setConfig(c);
    saveConfig(c);
    setSettings(false);
  };

  const send = async () => {
    const text = draft.trim();
    if (!text || busy) return;
    setDraft("");
    const next = [...items, { role: "user", text }];
    setItems(next);
    setBusy(true);
    const ctrl = new AbortController();
    abort.current = ctrl;
    // Only the visible text of the conversation goes back as history.
    const history = next.filter((m) => m.role === "user" || m.role === "assistant").map(({ role, text }) => ({ role, text }));
    try {
      await streamChat({
        config,
        messages: history,
        signal: ctrl.signal,
        onEvent: (e) => {
          if (e.type === "text") setItems((xs) => [...xs, { role: "assistant", text: e.text }]);
          else if (e.type === "tool") setItems((xs) => [...xs, { role: "tool", tool: e.tool, failed: e.failed }]);
          else if (e.type === "error") setItems((xs) => [...xs, { role: "error", text: e.text }]);
        },
      });
    } catch (err) {
      if (err.name !== "AbortError") {
        setItems((xs) => [...xs, { role: "error", text: `${err.message}. Is the Viman backend running?` }]);
      }
    } finally {
      setBusy(false);
      abort.current = null;
    }
  };

  const toggle = () => {
    setOpen((o) => !o);
    if (!open) setGreet((g) => g + 1);
  };

  const needsKey = !config || settings;

  return createPortal(
    <div className="fixed bottom-4 right-4 z-40 flex flex-col items-end gap-2">
      {open && (
        <div className="panel astro-panel flex h-[min(520px,calc(100vh-120px))] w-[min(380px,calc(100vw-32px))] flex-col overflow-hidden shadow-2xl">
          <div className="flex items-center justify-between border-b border-line px-4 py-2.5">
            <div>
              <div className="font-display text-[14px] text-ink">Astro</div>
              <div className="text-[11px] text-faint">{busy ? "working…" : config ? `${PRESETS[config.preset].label.replace(/ \(.*/, "")} · ${config.model || defaultModel}` : "Viman assistant"}</div>
            </div>
            <div className="flex items-center gap-1">
              {items.length > 1 && !needsKey && (
                <button className="btn-ghost px-2 py-1 text-[11px]" title="New chat" onClick={() => setItems([HELLO])} disabled={busy}>
                  New
                </button>
              )}
              {config && (
                <button className="btn-ghost px-2 py-1 text-[11px]" title="Provider, key and model" onClick={() => setSettings((s) => !s)}>
                  Settings
                </button>
              )}
              <button className="btn-ghost px-2 py-1 text-[13px]" title="Close" onClick={() => setOpen(false)}>
                ✕
              </button>
            </div>
          </div>

          {needsKey ? (
            <Setup initial={config} defaultModel={defaultModel || "claude-opus-5-5"} onSave={save} onCancel={config ? () => setSettings(false) : null} />
          ) : (
            <>
              <div ref={scroller} className="flex-1 space-y-2 overflow-y-auto px-4 py-3">
                {items.map((m, i) => (
                  <Message key={i} m={m} />
                ))}
                {busy && <div className="text-[12px] text-faint astro-dots">Astro is working</div>}
              </div>
              <form
                className="flex gap-2 border-t border-line p-3"
                onSubmit={(e) => {
                  e.preventDefault();
                  send();
                }}
              >
                <input
                  className="flex-1 rounded-md border border-line bg-bg px-3 py-2 text-[13px] text-ink outline-none focus:border-accent"
                  placeholder="Deploy me/shop, why did it fail?…"
                  value={draft}
                  onInput={(e) => setDraft(e.currentTarget.value)}
                  autoFocus
                />
                {busy ? (
                  <button type="button" className="btn-ghost px-3" onClick={() => abort.current?.abort()}>
                    Stop
                  </button>
                ) : (
                  <button type="submit" className="btn-primary px-3" disabled={!draft.trim()}>
                    Send
                  </button>
                )}
              </form>
            </>
          )}
        </div>
      )}

      <button
        type="button"
        onClick={toggle}
        title={open ? "Close Astro" : "Chat with Astro"}
        aria-label={open ? "Close the assistant" : "Open the assistant"}
        className="group relative grid h-[68px] w-[68px] place-items-center rounded-full border border-line bg-panel shadow-lg transition-transform hover:scale-105"
      >
        {busy && <span className="astro-bubble absolute -top-3 right-0 rounded-md border border-line bg-panel px-1.5 text-[11px] text-ink">…</span>}
        <span className={`astro astro-${move}`}>
          <Astronaut pose={pose} />
        </span>
      </button>
    </div>,
    document.body,
  );
}
