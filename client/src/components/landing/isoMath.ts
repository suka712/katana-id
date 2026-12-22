/** Shared isometric projection for the blueprint figures. */
export const S = 44;
const C = Math.cos(Math.PI / 6);
const H = 0.5;

export type P3 = [number, number, number];

export const proj = ([x, y, z]: P3): [number, number] => [(x - y) * C * S, (x + y) * H * S - z * S];

export const pts = (ps: P3[]) => ps.map((p) => proj(p).map((v) => v.toFixed(1)).join(",")).join(" ");

export const LINE = "rgba(255,255,255,0.34)";
export const LINE_SOFT = "rgba(255,255,255,0.16)";

