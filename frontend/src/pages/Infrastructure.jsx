import { Icon, Meter, Modal } from "../components/ui";
import { useApps, usePlatform, useSysInfo } from "../hooks/usePlatform";
import { mbToGB, percent } from "../lib/format";

function Body() {
  const { data: sys } = useSysInfo();
  const { data: platform } = usePlatform();
  const { data: apps } = useApps();
  const ramPct = percent(sys?.u_ram, sys?.t_ram);

  const components = [
    { name: "Docker engine", c: platform?.runtime, detail: "Builds images, runs containers" },
    { name: "Caddy proxy", c: platform?.proxy, detail: "Routes *.domain → container port" },
    { name: "GitHub App", c: platform?.github, detail: "Lists & clones repositories" },
  ];

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-1 gap-4 md:grid-cols-3">
        <Tile label="CPU" value={`${sys?.cores ?? "—"} cores`} note={`${sys?.os || ""} / ${sys?.architecture || ""}`} pct={100} />
        <Tile label="Memory" value={sys ? `${mbToGB(sys.u_ram)} / ${mbToGB(sys.t_ram)}` : "—"} note={`${ramPct}% utilized`} pct={ramPct} />
        <Tile
          label="Containers"
          value={`${(apps || []).filter((a) => a.status === "live").length} / ${(apps || []).length}`}
          note="live / total apps"
          pct={percent((apps || []).filter((a) => a.status === "live").length, (apps || []).length)}
        />
      </div>

      <div>
        <p className="mb-3 text-[11px] text-muted">PLATFORM COMPONENTS</p>
        <div className="panel">
          {components.map(({ name, c, detail }, i) => {
            const ok = c?.reachable;
            const off = c && !c.enabled;
            return (
              <div key={name} className={`grid grid-cols-[1.2fr_2fr_1fr] items-center gap-4 px-5 py-3.5 text-[12px] ${i ? "border-t border-line" : ""}`}>
                <span className="text-ink">{name}</span>
                <span className="truncate text-muted" title={c?.error}>
                  {c?.error || detail}
                </span>
                <span className={`flex items-center justify-end gap-2 ${off ? "text-muted" : ok ? "text-ok" : "text-err"}`}>
                  <span className="dot" /> {off ? "Disabled" : ok ? "Healthy" : "Unreachable"}
                </span>
              </div>
            );
          })}
        </div>
      </div>

      {sys?.gpus?.length > 0 && (
        <div>
          <p className="mb-3 text-[11px] text-muted">GPUS</p>
          <div className="panel">
            {sys.gpus.map((g, i) => (
              <div key={i} className={`flex justify-between px-5 py-3 text-[12px] ${i ? "border-t border-line" : ""}`}>
                <span className="text-ink">{g.product || "Unknown GPU"}</span>
                <span className="text-muted">{g.vendor}</span>
              </div>
            ))}
          </div>
        </div>
      )}

      <p className="flex items-center gap-2 text-[12px] text-ok">
        <Icon.Server size={13} /> {sys?.hostname} · traffic enters via Cloudflare Tunnel → Caddy :80 → 127.0.0.1:&lt;port&gt;
      </p>
    </div>
  );
}

function Tile({ label, value, note, pct }) {
  return (
    <div className="panel bg-panel-2 px-5 py-4">
      <p className="text-[12px] text-muted">{label}</p>
      <p className="mt-2 font-display text-[22px] font-semibold text-ink">{value}</p>
      <p className="mt-2 text-[11px] text-muted">{note}</p>
      <Meter value={pct} className="mt-3" />
    </div>
  );
}

// Inspector popup used from the Overview panel arrow.
export function InfraInspector({ onClose }) {
  const { data: platform } = usePlatform();
  return (
    <Modal
      eyebrow="INFRASTRUCTURE INSPECTOR"
      title="Infrastructure"
      subtitle={`local host  /  *.${platform?.baseDomain || ""}  /  single node`}
      onClose={onClose}
    >
      <Body />
    </Modal>
  );
}

export function Infrastructure() {
  return (
    <main className="mx-auto max-w-[1400px] px-6 py-7">
      <p className="eyebrow">// INFRASTRUCTURE</p>
      <h1 className="mb-6 mt-2 font-display text-[28px] font-semibold text-ink">Infrastructure</h1>
      <div className="rise panel p-6">
        <Body />
      </div>
    </main>
  );
}
