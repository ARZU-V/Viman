import { useEffect, useRef, useState } from "preact/hooks";

const DONE = new Set(["live", "failed", "stopped"]);
export const isDone = (status) => DONE.has(status);

/**
 * Follows one deployment: polls GET /api/v1/deployments/{id}?after=<last log id>
 * every second, appending only new log lines, and stops once it finishes.
 */
export function useDeploymentStream(id) {
  const [deployment, setDeployment] = useState(null);
  const [logs, setLogs] = useState([]);
  const [error, setError] = useState(null);
  const lastId = useRef(0);

  useEffect(() => {
    if (!id) return;
    let stopped = false;
    let timer;
    lastId.current = 0;
    setLogs([]);
    setDeployment(null);

    const tick = async () => {
      try {
        const res = await fetch(`/api/v1/deployments/${id}?after=${lastId.current}`);
        const body = await res.json().catch(() => ({}));
        if (!res.ok) throw new Error(body.error || `HTTP ${res.status}`);
        if (stopped) return;
        const fresh = body.logs || [];
        if (fresh.length) {
          lastId.current = fresh[fresh.length - 1].id;
          setLogs((prev) => prev.concat(fresh));
        }
        const { logs: _omit, ...meta } = body;
        setDeployment(meta);
        setError(null);
        if (isDone(body.status)) return; // finished: stop polling
      } catch (err) {
        if (!stopped) setError(err.message);
      }
      if (!stopped) timer = setTimeout(tick, 1000);
    };
    tick();

    return () => {
      stopped = true;
      clearTimeout(timer);
    };
  }, [id]);

  return { deployment, logs, error };
}

/** Re-renders every second while `active`, for live elapsed-time counters. */
export function useTicker(active) {
  const [, setNow] = useState(0);
  useEffect(() => {
    if (!active) return;
    const t = setInterval(() => setNow(Date.now()), 1000);
    return () => clearInterval(t);
  }, [active]);
}
