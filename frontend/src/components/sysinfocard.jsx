import { useApi } from "../hooks/useApi";
import { bytesToGB, percent } from "../lib/format"; // ← this line

export function SysInfoCard() {
  const { data, error, loading } = useApi("/api/v1/sysinfo", {
    refreshMs: 5000,
  });

  if (loading) {
    return (
      <div className="rounded-2xl bg-slate-800 p-6 text-slate-400 animate-pulse">
        loading system info
      </div>
    );
  }
  if (error) {
    return (
      <div class="rounded-2xl bg-red-950 border border-red-800 p-6 text-red-300">
        <p class="font-semibold">Failed to load system info</p>
        <p class="text-sm mt-1">{error}</p>
      </div>
    );
  }
  const ramPct = percent(data.u_ram, data.t_ram);

  return (
    <div
      class="rounded-2xl bg-slate-800 p-6 shadow-lg"
      animate={{ opacity: 1, y: 0 }}
    >
      <h2 class="text-xl font-semibold text-white mb-4">{data.hostname}</h2>

      <dl class="grid grid-cols-2 gap-4 text-sm">
        <Field label="OS" value={data.os} />
        <Field label="Architecture" value={data.architecture} />
        <Field label="CPU cores" value={data.cores} />
        <Field label="GPU" value={data.gpus?.length ?? 0} />
      </dl>

      <div class="mt-5">
        <div class="flex justify-between text-sm text-slate-300 mb-1">
          <span>RAM</span>
          <span>
            {bytesToGB(data.u_ram)} / {bytesToGB(data.t_ram)} ({ramPct}%)
          </span>
        </div>
        <div class="h-2 rounded-full bg-slate-700 overflow-hidden">
          <div
            class="h-full bg-indigo-500 transition-all duration-500"
            style={{ width: `${ramPct}%` }}
          />
        </div>
      </div>

      {data.gpus?.length > 0 && (
        <div class="mt-5">
          <h3 class="text-sm text-slate-400 mb-2">GPUs</h3>
          <ul class="space-y-1 text-sm text-slate-200">
            {data.gpus.map((g, i) => (
              <li key={i}>
                {g.vendor} {g.product} — {bytesToGB(g.vram)}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}

function Field({ label, value }) {
  return (
    <div>
      <dt class="text-slate-400">{label}</dt>
      <dd class="text-white font-medium">{value}</dd>
    </div>
  );
}
