import { useEffect, useState } from "preact/hooks";
import { postJSON } from "../lib/api";
import { announceDeploy, claim, release } from "../lib/deployEvents";
import { usePlatform } from "../hooks/usePlatform";
import { DeploymentProgress, Spinner } from "./DeploymentProgress";
import { EnvEditor, envPayload, loadEnvRows } from "./EnvEditor";
import { LiftoffDialog } from "./LiftoffDialog";
import { Icon, Modal } from "./ui";

// Same rules as runtime.Slug in the backend, so the preview URL matches.
export function slugify(s) {
  return (s || "")
    .toLowerCase()
    .trim()
    .replace(/[^a-z0-9-]+/g, "-")
    .replace(/-{2,}/g, "-")
    .replace(/^-+|-+$/g, "")
    .slice(0, 63)
    .replace(/-+$/, "");
}

/**
 * Deploy a GitHub repository in one click:
 *   POST /api/v1/deploy → background pipeline (clone, build, start, route)
 *   → poll progress → https://<subdomain>.<baseDomain> is live.
 *
 * `repo` is a GitHub repository ({name, fullName, cloneUrl, defaultBranch})
 * or an existing app ({name, repo, cloneUrl, branch, containerPort, subdomain})
 * for redeploys.
 */
export function DeployModal({ repo, onClose }) {
  const { data: platform } = usePlatform();
  const baseDomain = platform?.baseDomain || "arjit.space";

  const [form, setForm] = useState(null);
  const [deployment, setDeployment] = useState(null);
  const [result, setResult] = useState(null);
  const [error, setError] = useState(null);
  const [submitting, setSubmitting] = useState(false);
  const [showLiftoff, setShowLiftoff] = useState(false);
  // env: rows for EnvEditor; null while loading or if loading failed, in
  // which case the deploy leaves the stored env untouched.
  const [env, setEnv] = useState(null);
  const [envError, setEnvError] = useState(null);

  // While this popup shows a deployment it "claims" it, so the global
  // watcher does not also toast / pop a dialog for it.
  // The component stays mounted when closed (repo = null), so release the
  // claim as soon as the popup closes, not only on unmount.
  useEffect(() => {
    if (!deployment || !repo) return;
    claim(deployment.id);
    return () => release(deployment.id);
  }, [deployment?.id, repo]);

  useEffect(() => {
    if (!repo) return;
    setForm({
      subdomain: repo.subdomain || slugify(repo.name),
      branch: repo.branch || repo.defaultBranch || "main",
      // Empty = let the backend use the Dockerfile's EXPOSE port.
      containerPort: String(repo.containerPort || "").replace("/tcp", ""),
    });
    setDeployment(null);
    setResult(null);
    setError(null);
    setShowLiftoff(false);
    setEnv(null);
    setEnvError(null);

    let cancelled = false;
    loadEnvRows(slugify(repo.name))
      .then((rows) => !cancelled && setEnv(rows))
      .catch((err) => !cancelled && setEnvError(err.message));
    return () => {
      cancelled = true;
    };
  }, [repo]);

  if (!repo || !form) return null;

  const sub = slugify(form.subdomain);
  const publicUrl = `https://${sub || "your-app"}.${baseDomain}`;

  const deploy = async () => {
    setSubmitting(true);
    setError(null);
    setResult(null);
    try {
      const d = await postJSON("/api/v1/deploy", {
        name: repo.name,
        repo: repo.fullName || repo.repo || repo.name,
        cloneUrl: repo.cloneUrl,
        branch: form.branch,
        containerPort: form.containerPort,
        subdomain: sub,
        // Omitted when env did not load, so stored values are not wiped.
        ...(env && { env: envPayload(env) }),
      });
      announceDeploy(d);
      setDeployment(d);
    } catch (err) {
      setError(err.message);
    } finally {
      setSubmitting(false);
    }
  };

  const proxyDown = platform?.proxy?.enabled && !platform?.proxy?.reachable;
  const runtimeDown = platform && !platform.runtime?.reachable;

  return (
    <>
      <Modal
        eyebrow="DEPLOY"
        title={repo.name}
        subtitle={`${repo.fullName || repo.repo || ""}  ·  ${form.branch}  →  ${sub}.${baseDomain}`}
        onClose={onClose}
        footer={
          deployment &&
          result?.status === "failed" && (
            <button
              onClick={deploy}
              className="btn-ghost px-4 py-2 text-[12px]"
            >
              <Icon.Refresh size={13} /> Retry
            </button>
          )
        }
      >
        {!deployment ? (
          <div className="space-y-5">
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
              <label className="block sm:col-span-3">
                <span className="mb-1.5 block text-[11px] text-muted">
                  Subdomain
                </span>
                <div className="flex items-stretch">
                  <input
                    value={form.subdomain}
                    onInput={(e) =>
                      setForm({ ...form, subdomain: e.currentTarget.value })
                    }
                    className="field"
                    spellcheck={false}
                  />
                  <span className="flex items-center border border-l-0 border-line bg-panel-2 px-3 text-[12px] text-muted">
                    .{baseDomain}
                  </span>
                </div>
              </label>
              <label className="block">
                <span className="mb-1.5 block text-[11px] text-muted">
                  Branch
                </span>
                <input
                  value={form.branch}
                  onInput={(e) =>
                    setForm({ ...form, branch: e.currentTarget.value })
                  }
                  className="field"
                />
              </label>
              <label className="block">
                <span className="mb-1.5 block text-[11px] text-muted">
                  Container port
                </span>
                <input
                  value={form.containerPort}
                  inputMode="numeric"
                  placeholder="auto (EXPOSE)"
                  onInput={(e) =>
                    setForm({ ...form, containerPort: e.currentTarget.value })
                  }
                  className="field"
                />
              </label>
              <div className="block">
                <span className="mb-1.5 block text-[11px] text-muted">
                  Build file
                </span>
                <div
                  className="field text-muted"
                  title="Uses the repo's Containerfile/Dockerfile. If there is none, Viman generates one with docker init, falling back to its built-in templates."
                >
                  Repo's own, or generated
                </div>
              </div>
            </div>

            {envError ? (
              <p className="border border-warn/40 bg-warn/10 px-4 py-3 text-[12px] text-warn">
                Could not load environment variables ({envError}). Deploying keeps the stored ones unchanged.
              </p>
            ) : (
              <EnvEditor rows={env || []} onChange={setEnv} loading={env === null} />
            )}

            <div className="panel flex items-center justify-between gap-4 bg-panel-2 px-4 py-3">
              <div className="flex items-center gap-3 text-[12px]">
                <Icon.Globe size={15} className="text-accent-text" />
                <span className="text-muted">Will be live at</span>
                <span className="text-ink">{publicUrl}</span>
              </div>
              <span className="text-[11px] text-faint">
                via Cloudflare Tunnel → Caddy
              </span>
            </div>

            {(runtimeDown || proxyDown) && (
              <div className="border border-warn/40 bg-warn/10 px-4 py-3 text-[12px] text-warn">
                {runtimeDown && (
                  <p>
                    Docker is not reachable:{" "}
                    {platform.runtime?.error || "start Docker Desktop"}.
                  </p>
                )}
                {proxyDown && (
                  <p>
                    Caddy admin API is not reachable, so the domain step will
                    fail. Start it with{" "}
                    <code className="text-ink">caddy run --resume</code>.
                  </p>
                )}
              </div>
            )}

            {error && (
              <div className="rise border border-err/50 bg-err/10 px-4 py-3 text-[12px]">
                <p className="font-semibold text-err">Launch aborted</p>
                <p className="mt-1 break-words text-ink/90">{error}</p>
              </div>
            )}

            {submitting && <PreflightPanel />}

            <div className="flex items-center justify-between gap-4">
              <p className="text-[11px] text-faint">
                You can close this popup; progress stays in the tracker at the
                bottom-right.
              </p>
              <button
                onClick={deploy}
                disabled={submitting || !sub || !repo.cloneUrl || (env === null && !envError)}
                className="btn-primary shrink-0 px-8 py-2.5 text-[13px]"
              >
                {submitting ? <Spinner /> : <Icon.Rocket size={15} />}
                {submitting
                  ? "Pre-flight checks…"
                  : error
                    ? "Try again"
                    : "Deploy"}
              </button>
            </div>
          </div>
        ) : (
          <div className="space-y-5">
            <DeploymentProgress
              key={deployment.id}
              id={deployment.id}
              onDone={(d) => {
                setResult(d);
                if (d.status === "live") setShowLiftoff(true);
              }}
            />
            {result?.status === "live" && <LiveCard domain={result.domain} />}
            {result?.status === "failed" && (
              <div className="border border-err/40 bg-err/10 px-4 py-3 text-[12px] text-err">
                {result.error}
              </div>
            )}
          </div>
        )}
      </Modal>
      {/* outside the Modal: its transform would clip a fixed-position child */}
      {showLiftoff && result?.status === "live" && (
        <LiftoffDialog
          app={repo.name}
          url={`https://${result.domain}`}
          onClose={() => setShowLiftoff(false)}
        />
      )}
    </>
  );
}

// Shown while POST /deploy runs the backend's pre-flight checks.
function PreflightPanel() {
  return (
    <div className="rise panel flex items-center gap-5 bg-panel-2 px-5 py-4">
      <span className="preflight-rocket text-accent">
        <Icon.Rocket size={26} />
      </span>
      <div className="text-[12px]">
        <p className="text-ink">T-minus… running pre-flight checks</p>
        <ul className="mt-1 space-y-0.5 text-muted">
          <li className="flex items-center gap-2">
            <Spinner className="text-accent" /> Docker engine responding
          </li>
          <li className="flex items-center gap-2">
            <Spinner className="text-accent" /> Caddy proxy reachable
          </li>
        </ul>
      </div>
    </div>
  );
}

function LiveCard({ domain }) {
  return (
    <div className="rise panel flex items-center justify-between gap-4 border-ok/40 bg-ok/5 px-5 py-4">
      <div>
        <p className="text-[11px] text-ok">// LIFTOFF</p>
        <p className="mt-1 font-display text-[18px] text-ink">
          Deployment is live.
        </p>
      </div>
      <a
        href={`https://${domain}`}
        target="_blank"
        rel="noreferrer"
        className="btn-primary px-5 py-2 text-[12px]"
      >
        Open {domain} <Icon.Arrow size={12} />
      </a>
    </div>
  );
}
