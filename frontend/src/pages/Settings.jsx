import { THEMES } from "../theme/themes";
import { useTheme } from "../theme/ThemeContext";
import { usePlatform } from "../hooks/usePlatform";
import { Icon } from "../components/ui";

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
