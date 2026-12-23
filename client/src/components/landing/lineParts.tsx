import { useRef, type CSSProperties, type ReactNode } from "react";
import { useInView } from "framer-motion";
import { facePath, seamPath, sidePath, type Rect, type Skin } from "./slabMath";

/** The frame every drawing shares. It moves only while it is on screen. */
export const Figure = ({
  viewBox,
  label,
  loop,
  vars,
  children,
}: {
  viewBox: string;
  label: string;
  loop: number;
  vars?: Record<string, string>;
  children: ReactNode;
}) => {
  const ref = useRef<SVGSVGElement>(null);
  const playing = useInView(ref, { amount: 0.25 });
  return (
    <svg
      ref={ref}
      viewBox={viewBox}
      data-playing={playing}
      className="line-figure h-auto w-full"
      style={{ "--loop": `${loop}s`, ...vars } as CSSProperties}
      role="img"
      aria-label={label}
    >
      {children}
    </svg>
  );
};

/** A part that runs one of the keyframes in index.css, `at` seconds into its loop. */
export const Move = ({
  name,
  at,
  vars,
  children,
}: {
  name: string;
  at: number;
  vars?: Record<string, string>;
  children: ReactNode;
}) => (
  <g className="move" style={{ "--name": name, "--delay": `${-at}s`, ...vars } as CSSProperties}>
    {children}
  </g>
);

export const Slab = ({ rect, z, h, skin, seams }: { rect: Rect; z: number; h: number; skin: Skin; seams?: boolean }) => (
  <g stroke={skin.line} strokeLinejoin="round">
    <path d={sidePath(rect, z, h)} fill={skin.side} />
    {seams && <path d={seamPath(rect, z, h)} fill="none" strokeOpacity={0.6} />}
    <path d={facePath(rect, z + h)} fill={skin.top} />
  </g>
);

export const Mark = ({ rect, z, stroke, fill = "none" }: { rect: Rect; z: number; stroke: string; fill?: string }) => (
  <path d={facePath(rect, z)} stroke={stroke} fill={fill} />
);

/** A label joined to a point on the drawing by a short line. */
export const Callout = ({
  at: [x, y],
  to,
  strong,
  children,
}: {
  at: [number, number];
  to: "right" | "up" | "down";
  strong?: boolean;
  children: string;
}) => {
  const line = { right: "h34", up: "v-24", down: "v24" }[to];
  const text = { right: [x + 43, y], up: [x, y - 36], down: [x, y + 38] }[to];
  return (
    <g>
      <circle cx={x} cy={y} r={2} fill={strong ? "#7DB8F0" : "rgba(255,255,255,0.55)"} />
      <path d={`M${x} ${y}${line}`} stroke={strong ? "#3F7FBF" : "rgba(255,255,255,0.3)"} />
      <text
        x={text[0]}
        y={text[1]}
        dominantBaseline="central"
        textAnchor={to === "right" ? "start" : "middle"}
        className={strong ? "line-label fill-white" : "line-label fill-[#98A1B2]"}
      >
        {children}
      </text>
    </g>
  );
};
