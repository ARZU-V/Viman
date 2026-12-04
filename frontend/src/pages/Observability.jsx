import { useState } from "preact/hooks";
import { DeploymentProgress } from "../components/DeploymentProgress";
import { LiveActivity } from "../components/dashboard";
import { useDeployments } from "../hooks/usePlatform";

// Live build stream of whichever deployment is selected (latest by default).
export function Observability() {
  const { data: deployments } = useDeployments();
  const [selected, setSelected] = useState(null);
  const list = deployments || [];
  const id = selected || list[0]?.id;

  return (
    <main className="mx-auto max-w-[1400px] space-y-6 px-6 py-7">
      <div className="rise">
        <p className="eyebrow">// BUILD STREAM</p>
        <h1 className="mt-2 font-display text-[28px] font-semibold text-ink">Live build logs</h1>
      </div>
      <div className="grid grid-cols-1 gap-5 lg:grid-cols-[340px_1fr]">
        <LiveActivity deployments={list} limit={14} onSelect={(d) => setSelected(d.id)} />
        <div className="panel p-5">
          {id ? <DeploymentProgress key={id} id={id} /> : <p className="text-[12px] text-muted">No deployments yet.</p>}
        </div>
      </div>
    </main>
  );
}
