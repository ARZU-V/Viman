import { useState, useEffect } from 'preact/hooks';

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

export function useApi(path, { cacheKey = path, cacheOnly = false, refreshMs } = {}) {
  // Lazy init: read cache synchronously on first render (no flicker)
  const [data, setData] = useState(() => readCache(cacheKey));
  const [error, setError] = useState(null);
  const [loading, setLoading] = useState(() => !readCache(cacheKey));

  useEffect(() => {
    const ctrl = new AbortController();
    let timer;

    const load = (showLoading) => {
      if (cacheOnly) return;               // ✅ respect cacheOnly
      if (showLoading) setLoading(true);
      setError(null);

      fetch(path, { signal: ctrl.signal })
        .then(async (res) => {
          if (!res.ok) {
            const body = await res.json().catch(() => ({}));
            throw new Error(body.error || `HTTP ${res.status}`);
          }
          return res.json();
        })
        .then((json) => {
          if (ctrl.signal.aborted) return; // ✅ don't update after unmount
          writeCache(cacheKey, json);      // ✅ persist to localStorage
          setData(json);
        })
        .catch((err) => {
          if (err.name !== 'AbortError') setError(err.message);
        })
        .finally(() => {
          if (showLoading) setLoading(false);
        });
    };


    load(!readCache(cacheKey));

    if (refreshMs) {
      timer = setInterval(() => load(false), refreshMs);
    }

    return () => {
      ctrl.abort();
      clearInterval(timer);
    };
  }, [path, cacheKey, cacheOnly, refreshMs]);

  return { data, error, loading };
}