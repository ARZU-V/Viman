import { useState, useEffect, useCallback } from "preact/hooks";

function readCache(key) {
  try {
    const raw = localStorage.getItem(key);
    return raw ? JSON.parse(raw) : null;
  } catch {
    return null;
  }
}

function writeCache(key, value) {
  try {
    localStorage.setItem(key, JSON.stringify(value));
  } catch {
    // ignore quota / serialization errors
  }
}

/**
 * GET `path` as JSON. Shows the last cached response instantly (no flicker),
 * then refreshes. `refreshMs` polls; `refetch()` reloads on demand.
 * Pass `path = null` to skip fetching.
 */
export function useApi(path, { cacheKey = path, refreshMs, cache = true } = {}) {
  const [data, setData] = useState(() => (cache && path ? readCache(cacheKey) : null));
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(() => !!path && !(cache && readCache(cacheKey)));
  const [nonce, setNonce] = useState(0);

  const refetch = useCallback(() => setNonce((n) => n + 1), []);

  useEffect(() => {
    if (!path) return;
    const ctrl = new AbortController();
    let timer;

    const load = (showLoading) => {
      if (showLoading) setLoading(true);
      fetch(path, { signal: ctrl.signal })
        .then(async (res) => {
          const body = await res.json().catch(() => ({}));
          if (!res.ok) throw new Error(body.error || `HTTP ${res.status}`);
          return body;
        })
        .then((json) => {
          if (ctrl.signal.aborted) return;
          if (cache) writeCache(cacheKey, json);
          setData(json);
          setError(null);
        })
        .catch((err) => {
          if (err.name !== "AbortError") setError(err.message);
        })
        .finally(() => {
          if (showLoading && !ctrl.signal.aborted) setLoading(false);
        });
    };

    load(!(cache && readCache(cacheKey)));
    if (refreshMs) timer = setInterval(() => load(false), refreshMs);

    return () => {
      ctrl.abort();
      clearInterval(timer);
    };
  }, [path, cacheKey, refreshMs, nonce, cache]);

  return { data, error, loading, refetch };
}
