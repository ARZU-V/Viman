import { createContext } from "preact";
import { useContext, useEffect, useState } from "preact/hooks";
import { DEFAULT_THEME, cssVars, getTheme } from "./themes";

const STORAGE_KEY = "viman.theme";

const ThemeContext = createContext({
  theme: getTheme(DEFAULT_THEME),
  setTheme: () => {},
  customizeOpen: false,
  setCustomizeOpen: () => {},
});

function applyTheme(theme, animate) {
  const root = document.documentElement;
  if (animate) {
    // Briefly enable colour transitions on every element so the whole
    // dashboard cross-fades instead of snapping to the new palette.
    root.classList.add("theme-switching");
    window.setTimeout(() => root.classList.remove("theme-switching"), 450);
  }
  for (const [name, value] of Object.entries(cssVars(theme))) {
    root.style.setProperty(name, value);
  }
  root.dataset.theme = theme.id;
  root.style.colorScheme = theme.mode === "Light" ? "light" : "dark";
}

function readStored() {
  // ?theme=glacier in the URL previews a theme (handy for screenshots).
  const fromUrl = new URLSearchParams(window.location.search).get("theme");
  if (fromUrl) return fromUrl;
  try {
    return localStorage.getItem(STORAGE_KEY) || DEFAULT_THEME;
  } catch {
    return DEFAULT_THEME;
  }
}

// Apply before the first paint so there is no flash of the default theme.
applyTheme(getTheme(readStored()), false);

export function ThemeProvider({ children }) {
  const [themeId, setThemeId] = useState(readStored);
  const [customizeOpen, setCustomizeOpen] = useState(false);
  const theme = getTheme(themeId);

  useEffect(() => {
    applyTheme(theme, true);
    try {
      localStorage.setItem(STORAGE_KEY, theme.id);
    } catch {
      /* private mode: theme just won't persist */
    }
  }, [theme.id]);

  return (
    <ThemeContext.Provider
      value={{ theme, setTheme: setThemeId, customizeOpen, setCustomizeOpen }}
    >
      {children}
    </ThemeContext.Provider>
  );
}

export function useTheme() {
  return useContext(ThemeContext);
}
