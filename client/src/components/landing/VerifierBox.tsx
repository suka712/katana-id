import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import geo from "./verifier.json";
import { occluders } from "./occluders";

// The hero's verifier box: a rendered still (design/verifier.py) with a live layer drawn over it.
// The render's camera is orthographic, so a world point maps to the picture by one affine map
// built from the projected axes in verifier.json. Tokens stream along lanes into seven intake
// valves, each one's route lights up across the board under the glass, and its answer leaves
// through one of five outlets. The traffic is simulated in the browser; the page says so.

type V = [number, number];
const X = geo.x as V, Y = geo.y as V, Z = geo.z as V, O = geo.origin as V;
const { ledZ } = geo.box;
const P = geo.ports;
const at = (x: number, y: number, z: number): V => [
  O[0] + X[0] * x + Y[0] * y + Z[0] * z,
  O[1] + X[1] * x + Y[1] * y + Z[1] * z,
];

const VIOLET = "167,134,255";
const CORAL = "255,128,108";
const COLS = geo.leds.cols, ROWS = geo.leds.rows, PITCH = geo.leds.pitch;
const IN_REACH = 4.1, OUT_REACH = 1.9;

// A streak of light on a lane: `head` is its distance along the lane, from the far end for an
// intake (the mouth is at IN_REACH) and from the mouth for an outlet.
type Streak = { lane: number; head: number; len: number; speed: number; ok: boolean; stop: number };
// A token's route across the board: up its intake's column to its outlet's row, then across.
type Route = { col: number; row: number; t: number; dur: number; out: number; ok: boolean };

export type Tally = { ok: number; refused: number };

// The box's outline in picture pixels: the hull of its corners and valve tips
const OUTLINE: V[] = (() => {
  const { L: l, D: d, top } = geo.box;
  const pts: V[] = [];
  for (const x of [-l / 2, l / 2]) for (const y of [-d / 2, d / 2]) for (const z of [-0.06, top + 0.03]) pts.push(at(x, y, z));
  for (const x of P.inX) for (const dz of [-0.17, 0.17]) pts.push(at(x, P.inY, P.z + dz));
  for (const y of P.outY) for (const dz of [-0.17, 0.17]) pts.push(at(P.outX, y, P.z + dz));
  pts.sort((a, b) => a[0] - b[0] || a[1] - b[1]);
  const cross = (o: V, a: V, b: V) => (a[0] - o[0]) * (b[1] - o[1]) - (a[1] - o[1]) * (b[0] - o[0]);
  const lower: V[] = [], upper: V[] = [];
  for (const p of pts) {
    while (lower.length >= 2 && cross(lower[lower.length - 2], lower[lower.length - 1], p) <= 0) lower.pop();
    lower.push(p);
  }
  for (const p of [...pts].reverse()) {
    while (upper.length >= 2 && cross(upper[upper.length - 2], upper[upper.length - 1], p) <= 0) upper.pop();
    upper.push(p);
  }
  return [...lower.slice(0, -1), ...upper.slice(0, -1)];
})();

const ledIndex = (i: number, j: number) => i * ROWS + j;
const colOf = (x: number) => Math.max(0, Math.min(COLS - 1, Math.round(x / PITCH + (COLS - 1) / 2)));
const rowOf = (y: number) => Math.max(0, Math.min(ROWS - 1, Math.round(y / PITCH + (ROWS - 1) / 2)));

export const VerifierBox = ({
  className,
  paused = false,
  onTally,
}: {
  className?: string;
  paused?: boolean;
  onTally?: (t: Tally) => void;
}) => {
  const wrap = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const [still] = useState(() => window.matchMedia("(prefers-reduced-motion: reduce)").matches);
  const pausedRef = useRef(paused);
  const tallyRef = useRef(onTally);
  useEffect(() => {
    pausedRef.current = paused;
    tallyRef.current = onTally;
  });

  useEffect(() => {
    const el = canvas.current!, box = wrap.current!;
    const ctx = el.getContext("2d")!;
    let s = 1, raf = 0, visible = true, last = performance.now(), clock = 0;
    let spawnDebt = 0, burstUntil = 0, nextBurst = 2500, lastTold = 0;
    const ins: Streak[] = [], outs: Streak[] = [], routes: Route[] = [];
    const led = new Float32Array(COLS * ROWS);
    const tint = new Uint8Array(COLS * ROWS);
    const inGlow = new Float32Array(P.inX.length), outGlow = new Float32Array(P.outY.length);
    const outTint = new Uint8Array(P.outY.length);
    const tally: Tally = { ok: 0, refused: 0 };

    const resize = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const w = box.clientWidth;
      el.width = Math.round(w * dpr);
      el.height = Math.round(((w * geo.size[1]) / geo.size[0]) * dpr);
      s = (w / geo.size[0]) * dpr;
    };
    resize();
    const ro = new ResizeObserver(resize);
    ro.observe(box);
    const io = new IntersectionObserver(([e]) => (visible = e.isIntersecting));
    io.observe(box);
    // Let the grid's light pass behind the box
    const outline = () => {
      const r = box.getBoundingClientRect();
      if (r.width < 1) return null;
      const k = r.width / geo.size[0];
      return OUTLINE.map(([x, y]) => [r.left + x * k, r.top + y * k] as [number, number]);
    };
    occluders.add(outline);

    // Points along the lanes, in picture pixels
    const inLane = (k: number, d: number) => at(P.inX[k], P.inY - IN_REACH + d, P.z);
    const outLane = (k: number, d: number) => at(P.outX + d, P.outY[k], P.z);

    const newIn = (): Streak => ({
      lane: Math.floor(Math.random() * P.inX.length),
      head: 0,
      len: 0.3 + Math.random() * 0.7,
      speed: 5 + Math.random() * 5,
      ok: true,
      stop: IN_REACH,
    });
    const newOut = (lane: number, ok: boolean): Streak => ({
      lane,
      head: 0,
      len: ok ? 0.3 + Math.random() * 0.6 : 0.25,
      speed: ok ? 6 + Math.random() * 5 : 3,
      ok,
      stop: ok ? OUT_REACH : 0.55 + Math.random() * 0.3,
    });

    // Lanes: faint rails, brighter near the box
    const rail = (a: V, b: V) => {
      const g = ctx.createLinearGradient(a[0], a[1], b[0], b[1]);
      g.addColorStop(0, `rgba(${VIOLET},0)`);
      g.addColorStop(1, `rgba(${VIOLET},0.22)`);
      ctx.strokeStyle = g;
      ctx.lineWidth = 1.1;
      ctx.beginPath();
      ctx.moveTo(a[0], a[1]);
      ctx.lineTo(b[0], b[1]);
      ctx.stroke();
    };

    // A streak: a bright head fading back along its tail, with a soft halo
    const drawStreak = (a: V, b: V, rgb: string, alpha: number) => {
      const g = ctx.createLinearGradient(a[0], a[1], b[0], b[1]);
      g.addColorStop(0, `rgba(${rgb},0)`);
      g.addColorStop(0.75, `rgba(${rgb},${0.9 * alpha})`);
      g.addColorStop(1, `rgba(255,255,255,${alpha})`);
      ctx.strokeStyle = g;
      ctx.lineWidth = 2.6;
      ctx.beginPath();
      ctx.moveTo(a[0], a[1]);
      ctx.lineTo(b[0], b[1]);
      ctx.stroke();
      ctx.strokeStyle = `rgba(${rgb},${0.14 * alpha})`;
      ctx.lineWidth = 9;
      ctx.stroke();
    };

    const glowAt = (p: V, r: number, rgb: string, k: number) => {
      if (k < 0.02) return;
      const g = ctx.createRadialGradient(p[0], p[1], 0, p[0], p[1], r);
      g.addColorStop(0, `rgba(${rgb},${0.75 * k})`);
      g.addColorStop(1, `rgba(${rgb},0)`);
      ctx.fillStyle = g;
      ctx.fillRect(p[0] - r, p[1] - r, 2 * r, 2 * r);
    };

    const drawLeds = () => {
      ctx.save();
      const o = at(0, 0, ledZ);
      ctx.transform(X[0], X[1], -Y[0], -Y[1], o[0], o[1]);
      for (let i = 0; i < COLS; i++) {
        for (let j = 0; j < ROWS; j++) {
          const v = led[ledIndex(i, j)];
          if (v < 0.02) continue;
          const x = (i - (COLS - 1) / 2) * PITCH, y = -(j - (ROWS - 1) / 2) * PITCH;
          const rgb = tint[ledIndex(i, j)] ? CORAL : VIOLET;
          ctx.fillStyle = `rgba(${rgb},${0.18 * v})`;
          ctx.fillRect(x - 0.12, y - 0.12, 0.24, 0.24);
          ctx.fillStyle = `rgba(${rgb},${0.95 * v})`;
          ctx.fillRect(x - 0.045, y - 0.045, 0.09, 0.09);
          if (v > 0.55) {
            ctx.fillStyle = `rgba(255,255,255,${(v - 0.55) * 1.1})`;
            ctx.fillRect(x - 0.026, y - 0.026, 0.052, 0.052);
          }
        }
      }
      ctx.restore();
    };

    const draw = () => {
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.clearRect(0, 0, el.width, el.height);
      ctx.setTransform(s, 0, 0, s, 0, 0);
      ctx.globalCompositeOperation = "lighter";
      ctx.lineCap = "round";
      P.inX.forEach((_, k) => rail(inLane(k, 0), inLane(k, IN_REACH)));
      P.outY.forEach((_, k) => rail(outLane(k, OUT_REACH), outLane(k, 0)));
      for (const k of ins) {
        const head = Math.min(k.head, k.stop), tail = Math.max(0, Math.min(k.head - k.len, k.stop));
        if (head - tail > 0.005) drawStreak(inLane(k.lane, tail), inLane(k.lane, head), VIOLET, Math.min(1, k.head / 0.6));
      }
      for (const k of outs) {
        const head = Math.min(k.head, k.stop), tail = Math.max(0, k.head - k.len);
        const fade = k.ok
          ? 1 - Math.max(0, (head - OUT_REACH * 0.45) / (OUT_REACH * 0.55))
          : 1 - Math.max(0, (k.head - k.stop) / 0.5);
        if (head - tail > 0.005 && fade > 0) drawStreak(outLane(k.lane, tail), outLane(k.lane, head), k.ok ? VIOLET : CORAL, fade);
      }
      const r = 0.42 * Math.hypot(X[0], X[1]);
      P.inX.forEach((_, k) => glowAt(inLane(k, IN_REACH), r, VIOLET, inGlow[k]));
      P.outY.forEach((_, k) => glowAt(outLane(k, 0), r, outTint[k] ? CORAL : VIOLET, outGlow[k]));
      drawLeds();
      ctx.globalCompositeOperation = "source-over";
    };

    const step = (dt: number) => {
      clock += dt;
      const sec = dt / 1000;

      // Traffic swells and ebbs, with a burst every few seconds
      if (clock > nextBurst) {
        burstUntil = clock + 1100 + Math.random() * 700;
        nextBurst = clock + 4000 + Math.random() * 3500;
      }
      const rate = 26 * (0.75 + 0.35 * Math.sin(clock / 2300)) * (clock < burstUntil ? 2.6 : 1);
      spawnDebt += rate * sec;
      while (spawnDebt >= 1) {
        ins.push(newIn());
        spawnDebt -= 1;
      }

      // Intakes: a streak that reaches its mouth is swallowed and its route starts
      for (let n = ins.length - 1; n >= 0; n--) {
        const k = ins[n];
        const before = k.head;
        k.head += k.speed * sec;
        if (before < k.stop && k.head >= k.stop) {
          inGlow[k.lane] = Math.min(1, inGlow[k.lane] + 0.7);
          const out = Math.floor(Math.random() * P.outY.length);
          routes.push({
            col: colOf(P.inX[k.lane]),
            row: rowOf(P.outY[out]),
            t: 0,
            dur: 260 + Math.random() * 220,
            out,
            ok: Math.random() > 0.07,
          });
        }
        if (k.head - k.len >= k.stop) ins.splice(n, 1);
      }

      // Routes: a light runs up the intake's column to the outlet's row, then across to the edge
      for (let n = routes.length - 1; n >= 0; n--) {
        const r = routes[n];
        r.t += dt;
        const p = Math.min(1, r.t / r.dur);
        const up = r.row, across = COLS - 1 - r.col;
        const d = p * (up + across);
        const i = d <= up ? r.col : r.col + Math.round(d - up);
        const j = d <= up ? Math.round(d) : r.row;
        const here = ledIndex(i, j);
        led[here] = Math.max(led[here], 1);
        tint[here] = 0;
        if (p >= 1) {
          routes.splice(n, 1);
          outs.push(newOut(r.out, r.ok));
          outGlow[r.out] = Math.min(1, outGlow[r.out] + 0.8);
          outTint[r.out] = r.ok ? 0 : 1;
          if (r.ok) tally.ok++;
          else {
            tally.refused++;
            for (let a = COLS - 2; a < COLS; a++) {
              led[ledIndex(a, r.row)] = 1;
              tint[ledIndex(a, r.row)] = 1;
            }
          }
        }
      }
      for (let n = outs.length - 1; n >= 0; n--) {
        const k = outs[n];
        k.head += k.speed * sec;
        if (k.head - k.len > k.stop + (k.ok ? 0 : 0.5)) outs.splice(n, 1);
      }

      // Lights and mouths fade; a few lights idle
      const fade = Math.exp(-dt / 220), mouthFade = Math.exp(-dt / 160);
      for (let n = 0; n < led.length; n++) led[n] *= fade;
      for (let n = 0; n < inGlow.length; n++) inGlow[n] *= mouthFade;
      for (let n = 0; n < outGlow.length; n++) outGlow[n] *= mouthFade;
      const idle = Math.floor(Math.random() * led.length);
      if (led[idle] < 0.2) {
        led[idle] = 0.22;
        tint[idle] = 0;
      }
      if (clock - lastTold > 200) {
        lastTold = clock;
        tallyRef.current?.({ ...tally });
      }
    };

    const frame = (now: number) => {
      const dt = Math.min(50, now - last);
      last = now;
      if (visible && !document.hidden) {
        if (!pausedRef.current) step(dt);
        draw();
      }
      raf = requestAnimationFrame(frame);
    };

    if (still) {
      // One moment of traffic, held
      for (let n = 0; n < 22; n++) {
        const k = newIn();
        k.head = Math.random() * (IN_REACH + 0.4);
        ins.push(k);
      }
      for (let n = 0; n < 9; n++) {
        const k = newOut(n % P.outY.length, n !== 4);
        k.head = Math.random() * (k.ok ? OUT_REACH * 0.6 : k.stop);
        outs.push(k);
      }
      for (let n = 0; n < led.length; n++) led[n] = Math.random() < 0.12 ? 0.8 : 0.1;
      const paint = () => {
        resize();
        draw();
      };
      paint();
      const ro2 = new ResizeObserver(paint);
      ro2.observe(box);
      return () => {
        occluders.delete(outline);
        ro.disconnect();
        ro2.disconnect();
        io.disconnect();
      };
    }

    raf = requestAnimationFrame(frame);
    return () => {
      occluders.delete(outline);
      cancelAnimationFrame(raf);
      ro.disconnect();
      io.disconnect();
    };
  }, [still]);

  return (
    <div ref={wrap} className={cn("relative", className)} style={{ aspectRatio: `${geo.size[0]} / ${geo.size[1]}` }}>
      <img
        src="/verifier.webp"
        alt="A dark violet box with a glass top over a grid of lights. Streams of light run into seven valves on its front, cross the lights, and leave through five valves on its side."
        width={geo.size[0]}
        height={geo.size[1]}
        className="absolute inset-0 size-full"
      />
      <canvas ref={canvas} aria-hidden className="pointer-events-none absolute inset-0 size-full" />
    </div>
  );
};
