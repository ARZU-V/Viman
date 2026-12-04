// The backend reports RAM in megabytes (see sysinfo/collector.go).
export function mbToGB(mb) {
  if (!mb) return "0 GB";
  return (mb / 1024).toFixed(1) + " GB";
}

export function percent(used, total) {
  if (!total) return 0;
  return Math.round((used / total) * 100);
}

export function timeAgo(iso) {
  if (!iso) return "—";
  const s = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (s < 10) return "Just now";
  if (s < 60) return `${Math.floor(s)}s ago`;
  if (s < 3600) return `${Math.floor(s / 60)}m ago`;
  if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
  return `${Math.floor(s / 86400)}d ago`;
}

export function clock(iso) {
  if (!iso) return "--:--:--";
  return new Date(iso).toLocaleTimeString([], { hour12: false });
}

export function duration(startIso, endIso) {
  if (!startIso) return "—";
  const end = endIso ? new Date(endIso) : new Date();
  const s = Math.max(0, Math.round((end - new Date(startIso)) / 1000));
  return s < 60 ? `${s}s` : `${Math.floor(s / 60)}m ${s % 60}s`;
}
