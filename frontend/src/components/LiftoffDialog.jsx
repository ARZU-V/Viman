import { useEffect, useState } from "preact/hooks";
import { createPortal } from "preact/compat";
import { Icon } from "./ui";

const COUNTDOWN = 5;

/**
 * Shown when a deployment goes live: counts down and opens the app in a new
 * tab. Browsers may block a tab that was not opened by a click, so if that
 * happens the dialog stays with an Open button.
 */
export function LiftoffDialog({ url, app, onClose }) {
  const [left, setLeft] = useState(COUNTDOWN);
  const [blocked, setBlocked] = useState(false);
  const [paused, setPaused] = useState(false);

  useEffect(() => {
    if (paused || blocked) return;
    if (left <= 0) {
      const win = window.open(url, "_blank", "noopener");
      if (win) onClose();
      else setBlocked(true);
      return;
    }
    const t = setTimeout(() => setLeft((n) => n - 1), 1000);
    return () => clearTimeout(t);
  }, [left, paused, blocked]);

  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose();
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  const pct = ((COUNTDOWN - left) / COUNTDOWN) * 100;

  return createPortal(
    <div className="scrim fixed inset-0 z-[110] flex items-center justify-center p-4" onClick={onClose}>
      <div className="modal panel w-full max-w-md overflow-hidden border-t-2 border-t-ok text-center shadow-2xl shadow-black/50" onClick={(e) => e.stopPropagation()}>
        <div className="relative px-8 pb-6 pt-8">
          <div className="liftoff-rocket mx-auto mb-4 flex h-14 w-14 items-center justify-center border border-ok/40 bg-ok/10 text-ok">
            <Icon.Rocket size={26} />
          </div>
          <p className="text-[11px] text-ok">// LIFTOFF</p>
          <h2 className="mt-2 font-display text-[24px] font-semibold text-ink">{app} is live.</h2>
          <a href={url} target="_blank" rel="noreferrer" className="mt-2 inline-block break-all text-[13px] text-accent-text hover:underline">
            {url}
          </a>
          <p className="mt-5 text-[12px] text-muted">
            {blocked
              ? "Your browser blocked the automatic tab. Click Open to visit it."
              : paused
                ? "Redirect paused."
                : `Opening in a new tab in ${left}s…`}
          </p>
          {!blocked && !paused && (
            <div className="mx-auto mt-3 h-[3px] w-48 bg-line">
              <div className="h-full bg-ok transition-all duration-1000 ease-linear" style={{ width: `${pct}%` }} />
            </div>
          )}
        </div>
        <div className="flex items-center justify-center gap-3 border-t border-line px-6 py-4">
          <button onClick={() => (paused ? onClose() : setPaused(true))} className="btn-ghost px-4 py-2 text-[12px]">
            {paused || blocked ? "Close" : "Stay here"}
          </button>
          <a href={url} target="_blank" rel="noreferrer" onClick={onClose} className="btn-primary px-5 py-2 text-[12px]">
            Open now <Icon.Arrow size={12} />
          </a>
        </div>
      </div>
    </div>,
    document.body,
  );
}

