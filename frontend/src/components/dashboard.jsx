import { useState } from "preact/hooks";
import { Link } from "react-router-dom";
import { clock, mbToGB, percent, timeAgo } from "../lib/format";
import { postJSON } from "../lib/api";
import { DeploymentProgress } from "./DeploymentProgress";
import { DeployModal } from "./DeployModal";
import { Icon, Meter, Modal, PanelTitle, StatusBadge, statusInfo } from "./ui";

/* ---------------- Stat card ---------------- */

export function StatCard({ icon: I, label, value, note, noteTone = "text-ok", i = 0 }) {
  return (
    <div className="rise corner panel px-5 py-4 transition-colors hover:border-faint" style={{ "--i": i }}>
      <div className="flex items-center gap-3 text-[12px] text-muted">
        <I size={16} className="text-accent-text" />
        {label}
      </div>
      <div className="mt-2 flex items-end justify-between gap-3">
        <span className="font-display text-[26px] font-semibold text-ink">{value}</span>
        <span className={`pb-1 text-[11px] ${noteTone}`}>{note}</span>
      </div>
    </div>
  );
}

/* ---------------- Deployment activity chart ---------------- */

const DAY = 86400000;

// Buckets the last 7 days of deployments into successful / failed counts.
export function activityByDay(deployments) {
  const today = new Date();
  today.setHours(0, 0, 0, 0);
  const days = Array.from({ length: 7 }, (_, k) => {
    const start = new Date(today.getTime() - (6 - k) * DAY);
    return { start, label: start.toLocaleDateString([], { weekday: "short" }), ok: 0, failed: 0 };
  });
  for (const d of deployments || []) {
    const t = new Date(d.startedAt).getTime();
    const idx = Math.floor((t - days[0].start.getTime()) / DAY);
    if (idx < 0 || idx > 6) continue;
    if (d.status === "live" || d.status === "stopped") days[idx].ok++;
    else if (d.status === "failed") days[idx].failed++;
  }
  return days;
}

function niceMax(n) {
  if (n <= 4) return 4;
  const step = Math.pow(10, Math.floor(Math.log10(n)));
  return Math.ceil(n / step) * step;
}

export function DeployActivityChart({ deployments, onOpen, tall = false }) {
  const days = activityByDay(deployments);
  const total = days.reduce((s, d) => s + d.ok + d.failed, 0);
  const max = niceMax(Math.max(...days.map((d) => d.ok + d.failed), 1));
  const [hover, setHover] = useState(null);
  const h = tall ? 220 : 120;

  return (
    <div className="panel flex h-full flex-col">
      <PanelTitle onOpen={onOpen} right={<span>Last 7 days</span>}>
        Deployment activity
      </PanelTitle>
      <div className="flex flex-1 flex-col px-5 pb-4 pt-4">
        <div className="mb-4 flex items-center justify-between">
          <div className="flex items-baseline gap-3">
            <span className="font-display text-[24px] font-semibold text-ink">{total}</span>
            <span className="text-[11px] text-muted">total deploys</span>
          </div>
          {/* Legend: two series, so always shown. */}
          <div className="flex items-center gap-4 text-[11px] text-muted">
            <span className="flex items-center gap-1.5">
              <span className="h-2 w-2 bg-accent" /> Successful
            </span>
            <span className="flex items-center gap-1.5">
              <span className="h-2 w-2" style={{ background: "var(--chart-muted)" }} /> Failed
            </span>
          </div>
        </div>

        <div className="relative flex gap-3" style={{ height: h }}>
          {/* y axis + recessive gridlines */}
          <div className="flex w-5 flex-col justify-between text-right text-[10px] text-faint">
            <span>{max}</span>
            <span>{max / 2}</span>
            <span>0</span>
          </div>
          <div className="relative flex-1">
            {[0, 0.5, 1].map((f) => (
              <div key={f} className="absolute left-0 right-0 border-t border-line/60" style={{ top: `${f * 100}%` }} />
            ))}
            <div className="absolute inset-0 flex items-end justify-around gap-2 px-1">
              {days.map((d, i) => {
                const okH = (d.ok / max) * 100;
                const failH = (d.failed / max) * 100;
                const active = hover === i;
                return (
                  <div
                    key={d.label + i}
                    className="relative flex h-full w-full max-w-[44px] cursor-default flex-col justify-end"
                    onMouseEnter={() => setHover(i)}
                    onMouseLeave={() => setHover(null)}
                  >
                    {/* failed on top of successful, 2px surface gap between */}
                    {d.failed > 0 && (
                      <div
                        className="grow rounded-t-[4px]"
                        style={{ "--i": i, height: `${failH}%`, background: "var(--chart-muted)", marginBottom: d.ok ? 2 : 0 }}
                      />
                    )}
                    {d.ok > 0 && (
                      <div
                        className={`grow bg-accent transition-opacity ${d.failed ? "" : "rounded-t-[4px]"} ${hover !== null && !active ? "opacity-50" : ""}`}
                        style={{ "--i": i, height: `${okH}%` }}
                      />
                    )}
                    {d.ok + d.failed === 0 && <div className="h-[2px] bg-line" />}
                    {active && (
                      <div className="pointer-events-none absolute bottom-full left-1/2 z-10 mb-2 w-max -translate-x-1/2 border border-line bg-panel-2 px-3 py-2 text-[11px] shadow-lg">
                        <p className="mb-1 text-muted">{d.start.toLocaleDateString([], { weekday: "long", month: "short", day: "numeric" })}</p>
                        <p className="flex items-center gap-2 text-ink">
                          <span className="h-2 w-2 bg-accent" /> {d.ok} successful
                        </p>
                        <p className="flex items-center gap-2 text-ink">
                          <span className="h-2 w-2" style={{ background: "var(--chart-muted)" }} /> {d.failed} failed
                        </p>
                      </div>
                    )}
                  </div>
                );
              })}
            </div>
          </div>
        </div>
        <div className="ml-8 mt-2 flex justify-around px-1 text-[10px] text-muted">
          {days.map((d, i) => (
            <span key={i} className="w-full max-w-[44px] text-center">
              {d.label}
            </span>
          ))}
        </div>

        {/* Table view for screen readers. */}
        <table className="sr-only">
          <caption>Deployments per day, last 7 days</caption>
          <thead>
            <tr><th>Day</th><th>Successful</th><th>Failed</th></tr>
          </thead>
          <tbody>
            {days.map((d, i) => (
              <tr key={i}><td>{d.label}</td><td>{d.ok}</td><td>{d.failed}</td></tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}

/* ---------------- Infrastructure ---------------- */

export function InfraPanel({ sys, platform, apps, onOpen }) {
  const ramPct = percent(sys?.u_ram, sys?.t_ram);
  const running = (apps || []).filter((a) => a.status === "live").length;
  const healthy = platform?.runtime?.reachable && (!platform?.proxy?.enabled || platform?.proxy?.reachable);

  return (
    <div className="panel flex h-full flex-col">
      <PanelTitle
        onOpen={onOpen}
        right={
          <span className={`flex items-center gap-2 ${healthy ? "text-ok" : "text-warn"}`}>
            <span className="dot" /> {healthy ? "Healthy" : "Degraded"}
          </span>
        }
      >
        Infrastructure
      </PanelTitle>
      <div className="flex-1 space-y-5 px-5 py-5 text-[12px]">
        <Row label="Memory" value={sys ? `${mbToGB(sys.u_ram)} / ${mbToGB(sys.t_ram)}` : "—"} pct={ramPct} />
        <Row label="Containers live" value={`${running} / ${(apps || []).length}`} pct={percent(running, (apps || []).length)} />
        <Row label="CPU cores" value={sys?.cores ?? "—"} pct={sys ? 100 : 0} />
      </div>
      <div className="flex items-center justify-between border-t border-line px-5 py-3 text-[11px]">
        <span className="flex items-center gap-2 text-muted">
          <Icon.Server size={12} /> {sys?.hostname || "host"}
        </span>
        <span className="text-ok">
          {sys?.os}/{sys?.architecture}
        </span>
      </div>
    </div>
  );
}

function Row({ label, value, pct }) {
  return (
    <div>
      <div className="mb-2 flex justify-between">
        <span className="text-muted">{label}</span>
        <span className="text-ink">{value}</span>
      </div>
      <Meter value={pct} />
    </div>
  );
}

/* ---------------- Live activity ---------------- */

const toneText = { ok: "text-ok", warn: "text-warn", err: "text-err", muted: "text-muted" };

function eventText(d) {
  switch (d.status) {
    case "live":
      return `Deployment is live`;
    case "failed":
      return `Failed: ${(d.error || "").slice(0, 48)}`;
    case "stopped":
      return "Stopped";
    default:
      return `${statusInfo(d.status).label}…`;
  }
}

export function LiveActivity({ deployments, onOpen, onSelect, limit = 4 }) {
  const items = (deployments || []).slice(0, limit);
  return (
    <div className="panel flex h-full flex-col">
      <PanelTitle
        onOpen={onOpen}
        right={
          <span className="flex items-center gap-2 border border-ok/40 bg-ok/10 px-2 py-0.5 text-ok">
            <span className="dot dot-live" />
            LIVE
          </span>
        }
      >
        Live activity
      </PanelTitle>
      <div className="flex-1 space-y-3 px-5 py-4 text-[12px]">
        {items.length === 0 && <p className="text-muted">No deployments yet. Hit Deploy on a repo to see events here.</p>}
        {items.map((d, i) => (
          <button
            key={d.id}
            onClick={() => onSelect?.(d)}
            className="rise grid w-full grid-cols-[72px_1fr] gap-x-3 text-left transition hover:translate-x-0.5"
            style={{ "--i": i }}
          >
            <span className="text-faint">{clock(d.finishedAt || d.startedAt)}</span>
            <span className="truncate text-ink">{d.app}</span>
            <span />
            <span className={`truncate ${toneText[statusInfo(d.status).tone]}`}>{eventText(d)}</span>
          </button>
        ))}
      </div>
      <button
        onClick={onOpen}
        className="flex items-center justify-between border-t border-line px-5 py-3 text-[11px] text-muted transition hover:text-ink"
      >
        <span className="flex items-center gap-2">
          <span className="text-accent-text">&gt;_</span> View all logs
        </span>
        <Icon.Arrow size={11} />
      </button>
    </div>
  );
}

/* ---------------- Projects table ---------------- */

export function ProjectsTable({ apps, deployments, onImport, refetch }) {
  const [filter, setFilter] = useState("");
  const [redeploy, setRedeploy] = useState(null);
  const [logsFor, setLogsFor] = useState(null);
  const [busy, setBusy] = useState(null);
  const list = (apps || []).filter((a) => a.name.includes(filter.toLowerCase()) || (a.domain || "").includes(filter.toLowerCase()));

  const stop = async (app) => {
    setBusy(app.name);
    try {
      await postJSON(`/api/v1/apps/${app.name}/stop`);
      refetch?.();
    } catch (err) {
      alert(err.message);
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="panel">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-line px-5 py-4">
        <div className="flex items-center gap-3">
          <h3 className="font-display text-[15px] font-semibold text-ink">Your projects</h3>
          <span className="border border-line px-2 py-0.5 text-[11px] text-muted">{(apps || []).length}</span>
        </div>
        <div className="flex items-center gap-3">
          <div className="flex w-56 items-center gap-2 border border-line bg-bg px-3 py-2 text-[12px]">
            <Icon.Search size={12} className="text-muted" />
            <input
              value={filter}
              onInput={(e) => setFilter(e.currentTarget.value)}
              placeholder="Filter projects..."
              className="w-full bg-transparent text-ink outline-none placeholder:text-faint"
            />
          </div>
          {onImport && (
            <button onClick={onImport} className="btn-ghost px-4 py-2 text-[12px]">
              <Icon.Github size={13} /> Import repo
            </button>
          )}
        </div>
      </div>

      <div className="overflow-x-auto">
        <table className="w-full min-w-[860px] border-collapse text-[12px]">
          <thead>
            <tr className="text-left text-[10px] uppercase tracking-wider text-faint">
              <th className="px-5 py-3 font-normal">Project</th>
              <th className="px-3 py-3 font-normal">Status</th>
              <th className="px-3 py-3 font-normal">Latest deployment</th>
              <th className="px-3 py-3 font-normal">Branch</th>
              <th className="px-3 py-3 font-normal">Updated</th>
              <th className="px-5 py-3 text-right font-normal">Actions</th>
            </tr>
          </thead>
          <tbody>
            {list.length === 0 && (
              <tr>
                <td colSpan={6} className="px-5 py-10 text-center text-muted">
                  Nothing deployed yet. {onImport ? "Import a repo to launch your first project." : ""}
                </td>
              </tr>
            )}
            {list.map((a, i) => {
              const busyApp = statusInfo(a.status).busy;
              return (
                <tr
                  key={a.name}
                  style={{ "--i": i }}
                  className={`rise border-t border-line transition-colors hover:bg-panel-2 ${busyApp ? "bg-warn/5 outline outline-1 -outline-offset-1 outline-warn/40" : ""}`}
                >
                  <td className="px-5 py-3.5">
                    <div className="flex items-center gap-3">
                      <span className="flex h-8 w-8 items-center justify-center border border-line bg-panel-2 text-muted">
                        <Icon.Globe size={14} />
                      </span>
                      <div className="min-w-0">
                        <p className="flex items-center gap-2 truncate text-ink">
                          {a.name}
                          {a.prNumber > 0 && <span className="border border-accent/40 px-1 text-[9px] text-accent-text">PR #{a.prNumber}</span>}
                        </p>
                        {a.publicUrl ? (
                          <a href={a.publicUrl} target="_blank" rel="noreferrer" className="text-[11px] text-muted hover:text-accent-text">
                            {a.domain}
                          </a>
                        ) : (
                          <p className="text-[11px] text-faint">{a.domain}</p>
                        )}
                      </div>
                    </div>
                  </td>
                  <td className="px-3 py-3.5">
                    <StatusBadge status={a.status} />
                  </td>
                  <td className="px-3 py-3.5">
                    <p className="max-w-[240px] truncate text-ink">{a.commitMessage || "—"}</p>
                    <p className="text-[11px] text-faint">{a.commit || ""}</p>
                  </td>
                  <td className="px-3 py-3.5 text-muted">
                    <span className="flex items-center gap-2">
                      <Icon.Branch size={13} /> {a.branch}
                    </span>
                  </td>
                  <td className="px-3 py-3.5 text-muted">{timeAgo(a.updatedAt)}</td>
                  <td className="px-5 py-3.5">
                    <div className="flex items-center justify-end gap-2">
                      <Link
                        to={`/build?app=${encodeURIComponent(a.parent || a.name)}`}
                        title="Launch control: pick a commit, roll back, runtime logs, settings"
                        className="border border-transparent p-1.5 text-muted transition hover:border-line hover:text-ink"
                      >
                        <Icon.Terminal size={13} />
                      </Link>
                      <IconBtn title="Build logs" onClick={() => setLogsFor(a.lastDeploymentId)} disabled={!a.lastDeploymentId}>
                        <Icon.Logs size={13} />
                      </IconBtn>
                      <IconBtn title="Redeploy" onClick={() => setRedeploy(a)} disabled={busyApp}>
                        <Icon.Refresh size={13} />
                      </IconBtn>
                      <IconBtn title="Stop" onClick={() => stop(a)} disabled={a.status !== "live" || busy === a.name}>
                        <Icon.Stop size={12} />
                      </IconBtn>
                      {a.publicUrl && (
                        <a href={a.publicUrl} target="_blank" rel="noreferrer" title="Open" className="p-1.5 text-accent-text transition hover:-translate-y-0.5">
                          <Icon.Arrow size={14} />
                        </a>
                      )}
                    </div>
                  </td>
                </tr>
              );
            })}
          </tbody>
        </table>
      </div>

      <DeployModal repo={redeploy} onClose={() => { setRedeploy(null); refetch?.(); }} />
      {logsFor && <LogsModal id={logsFor} deployments={deployments} onClose={() => setLogsFor(null)} />}
    </div>
  );
}

function IconBtn({ children, ...rest }) {
  return (
    <button
      {...rest}
      className="border border-transparent p-1.5 text-muted transition hover:border-line hover:text-ink disabled:pointer-events-none disabled:opacity-30"
    >
      {children}
    </button>
  );
}

/* ---------------- Logs inspector ---------------- */

export function LogsModal({ id, deployments, onClose }) {
  const d = (deployments || []).find((x) => x.id === id);
  return (
    <Modal eyebrow="BUILD STREAM" title="Live build logs" subtitle={d ? `${d.app}  /  ${d.domain}  /  ${d.id}` : id} onClose={onClose}>
      <DeploymentProgress id={id} />
    </Modal>
  );
}
