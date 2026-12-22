import { proj, type P3 } from "./isoMath";

type P2 = [number, number];
export type Rect = { x: number; y: number; w: number; d: number; r: number };

const STEPS = 10;

const arc = (cx: number, cy: number, r: number, from: number, to: number): P2[] =>
  Array.from({ length: STEPS + 1 }, (_, i) => {
    const a = from + ((to - from) * i) / STEPS;
    return [cx + r * Math.cos(a), cy + r * Math.sin(a)];
  });

const line = (points: P2[], z: number, start = "M") =>
  points
    .map(([x, y], i) => {
      const [sx, sy] = proj([x, y, z] as P3);
      return `${i ? "L" : start}${sx.toFixed(1)} ${sy.toFixed(1)}`;
    })
    .join("");

/** A rounded rectangle lying flat at height z. */
export const facePath = ({ x, y, w, d, r }: Rect, z: number) => {
  const q = Math.PI / 2;
  return `${line(
    [
      ...arc(x + r, y + r, r, 2 * q, 3 * q),
      ...arc(x + w - r, y + r, r, 3 * q, 4 * q),
      ...arc(x + w - r, y + d - r, r, 0, q),
      ...arc(x + r, y + d - r, r, q, 2 * q),
    ],
    z,
  )}Z`;
};

/** The visible side of a rounded slab: its front outline swept from z to z + h. */
export const sidePath = ({ x, y, w, d, r }: Rect, z: number, h: number) => {
  const q = Math.PI / 4;
  // From the rightmost point on screen, round the near corner, to the leftmost.
  const front = [
    ...arc(x + w - r, y + r, r, -q, 0),
    ...arc(x + w - r, y + d - r, r, 0, 2 * q),
    ...arc(x + r, y + d - r, r, 2 * q, 3 * q),
  ];
  return `${line(front, z + h)}${line([...front].reverse(), z, "L")}Z`;
};

/** The two seams where the near corner starts to turn. */
export const seamPath = ({ x, y, w, d, r }: Rect, z: number, h: number) =>
  ([
    [x + w, y + d - r],
    [x + w - r, y + d],
  ] as P2[])
    .map((p) => line([p], z + h) + line([p], z, "L"))
    .join("");

/** Everything at or above a flat opening at height z: clips things that rise out of a hole. */
export const risePath = ({ x, y, w, d, r }: Rect, z: number, up: number) => {
  const q = Math.PI / 4;
  const front = [
    ...arc(x + w - r, y + r, r, -q, 0),
    ...arc(x + w - r, y + d - r, r, 0, 2 * q),
    ...arc(x + r, y + d - r, r, 2 * q, 3 * q),
  ];
  return `${line(front, z)}${line([front[front.length - 1], front[0]], z + up, "L")}Z`;
};

/** An upright rounded card facing down-left, standing at depth y. */
export const cardPath = (x: number, w: number, y: number, z: number, h: number, r: number) => {
  const q = Math.PI / 2;
  const points = [
    ...arc(x + r, z + r, r, 2 * q, 3 * q),
    ...arc(x + w - r, z + r, r, 3 * q, 4 * q),
    ...arc(x + w - r, z + h - r, r, 0, q),
    ...arc(x + r, z + h - r, r, q, 2 * q),
  ];
  return `${points
    .map(([px, pz], i) => {
      const [sx, sy] = proj([px, y, pz] as P3);
      return `${i ? "L" : "M"}${sx.toFixed(1)} ${sy.toFixed(1)}`;
    })
    .join("")}Z`;
};

export type Skin = { line: string; top: string; side: string };

export const GREY = { line: "rgba(255,255,255,0.3)", soft: "rgba(255,255,255,0.15)", top: "#0A0C10", side: "#07080B" };
export const BLUE = { line: "#3F7FBF", soft: "#2A5C91", top: "#0A2342", side: "#0E335F" };
export const LIT = { line: "#B5DAF8", top: "#7DB8F0", side: "#4585C4" };
/** A reply on its way back: the same tile, hollow. */
export const REPLY = { line: "#7DB8F0", top: "#0C2B50", side: "#0A2342" };
export const RED = { line: "#FDA4AF", top: "#4A1B26", side: "#32121A" };
