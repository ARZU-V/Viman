import { useEffect } from "preact/hooks";
import { Icon } from "./ui";
import { THEMES, DEFAULT_THEME } from "../theme/themes";
import { useTheme } from "../theme/ThemeContext";

// "Make it your launchpad." — picking a card applies the theme immediately
// (live preview); the choice is saved to localStorage by ThemeContext.
export function ThemeModal() {
  const { theme, setTheme, customizeOpen, setCustomizeOpen } = useTheme();
  const close = () => setCustomizeOpen(false);

  useEffect(() => {
    if (!customizeOpen) return;
    const onKey = (e) => e.key === "Escape" && close();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [customizeOpen]);

  if (!customizeOpen) return null;

  return (
    <div className="scrim fixed inset-0 z-[100] flex items-start justify-center overflow-y-auto p-4 pt-[10vh]" onClick={close}>
      <div className="modal panel w-full max-w-[560px] border-t-2 border-t-accent shadow-2xl shadow-black/50" onClick={(e) => e.stopPropagation()}>
        <div className="flex items-start justify-between border-b border-line px-7 pb-5 pt-6">
          <div>
            <p className="eyebrow">// DASHBOARD APPEARANCE</p>
            <h2 className="mt-2 font-display text-[24px] font-semibold text-ink">Make it your launchpad.</h2>
            <p className="mt-2 text-[12px] text-muted">Choose a color and style preset. Preview it instantly.</p>
          </div>
          <button onClick={close} aria-label="Close" className="btn-ghost h-8 w-8 text-muted hover:text-ink">
            <Icon.Close size={14} />
          </button>
        </div>

        <div className="px-7 py-6">
          <div className="mb-4 flex items-center justify-between text-[11px] text-muted">
            <span>THEME PRESETS</span>
            <span>{theme.name} selected</span>
          </div>

          <div className="grid grid-cols-2 gap-4">
            {THEMES.map((t, i) => {
              const active = t.id === theme.id;
              return (
                <button
                  key={t.id}
                  onClick={() => setTheme(t.id)}
                  style={{ "--i": i }}
                  className={`rise group relative overflow-hidden border p-4 text-left transition-all duration-300 hover:-translate-y-0.5 ${
                    active ? "border-accent bg-accent/5" : "border-line bg-panel-2 hover:border-faint"
                  }`}
                >
                  <div className="flex items-center gap-3">
                    <span
                      className="flex h-10 w-10 items-center justify-center text-[13px] font-semibold transition-transform duration-300 group-hover:scale-110"
                      style={{ background: t.accent, color: t.accentInk }}
                    >
                      &gt;_
                    </span>
                    <div>
                      <p
                        className="text-[17px] font-semibold text-ink"
                        style={{ fontFamily: t.style === "Pixel" ? '"Pixelify Sans", monospace' : '"Space Grotesk", sans-serif' }}
                      >
                        {t.name}
                      </p>
                      <p className="text-[11px] text-muted">
                        {t.style} · {t.mode}
                      </p>
                    </div>
                  </div>
                  <div className="mt-5 flex items-center justify-between text-[11px]">
                    <span className="text-muted">{t.accent}</span>
                    {active ? (
                      <span className="flex items-center gap-1 text-accent-text">
                        <Icon.Check size={12} /> ACTIVE
                      </span>
                    ) : (
                      <span className="text-muted transition group-hover:text-ink">Choose →</span>
                    )}
                  </div>
                  {/* swatch strip of the preset's surfaces */}
                  <div className="absolute bottom-0 left-0 right-0 flex h-[3px] opacity-0 transition-opacity group-hover:opacity-100">
                    <span className="flex-1" style={{ background: t.base.bg }} />
                    <span className="flex-1" style={{ background: t.base.panel2 }} />
                    <span className="flex-1" style={{ background: t.accent }} />
                  </div>
                </button>
              );
            })}
          </div>

          <p className="mt-6 text-[11px] text-muted">Applies across the dashboard and every detail popup.</p>
        </div>

        <div className="flex items-center justify-between border-t border-line px-7 py-4">
          <button onClick={() => setTheme(DEFAULT_THEME)} className="btn-ghost px-4 py-2 text-[12px]">
            Reset to Ember
          </button>
          <button onClick={close} className="btn-primary px-16 py-2 text-[12px]">
            Done
          </button>
        </div>
      </div>
    </div>
  );
}
