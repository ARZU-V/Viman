// POST JSON and return the parsed body, throwing the server's error message.
export async function postJSON(path, body) {
  const res = await fetch(path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
  return data;
}

// Fired when a deployment goes live; the hero rocket listens and launches.
export const LAUNCH_EVENT = "viman:launch";
export function celebrateLaunch() {
  window.dispatchEvent(new CustomEvent(LAUNCH_EVENT));
}
