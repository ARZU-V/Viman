import { h } from "preact";
import "preact-in-motion";
import { options } from "../../constants/list";
import { NavLink ,useLocation} from "react-router-dom";
export function NavHeader() {
   const { pathname } = useLocation();  // ← this is what NavLink reads too
  console.log("current path:", pathname);
  return (
    <header className="sticky top-0 z-50 w-full bg-[#0b0b0b] border-b border-neutral-800 px-6 h-16 flex items-center justify-between text-neutral-200 font-mono">
      <ul className="flex items-center gap-16 space-x-2 text-sm text-neutral-400 bg-[#121212]0 px-6 py-1.5  hover:border-neutral-700 transition">
        {options.map((option) => (
          <li key={option.path}>
            <NavLink
              to={option.path}
              end={option.path === "/overview"} // exact match for the overview tab
              className={({ isActive }) =>
                isActive ? "nav-item active" : "nav-item"
              }
            >
              {option.label}
            </NavLink>
          </li>
        ))}
      </ul>
      <div className="flex items-center gap-16 space-x-2 text-sm text-neutral-400 bg-[#121212]0 px-6 py-1.5  hover:border-neutral-700 transition">
        <div
          className="text-green-500"
          animate={{ opacity: [1, 0, 1] }}
          transition={{ duration: 1, repeat: Infinity, ease: "linear" }}
        >
          ⬤
        </div>
        <span className="text-green-500"> All things are Operational Boss</span>
      </div>
    </header>
  );
}
