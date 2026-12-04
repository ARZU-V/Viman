// The six presets from the "Make it your launchpad" design (Viman.pdf p.7-12).
// Each preset is just a set of CSS variables; index.css maps them to Tailwind
// colors (bg-panel, text-accent, border-line, ...), so every component follows
// the active theme without knowing which one it is.

const dark = {
  bg: "#0c0d0b",
  panel: "#121311",
  panel2: "#181a16",
  line: "#272924",
  text: "#ebe8e0",
  muted: "#8d8c85",
  faint: "#5b5c56",
  ok: "#7bd88f",
  warn: "#f2b04b",
  err: "#ff6b6b",
  grid: "rgba(255,255,255,0.035)",
  chartMuted: "#6b6b6b",
  scrim: "rgba(5,6,5,0.72)",
};

const light = {
  bg: "#f4f1e8",
  panel: "#fffdf7",
  panel2: "#f1ede2",
  line: "#ddd6c6",
  text: "#1d1b16",
  muted: "#6b665a",
  faint: "#a39d8e",
  ok: "#2f8a46",
  warn: "#a86c0c",
  err: "#c4402f",
  grid: "rgba(0,0,0,0.045)",
  chartMuted: "#5a5a5a",
  scrim: "rgba(40,36,28,0.35)",
};

export const THEMES = [
  { id: "ember", name: "Ember", style: "Pixel", mode: "Dark", accent: "#FF6B00", accentInk: "#0c0d0b", base: dark },
  { id: "terminal", name: "Terminal", style: "Pixel", mode: "Dark", accent: "#B2ED65", accentInk: "#0c0d0b", base: dark },
  { id: "glacier", name: "Glacier", style: "Pixel", mode: "Dark", accent: "#65DDEA", accentInk: "#0c0d0b", base: dark },
  { id: "nebula", name: "Nebula", style: "Pixel", mode: "Dark", accent: "#B79AFF", accentInk: "#0c0d0b", base: dark },
  { id: "rose", name: "Rose", style: "Clean", mode: "Dark", accent: "#FF92BC", accentInk: "#0c0d0b", base: dark },
  // On a light background the raw accent is too pale for text, so Daylight
  // gets a darker accentText for links and labels.
  { id: "daylight", name: "Daylight", style: "Clean", mode: "Light", accent: "#D1A133", accentInk: "#1d1b16", accentText: "#8a6510", base: light },
];

export const DEFAULT_THEME = "ember";

export function getTheme(id) {
  return THEMES.find((t) => t.id === id) || THEMES[0];
}

// cssVars turns a preset into the variables index.css reads.
export function cssVars(theme) {
  const b = theme.base;
  return {
    "--bg": b.bg,
    "--panel": b.panel,
    "--panel-2": b.panel2,
    "--line": b.line,
    "--text": b.text,
    "--muted": b.muted,
    "--faint": b.faint,
    "--ok": b.ok,
    "--warn": b.warn,
    "--err": b.err,
    "--grid": b.grid,
    "--chart-muted": b.chartMuted,
    "--scrim": b.scrim,
    "--accent": theme.accent,
    "--accent-ink": theme.accentInk,
    "--accent-text": theme.accentText || theme.accent,
    "--display":
      theme.style === "Pixel"
        ? '"Pixelify Sans", "JetBrains Mono", monospace'
        : '"Space Grotesk", "Inter", system-ui, sans-serif',
  };
}
