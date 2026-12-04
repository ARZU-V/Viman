import { useState } from "preact/hooks";
import { useApi } from "../hooks/useApi";
import { DeployModal } from "./DeployModal";
import { Icon } from "./ui";

// GitHub repositories the Viman GitHub App can see, each with a Deploy button.
export function Repolist({ onDeployed }) {
  const { data, error, loading, refetch } = useApi("/api/v1/repositories");
  const [deployTarget, setDeployTarget] = useState(null);

  if (loading) {
    return (
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2 lg:grid-cols-3">
        {[0, 1, 2].map((n) => (
          <div key={n} className="skeleton h-36 border border-line" />
        ))}
      </div>
    );
  }

  if (error && !data) {
    return (
      <div className="flex items-center justify-between border border-err/40 bg-err/10 p-4 text-[12px] text-err">
        <p>Failed to fetch repositories: {error}</p>
        <button onClick={refetch} className="btn-ghost px-3 py-1 text-[11px]">
          Retry
        </button>
      </div>
    );
  }

  return (
    <>
      <ul className="m-0 grid list-none grid-cols-1 gap-4 p-0 md:grid-cols-2 lg:grid-cols-3">
        {(data || []).map((item, i) => (
          <li
            key={item.id}
            style={{ "--i": i }}
            className="rise group panel relative flex flex-col justify-between overflow-hidden p-5 transition-all duration-300 hover:-translate-y-1 hover:border-accent/60"
          >
            {/* soft accent glow on hover */}
            <div className="pointer-events-none absolute -right-16 -top-16 h-40 w-40 rounded-full bg-accent/0 blur-2xl transition-colors duration-500 group-hover:bg-accent/15" />

            <div className="relative flex items-start justify-between gap-2">
              <div className="min-w-0">
                <h3 className="truncate font-display text-[15px] font-semibold text-ink">{item.name}</h3>
                <p className="mt-0.5 truncate text-[11px] text-muted">{item.fullName}</p>
              </div>
              <span
                className={`flex shrink-0 items-center gap-1 border px-1.5 py-0.5 text-[10px] uppercase tracking-wider ${
                  item.private ? "border-warn/30 bg-warn/10 text-warn" : "border-ok/30 bg-ok/10 text-ok"
                }`}
              >
                {item.private && <Icon.Lock size={9} />}
                {item.private ? "Private" : "Public"}
              </span>
            </div>

            <div className="relative mt-5 flex items-center justify-between gap-2 border-t border-line pt-4 text-[12px]">
              <span className="flex min-w-0 items-center gap-1.5 text-muted">
                <Icon.Branch size={13} className="text-accent-text" />
                <span className="truncate">{item.defaultBranch}</span>
              </span>
              <div className="flex shrink-0 items-center gap-3">
                <a href={item.htmlUrl} target="_blank" rel="noopener noreferrer" className="text-muted transition hover:text-ink">
                  <Icon.Github size={14} />
                </a>
                <button
                  onClick={() => setDeployTarget(item)}
                  className="btn-primary px-3.5 py-1.5 text-[11px] uppercase tracking-wider"
                >
                  <Icon.Rocket size={12} /> Deploy
                </button>
              </div>
            </div>
          </li>
        ))}
      </ul>

      <DeployModal
        repo={deployTarget}
        onClose={() => {
          setDeployTarget(null);
          onDeployed?.();
        }}
      />
    </>
  );
}
