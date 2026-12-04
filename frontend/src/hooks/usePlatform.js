import { useApi } from "./useApi";

// Shared polling hooks. Each component that uses one gets its own poller;
// the endpoints are cheap and local, so that is fine for now.

export const useApps = () => useApi("/api/v1/apps", { refreshMs: 3000 });
export const useDeployments = () => useApi("/api/v1/deployments", { refreshMs: 3000 });
export const usePlatform = () => useApi("/api/v1/platform", { refreshMs: 15000 });
export const useSysInfo = () => useApi("/api/v1/sysinfo", { refreshMs: 5000 });
