import { NavLink } from "react-router-dom";
import { options } from "../../constants/list";
import { usePlatform } from "../../hooks/usePlatform";

// Overall health from GET /api/v1/platform: Docker and Caddy must both be up
// for deploys to reach the internet.
function systemStatus(platform, error) {
  if (error) return { tone: "text-err", text: "Control plane unreachable" };
  if (!platform) return { tone: "text-muted", text: "Checking systems…" };
  const down = [];
  if (!platform.runtime?.reachable) down.push("Docker");
  if (platform.proxy?.enabled && !platform.proxy?.reachable) down.push("Caddy");
  if (down.length) return { tone: "text-warn", text: `${down.join(" + ")} offline` };
  return { tone: "text-ok", text: "All systems operational" };
}

export function NavHeader() {
  const { data, error } = usePlatform();
  const status = systemStatus(data, error);

  return (
    <nav className="border-b border-line bg-bg/60 backdrop-blur-sm">
      <div className="mx-auto flex max-w-[1400px] items-center justify-between px-6">
        <ul className="m-0 flex list-none items-center gap-12 p-0 pl-3 text-[13px]">
          {options.map((option) => (
            <li key={option.path}>
              <NavLink
                to={option.path}
                className={({ isActive }) => (isActive ? "nav-item active" : "nav-item")}
              >
                {option.label}
              </NavLink>
            </li>
          ))}
        </ul>
        <div className={`flex items-center gap-2.5 text-[12px] ${status.tone}`} title={data?.proxy?.error || data?.runtime?.error || ""}>
          <span className="dot dot-live" />
          {status.text}
        </div>
      </div>
    </nav>
  );
}
