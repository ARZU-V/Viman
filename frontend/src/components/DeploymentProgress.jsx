import { useEffect, useRef, useState } from "preact/hooks";
import { isDone, useDeploymentStream, useTicker } from "../hooks/useDeploymentStream";
import { celebrateLaunch } from "../lib/api";
import { clock, duration } from "../lib/format";
import { Icon, StatusBadge } from "./ui";

// The pipeline the backend runs (internal/deploy/service.go), in order.
export const STEPS = [
  { key: "cloning", label: "Clone", hint: "Fetching the repository and preparing a Dockerfile…" },
  { key: "building", label: "Build", hint: "Building the image. First builds download base images and can take a few minutes." },
  { key: "starting", label: "Start", hint: "Starting the new version next to the live one and health-checking it. The site stays up on the current version…" },
  { key: "routing", label: "Route", hint: "Switching traffic to the new version. Caddy hands over gracefully, so no request is dropped…" },
  { key: "live", label: "Live", hint: "Liftoff!" },
];

export function stepIndex(d, logs = []) {
  if (!d) return 0;
  if (d.status === "live") return STEPS.length - 1;
  if (d.status === "failed") {
    const last = [...logs].reverse().find((l) => l.level === "error");
    const map = { clone: 0, setup: 0, build: 1, start: 2, route: 3 };
    return map[last?.step] ?? 1;
  }
  const i = STEPS.findIndex((s) => s.key === d.status);
  return i < 0 ? 0 : i;
}

export function Spinner({ className = "" }) {
  return (
    <span
      className={`inline-block h-3 w-3 animate-spin border-2 border-current border-r-transparent ${className}`}
      style={{ borderRadius: "999px" }}
    />
  );
}

/**
 * Live view of one deployment: step rail with a rocket riding it, elapsed
 * timer, what is happening right now, and the streaming log.
 * Fires the hero rocket launch when a deploy we watched goes live.
 */
export function DeploymentProgress({ id, onDone }) {
  const { deployment: d, logs, error } = useDeploymentStream(id);
  const logRef = useRef(null);
  const [follow, setFollow] = useState(true);
  const sawRunning = useRef(false);
  const reported = useRef(false);

  const finished = d && isDone(d.status);
  useTicker(!finished);

  useEffect(() => {
    if (d && !finished) sawRunning.current = true;
    if (finished && !reported.current) {
      reported.current = true;
      onDone?.(d);
      if (d.status === "live" && sawRunning.current) celebrateLaunch();
    }
  }, [d?.status]);

  useEffect(() => {
    const el = logRef.current;
    if (el && follow) el.scrollTop = el.scrollHeight;
  }, [logs.length, follow]);

  const idx = stepIndex(d, logs);
  const failed = d?.status === "failed";
  const railPct = (idx / (STEPS.length - 1)) * 100;
  const latest = logs.length ? logs[logs.length - 1].text : "Waiting for the first log line…";

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 text-[12px]">
        <div className="flex items-center gap-3 text-muted">
          <StatusBadge status={d?.status || "queued"} />
          <span>{d?.domain}</span>
        </div>
        <div className="flex items-center gap-4 text-muted">
          {d?.dockerfile && (
            <span
              className={`border px-2 py-0.5 text-[10px] uppercase tracking-wider ${
                d.dockerfile === "repository" ? "border-line text-muted" : "border-accent/50 text-accent-text"
              }`}
              title="Where the Dockerfile came from"
            >
              {d.dockerfile === "repository" ? "repo Dockerfile" : `generated · ${d.dockerfile}`}
            </span>
          )}
          {d?.commit && (
            <span>
              <span className="text-ink">{d.commit}</span> · {d.commitMessage}
            </span>
          )}
          <span className="tabular-nums text-ink" title="Elapsed">
            ⏱ {duration(d?.startedAt, d?.finishedAt)}
          </span>
        </div>
      </div>

      {/* Step rail with a rocket riding it */}
      <div className="panel bg-panel-2 px-6 pb-5 pt-9">
        <div className="relative mx-3">
          <div className="h-[3px] bg-line" />
          <div
            className={`absolute left-0 top-0 h-[3px] transition-all duration-700 ${failed ? "bg-err" : "bg-accent"}`}
            style={{ width: `${railPct}%` }}
          />
          <div className="rail-rocket absolute -top-7 -translate-x-1/2" style={{ left: `${railPct}%` }}>
            {/* tilt on the outer span, bob animation on the inner one */}
            <span className={`inline-block rotate-45 ${failed ? "text-err" : "text-accent"}`}>
              <span className={`inline-block ${finished ? "" : "rocket"}`}>
                <Icon.Rocket size={18} />
              </span>
            </span>
          </div>
          <div className="absolute -top-[5px] left-0 right-0 flex justify-between">
            {STEPS.map((s, i) => {
              const reached = i <= idx;
              const isFail = failed && i === idx;
              const current = !finished && i === idx;
              return (
                <span
                  key={s.key}
                  className={`h-[13px] w-[13px] border-2 transition-colors duration-500 ${
                    isFail ? "border-err bg-err" : reached ? "border-accent bg-accent" : "border-line bg-panel"
                  } ${current ? "dot-live text-accent" : ""}`}
                />
              );
            })}
          </div>
        </div>
        <div className="mt-4 flex justify-between text-[11px]">
          {STEPS.map((s, i) => (
            <span
              key={s.key}
              className={`flex items-center gap-1.5 ${i <= idx ? (failed && i === idx ? "text-err" : "text-ink") : "text-faint"}`}
            >
              {!finished && i === idx && <Spinner className="text-accent" />}
              {s.label}
            </span>
          ))}
        </div>

        {/* What is happening right now */}
        {!finished && (
          <div className="mt-5 border-t border-line pt-4 text-[12px]">
            <p className="text-ink">{STEPS[idx].hint}</p>
            <p className="mt-1 truncate text-muted" title={latest}>
              <span className="text-accent-text">›</span> {latest}
            </p>
          </div>
        )}
      </div>

      {/* Live log */}
      <div className="panel overflow-hidden bg-bg">
        <div className="flex items-center justify-between border-b border-line px-4 py-2 text-[11px] text-muted">
          <span className="flex items-center gap-2">
            <Icon.Terminal size={12} /> build stream · {logs.length} lines
          </span>
          {!finished ? (
            <span className="flex items-center gap-2 text-ok">
              <span className="dot dot-live" /> LIVE
            </span>
          ) : (
            <span>{d?.finishedAt ? `finished ${clock(d.finishedAt)}` : ""}</span>
          )}
        </div>
        <div
          ref={logRef}
          onScroll={(e) => {
            const el = e.currentTarget;
            setFollow(el.scrollHeight - el.scrollTop - el.clientHeight < 30);
          }}
          className="scroll-thin h-64 overflow-y-auto px-4 py-3 text-[11.5px] leading-[1.7]"
        >
          {error && <p className="text-err">Lost contact with the control plane: {error} (retrying…)</p>}
          {logs.map((l) => (
            <div key={l.id} className="flex gap-4">
              <span className="shrink-0 text-faint">{clock(l.time)}</span>
              <span className="w-12 shrink-0 text-muted">{l.step}</span>
              <span
                className={`whitespace-pre-wrap break-all ${
                  l.level === "error" ? "text-err" : l.level === "warn" ? "text-warn" : l.level === "success" ? "text-ok" : "text-ink/85"
                }`}
              >
                {l.text}
              </span>
            </div>
          ))}
          {!finished && (
            <div className="mt-1 text-muted">
              &gt;_ <span className="caret">▌</span>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
