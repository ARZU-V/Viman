import { useEffect, useMemo, useRef, useState } from "preact/hooks";
import { useSearchParams } from "react-router-dom";
import { DeploymentProgress, Spinner } from "../components/DeploymentProgress";
import { slugify } from "../components/DeployModal";
import { EnvEditor, envPayload, loadEnvRows } from "../components/EnvEditor";
import { Icon, StatusBadge } from "../components/ui";
import { useApi } from "../hooks/useApi";
import { useApps, usePlatform } from "../hooks/usePlatform";
import { postJSON, sendJSON } from "../lib/api";
import { announceDeploy, claim, release } from "../lib/deployEvents";
import { clock, timeAgo } from "../lib/format";

const firstLine = (s) => (s || "").split("\n")[0];
const sameRepo = (a, b) => (a || "").toLowerCase() === (b || "").toLowerCase();

/**
 * Launch control: pick a repository, a branch and any commit in its history,
 * then build and ship exactly that commit with a zero-downtime swap. For an
 * app that already runs, the same page holds its history (with one-click
 * rollbacks), its runtime logs and its settings.
 */
export function Build() {
  const [params, setParams] = useSearchParams();
  const { data: repos } = useApi("/api/v1/repositories");
  const { data: apps, refetch: refetchApps } = useApps();

  // ?app=<name> opens an existing app; ?repo=<owner/name> a repository.
  const appParam = params.get("app");
  const fromApp = (apps || []).find((a) => a.name === appParam);
  const repoName = params.get("repo") || fromApp?.repo || "";
  const repo = useMemo(() => {
    const r = (repos || []).find((x) => sameRepo(x.fullName, repoName));
    if (r) return r;
    if (fromApp) {
      return { fullName: fromApp.repo, name: fromApp.repo.split("/").pop(), cloneUrl: fromApp.cloneUrl, defaultBranch: fromApp.branch };
    }
    return null;
  }, [repos, repoName, fromApp?.name]);

  const repoApps = (apps || []).filter((a) => repo && sameRepo(a.repo, repo.fullName) && !a.parent);
  const [target, setTarget] = useState(null); // app name, or "" for a new app
  const app = repoApps.find((a) => a.name === target) || null;
  useEffect(() => {
    // Default target: the app from the URL, else the repo's first app.
    setTarget(appParam && repoApps.some((a) => a.name === appParam) ? appParam : repoApps[0]?.name || "");
  }, [repo?.fullName, repoApps.length, appParam]);

  const [branch, setBranch] = useState("");
  useEffect(() => setBranch(app?.branch || repo?.defaultBranch || "main"), [repo?.fullName, app?.name]);
  const [commit, setCommit] = useState(null);
  useEffect(() => setCommit(null), [repo?.fullName, branch]);

  const pick = (r) => setParams({ repo: r.fullName });

  return (
    <main className="mx-auto max-w-[1500px] space-y-6 px-6 py-7">
      <div className="rise flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="eyebrow">// LAUNCH CONTROL</p>
          <h1 className="mt-2 font-display text-[28px] font-semibold text-ink">Build any commit</h1>
          <p className="mt-2 max-w-2xl text-[13px] text-muted">
            Pick a point in history and ship exactly that. The live site keeps serving until the new version passes its
            health check, then traffic switches over with no downtime.
          </p>
        </div>
        <SwapDiagram />
      </div>

      <div className="grid grid-cols-1 gap-6 xl:grid-cols-[280px_minmax(0,1fr)_420px]">
        <RepoRail repos={repos} apps={apps} selected={repo?.fullName} onSelect={pick} />

        {repo ? (
          <CommitTimeline
            repo={repo}
            branch={branch}
            setBranch={setBranch}
            liveCommit={app?.commit}
            selected={commit?.sha}
            onSelect={setCommit}
          />
        ) : (
          <div className="panel flex min-h-[420px] flex-col items-center justify-center gap-3 p-10 text-center">
            <Icon.Branch size={28} className="text-accent-text" />
            <p className="font-display text-[16px] text-ink">Choose a repository</p>
            <p className="max-w-sm text-[12px] text-muted">Its branches and commit history appear here. Any commit can be built and launched.</p>
          </div>
        )}

        <div className="space-y-6">
          {repo && (
            <LaunchPanel
              repo={repo}
              apps={repoApps}
              target={target}
              setTarget={setTarget}
              app={app}
              branch={branch}
              commit={commit}
              onLaunched={refetchApps}
            />
          )}
        </div>
      </div>

      {app && <AppOps app={app} previews={(apps || []).filter((a) => a.parent === app.name)} refetch={refetchApps} onDeleted={() => setParams({ repo: repo.fullName })} />}
    </main>
  );
}

/* ---------------- How the swap works ---------------- */

function SwapDiagram() {
  const box = "border px-2.5 py-1.5 text-[10px] uppercase tracking-wider";
  return (
    <div className="hidden items-center gap-2 text-faint lg:flex" title="Zero-downtime blue-green swap">
      <span className={`${box} border-ok/40 bg-ok/10 text-ok`}>
        <span className="dot dot-live mr-1.5" />v1 serving
      </span>
      <Icon.Right size={12} />
      <span className={`${box} border-warn/40 bg-warn/10 text-warn`}>v2 health check</span>
      <Icon.Right size={12} />
      <span className={`${box} border-accent/50 bg-accent/10 text-accent-text`}>switch</span>
      <Icon.Right size={12} />
      <span className={`${box} border-line text-muted`}>v1 drained</span>
    </div>
  );
}

/* ---------------- Repositories ---------------- */

function RepoRail({ repos, apps, selected, onSelect }) {
  const [q, setQ] = useState("");
  const list = (repos || []).filter((r) => r.fullName.toLowerCase().includes(q.toLowerCase()));
  const liveFor = (r) => (apps || []).filter((a) => sameRepo(a.repo, r.fullName) && !a.parent);

  return (
    <aside className="panel flex max-h-[720px] flex-col">
      <div className="border-b border-line p-3">
        <div className="flex items-center gap-2 border border-line bg-bg px-3 py-2 text-[12px]">
          <Icon.Search size={12} className="text-muted" />
          <input
            value={q}
            onInput={(e) => setQ(e.currentTarget.value)}
            placeholder="Search repositories…"
            className="w-full bg-transparent text-ink outline-none placeholder:text-faint"
          />
        </div>
      </div>
      <ul className="m-0 flex-1 list-none overflow-y-auto p-0">
        {!repos && [0, 1, 2, 3].map((n) => <li key={n} className="skeleton m-3 h-10" />)}
        {list.map((r) => {
          const deployed = liveFor(r);
          const active = sameRepo(r.fullName, selected);
          return (
            <li key={r.id}>
              <button
                onClick={() => onSelect(r)}
                className={`flex w-full items-center justify-between gap-2 border-l-2 px-4 py-2.5 text-left text-[12px] transition ${
                  active ? "border-l-accent bg-panel-2 text-ink" : "border-l-transparent text-muted hover:bg-panel-2 hover:text-ink"
                }`}
              >
                <span className="min-w-0">
                  <span className="block truncate">{r.name}</span>
                  <span className="block truncate text-[10px] text-faint">{r.fullName}</span>
                </span>
                {deployed.length > 0 && (
                  <span className={`shrink-0 ${deployed.some((a) => a.status === "live") ? "text-ok" : "text-faint"}`} title={deployed.map((a) => a.name).join(", ")}>
                    <span className={`dot ${deployed.some((a) => a.status === "live") ? "dot-live" : ""}`} />
                  </span>
                )}
              </button>
            </li>
          );
        })}
      </ul>
    </aside>
  );
}

/* ---------------- Branch + commit timeline ---------------- */

function useCommits(fullName, branch) {
  const [state, setState] = useState({ commits: [], more: false, loading: true, error: null, page: 1 });
  const load = (page) => {
    setState((s) => ({ ...s, loading: true, error: null }));
    fetch(`/api/v1/repositories/${fullName}/commits?branch=${encodeURIComponent(branch)}&page=${page}`)
      .then(async (res) => {
        const body = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(body.error || `HTTP ${res.status}`);
        return body;
      })
      .then((body) =>
        setState((s) => ({
          commits: page === 1 ? body.commits : [...s.commits, ...body.commits],
          more: body.more,
          loading: false,
          error: null,
          page,
        })),
      )
      .catch((err) => setState((s) => ({ ...s, loading: false, error: err.message })));
  };
  useEffect(() => {
    if (fullName && branch) load(1);
  }, [fullName, branch]);
  return { ...state, loadMore: () => load(state.page + 1), reload: () => load(1) };
}

function CommitTimeline({ repo, branch, setBranch, liveCommit, selected, onSelect }) {
  const { data: branches } = useApi(`/api/v1/repositories/${repo.fullName}/branches`);
  const { commits, more, loading, error, loadMore, reload } = useCommits(repo.fullName, branch);

  return (
    <section className="panel flex max-h-[720px] flex-col">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-4">
        <div className="min-w-0">
          <h3 className="truncate font-display text-[15px] font-semibold text-ink">{repo.fullName}</h3>
          <p className="text-[11px] text-muted">{commits.length ? `${commits.length}${more ? "+" : ""} commits` : "History"}</p>
        </div>
        <div className="flex items-center gap-2">
          <label className="flex items-center gap-2 border border-line bg-bg px-3 py-1.5 text-[12px]">
            <Icon.Branch size={13} className="text-accent-text" />
            <select value={branch} onChange={(e) => setBranch(e.currentTarget.value)} className="bg-transparent text-ink outline-none">
              {!(branches || []).some((b) => b.name === branch) && <option value={branch}>{branch}</option>}
              {(branches || []).map((b) => (
                <option key={b.name} value={b.name} className="bg-panel">
                  {b.name}
                </option>
              ))}
            </select>
          </label>
          <button onClick={reload} title="Refresh" className="btn-ghost h-8 w-8 text-muted">
            <Icon.Refresh size={13} />
          </button>
        </div>
      </div>

      <div className="flex-1 overflow-y-auto px-5 py-4">
        {error && <p className="border border-err/40 bg-err/10 px-4 py-3 text-[12px] text-err">Could not load commits: {error}</p>}
        {loading && commits.length === 0 && [0, 1, 2, 3, 4].map((n) => <div key={n} className="skeleton mb-3 ml-8 h-12" />)}

        <ol className="relative m-0 list-none p-0">
          {/* the rail */}
          {commits.length > 0 && <span className="absolute bottom-3 left-[11px] top-3 w-px bg-line" />}
          {commits.map((c, i) => {
            const isLive = liveCommit && c.sha.startsWith(liveCommit);
            const isSel = c.sha === selected;
            return (
              <li key={c.sha} style={{ "--i": Math.min(i, 12) }} className="rise relative">
                <button
                  onClick={() => onSelect(c)}
                  className={`group flex w-full items-start gap-4 py-2.5 pl-0 pr-3 text-left transition ${isSel ? "" : "hover:translate-x-0.5"}`}
                >
                  <span
                    className={`relative z-10 mt-1 flex h-[23px] w-[23px] shrink-0 items-center justify-center border-2 transition ${
                      isSel
                        ? "border-accent bg-accent text-accent-ink"
                        : isLive
                          ? "border-ok bg-bg text-ok"
                          : "border-line bg-bg text-faint group-hover:border-accent"
                    }`}
                    style={{ borderRadius: "999px" }}
                  >
                    {isSel ? <Icon.Check size={11} /> : isLive ? <span className="dot dot-live" /> : <span className="dot opacity-60" />}
                  </span>
                  <span className={`min-w-0 flex-1 border px-3.5 py-2.5 transition ${isSel ? "border-accent/60 bg-accent/5" : "border-transparent group-hover:border-line group-hover:bg-panel-2"}`}>
                    <span className="flex items-start justify-between gap-3">
                      <span className="truncate text-[13px] text-ink">{firstLine(c.message)}</span>
                      {isLive && <span className="shrink-0 border border-ok/40 bg-ok/10 px-1.5 py-0.5 text-[9px] uppercase tracking-wider text-ok">live</span>}
                      {i === 0 && !isLive && <span className="shrink-0 border border-line px-1.5 py-0.5 text-[9px] uppercase tracking-wider text-muted">head</span>}
                    </span>
                    <span className="mt-1 flex items-center gap-2 text-[11px] text-faint">
                      {c.avatar && <img src={c.avatar} alt="" className="h-4 w-4" style={{ borderRadius: "999px" }} />}
                      <span className="text-muted">{c.author}</span>
                      <span>·</span>
                      <code className="text-accent-text">{c.sha.slice(0, 7)}</code>
                      <span>·</span>
                      <span title={clock(c.date)}>{timeAgo(c.date)}</span>
                    </span>
                  </span>
                </button>
              </li>
            );
          })}
        </ol>

        {more && (
          <button onClick={loadMore} disabled={loading} className="btn-ghost ml-8 mt-2 px-4 py-2 text-[11px]">
            {loading ? <Spinner /> : <Icon.Chevron size={12} className="rotate-90" />} Older commits
          </button>
        )}
      </div>
    </section>
  );
}

/* ---------------- Launch panel ---------------- */

function LaunchPanel({ repo, apps, target, setTarget, app, branch, commit, onLaunched }) {
  const { data: platform } = usePlatform();
  const base = platform?.baseDomain || "arjit.space";
  const isNew = !app;

  const [sub, setSub] = useState("");
  const [port, setPort] = useState("");
  const [health, setHealth] = useState("");
  const [env, setEnv] = useState(null);
  const [envError, setEnvError] = useState(null);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState(null);
  const [watching, setWatching] = useState(null);

  useEffect(() => {
    setSub(app?.subdomain || slugify(repo.name));
    setPort(String(app?.containerPort || "").replace("/tcp", ""));
    setHealth(app?.healthPath || "");
    setError(null);
    setEnv(null);
    setEnvError(null);
    let cancelled = false;
    loadEnvRows(app?.name || slugify(repo.name))
      .then((rows) => !cancelled && setEnv(rows))
      .catch((err) => !cancelled && setEnvError(err.message));
    return () => {
      cancelled = true;
    };
  }, [repo.fullName, app?.name]);

  // The popup-style claim keeps the global tracker from also toasting.
  useEffect(() => {
    if (!watching) return;
    claim(watching);
    return () => release(watching);
  }, [watching]);

  const launch = async () => {
    setSubmitting(true);
    setError(null);
    try {
      const d = await postJSON("/api/v1/deploy", {
        name: app?.name || slugify(sub || repo.name),
        repo: repo.fullName,
        cloneUrl: repo.cloneUrl,
        branch,
        commit: commit?.sha,
        containerPort: port,
        subdomain: slugify(sub),
        healthPath: health,
        ...(env && { env: envPayload(env) }),
      });
      announceDeploy(d);
      setWatching(d.id);
      onLaunched?.();
    } catch (err) {
      setError(err.message);
    } finally {
      setSubmitting(false);
    }
  };

  if (watching) {
    return (
      <section className="panel">
        <div className="flex items-center justify-between border-b border-line px-5 py-4">
          <h3 className="font-display text-[15px] font-semibold text-ink">In flight</h3>
          <button onClick={() => setWatching(null)} className="btn-ghost px-3 py-1.5 text-[11px]">
            New launch
          </button>
        </div>
        <div className="p-5">
          <DeploymentProgress key={watching} id={watching} onDone={() => onLaunched?.()} />
        </div>
      </section>
    );
  }

  return (
    <section className="panel xl:sticky xl:top-4">
      <div className="border-b border-line px-5 py-4">
        <p className="eyebrow">// LAUNCH</p>
        <div className="mt-3 border border-line bg-panel-2 px-4 py-3">
          {commit ? (
            <>
              <p className="truncate text-[13px] text-ink">{firstLine(commit.message)}</p>
              <p className="mt-1 text-[11px] text-faint">
                <code className="text-accent-text">{commit.sha.slice(0, 7)}</code> · {branch} · {commit.author}
              </p>
            </>
          ) : (
            <>
              <p className="text-[13px] text-ink">Latest on {branch}</p>
              <p className="mt-1 text-[11px] text-faint">Pick a commit on the left to pin an exact version.</p>
            </>
          )}
        </div>
      </div>

      <div className="space-y-4 px-5 py-5">
        <label className="block">
          <span className="mb-1.5 block text-[11px] text-muted">Ship to</span>
          <select value={target ?? ""} onChange={(e) => setTarget(e.currentTarget.value)} className="field">
            {apps.map((a) => (
              <option key={a.name} value={a.name} className="bg-panel">
                {a.name}: {a.domain} ({a.status})
              </option>
            ))}
            <option value="" className="bg-panel">
              + New app
            </option>
          </select>
        </label>

        {isNew && (
          <label className="block">
            <span className="mb-1.5 block text-[11px] text-muted">Subdomain</span>
            <div className="flex items-stretch">
              <input value={sub} onInput={(e) => setSub(e.currentTarget.value)} className="field" spellcheck={false} />
              <span className="flex items-center border border-l-0 border-line bg-panel-2 px-3 text-[12px] text-muted">.{base}</span>
            </div>
          </label>
        )}

        <div className="grid grid-cols-2 gap-3">
          <label className="block">
            <span className="mb-1.5 block text-[11px] text-muted">Container port</span>
            <input value={port} inputMode="numeric" placeholder="auto (EXPOSE)" onInput={(e) => setPort(e.currentTarget.value)} className="field" />
          </label>
          <label className="block">
            <span className="mb-1.5 block text-[11px] text-muted">Health check path</span>
            <input value={health} placeholder="/" onInput={(e) => setHealth(e.currentTarget.value)} className="field" spellcheck={false} />
          </label>
        </div>

        {envError ? (
          <p className="border border-warn/40 bg-warn/10 px-4 py-3 text-[12px] text-warn">
            Could not load environment variables ({envError}). Launching keeps the stored ones unchanged.
          </p>
        ) : (
          <EnvEditor rows={env || []} onChange={setEnv} loading={env === null} />
        )}

        {!isNew && app.status === "live" && (
          <p className="flex items-start gap-2 text-[11px] text-muted">
            <span className="dot dot-live mt-1 text-ok" />
            <span>
              <span className="text-ink">{app.domain}</span> keeps serving <code>{app.commit}</code> until this build passes its health check.
            </span>
          </p>
        )}

        {error && (
          <div className="rise border border-err/50 bg-err/10 px-4 py-3 text-[12px]">
            <p className="font-semibold text-err">Launch aborted</p>
            <p className="mt-1 break-words text-ink/90">{error}</p>
          </div>
        )}

        <button
          onClick={launch}
          disabled={submitting || !repo.cloneUrl || (isNew && !slugify(sub)) || (env === null && !envError)}
          className="btn-primary w-full px-6 py-3 text-[13px]"
        >
          {submitting ? <Spinner /> : <Icon.Rocket size={15} />}
          {submitting ? "Pre-flight checks…" : commit ? `Launch ${commit.sha.slice(0, 7)}` : `Launch latest ${branch}`}
        </button>
      </div>
    </section>
  );
}

/* ---------------- History / logs / settings of a running app ---------------- */

function AppOps({ app, previews, refetch, onDeleted }) {
  const [tab, setTab] = useState("history");
  const tabs = [
    ["history", "History & rollback", Icon.Refresh],
    ["logs", "Runtime logs", Icon.Terminal],
    ["settings", "Settings", Icon.Grid],
  ];
  return (
    <section className="panel rise">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-line px-5">
        <div className="flex items-center gap-3 py-4">
          <h3 className="font-display text-[15px] font-semibold text-ink">{app.name}</h3>
          <StatusBadge status={app.status} />
          {app.publicUrl && (
            <a href={app.publicUrl} target="_blank" rel="noreferrer" className="text-[12px] text-muted hover:text-accent-text">
              {app.domain} <Icon.Arrow size={11} />
            </a>
          )}
        </div>
        <div className="flex">
          {tabs.map(([key, label, I]) => (
            <button
              key={key}
              onClick={() => setTab(key)}
              className={`flex items-center gap-2 border-b-2 px-4 py-4 text-[12px] transition ${tab === key ? "border-accent text-ink" : "border-transparent text-muted hover:text-ink"}`}
            >
              <I size={12} /> {label}
            </button>
          ))}
        </div>
      </div>
      <div className="p-5">
        {tab === "history" && <History app={app} refetch={refetch} />}
        {tab === "logs" && <RuntimeLogs app={app} />}
        {tab === "settings" && <Settings app={app} previews={previews} refetch={refetch} onDeleted={onDeleted} />}
      </div>
    </section>
  );
}

const TRIGGER = {
  manual: "manual",
  commit: "pinned commit",
  push: "git push",
  preview: "PR preview",
  rollback: "rollback",
};

function History({ app, refetch }) {
  const { data, refetch: reload } = useApi(`/api/v1/apps/${app.name}/deployments`, { refreshMs: 4000, cache: false });
  const [busy, setBusy] = useState(null);
  const [error, setError] = useState(null);
  const [watching, setWatching] = useState(null);
  const active = (data || []).some((d) => !["live", "failed", "stopped"].includes(d.status));

  const rollback = async (d) => {
    setBusy(d.id);
    setError(null);
    try {
      const r = await postJSON(`/api/v1/apps/${app.name}/rollback`, { deploymentId: d.id });
      announceDeploy(r);
      setWatching(r.id);
      reload();
      refetch?.();
    } catch (err) {
      setError(err.message);
    } finally {
      setBusy(null);
    }
  };

  return (
    <div className="space-y-4">
      {watching && (
        <div className="border border-line p-4">
          <DeploymentProgress key={watching} id={watching} onDone={() => { reload(); refetch?.(); }} />
        </div>
      )}
      {error && <p className="border border-err/40 bg-err/10 px-4 py-3 text-[12px] text-err">{error}</p>}
      <p className="text-[11px] text-faint">
        The images of the last 5 successful deploys are kept. Rolling back swaps one in with no rebuild and no downtime, using the current environment variables.
      </p>
      <div className="border border-line">
        {(data || []).map((d, i) => {
          const current = d.id === app.liveDeploymentId;
          const canRollback = d.image && d.status === "live" && !current && !active;
          return (
            <div key={d.id} className={`grid grid-cols-[100px_minmax(0,1fr)_110px_90px_120px] items-center gap-4 px-4 py-3 text-[12px] ${i ? "border-t border-line" : ""} ${current ? "bg-ok/5" : ""}`}>
              <StatusBadge status={current ? "live" : d.status === "live" ? "stopped" : d.status} />
              <span className="min-w-0">
                <span className="block truncate text-ink">{firstLine(d.commitMessage) || (d.status === "failed" ? d.error : "—")}</span>
                <span className="block text-[11px] text-faint">
                  <code className="text-accent-text">{d.commit || "·······"}</code> · {d.branch}
                  {d.rollbackOf && <> · back to {d.rollbackOf.split("-").pop()}</>}
                </span>
              </span>
              <span className="text-[11px] text-muted">{TRIGGER[d.trigger] || d.trigger}</span>
              <span className="text-[11px] text-muted" title={clock(d.startedAt)}>
                {timeAgo(d.startedAt)}
              </span>
              <span className="text-right">
                {current ? (
                  <span className="text-[10px] uppercase tracking-wider text-ok">serving now</span>
                ) : canRollback ? (
                  <button onClick={() => rollback(d)} disabled={busy} className="btn-ghost px-3 py-1.5 text-[11px]">
                    {busy === d.id ? <Spinner /> : <Icon.Refresh size={11} />} Roll back
                  </button>
                ) : d.status === "live" && !d.image ? (
                  <span className="text-[10px] text-faint" title="Image pruned; launch this commit again to rebuild it">pruned</span>
                ) : null}
              </span>
            </div>
          );
        })}
        {data && data.length === 0 && <p className="px-4 py-6 text-center text-[12px] text-muted">No deployments yet.</p>}
      </div>
    </div>
  );
}

function RuntimeLogs({ app }) {
  const [follow, setFollow] = useState(true);
  const [tail, setTail] = useState(300);
  const { data, error, refetch } = useApi(`/api/v1/apps/${app.name}/logs?tail=${tail}`, { refreshMs: follow ? 3000 : undefined, cache: false });
  const [q, setQ] = useState("");
  const box = useRef(null);
  const lines = (data?.lines || []).filter((l) => !q || l.toLowerCase().includes(q.toLowerCase()));

  useEffect(() => {
    if (follow && box.current) box.current.scrollTop = box.current.scrollHeight;
  }, [data, follow]);

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-[11px] text-muted">
          {data?.container ? (
            <>
              stdout + stderr of <code className="text-ink">{data.container}</code>
            </>
          ) : (
            "Container output"
          )}
        </p>
        <div className="flex items-center gap-2 text-[11px]">
          <input value={q} onInput={(e) => setQ(e.currentTarget.value)} placeholder="Filter…" className="field w-40 py-1.5 text-[11px]" />
          <select value={tail} onChange={(e) => setTail(Number(e.currentTarget.value))} className="field w-auto py-1.5 text-[11px]">
            {[100, 300, 1000, 3000].map((n) => (
              <option key={n} value={n} className="bg-panel">
                last {n}
              </option>
            ))}
          </select>
          <button onClick={() => setFollow(!follow)} className={`btn-ghost px-3 py-1.5 ${follow ? "text-ok" : "text-muted"}`}>
            <span className={`dot ${follow ? "dot-live" : ""}`} /> {follow ? "Following" : "Paused"}
          </button>
          <button onClick={refetch} className="btn-ghost h-8 w-8 text-muted" title="Refresh">
            <Icon.Refresh size={12} />
          </button>
        </div>
      </div>
      <div ref={box} className="h-[420px] overflow-auto border border-line bg-bg p-3 font-mono text-[11px] leading-relaxed">
        {error && <p className="text-err">{error}</p>}
        {!error && lines.length === 0 && <p className="text-faint">{data ? "No output yet." : "Loading…"}</p>}
        {lines.map((l, i) => {
          // Docker prefixes each line with an RFC 3339 timestamp.
          const sp = l.indexOf(" ");
          const ts = sp > 0 && /^\d{4}-\d\d-\d\dT/.test(l) ? l.slice(0, sp) : "";
          const text = ts ? l.slice(sp + 1) : l;
          const bad = /error|exception|fatal|panic|ERR!/i.test(text);
          return (
            <div key={i} className="flex gap-3 whitespace-pre-wrap break-all">
              {ts && <span className="shrink-0 text-faint">{clock(ts)}</span>}
              <span className={bad ? "text-err" : "text-ink/85"}>{text}</span>
            </div>
          );
        })}
      </div>
    </div>
  );
}

function Toggle({ on, onChange, label, hint, disabled }) {
  return (
    <button type="button" onClick={() => onChange(!on)} disabled={disabled} className="flex w-full items-start justify-between gap-4 text-left disabled:opacity-40">
      <span>
        <span className="block text-[13px] text-ink">{label}</span>
        <span className="mt-0.5 block text-[11px] text-muted">{hint}</span>
      </span>
      <span className={`relative mt-0.5 h-5 w-9 shrink-0 border transition ${on ? "border-accent bg-accent/30" : "border-line bg-panel-2"}`}>
        <span className={`absolute top-0.5 h-3.5 w-3.5 transition-all ${on ? "left-[18px] bg-accent" : "left-0.5 bg-faint"}`} />
      </span>
    </button>
  );
}

function Settings({ app, previews, refetch, onDeleted }) {
  const { data: platform } = usePlatform();
  const hooks = platform?.webhooks;
  const [health, setHealth] = useState(app.healthPath || "");
  const [msg, setMsg] = useState(null);
  const [confirm, setConfirm] = useState("");

  const save = async (patch) => {
    setMsg(null);
    try {
      await sendJSON("PATCH", `/api/v1/apps/${app.name}/settings`, patch);
      refetch?.();
      setMsg({ ok: true, text: "Saved" });
    } catch (err) {
      setMsg({ ok: false, text: err.message });
    }
  };
  const remove = async () => {
    try {
      await sendJSON("DELETE", `/api/v1/apps/${app.name}`);
      refetch?.();
      onDeleted?.();
    } catch (err) {
      setMsg({ ok: false, text: err.message });
    }
  };

  return (
    <div className="grid grid-cols-1 gap-6 lg:grid-cols-2">
      <div className="space-y-5">
        <div className={`border px-4 py-3 text-[12px] ${hooks?.enabled ? "border-ok/30 bg-ok/5" : "border-warn/40 bg-warn/10"}`}>
          {hooks?.enabled ? (
            <p className="text-muted">
              GitHub webhooks are on: <code className="text-ink">{hooks.url}</code>
            </p>
          ) : (
            <p className="text-warn">
              Webhooks are off. Set <code>GITHUB_WEBHOOK_SECRET</code> in <code>backend/.env</code> and the GitHub App's webhook URL (see docs/DEPLOYING.md) to deploy on push.
            </p>
          )}
        </div>
        <Toggle
          on={app.autoDeploy}
          onChange={(v) => save({ autoDeploy: v })}
          label="Deploy on push"
          hint={`Every push to ${app.branch} ships that exact commit with a zero-downtime swap. Pushes during a deploy are queued; only the newest runs.`}
        />
        <Toggle
          on={app.previews}
          onChange={(v) => save({ previews: v })}
          label="Pull request previews"
          hint={`Each PR into ${app.branch} gets ${app.subdomain}-pr-<n>.${platform?.baseDomain || "…"}, rebuilt on every push and removed when it closes. PRs from forks are skipped.`}
        />
        <label className="block">
          <span className="mb-1.5 block text-[13px] text-ink">Health check path</span>
          <span className="mb-2 block text-[11px] text-muted">Requested on the new container before traffic switches. Any answer below 500 counts as healthy.</span>
          <div className="flex gap-2">
            <input value={health} placeholder="/" onInput={(e) => setHealth(e.currentTarget.value)} className="field" spellcheck={false} />
            <button onClick={() => save({ healthPath: health })} className="btn-ghost shrink-0 px-4 text-[12px]">
              Save
            </button>
          </div>
        </label>
        {msg && <p className={`text-[12px] ${msg.ok ? "text-ok" : "text-err"}`}>{msg.text}</p>}
      </div>

      <div className="space-y-5">
        <div>
          <p className="mb-2 text-[13px] text-ink">Open previews</p>
          {previews.length === 0 ? (
            <p className="text-[12px] text-faint">None.</p>
          ) : (
            <ul className="m-0 list-none space-y-2 p-0">
              {previews.map((p) => (
                <li key={p.name} className="flex items-center justify-between gap-3 border border-line px-3 py-2 text-[12px]">
                  <span className="flex items-center gap-3">
                    <span className="border border-accent/40 px-1.5 py-0.5 text-[10px] text-accent-text">PR #{p.prNumber}</span>
                    <StatusBadge status={p.status} />
                  </span>
                  {p.publicUrl && (
                    <a href={p.publicUrl} target="_blank" rel="noreferrer" className="text-muted hover:text-accent-text">
                      {p.domain} <Icon.Arrow size={11} />
                    </a>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>

        <div className="border border-err/30 p-4">
          <p className="text-[13px] text-err">Delete app</p>
          <p className="mt-1 text-[11px] text-muted">Stops the container, removes the route, every image, deployment, log and environment variable. Type the app name to confirm.</p>
          <div className="mt-3 flex gap-2">
            <input value={confirm} onInput={(e) => setConfirm(e.currentTarget.value)} placeholder={app.name} className="field" spellcheck={false} />
            <button onClick={remove} disabled={confirm !== app.name} className="shrink-0 border border-err/50 px-4 text-[12px] text-err transition hover:bg-err/10 disabled:opacity-30">
              Delete
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
