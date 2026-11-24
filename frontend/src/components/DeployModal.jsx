import { useEffect, useState } from "preact/hooks";

export function DeployModal({ repo, onClose }) {
  const [tab, setTab] = useState("runtime"); // "runtime" | "podman"
  const [status, setStatus] = useState(null); // { type, message }
  const [busyAction, setBusyAction] = useState(null); // "build" | "start" | "stop" | null

  const [form, setForm] = useState({
    branch: repo?.defaultBranch || "main",
    port: 3000,
    env: "production",
    memory: "512m",
  });

  useEffect(() => {
    if (repo) {
      setForm((prev) => ({
        ...prev,
        branch: repo.defaultBranch || "main",
      }));
      setStatus(null);
    }
  }, [repo]);

  if (!repo) return null;

  const runRuntimeAction = async (action) => {
    setBusyAction(action);
    setStatus(null);
    try {
      const res = await fetch("/api/v1/runtime", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          name: repo.name,
          cloneUrl: repo.cloneUrl || repo.htmlUrl,
          branch: form.branch,
          containerPort: String(form.port || 80),
          action,
        }),
      });

      const body = await res.json();
      if (!res.ok || !body.ok) {
        throw new Error(body.error || `Action "${action}" failed (HTTP ${res.status})`);
      }

      if (action === "build") {
        setStatus({
          type: "ok",
          message: `Image ready: ${body.data?.imageTag || `${repo.name.toLowerCase()}:latest`}`,
        });
      } else if (action === "stop") {
        setStatus({
          type: "ok",
          message: `Stopped container: ${body.data?.containerId || repo.name}`,
        });
      } else if (action === "start") {
        const targetUrl = body.data?.url;
        if (targetUrl) {
          setStatus({ type: "ok", message: `Redirecting to ${targetUrl}...` });
          window.location.assign(targetUrl);
        } else {
          setStatus({
            type: "ok",
            message: `Started container: ${body.data?.containerId || "n/a"}`,
          });
        }
      }
    } catch (err) {
      setStatus({ type: "err", message: err.message });
    } finally {
      setBusyAction(null);
    }
  };

  const deployViaPodman = async () => {
    setBusyAction("podman");
    setStatus(null);
    try {
      const res = await fetch("/api/v1/deploy/podman", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          repoId: repo.id,
          fullName: repo.fullName,
          branch: form.branch,
          port: form.port,
        }),
      });
      const body = await res.json();
      if (!res.ok) throw new Error(body.error || `HTTP ${res.status}`);
      setStatus({
        type: "ok",
        message: body.containerId
          ? `Podman container started: ${body.containerId}`
          : "Podman deploy triggered.",
      });
    } catch (err) {
      setStatus({ type: "err", message: err.message });
    } finally {
      setBusyAction(null);
    }
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-black/70 backdrop-blur-sm font-mono"
      onClick={onClose}
    >
      <div
        className="relative w-full max-w-lg bg-[#121212] border border-neutral-800 shadow-2xl"
        onClick={(e) => e.stopPropagation()}
      >
        {/* Header */}
        <div className="flex items-center justify-between px-5 py-3 border-b border-neutral-800">
          <div className="min-w-0">
            <h2 className="text-white text-sm font-semibold truncate">
              Deploy · {repo.name}
            </h2>
            <p className="text-neutral-500 text-[11px] truncate">{repo.fullName}</p>
          </div>
          <button
            onClick={onClose}
            className="text-neutral-500 hover:text-white transition-colors text-lg leading-none px-2"
            aria-label="Close"
          >
            ×
          </button>
        </div>

        {/* Tabs */}
        <div className="flex border-b border-neutral-800 text-xs">
          <TabButton active={tab === "runtime"} onClick={() => setTab("runtime")}>
            Docker Runtime
          </TabButton>
          <TabButton active={tab === "podman"} onClick={() => setTab("podman")}>
            Podman CLI
          </TabButton>
        </div>

        {/* Body */}
        <div className="p-5 space-y-4 text-xs">
          {tab === "runtime" && (
            <>
              <Field label="Branch">
                <input
                  value={form.branch}
                  onInput={(e) => setForm({ ...form, branch: e.currentTarget.value })}
                  className="input"
                />
              </Field>
              <Field label="Container Port">
                <input
                  type="number"
                  value={form.port}
                  onInput={(e) => setForm({ ...form, port: Number(e.currentTarget.value) })}
                  className="input"
                />
              </Field>
              <Field label="Environment">
                <select
                  value={form.env}
                  onChange={(e) => setForm({ ...form, env: e.currentTarget.value })}
                  className="input"
                >
                  <option value="production">production</option>
                  <option value="staging">staging</option>
                  <option value="development">development</option>
                </select>
              </Field>
              <Field label="Memory limit">
                <input
                  value={form.memory}
                  onInput={(e) => setForm({ ...form, memory: e.currentTarget.value })}
                  className="input"
                />
              </Field>

              <div className="grid grid-cols-3 gap-2 pt-1">
                <button
                  disabled={!!busyAction}
                  onClick={() => runRuntimeAction("build")}
                  className="px-3 py-2 text-xs border border-neutral-700 text-neutral-200 hover:border-orange-500 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
                >
                  {busyAction === "build" ? "Building…" : "Build Image"}
                </button>

                <button
                  disabled={!!busyAction}
                  onClick={() => runRuntimeAction("start")}
                  className="px-3 py-2 text-xs font-semibold border border-orange-500/60 bg-orange-500/15 text-orange-400 hover:bg-orange-500/25 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
                >
                  {busyAction === "start" ? "Starting…" : "Start & Open"}
                </button>

                <button
                  disabled={!!busyAction}
                  onClick={() => runRuntimeAction("stop")}
                  className="px-3 py-2 text-xs border border-red-900/70 text-red-400 hover:bg-red-950/30 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
                >
                  {busyAction === "stop" ? "Stopping…" : "Stop"}
                </button>
              </div>
            </>
          )}

          {tab === "podman" && (
            <div className="space-y-3">
              <p className="text-neutral-400 leading-relaxed">
                Runs the repo directly through the Go backend, which executes
                the Podman CLI on the host:
              </p>
              <pre className="bg-black border border-neutral-800 p-3 text-[11px] text-emerald-400 overflow-x-auto">
{`podman build -t ${repo.name.toLowerCase()} ./${repo.name}
podman run -d --name ${repo.name.toLowerCase()} \\
  -p ${form.port}:${form.port} \\
  --memory=${form.memory} \\
  ${repo.name.toLowerCase()}`}
              </pre>
              <p className="text-neutral-500 text-[11px]">
                Endpoint: <code className="text-orange-400">POST /api/v1/deploy/podman</code>
              </p>
            </div>
          )}

          {status && (
            <div
              className={`p-2 border text-[11px] break-all ${
                status.type === "ok"
                  ? "bg-emerald-950/30 border-emerald-900/50 text-emerald-400"
                  : "bg-red-950/30 border-red-900/50 text-red-400"
              }`}
            >
              {status.message}
            </div>
          )}
        </div>

        {/* Footer */}
        <div className="flex items-center justify-end gap-2 px-5 py-3 border-t border-neutral-800">
          <button
            onClick={onClose}
            className="px-3 py-1.5 text-xs text-neutral-400 border border-neutral-800 hover:bg-neutral-900 transition-colors"
          >
            Close
          </button>
          {tab === "podman" && (
            <button
              onClick={deployViaPodman}
              disabled={!!busyAction}
              className="px-4 py-1.5 text-xs font-semibold uppercase tracking-wider text-black bg-orange-500 hover:bg-orange-400 disabled:opacity-50 disabled:cursor-not-allowed transition-colors"
            >
              {busyAction === "podman" ? "Deploying…" : "Deploy"}
            </button>
          )}
        </div>
      </div>

      <style>{`
        .input {
          width: 100%;
          background: #0a0a0a;
          border: 1px solid #262626;
          padding: 6px 10px;
          color: #e5e5e5;
          font-size: 11px;
          outline: none;
        }
        .input:focus { border-color: rgba(249,115,22,0.5); }
      `}</style>
    </div>
  );
}

function TabButton({ active, onClick, children }) {
  return (
    <button
      onClick={onClick}
      className={`px-4 py-2.5 uppercase tracking-wider transition-colors border-b-2 ${
        active
          ? "text-orange-500 border-orange-500"
          : "text-neutral-500 border-transparent hover:text-neutral-300"
      }`}
    >
      {children}
    </button>
  );
}

function Field({ label, children }) {
  return (
    <label className="block">
      <span className="block text-neutral-500 text-[10px] uppercase tracking-wider mb-1">
        {label}
      </span>
      {children}
    </label>
  );
}