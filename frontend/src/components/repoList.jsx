import { useState } from "preact/hooks";
import { useApi } from "../hooks/useApi";
import { DeployModal } from "./DeployModal";

export function Repolist() {
  const { data, error, loading, refetch } = useApi("/api/v1/repositories", {
    refreshMs: 5000000,
  });

  const [deployTarget, setDeployTarget] = useState(null); // repo object | null

  if (loading) {
    return (
      <div className="py-1 grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4 font-mono">
        {[1, 2, 3].map((n) => (
          <div
            key={n}
            className="bg-[#121212] border border-neutral-800 p-5 h-36 animate-pulse"
          />
        ))}
      </div>
    );
  }

  if (error && !data) {
    return (
      <div className="p-4 bg-red-950/20 border border-red-900/50 text-red-400 font-mono text-xs flex items-center justify-between">
        <p>Failed to fetch repositories.</p>
        <button
          onClick={refetch}
          className="px-3 py-1 border border-red-900/50 hover:bg-red-900/20 transition-colors"
        >
          Retry
        </button>
      </div>
    );
  }

  const repositories = data || [];

  return (
    <>
      <ul className="py-1 grid grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-4 font-mono list-none p-0 m-0">
        {repositories.map((item) => (
          <li
            key={item.id}
            className="group relative bg-[#121212] border border-neutral-800 p-5 flex flex-col justify-between transition-all duration-300 hover:-translate-y-1 hover:border-orange-500/50 overflow-hidden"
          >
            {/* Glossy sheen effect on hover */}
            <div className="absolute inset-0 from-orange-500/0 via-orange-500/5 to-transparent opacity-0 group-hover:opacity-100 transition-opacity duration-300 pointer-events-none" />

            {/* Top section: Name & Privacy Badge */}
            <div className="flex items-start justify-between gap-2 relative z-10">
              <div className="min-w-0">
                <h3 className="text-white text-sm font-semibold tracking-wide truncate">
                  {item.name}
                </h3>
                <p className="text-neutral-500 text-xs mt-0.5 truncate">
                  {item.fullName}
                </p>
              </div>

              <span
                className={`shrink-0 text-[10px] px-1.5 py-0.5 border uppercase tracking-wider ${
                  item.private
                    ? "bg-amber-500/10 text-amber-500 border-amber-500/20"
                    : "bg-emerald-500/10 text-emerald-500 border-emerald-500/20"
                }`}
              >
                {item.private ? "Private" : "Public"}
              </span>
            </div>

            {/* Bottom section: Branch & Actions */}
            <div className="flex items-center justify-between pt-4 border-t border-neutral-800/80 mt-4 text-xs text-neutral-400 relative z-10 gap-2">
              <div className="flex items-center space-x-1.5 min-w-0">
                <svg
                  className="w-3.5 h-3.5 text-orange-500 shrink-0"
                  fill="none"
                  stroke="currentColor"
                  viewBox="0 0 24 24"
                >
                  <path
                    strokeLinecap="round"
                    strokeLinejoin="round"
                    strokeWidth="2"
                    d="M8 7v8a2 2 0 002 2h6M8 7V5a2 2 0 012-2h4.586a1 1 0 01.707.293l4.414 4.414a1 1 0 01.293.707V15a2 2 0 01-2 2h-2"
                  />
                </svg>
                <span className="text-neutral-300 truncate">{item.defaultBranch}</span>
              </div>

              <div className="flex items-center gap-2 shrink-0">
                {/* NEW: Fancy Deploy button */}
                <DeployButton onClick={() => setDeployTarget(item)} />

                <a
                  href={item.htmlUrl}
                  target="_blank"
                  rel="noopener noreferrer"
                  className="text-orange-500 opacity-0 group-hover:opacity-100 transition-opacity duration-200 flex items-center space-x-1"
                >
                  <span>View</span>
                  <span>→</span>
                </a>
              </div>
            </div>
          </li>
        ))}
      </ul>

      {/* Deploy modal — rendered once, controlled by state */}
      <DeployModal
        repo={deployTarget}
        onClose={() => setDeployTarget(null)}
      />
    </>
  );
}

/* ---------------- Fancy Deploy Button ---------------- */

function DeployButton({ onClick }) {
  return (
    <button
      onClick={onClick}
      title="Deploy this repository"
      className="
        relative inline-flex items-center gap-1.5 px-2.5 py-1
        text-[10px] uppercase tracking-wider font-semibold
        text-orange-400 border border-orange-500/30
        bg-orange-500/5
        opacity-0 group-hover:opacity-100
        translate-y-1 group-hover:translate-y-0
        transition-all duration-300
        hover:bg-orange-500/15 hover:border-orange-500/60
        hover:shadow-[0_0_12px_-2px_rgba(249,115,22,0.5)]
        active:scale-95
        overflow-hidden
      "
    >
      {/* animated shimmer sweep */}
      <span className="absolute inset-0 -translate-x-full hover:translate-x-full bg-gradient-to-r from-transparent via-orange-500/20 to-transparent transition-transform duration-700" />

      {/* rocket icon */}
      <svg
        className="w-3 h-3 relative z-10"
        fill="none"
        stroke="currentColor"
        viewBox="0 0 24 24"
      >
        <path
          strokeLinecap="round"
          strokeLinejoin="round"
          strokeWidth="2"
          d="M5 13l4 4L19 7"
        />
      </svg>
      <span className="relative z-10">Deploy</span>
    </button>
  );
}