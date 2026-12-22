/**
 * A tiny isometric drawing kit for the blueprint figures. Every figure uses the
 * same projection, line weight and surface shades, so they read as one set.
 *
 * World axes: x runs down-right, y runs down-left, z runs up. One unit = S px.
 */
import type { ReactNode } from "react";

import { LINE, LINE_SOFT, proj, pts, type P3 } from "./isoMath";

/** Surface shades: lit top, left side, right side. */
const DARK = { top: "#0D1016", left: "#090B10", right: "#06080B" };
const BLUE = { top: "#4C9BE6", left: "#1F5EAD", right: "#163F78" };

export type Tone = "dark" | "blue";

/** A rectangular block with its near corner at (x, y, z). */
export const Box = ({
  at: [x, y, z],
  size: [w, d, h],
  tone = "dark",
  stroke = LINE,
}: {
  at: P3;
  size: P3;
  tone?: Tone;
  stroke?: string;
}) => {
  const f = tone === "blue" ? BLUE : DARK;
  const top: P3[] = [
    [x, y, z + h],
    [x + w, y, z + h],
    [x + w, y + d, z + h],
    [x, y + d, z + h],
  ];
  // Visible sides face +y (left on screen) and +x (right on screen).
  const left: P3[] = [
    [x, y + d, z],
    [x + w, y + d, z],
    [x + w, y + d, z + h],
    [x, y + d, z + h],
  ];
  const right: P3[] = [
    [x + w, y, z],
    [x + w, y + d, z],
    [x + w, y + d, z + h],
    [x + w, y, z + h],
  ];
  return (
    <g stroke={stroke} strokeWidth={1} strokeLinejoin="round">
      <polygon points={pts(left)} fill={f.left} />
      <polygon points={pts(right)} fill={f.right} />
      <polygon points={pts(top)} fill={f.top} />
    </g>
  );
};

/** A flat shape lying on a horizontal plane at height z. */
export const Flat = ({
  points,
  z,
  fill = "none",
  stroke = LINE,
  dash,
}: {
  points: [number, number][];
  z: number;
  fill?: string;
  stroke?: string;
  dash?: string;
}) => (
  <polygon
    points={pts(points.map(([x, y]) => [x, y, z] as P3))}
    fill={fill}
    stroke={stroke}
    strokeWidth={1}
    strokeDasharray={dash}
    strokeLinejoin="round"
  />
);

/** A line through world points. */
export const Path = ({
  through,
  stroke = LINE,
  dash,
  width = 1,
}: {
  through: P3[];
  stroke?: string;
  dash?: string;
  width?: number;
}) => (
  <polyline
    points={pts(through)}
    fill="none"
    stroke={stroke}
    strokeWidth={width}
    strokeDasharray={dash}
    strokeLinecap="round"
    strokeLinejoin="round"
  />
);

/**
 * A small mono label joined to a point on an object by a leader line. The text sits
 * just above the object's highest point (or below `clear` when `below` is set), so it
 * never lands on the drawing.
 */
export const Label = ({
  at,
  clear,
  below = false,
  children,
}: {
  at: P3;
  clear: P3;
  below?: boolean;
  children: ReactNode;
}) => {
  const [x, y] = proj(at);
  const edge = proj(clear)[1];
  const ty = below ? edge + 34 : edge - 22;
  return (
    <g>
      <line x1={x} y1={y} x2={x} y2={below ? ty - 12 : ty + 6} stroke={LINE_SOFT} strokeWidth={1} />
      <text
        x={x}
        y={ty}
        textAnchor="middle"
        className="fill-white/50 font-mono"
        style={{ fontSize: 10, letterSpacing: "0.08em" }}
      >
        {children}
      </text>
    </g>
  );
};
