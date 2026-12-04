import { useEffect, useState } from "preact/hooks";
import { LAUNCH_EVENT } from "../lib/api";

// Pixel-art hero from the design: planet, stars, mountains and a rocket.
// Everything is drawn from tiny pixel maps as SVG <rect>s, so it scales
// crisply and recolours with the theme (accent = var(--accent)).
//
// Rocket states: idle (bobbing, flame flickering) → launching (flies off,
// smoke, ground shakes) → returning (drops back in) → idle.

const P = 4; // size of one "pixel" in SVG units

const ROCKET = [
  "...WW...",
  "..WWWW..",
  "..WBBW..",
  "..WBBW..",
  "..WWWW..",
  "..WWWW..",
  ".AWWWWA.",
  "AAWWWWAA",
  "A..AA..A",
];

const FLAME = ["..AYYA..", "...AA...", "...A...."];

const COLORS = {
  W: "var(--text)",
  B: "var(--bg)",
  A: "var(--accent)",
  Y: "#ffd76a",
};

function PixelMap({ rows, x, y }) {
  const out = [];
  rows.forEach((row, ry) =>
    [...row].forEach((c, rx) => {
      if (c !== ".") {
        out.push(<rect key={`${rx}-${ry}`} x={x + rx * P} y={y + ry * P} width={P} height={P} fill={COLORS[c]} />);
      }
    }),
  );
  return out;
}

// A pixel disc: one rect per row, widths from the circle equation.
function Planet({ cx, cy, r }) {
  const rows = [];
  for (let i = -r; i < r; i++) {
    const half = Math.round(Math.sqrt(r * r - (i + 0.5) ** 2));
    rows.push(<rect key={i} x={cx - half * P} y={cy + i * P} width={half * 2 * P} height={P} fill="var(--accent)" />);
  }
  return (
    <g>
      {rows}
      {/* craters */}
      <rect x={cx + 2 * P} y={cy - 3 * P} width={P * 2} height={P} fill="var(--bg)" opacity="0.35" />
      <rect x={cx - 4 * P} y={cy + P} width={P * 3} height={P} fill="var(--bg)" opacity="0.3" />
      <rect x={cx + P} y={cy + 3 * P} width={P} height={P} fill="var(--bg)" opacity="0.3" />
    </g>
  );
}

// Stepped mountain silhouette, generated once from a fixed height profile.
const PROFILE = [2, 3, 3, 4, 6, 5, 4, 5, 7, 9, 8, 6, 5, 6, 8, 11, 10, 8, 7, 6, 7, 9, 8, 6, 4, 5, 6, 5, 3, 4, 6, 8, 7, 5, 4, 3, 4, 5, 3, 2];

function Mountains({ width, baseY, shaking }) {
  const col = width / PROFILE.length;
  return (
    <g className={`mountains ${shaking ? "shaking" : ""}`}>
      {PROFILE.map((h, i) => (
        <g key={i}>
          <rect x={i * col} y={baseY - h * P} width={col + 0.5} height={h * P} fill="var(--line)" />
          <rect x={i * col} y={baseY - h * P} width={col + 0.5} height={P} fill="var(--faint)" opacity="0.8" />
        </g>
      ))}
      <rect x="0" y={baseY} width={width} height={P * 2} fill="var(--line)" />
    </g>
  );
}

const STARS = [
  [70, 18, 0], [150, 46, 0.6], [215, 12, 1.2], [300, 30, 0.3], [380, 14, 1.8], [40, 60, 2.1], [250, 62, 0.9],
];

function Star({ x, y, d }) {
  return (
    <g className="star" style={{ "--d": `${d}s` }} fill="var(--text)">
      <rect x={x} y={y - 3} width="2" height="8" />
      <rect x={x - 3} y={y} width="8" height="2" />
    </g>
  );
}

export function PixelScene() {
  const [phase, setPhase] = useState("idle");

  const launch = () => setPhase((p) => (p === "idle" ? "launching" : p));

  useEffect(() => {
    window.addEventListener(LAUNCH_EVENT, launch);
    return () => window.removeEventListener(LAUNCH_EVENT, launch);
  }, []);

  useEffect(() => {
    if (phase === "launching") {
      const t = setTimeout(() => setPhase("returning"), 1700);
      return () => clearTimeout(t);
    }
    if (phase === "returning") {
      const t = setTimeout(() => setPhase("idle"), 950);
      return () => clearTimeout(t);
    }
  }, [phase]);

  const W = 420;
  const H = 130;
  const baseY = H - 14;
  const rocketX = 348;
  const rocketY = baseY - 62;

  return (
    <svg
      viewBox={`0 0 ${W} ${H}`}
      className="h-full w-full overflow-visible"
      shapeRendering="crispEdges"
      role="img"
      aria-label="Pixel rocket next to a planet. Click to launch."
    >
      {STARS.map(([x, y, d]) => (
        <Star key={`${x}-${y}`} x={x} y={y} d={d} />
      ))}
      <Planet cx={318} cy={34} r={7} />
      <Mountains width={W} baseY={baseY} shaking={phase === "launching"} />

      {phase === "launching" &&
        [-14, -6, 4, 12].map((dx, i) => (
          <rect
            key={dx}
            className="smoke"
            style={{ "--dx": `${dx}px`, "--d": `${i * 0.12}s` }}
            x={rocketX + 12}
            y={baseY - 8}
            width="8"
            height="8"
            fill="var(--faint)"
          />
        ))}

      <g
        className={`rocket cursor-pointer ${phase === "launching" ? "launching" : ""} ${phase === "returning" ? "returning" : ""}`}
        onClick={launch}
      >
        <PixelMap rows={ROCKET} x={rocketX} y={rocketY} />
        <g className="flame">
          <PixelMap rows={FLAME} x={rocketX} y={rocketY + ROCKET.length * P} />
        </g>
      </g>
    </svg>
  );
}
