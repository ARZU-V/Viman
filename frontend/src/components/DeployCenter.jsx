import { createContext } from "preact";
import { useCallback, useContext, useEffect, useRef, useState } from "preact/hooks";
import { useApi } from "../hooks/useApi";
import { isDone, useTicker } from "../hooks/useDeploymentStream";
import { celebrateLaunch } from "../lib/api";
import { DEPLOY_STARTED, isClaimed } from "../lib/deployEvents";
import { duration } from "../lib/format";
import { LogsModal } from "./dashboard";
import { Spinner, STEPS, stepIndex } from "./DeploymentProgress";
import { Icon, statusInfo } from "./ui";
import { LiftoffDialog } from "./LiftoffDialog";

/* ======================= Toasts ======================= */

const ToastContext = createContext({ push: () => {} });
export const useToast = () => useContext(ToastContext);

const toneStyle = {
  info: "border-accent/50",
  ok: "border-ok/60",
  err: "border-err/60",
};

export function ToastProvider({ children }) {
  const [toasts, setToasts] = useState([]);

  const dismiss = useCallback((id) => setToasts((t) => t.filter((x) => x.id !== id)), []);
  const push = useCallback(
    (toast) => {
      const id = Math.random().toString(36).slice(2);
      setToasts((t) => [...t.slice(-3), { ...toast, id }]);
      setTimeout(() => dismiss(id), toast.tone === "err" ? 12000 : 6000);
    },
    [dismiss],
  );

  return (
    <ToastContext.Provider value={{ push }}>
      {children}
      <div className="pointer-events-none fixed left-1/2 top-20 z-[120] flex w-[420px] max-w-[92vw] -translate-x-1/2 flex-col gap-2">
        {toasts.map((t) => (
          <div
            key={t.id}
            className={`toast-in panel pointer-events-auto flex items-start gap-3 border-l-4 px-4 py-3 shadow-2xl shadow-black/40 ${toneStyle[t.tone || "info"]}`}
          >
            <span className={`mt-0.5 ${t.tone === "err" ? "text-err" : t.tone === "ok" ? "text-ok" : "text-accent-text"}`}>
              {t.tone === "err" ? <Icon.Close size={14} /> : t.tone === "ok" ? <Icon.Check size={14} /> : <Icon.Rocket size={14} />}
            </span>
            <div className="min-w-0 flex-1 text-[12px]">
              <p className="text-ink">{t.title}</p>
              {t.body && <p className="mt-0.5 break-words text-muted">{t.body}</p>}
              {t.action && (
                <button
                  onClick={() => {
                    t.action.onClick();
                    dismiss(t.id);
                  }}
                  className="mt-2 text-[11px] text-accent-text underline-offset-4 hover:underline"
                >
                  {t.action.label} →
                </button>
              )}
            </div>
            <button onClick={() => dismiss(t.id)} className="text-faint hover:text-ink" aria-label="Dismiss">
              <Icon.Close size={12} />
            </button>
          </div>
        ))}
      </div>
    </ToastContext.Provider>
  );
}

/* ======================= Watcher + floating dock ======================= */

/**
 * Mounted once in the layout. Polls deployments and:
 *  - shows a floating tracker for every deployment in progress (any page),
 *  - toasts when a deploy starts / fails,
 *  - launches the rocket and opens the Liftoff dialog when one goes live.
 * Deployments shown inside the Deploy popup are "claimed" by it and skip the
 * toasts/dialog so nothing is announced twice.
 */
export function DeployCenter() {
  const { data } = useApi("/api/v1/deployments", { refreshMs: 2000, cache: false });
  const { push } = useToast();
  const prev = useRef(null); // id -> status from the previous poll
  const [optimistic, setOptimistic] = useState([]);
  const [liftoff, setLiftoff] = useState(null);
  const [logsFor, setLogsFor] = useState(null);
  const [collapsed, setCollapsed] = useState(false);

  // Show a deploy the moment it is created, before the next poll.
  useEffect(() => {
    const onStart = (e) => setOptimistic((o) => [e.detail, ...o.filter((x) => x.id !== e.detail.id)]);
    window.addEventListener(DEPLOY_STARTED, onStart);
    return () => window.removeEventListener(DEPLOY_STARTED, onStart);
  }, []);

  useEffect(() => {
    if (!data) return;
    const first = prev.current === null;
    const before = prev.current || new Map();
    const next = new Map();

    for (const d of data) {
      next.set(d.id, d.status);
      if (first) continue; // don't announce history on page load

      const was = before.get(d.id) ?? optimistic.find((o) => o.id === d.id)?.status;
      const claimed = isClaimed(d.id);

      if (was === undefined && !isDone(d.status) && !claimed) {
        push({ tone: "info", title: `Deploying ${d.app}`, body: `${d.branch} → ${d.domain}`, action: { label: "Watch", onClick: () => setLogsFor(d.id) } });
      }
      if (was !== undefined && !isDone(was) && isDone(d.status)) {
        if (d.status === "live") {
          celebrateLaunch();
          if (!claimed) setLiftoff({ app: d.app, url: `https://${d.domain}` });
        } else if (d.status === "failed" && !claimed) {
          push({ tone: "err", title: `${d.app} failed to deploy`, body: d.error, action: { label: "View logs", onClick: () => setLogsFor(d.id) } });
        }
      }
    }
    prev.current = next;
    setOptimistic((o) => o.filter((x) => !next.has(x.id)));
  }, [data]);

  // Polled data wins over the optimistic copy of the same deployment.
  const polled = (data || []).filter((d) => !isDone(d.status));
  const polledIds = new Set((data || []).map((d) => d.id));
  const active = [...optimistic.filter((o) => !polledIds.has(o.id)), ...polled];
  useTicker(active.length > 0);

  return (
    <>
      {active.length > 0 && (
        <div className="dock-in fixed bottom-5 right-5 z-[90] w-[340px] max-w-[92vw]">
          <div className="panel border-t-2 border-t-accent shadow-2xl shadow-black/50">
            <button
              onClick={() => setCollapsed((c) => !c)}
              className="flex w-full items-center justify-between px-4 py-3 text-[12px]"
            >
              <span className="flex items-center gap-2 text-ink">
                <Spinner className="text-accent" />
                {active.length === 1 ? "1 deployment in progress" : `${active.length} deployments in progress`}
              </span>
              <Icon.Chevron size={13} className={`text-muted transition-transform ${collapsed ? "rotate-180" : ""}`} />
            </button>
            {!collapsed && (
              <div className="border-t border-line">
                {active.map((d) => {
                  const idx = stepIndex(d);
                  return (
                    <button
                      key={d.id}
                      onClick={() => setLogsFor(d.id)}
                      className="block w-full px-4 py-3 text-left transition-colors hover:bg-panel-2"
                    >
                      <div className="flex items-center justify-between text-[12px]">
                        <span className="truncate text-ink">{d.app}</span>
                        <span className="tabular-nums text-muted">{duration(d.startedAt)}</span>
                      </div>
                      <div className="mt-1 flex items-center justify-between text-[11px]">
                        <span className="text-warn">
                          {statusInfo(d.status).label} · step {idx + 1}/{STEPS.length}
                        </span>
                        <span className="truncate pl-2 text-faint">{d.domain}</span>
                      </div>
                      <div className="mt-2 h-[3px] bg-line">
                        <div
                          className="progress-stripes h-full bg-accent transition-all duration-700"
                          style={{ width: `${((idx + 0.5) / STEPS.length) * 100}%` }}
                        />
                      </div>
                    </button>
                  );
                })}
              </div>
            )}
          </div>
        </div>
      )}

      {liftoff && <LiftoffDialog {...liftoff} onClose={() => setLiftoff(null)} />}
      {logsFor && <LogsModal id={logsFor} deployments={data} onClose={() => setLogsFor(null)} />}
    </>
  );
}
