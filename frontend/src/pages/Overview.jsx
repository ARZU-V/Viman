import { useState } from "preact/hooks";
import { useNavigate } from "react-router-dom";
import { PixelScene } from "../components/PixelScene";
import {
  DeployActivityChart,
  InfraPanel,
  LiveActivity,
  LogsModal,
  ProjectsTable,
  StatCard,
} from "../components/dashboard";
import { InfraInspector } from "./Infrastructure";
import { Icon } from "../components/ui";
import { useApps, useDeployments, usePlatform, useSysInfo } from "../hooks/usePlatform";
import { useTheme } from "../theme/ThemeContext";

export function Overview() {
  const navigate = useNavigate();
  const { theme } = useTheme();
  const { data: apps, refetch: refetchApps } = useApps();
  const { data: deployments } = useDeployments();
  const { data: platform } = usePlatform();
  const { data: sys } = useSysInfo();
  const [infraOpen, setInfraOpen] = useState(false);
  const [logsFor, setLogsFor] = useState(null);

  const appList = apps || [];
  const deployList = deployments || [];
  const live = appList.filter((a) => a.status === "live").length;
  const weekAgo = Date.now() - 7 * 86400000;
  const thisWeek = deployList.filter((d) => new Date(d.startedAt).getTime() > weekAgo);
  const finished = thisWeek.filter((d) => d.status === "live" || d.status === "failed" || d.status === "stopped");
  const successRate = finished.length
    ? Math.round((finished.filter((d) => d.status !== "failed").length / finished.length) * 100)
    : null;

  return (
    <main className="mx-auto max-w-[1400px] space-y-6 px-6 py-7">
      {/* Hero */}
      <section className="grid grid-cols-1 items-center gap-6 lg:grid-cols-[1fr_auto_1fr]">
        <div className="rise">
          <p className="eyebrow">// MISSION CONTROL</p>
          <h1 className="mt-3 font-display text-[34px] font-semibold leading-none text-ink">
            Ready for liftoff<span className="text-accent">.</span>
          </h1>
          <p className="mt-4 text-[13px] text-muted">Your projects. Your infrastructure. One launchpad.</p>
          <p className="mt-3 flex items-center gap-2 text-[11px] text-faint">
            <Icon.Arrow size={10} /> Select a panel to explore · {theme.name}
          </p>
        </div>
        <button onClick={() => navigate("/projects")} className="rise btn-primary px-6 py-3 text-[13px]" style={{ "--i": 2 }}>
          <Icon.Plus size={15} /> New project
        </button>
        <div className="rise h-[130px] lg:-mr-4" style={{ "--i": 3 }}>
          <PixelScene />
        </div>
      </section>

      {/* Stats */}
      <section className="grid grid-cols-2 gap-5 lg:grid-cols-4">
        <StatCard i={0} icon={Icon.Box} label="Projects" value={appList.length} note={`${live} live`} />
        <StatCard
          i={1}
          icon={Icon.Rocket}
          label="Deployments"
          value={deployList.length}
          note={`${thisWeek.length} this week`}
        />
        <StatCard
          i={2}
          icon={Icon.Server}
          label="Services online"
          value={`${live} / ${appList.length}`}
          note={live === appList.length ? "All systems healthy" : "Some stopped"}
          noteTone={live === appList.length ? "text-ok" : "text-warn"}
        />
        <StatCard
          i={3}
          icon={Icon.Pulse}
          label="Success rate"
          value={successRate === null ? "—" : `${successRate}%`}
          note="Last 7 days"
          noteTone="text-muted"
        />
      </section>

      {/* Panels */}
      <section className="grid grid-cols-1 gap-5 lg:grid-cols-[1.25fr_1fr_1fr]">
        <div className="rise" style={{ "--i": 4 }}>
          <DeployActivityChart deployments={deployList} onOpen={() => navigate("/deployments")} />
        </div>
        <div className="rise" style={{ "--i": 5 }}>
          <InfraPanel sys={sys} platform={platform} apps={appList} onOpen={() => setInfraOpen(true)} />
        </div>
        <div className="rise" style={{ "--i": 6 }}>
          <LiveActivity
            deployments={deployList}
            onOpen={() => navigate("/observability")}
            onSelect={(d) => setLogsFor(d.id)}
          />
        </div>
      </section>

      <ProjectsTable
        apps={appList}
        deployments={deployList}
        refetch={refetchApps}
        onImport={() => navigate("/projects")}
      />

      {/* Platform strip (replaces the design's "workspace usage" bar) */}
      <section className="panel grid grid-cols-1 gap-4 px-5 py-4 text-[12px] md:grid-cols-4">
        <Strip label="BASE DOMAIN" value={`*.${platform?.baseDomain || "—"}`} />
        <Strip label="EDGE" value="Cloudflare Tunnel" />
        <Strip
          label="PROXY"
          value={platform?.proxy?.reachable ? "Caddy · connected" : "Caddy · offline"}
          tone={platform?.proxy?.reachable ? "text-ok" : "text-warn"}
        />
        <Strip
          label="RUNTIME"
          value={platform?.runtime?.reachable ? "Docker · connected" : "Docker · offline"}
          tone={platform?.runtime?.reachable ? "text-ok" : "text-warn"}
        />
      </section>

      {infraOpen && <InfraInspector onClose={() => setInfraOpen(false)} />}
      {logsFor && <LogsModal id={logsFor} deployments={deployList} onClose={() => setLogsFor(null)} />}
    </main>
  );
}

function Strip({ label, value, tone = "text-ink" }) {
  return (
    <div className="md:border-l md:border-line md:pl-4 md:first:border-l-0 md:first:pl-0">
      <p className="text-[10px] text-muted">{label}</p>
      <p className={`mt-1 ${tone}`}>{value}</p>
    </div>
  );
}
