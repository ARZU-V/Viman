import { useEffect } from "preact/hooks";
import { createPortal } from "preact/compat";

/* ---------------- Icons (stroke icons, inherit currentColor) ---------------- */

const Svg = ({ children, size = 14, ...rest }) => (
  <svg
    width={size}
    height={size}
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="1.8"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden="true"
    {...rest}
  >
    {children}
  </svg>
);

export const Icon = {
  Terminal: (p) => <Svg {...p}><path d="M5 7l5 5-5 5M12 17h7" /></Svg>,
  Grid: (p) => <Svg {...p}><rect x="4" y="4" width="7" height="7" /><rect x="13" y="4" width="7" height="7" /><rect x="4" y="13" width="7" height="7" /><rect x="13" y="13" width="7" height="7" /></Svg>,
  Search: (p) => <Svg {...p}><circle cx="11" cy="11" r="6" /><path d="M20 20l-4.5-4.5" /></Svg>,
  Bell: (p) => <Svg {...p}><path d="M6 16V11a6 6 0 1112 0v5l1.5 2h-15zM10 20h4" /></Svg>,
  Arrow: (p) => <Svg {...p}><path d="M7 17L17 7M9 7h8v8" /></Svg>,
  Right: (p) => <Svg {...p}><path d="M5 12h14M13 6l6 6-6 6" /></Svg>,
  Chevron: (p) => <Svg {...p}><path d="M6 9l6 6 6-6" /></Svg>,
  Plus: (p) => <Svg {...p}><path d="M12 5v14M5 12h14" /></Svg>,
  Close: (p) => <Svg {...p}><path d="M6 6l12 12M18 6L6 18" /></Svg>,
  Check: (p) => <Svg {...p}><path d="M5 12.5l4.5 4.5L19 7.5" /></Svg>,
  Box: (p) => <Svg {...p}><path d="M12 3l8 4.5v9L12 21l-8-4.5v-9zM4 7.5l8 4.5 8-4.5M12 12v9" /></Svg>,
  Rocket: (p) => <Svg {...p}><path d="M12 3c3 2 5 5.5 5 10l-2 3H9l-2-3c0-4.5 2-8 5-10zM9 16l-2 4M15 16l2 4M12 9.5v.01" /></Svg>,
  Server: (p) => <Svg {...p}><rect x="4" y="4" width="16" height="7" /><rect x="4" y="13" width="16" height="7" /><path d="M8 7.5h.01M8 16.5h.01" /></Svg>,
  Pulse: (p) => <Svg {...p}><path d="M3 12h4l2-5 4 10 2-5h6" /></Svg>,
  Branch: (p) => <Svg {...p}><circle cx="6" cy="5" r="2" /><circle cx="6" cy="19" r="2" /><circle cx="18" cy="8" r="2" /><path d="M6 7v10M18 10c0 4-6 3-11.5 7" /></Svg>,
  Globe: (p) => <Svg {...p}><circle cx="12" cy="12" r="8" /><path d="M4 12h16M12 4c2.5 2.5 2.5 13.5 0 16M12 4c-2.5 2.5-2.5 13.5 0 16" /></Svg>,
  Github: (p) => <Svg {...p}><path d="M9 19c-4 1.5-4-2-6-2.5M15 21v-3.5c0-1 .1-1.4-.5-2 2.8-.3 5.5-1.4 5.5-6a4.6 4.6 0 00-1.3-3.2 4.2 4.2 0 00-.1-3.2s-1.1-.3-3.5 1.3a12 12 0 00-6.2 0C6.5 2.8 5.4 3.1 5.4 3.1a4.2 4.2 0 00-.1 3.2A4.6 4.6 0 004 9.5c0 4.6 2.7 5.7 5.5 6-.6.6-.6 1.2-.5 2V21" /></Svg>,
  Stop: (p) => <Svg {...p}><rect x="6" y="6" width="12" height="12" /></Svg>,
  Logs: (p) => <Svg {...p}><path d="M5 6h14M5 10h14M5 14h9M5 18h6" /></Svg>,
  Refresh: (p) => <Svg {...p}><path d="M20 11a8 8 0 10-2.3 5.7M20 5v6h-6" /></Svg>,
  Lock: (p) => <Svg {...p}><rect x="5" y="11" width="14" height="9" /><path d="M8 11V8a4 4 0 118 0v3" /></Svg>,
  Palette: (p) => <Svg {...p}><path d="M12 3a9 9 0 100 18c1 0 1.5-.8 1.5-1.6 0-1-.8-1.4-.8-2.3 0-.9.7-1.6 1.6-1.6H17a4 4 0 004-4C21 6.6 17 3 12 3z" /><circle cx="7.5" cy="11" r="1" /><circle cx="10" cy="7" r="1" /><circle cx="15" cy="7" r="1" /></Svg>,
};

/* ---------------- Status ---------------- */

const STATUS = {
  live: { label: "Ready", tone: "ok", live: true },
  failed: { label: "Failed", tone: "err" },
  stopped: { label: "Stopped", tone: "muted" },
  queued: { label: "Queued", tone: "warn", busy: true },
  cloning: { label: "Cloning", tone: "warn", busy: true },
  building: { label: "Building", tone: "warn", busy: true },
  starting: { label: "Starting", tone: "warn", busy: true },
  routing: { label: "Routing", tone: "warn", busy: true },
};

export function statusInfo(status) {
  return STATUS[status] || { label: status || "Unknown", tone: "muted" };
}

const toneClass = {
  ok: "text-ok border-ok/30 bg-ok/10",
  warn: "text-warn border-warn/35 bg-warn/10",
  err: "text-err border-err/35 bg-err/10",
  muted: "text-muted border-line bg-panel-2",
};

export function StatusBadge({ status }) {
  const s = statusInfo(status);
  return (
    <span
      className={`inline-flex items-center gap-2 border px-2.5 py-1 text-[11px] ${toneClass[s.tone]}`}
    >
      <span className={`dot ${s.live || s.busy ? "dot-live" : ""}`} />
      {s.label}
    </span>
  );
}

/* ---------------- Meter ---------------- */

export function Meter({ value, className = "" }) {
  const pct = Math.max(0, Math.min(100, value || 0));
  return (
    <div className={`h-[5px] w-full bg-line/70 ${className}`}>
      <div className="fill h-full bg-accent" style={{ width: `${pct}%` }} />
    </div>
  );
}

/* ---------------- Inspector modal ---------------- */

/**
 * The "inspector" popup from the design: accent rule on top, eyebrow,
 * display-font title, Esc / click-outside to close, footer hint.
 */
export function Modal({ eyebrow, title, subtitle, aside, onClose, children, footer, width = "max-w-3xl" }) {
  useEffect(() => {
    const onKey = (e) => e.key === "Escape" && onClose?.();
    window.addEventListener("keydown", onKey);
    document.body.style.overflow = "hidden";
    return () => {
      window.removeEventListener("keydown", onKey);
      document.body.style.overflow = "";
    };
  }, [onClose]);

  // Portal to <body>: page wrappers animate `transform`, which would make a
  // fixed overlay position against the page instead of the viewport.
  return createPortal(
    <div
      className="scrim fixed inset-0 z-[100] flex items-start justify-center overflow-y-auto p-4 pt-[8vh]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        className={`modal panel w-full ${width} border-t-2 border-t-accent shadow-2xl shadow-black/50`}
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex items-start justify-between gap-6 border-b border-line px-7 pb-5 pt-6">
          <div className="min-w-0">
            {eyebrow && <p className="eyebrow">// {eyebrow}</p>}
            <h2 className="mt-2 truncate font-display text-[26px] font-semibold leading-tight text-ink">
              {title}
            </h2>
            {subtitle && <p className="mt-2 text-[12px] text-muted">{subtitle}</p>}
          </div>
          <div className="flex shrink-0 items-center gap-4">
            {aside}
            <button
              onClick={onClose}
              aria-label="Close"
              className="btn-ghost h-8 w-8 text-muted hover:text-ink"
            >
              <Icon.Close size={14} />
            </button>
          </div>
        </div>
        <div className="px-7 py-6">{children}</div>
        <div className="flex items-center justify-between gap-4 border-t border-line px-7 py-4">
          <p className="text-[11px] text-faint">Esc or click outside to return to your dashboard.</p>
          <div className="flex items-center gap-3">
            {footer}
            <button onClick={onClose} className="btn-primary px-5 py-2 text-[12px]">
              Back to dashboard
            </button>
          </div>
        </div>
      </div>
    </div>,
    document.body,
  );
}

/* ---------------- Panel header ---------------- */

export function PanelTitle({ children, right, onOpen }) {
  return (
    <div className="flex items-center justify-between border-b border-line px-5 py-4">
      <h3 className="font-display text-[15px] font-semibold text-ink">{children}</h3>
      <div className="flex items-center gap-4 text-[11px] text-muted">
        {right}
        {onOpen && (
          <button
            onClick={onOpen}
            aria-label="Open inspector"
            className="text-accent-text transition-transform hover:-translate-y-0.5 hover:translate-x-0.5"
          >
            <Icon.Arrow size={14} />
          </button>
        )}
      </div>
    </div>
  );
}
