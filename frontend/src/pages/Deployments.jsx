import { useState } from "preact/hooks";
import { DeployActivityChart, LogsModal } from "../components/dashboard";
import { Icon, StatusBadge } from "../components/ui";
import { useDeployments } from "../hooks/usePlatform";
import { clock, duration, timeAgo } from "../lib/format";

export function Deployments() {
  const { data: deployments } = useDeployments();
  const [logsFor, setLogsFor] = useState(null);
  const list = deployments || [];

  return (
    <main className="mx-auto max-w-[1400px] space-y-6 px-6 py-7">
      <div className="rise">
        <p className="eyebrow">// DEPLOYMENT INSPECTOR</p>
        <h1 className="mt-2 font-display text-[28px] font-semibold text-ink">Deployments</h1>
      </div>

      <DeployActivityChart deployments={list} tall />

      <div className="panel">
        {list.length === 0 && <p className="px-5 py-10 text-center text-[12px] text-muted">No deployments yet.</p>}
        {list.map((d, i) => (
          <button
            key={d.id}
            onClick={() => setLogsFor(d.id)}
            style={{ "--i": Math.min(i, 12) }}
            className={`rise grid w-full grid-cols-[110px_1.2fr_1.6fr_90px_100px_24px] items-center gap-4 px-5 py-3.5 text-left text-[12px] transition-colors hover:bg-panel-2 ${i ? "border-t border-line" : ""}`}
          >
            <StatusBadge status={d.status} />
            <span className="min-w-0">
              <span className="block truncate text-ink">{d.app}</span>
              <span className="block truncate text-[11px] text-faint">{d.domain}</span>
            </span>
            <span className="min-w-0">
              <span className="block truncate text-ink">{d.commitMessage || (d.status === "failed" ? d.error : "—")}</span>
              <span className="block text-[11px] text-faint">
                {d.commit || "·······"} · {d.branch}
              </span>
            </span>
            <span className="text-muted">{duration(d.startedAt, d.finishedAt)}</span>
            <span className="text-muted" title={clock(d.startedAt)}>
              {timeAgo(d.startedAt)}
            </span>
            <Icon.Arrow size={12} className="text-accent-text" />
          </button>
        ))}
      </div>

      {logsFor && <LogsModal id={logsFor} deployments={list} onClose={() => setLogsFor(null)} />}
    </main>
  );
}
