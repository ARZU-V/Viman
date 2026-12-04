import { Icon } from "../ui";
import { useTheme } from "../../theme/ThemeContext";
import { usePlatform } from "../../hooks/usePlatform";

export function Header() {
  const { theme, setCustomizeOpen } = useTheme();
  const { data: platform } = usePlatform();

  return (
    <header className="sticky top-0 z-50 border-b border-line bg-bg/85 backdrop-blur-md">
      <div className="mx-auto flex h-16 max-w-[1400px] items-center justify-between gap-6 px-6">
        {/* Brand + workspace */}
        <div className="flex items-center gap-5">
          <a href="/overview" className="group flex items-center gap-3">
            <span className="flex h-9 w-9 items-center justify-center bg-accent text-accent-ink transition-transform duration-300 group-hover:-rotate-6 group-hover:scale-105">
              <Icon.Terminal size={18} />
            </span>
            <span className="font-display text-[20px] font-semibold tracking-tight text-ink">launchpad</span>
          </a>
          <span className="h-6 w-px bg-line" />
          <div className="flex items-center gap-2 text-[12px] text-ink">
            <span>{platform?.baseDomain || "local"} / workspace</span>
            <Icon.Chevron size={13} className="text-muted" />
          </div>
          <span className="border border-accent/50 px-1.5 py-0.5 text-[10px] text-accent-text">SELF-HOSTED</span>
        </div>

        {/* Actions */}
        <div className="flex items-center gap-4">
          <button
            onClick={() => setCustomizeOpen(true)}
            className="group flex items-center gap-2.5 border border-accent bg-accent/10 px-4 py-2 text-[12px] text-ink transition hover:bg-accent/20"
          >
            <span className="h-3 w-3 bg-accent transition-transform duration-300 group-hover:rotate-45" />
            Customize
            <span className="text-[10px] text-muted">· {theme.name}</span>
          </button>

          <div className="hidden w-60 items-center gap-2 border border-line bg-panel px-3 py-2 text-[12px] text-muted lg:flex">
            <Icon.Search size={13} />
            <span className="flex-1">Search projects...</span>
            <kbd className="text-[10px] text-faint">⌘ K</kbd>
          </div>

          <button className="relative p-2 text-muted transition hover:text-ink" aria-label="Notifications">
            <Icon.Bell size={16} />
            <span className="absolute right-1.5 top-1.5 h-1.5 w-1.5 bg-accent" />
          </button>

          <span className="h-6 w-px bg-line" />
          <a
            href="https://github.com/ARZU-V/viman"
            target="_blank"
            rel="noreferrer"
            className="flex items-center gap-1 text-[12px] text-muted transition hover:text-ink"
          >
            Docs <Icon.Arrow size={11} />
          </a>
          <span className="flex h-8 w-8 items-center justify-center border border-ok/40 bg-ok/10 text-ok">
            <Icon.Terminal size={14} />
          </span>
        </div>
      </div>
    </header>
  );
}
