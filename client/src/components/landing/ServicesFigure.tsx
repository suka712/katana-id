import { useId } from "react";
import { proj, S, type P3 } from "./isoMath";
import { Callout, Figure, Mark, Move, Slab } from "./lineParts";
import { BLUE, facePath, GREY, LIT, risePath, type Rect } from "./slabMath";

const LOOP = 12;
const COUNT = 18;
const HUB = 2.8;
const HUB_H = 0.42;
const SIDE = 1.8;
const SIDE_H = 0.45;
const FAR = 5.2; // from the middle of Katana to the middle of a service
const LANE = 0.4; // each track has an outbound and an inbound lane

type Dir = [number, number];
const AGENTS: Dir = [-1, 0];
const TOOLS: Dir[] = [
  [1, 0],
  [0, -1],
  [0, 1],
];
const ALL: Dir[] = [AGENTS, ...TOOLS];

const square = ([cx, cy]: Dir, size: number, r: number): Rect => ({ x: cx - size / 2, y: cy - size / 2, w: size, d: size, r });
const pill = (x: number, y: number, w: number, d: number): Rect => ({ x, y, w, d, r: Math.min(w, d) / 2 });

/** A point on a track: `t` out from Katana's middle, on the lane to one side. */
const onTrack = ([dx, dy]: Dir, t: number, lane: number): Dir => [dx * t + dy * lane, dy * t - dx * lane];

const Track = ({ dir, lane }: { dir: Dir; lane: number }) => {
  const [ax, ay] = onTrack(dir, 1.2, lane);
  const [bx, by] = onTrack(dir, FAR - 0.6, lane);
  const g = 0.32;
  return (
    <Mark
      rect={pill(Math.min(ax, bx) - g, Math.min(ay, by) - g, Math.abs(ax - bx) + g * 2, Math.abs(ay - by) + g * 2)}
      z={0}
      stroke={GREY.soft}
      fill="#06080B"
    />
  );
};

type Ray = "ask" | "reply" | "refused";
const RAYS: Record<Ray, { beam: string; tip: string }> = {
  ask: { beam: "#7DB8F0", tip: "#F2F9FF" },
  reply: { beam: "#2F6FB5", tip: "#8CC3F5" },
  refused: { beam: "#E5566B", tip: "#FFD5DA" },
};
const RAY = 1.7; // tail to tip

/** A ray of light running along one lane. It starts and ends hidden under a block. */
const Leg = ({ dir, out, at, ray }: { dir: Dir; out: boolean; at: number; ray: Ray }) => {
  const id = useId();
  const lane = out ? LANE : -LANE;
  const point = (t: number) => proj([...onTrack(dir, t, lane), 0] as P3);
  // Where the tip starts and stops, and where the tail is at the start.
  const [from, to, back] = out ? [1, FAR + 0.8, 1 - RAY] : [FAR - 0.7, -0.6, FAR - 0.7 + RAY];
  const [ax, ay] = point(from);
  const [bx, by] = point(to);
  const [tx, ty] = point(back);
  const d = `M${tx.toFixed(1)} ${ty.toFixed(1)}L${ax.toFixed(1)} ${ay.toFixed(1)}`;
  const { beam, tip } = RAYS[ray];
  return (
    <Move name="leg" at={at} vars={{ "--dx": `${(bx - ax).toFixed(1)}px`, "--dy": `${(by - ay).toFixed(1)}px` }}>
      <linearGradient id={id} gradientUnits="userSpaceOnUse" x1={tx} y1={ty} x2={ax} y2={ay}>
        <stop offset="0" stopColor={beam} stopOpacity={0} />
        <stop offset="0.75" stopColor={beam} />
        <stop offset="1" stopColor={tip} />
      </linearGradient>
      <g stroke={`url(#${id})`} strokeLinecap="round">
        <path d={d} strokeWidth={11} strokeOpacity={0.14} />
        <path d={d} strokeWidth={6} strokeOpacity={0.25} />
        <path d={d} strokeWidth={2.2} />
      </g>
    </Move>
  );
};

/** Agent to Katana, on to a tool, and the reply home. Fractions are of the loop. */
const JOURNEYS = Array.from({ length: COUNT }, (_, i) => ({ start: (i * LOOP) / COUNT, tool: TOOLS[i % 3], ok: i % 9 !== 4 }));

const MODULES = Array.from({ length: 9 }, (_, i) => {
  const at: Dir = [((i % 3) - 1) * 0.8, (Math.floor(i / 3) - 1) * 0.8];
  return { at, high: [0.35, 0.8, 0.5, 1.0, 1.35, 0.7, 0.45, 0.95, 0.3][i], lit: i === 4 || i === 1, delay: ((i * 4) % 9) * 1.3 };
});
const MODULE_H = 1.6;

const Glyph = ({ dir, i }: { dir: Dir; i: number }) => {
  const [cx, cy] = [dir[0] * FAR, dir[1] * FAR];
  const z = SIDE_H;
  if (i === 0)
    // Agents: a prompt and its lines
    return (
      <>
        <Mark rect={pill(cx - 0.55, cy - 0.51, 1.10, 0.26)} z={z} stroke={GREY.line} />
        <Mark rect={pill(cx - 0.55, cy - 0.09, 0.77, 0.19)} z={z} stroke={GREY.soft} />
        <Mark rect={pill(cx - 0.55, cy + 0.26, 0.94, 0.19)} z={z} stroke={GREY.soft} />
      </>
    );
  if (i === 1)
    // Payments: a card with its stripe
    return (
      <>
        <Mark rect={{ x: cx - 0.6, y: cy - 0.41, w: 1.2, d: 0.82, r: 0.14 }} z={z} stroke={GREY.line} />
        <Mark rect={pill(cx - 0.42, cy - 0.22, 0.85, 0.14)} z={z} stroke={GREY.soft} />
        <Mark rect={pill(cx - 0.42, cy + 0.10, 0.36, 0.14)} z={z} stroke={GREY.soft} />
      </>
    );
  if (i === 2)
    // Calendar: days
    return (
      <>
        {Array.from({ length: 9 }, (_, k) => (
          <Mark key={k} rect={square([cx + ((k % 3) - 1) * 0.41, cy + (Math.floor(k / 3) - 1) * 0.41], 0.27, 0.07)} z={z} stroke={k === 5 ? GREY.line : GREY.soft} />
        ))}
      </>
    );
  // Code: indented lines
  return (
    <>
      {[
        [0, 0.8],
        [0.3, 0.9],
        [0.3, 0.6],
        [0, 0.45],
      ].map(([dx, w], k) => (
        <Mark key={k} rect={pill(cx - 0.55 + dx, cy - 0.56 + k * 0.32, w, 0.17)} z={z} stroke={k === 0 ? GREY.line : GREY.soft} />
      ))}
    </>
  );
};

const top = ([dx, dy]: Dir) => proj([dx * FAR - SIDE / 2 + 0.09, dy * FAR - SIDE / 2 + 0.09, SIDE_H] as P3);
const bottom = ([dx, dy]: Dir) => proj([dx * FAR + SIDE / 2 - 0.09, dy * FAR + SIDE / 2 - 0.09, 0] as P3);

export const ServicesFigure = () => {
  const id = useId();
  const hub = square([0, 0], HUB, 0.4);
  return (
    <Figure
      viewBox="-275 -218 550 420"
      loop={LOOP}
      label="Katana sits between your agents, payments, calendar and code. Requests and replies run both ways as rays of light, and a refused request turns back in red. Blocks on Katana rise and sink with the traffic."
    >
      {ALL.map((d) => (
        <g key={d.join()}>
          <Track dir={d} lane={LANE} />
          <Track dir={d} lane={-LANE} />
        </g>
      ))}

      {JOURNEYS.map(({ start, tool, ok }, i) => {
        const leg = (f: number) => (((start - f * LOOP) % LOOP) + LOOP) % LOOP;
        return (
          <g key={i}>
            <Leg dir={AGENTS} out={false} at={leg(0)} ray="ask" />
            {ok && <Leg dir={tool} out at={leg(0.2)} ray="ask" />}
            {ok && <Leg dir={tool} out={false} at={leg(0.42)} ray="reply" />}
            <Leg dir={AGENTS} out at={leg(0.62)} ray={ok ? "reply" : "refused"} />
          </g>
        );
      })}

      {/* Back to front, so nearer blocks cover what runs into them */}
      {[0, 2].map((i) => (
        <g key={i}>
          <Slab rect={square([ALL[i][0] * FAR, ALL[i][1] * FAR], SIDE, 0.3)} z={0} h={SIDE_H} skin={GREY} seams />
          <Glyph dir={ALL[i]} i={i} />
        </g>
      ))}

      <Slab rect={hub} z={0} h={HUB_H} skin={BLUE} seams />
      {MODULES.map((m, i) => {
        const hole = square(m.at, 0.6, 0.13);
        const px = (h: number) => `${((MODULE_H - h) * S).toFixed(1)}px`;
        return (
          <g key={i}>
            <path d={facePath(hole, HUB_H)} fill="#051223" stroke={BLUE.line} />
            <clipPath id={`${id}-${i}`}>
              <path d={facePath(hole, HUB_H)} />
              <path d={risePath(hole, HUB_H, 3)} />
            </clipPath>
            <g clipPath={`url(#${id}-${i})`}>
              <Move name="module-rise" at={m.delay} vars={{ "--low": px(0.06), "--high": px(m.high) }}>
                <Slab
                  rect={square(m.at, 0.56, 0.12)}
                  z={HUB_H}
                  h={MODULE_H}
                  skin={m.lit ? LIT : { line: "#5D9FDD", top: "#1D5288", side: "#123D6E" }}
                />
              </Move>
            </g>
          </g>
        );
      })}

      {[1, 3].map((i) => (
        <g key={i}>
          <Slab rect={square([ALL[i][0] * FAR, ALL[i][1] * FAR], SIDE, 0.3)} z={0} h={SIDE_H} skin={GREY} seams />
          <Glyph dir={ALL[i]} i={i} />
        </g>
      ))}

      <Callout at={top(AGENTS)} to="up">
        Agents
      </Callout>
      <Callout at={top(TOOLS[1])} to="up">
        Calendar
      </Callout>
      <Callout at={bottom(TOOLS[2])} to="down">
        Code
      </Callout>
      <Callout at={bottom(TOOLS[0])} to="down">
        Payments
      </Callout>
      <Callout at={proj([HUB / 2 - 0.12, -HUB / 2 + 0.12, HUB_H] as P3)} to="right" strong>
        Katana
      </Callout>
    </Figure>
  );
};
