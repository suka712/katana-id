import { useEffect, useRef, type RefObject } from "react";
import { occluders } from "./occluders";

// Light seeping through the page's grid, as if the rules were cracks in a dark wall with light
// behind it. It reads the 1px rule borders under `root` and merges them into lines. A seep
// starts at a point, usually a junction, and creeps outward along its line over seconds,
// slowing as it goes; its brightness is uneven along the crack and shimmers; a haze spills off
// the line; where it reaches a junction it may leak into the crossing line. Then it recedes.
// One canvas fixed to the viewport. Nothing runs under reduced motion, while paused, or in a
// background tab.

type Seg = { h: boolean; at: number; a: number; b: number; cross: number[] };
type Seep = {
  seg: number;
  origin: number;
  reachLo: number; // how far it will creep, each way
  reachHi: number;
  t: number;
  grow: number;
  hold: number;
  fade: number;
  power: number;
  depth: number;
  phase: number;
  noise: Float32Array; // the crack's unevenness, one value every CELL px from the segment's start
  leaked: Set<number>;
};

const VIOLET: [number, number, number] = [167, 134, 255];
const CELL = 11;
const STOP = 10; // px between gradient stops
const ROOTS = 5; // seeps that start on their own, on screen at once
// The haze: [width in px, strength]
const LAYERS: [number, number][] = [
  [3, 0.5],
  [8, 0.2],
  [18, 0.09],
  [40, 0.038],
];

const smooth = (e0: number, e1: number, x: number) => {
  const t = Math.min(1, Math.max(0, (x - e0) / (e1 - e0)));
  return t * t * (3 - 2 * t);
};
const easeOut = (t: number) => 1 - Math.pow(1 - Math.min(1, t), 3);

export const GridLight = ({ root, paused }: { root: RefObject<HTMLElement | null>; paused: boolean }) => {
  const canvas = useRef<HTMLCanvasElement>(null);
  const pausedRef = useRef(paused);
  useEffect(() => {
    pausedRef.current = paused;
  });

  useEffect(() => {
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const el = canvas.current!, page = root.current!;
    const ctx = el.getContext("2d")!;
    let segs: Seg[] = [], seeps: Seep[] = [];
    let dpr = 1, raf = 0, last = performance.now(), rule = "", sinceSpawn = 99999;

    const size = () => {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      el.width = Math.round(innerWidth * dpr);
      el.height = Math.round(innerHeight * dpr);
    };

    // The rule-coloured 1px borders, in page coordinates, merged into long lines
    const scan = () => {
      if (!rule) {
        const probe = document.createElement("div");
        probe.className = "border border-rule";
        page.appendChild(probe);
        rule = getComputedStyle(probe).borderTopColor;
        probe.remove();
      }
      const raw: Omit<Seg, "cross">[] = [];
      const sy = scrollY;
      for (const node of page.querySelectorAll<HTMLElement>("*")) {
        const cs = getComputedStyle(node);
        const r = node.getBoundingClientRect();
        if (r.width < 1 || r.height < 1) continue;
        const side = (w: string, c: string) => parseFloat(w) >= 1 && parseFloat(w) < 1.6 && c === rule;
        if (side(cs.borderTopWidth, cs.borderTopColor)) raw.push({ h: true, at: r.top + sy + 0.5, a: r.left, b: r.right });
        if (side(cs.borderBottomWidth, cs.borderBottomColor)) raw.push({ h: true, at: r.bottom + sy - 0.5, a: r.left, b: r.right });
        if (side(cs.borderLeftWidth, cs.borderLeftColor)) raw.push({ h: false, at: r.left + 0.5, a: r.top + sy, b: r.bottom + sy });
        if (side(cs.borderRightWidth, cs.borderRightColor)) raw.push({ h: false, at: r.right - 0.5, a: r.top + sy, b: r.bottom + sy });
      }
      const merged: Seg[] = [];
      for (const h of [true, false]) {
        const lines = raw
          .filter((s) => s.h === h)
          .map((s) => ({ ...s, at: Math.round(s.at) }))
          .sort((p, q) => p.at - q.at || p.a - q.a);
        for (const s of lines) {
          const prev = merged[merged.length - 1];
          if (prev && prev.h === h && prev.at === s.at && s.a <= prev.b + 2) prev.b = Math.max(prev.b, s.b);
          else merged.push({ ...s, cross: [] });
        }
      }
      const old = segs;
      segs = merged.filter((s) => s.b - s.a > 80);
      for (const s of segs) {
        for (const t of segs) {
          if (t.h === s.h) continue;
          if (t.at >= s.a - 2 && t.at <= s.b + 2 && s.at >= t.a - 2 && s.at <= t.b + 2) s.cross.push(t.at);
        }
        s.cross.sort((p, q) => p - q);
      }
      // Keep the seeps whose line is still there; drop the rest
      seeps = seeps.flatMap((sp) => {
        const was = old[sp.seg];
        const i = segs.findIndex((s) => s.h === was.h && Math.abs(s.at - was.at) < 1.5 && sp.origin >= s.a && sp.origin <= s.b);
        return i < 0 ? [] : [{ ...sp, seg: i }];
      });
    };

    const crackNoise = (s: Seg) => {
      const n = Math.ceil((s.b - s.a) / CELL) + 2;
      const fine = Float32Array.from({ length: n }, () => Math.random());
      const coarse = Float32Array.from({ length: Math.ceil(n / 5) + 2 }, () => Math.random());
      // Mostly lit, with dim stretches and a few bright fissures
      return Float32Array.from({ length: n }, (_, i) => {
        const c = coarse[Math.floor(i / 5)] * (1 - (i % 5) / 5) + coarse[Math.floor(i / 5) + 1] * ((i % 5) / 5);
        const v = 0.25 + 0.55 * c + 0.45 * fine[i] * fine[i];
        return Math.min(1.35, v);
      });
    };
    const noiseAt = (sp: Seep, s: Seg, x: number) => {
      const f = (x - s.a) / CELL, i = Math.max(0, Math.floor(f)), k = f - i;
      const a = sp.noise[Math.min(i, sp.noise.length - 1)], b = sp.noise[Math.min(i + 1, sp.noise.length - 1)];
      const w = (1 - Math.cos(k * Math.PI)) / 2;
      return a * (1 - w) + b * w;
    };

    const visibleSeg = (s: Seg) => {
      const top = scrollY - 80, bottom = scrollY + innerHeight + 80;
      return s.h ? s.at > top && s.at < bottom : s.b > top && s.a < bottom;
    };

    const start = (i: number, origin: number, power: number, depth: number) => {
      const s = segs[i];
      const reach = (depth ? 120 : 220) + Math.random() * (depth ? 260 : 520);
      seeps.push({
        seg: i,
        origin,
        reachLo: Math.min(origin - s.a, reach * (0.6 + Math.random() * 0.8)),
        reachHi: Math.min(s.b - origin, reach * (0.6 + Math.random() * 0.8)),
        t: 0,
        grow: 3200 + Math.random() * 2600,
        hold: 1400 + Math.random() * 2600,
        fade: 2600 + Math.random() * 2200,
        power,
        depth,
        phase: Math.random() * 1000,
        noise: crackNoise(s),
        leaked: new Set(),
      });
    };

    const spawn = () => {
      const seen = segs.map((s, i) => [s, i] as const).filter(([s]) => visibleSeg(s) && s.cross.length);
      if (!seen.length) return;
      const [s, i] = seen[Math.floor(Math.random() * seen.length)];
      // Clamp the origin to the visible part of a vertical line
      const inView = s.cross.filter((c) => (s.h ? c > 0 && c < innerWidth : c > scrollY && c < scrollY + innerHeight));
      const pool = inView.length ? inView : s.cross;
      start(i, pool[Math.floor(Math.random() * pool.length)], 0.85 + Math.random() * 0.4, 0);
    };

    const envelope = (sp: Seep) => {
      const rise = smooth(0, 1, sp.t / 1400);
      const out = sp.t > sp.grow + sp.hold ? 1 - smooth(0, 1, (sp.t - sp.grow - sp.hold) / sp.fade) : 1;
      return rise * out;
    };
    const extent = (sp: Seep) => {
      const spread = easeOut(sp.t / sp.grow);
      const recede = sp.t > sp.grow + sp.hold ? 1 - 0.35 * smooth(0, 1, (sp.t - sp.grow - sp.hold) / sp.fade) : 1;
      return spread * recede;
    };

    const step = (dt: number) => {
      sinceSpawn += dt;
      let roots = 0;
      for (let n = seeps.length - 1; n >= 0; n--) {
        const sp = seeps[n];
        sp.t += dt;
        if (sp.t > sp.grow + sp.hold + sp.fade) {
          seeps.splice(n, 1);
          continue;
        }
        if (!sp.depth && visibleSeg(segs[sp.seg])) roots++;
        // Leak into crossing lines the light has reached
        if (sp.depth < 2 && sp.t < sp.grow + sp.hold) {
          const s = segs[sp.seg], e = extent(sp);
          for (const c of s.cross) {
            if (sp.leaked.has(c) || Math.abs(c - sp.origin) < 2) continue;
            const d = c - sp.origin;
            if ((d < 0 && -d <= sp.reachLo * e) || (d > 0 && d <= sp.reachHi * e)) {
              sp.leaked.add(c);
              if (Math.random() < 0.5) {
                const t = segs.findIndex((o) => o.h !== s.h && Math.abs(o.at - c) < 2.5 && s.at >= o.a - 2 && s.at <= o.b + 2);
                if (t >= 0) start(t, s.at, sp.power * 0.68, sp.depth + 1);
              }
            }
          }
        }
      }
      if (roots < ROOTS && sinceSpawn > 900) {
        spawn();
        sinceSpawn = Math.random() * 600;
      }
    };

    const drawSeep = (sp: Seep, time: number) => {
      const s = segs[sp.seg];
      const env = envelope(sp) * sp.power;
      if (env < 0.01) return;
      const e = extent(sp);
      const lo = sp.origin - sp.reachLo * e, hi = sp.origin + sp.reachHi * e;
      if (hi - lo < 2) return;
      // Off screen: skip
      if (s.h ? s.at < scrollY - 60 || s.at > scrollY + innerHeight + 60 : hi < scrollY - 60 || lo > scrollY + innerHeight + 60) return;

      const level = (x: number) => {
        const d = x - sp.origin, reach = d < 0 ? sp.reachLo * e : sp.reachHi * e;
        const r = Math.abs(d) / Math.max(reach, 1);
        const profile = (1 - smooth(0.45, 1, r)) * (0.45 + 0.55 * Math.exp(-r * 1.6));
        const shimmer = 0.78 + 0.22 * Math.sin(time * 0.0013 + x * 0.021 + sp.phase) * Math.sin(time * 0.0007 + x * 0.006);
        return env * profile * noiseAt(sp, s, x) * shimmer;
      };

      const [x0, y0, x1, y1] = s.h ? [lo, s.at, hi, s.at] : [s.at, lo, s.at, hi];
      const core = ctx.createLinearGradient(x0, y0, x1, y1);
      const haze = ctx.createLinearGradient(x0, y0, x1, y1);
      const n = Math.max(2, Math.ceil((hi - lo) / STOP));
      for (let i = 0; i <= n; i++) {
        const u = i / n, a = Math.min(1, level(lo + (hi - lo) * u));
        const w = Math.max(0, a - 0.5) * 1.6; // the brightest stretches run white
        const c = VIOLET.map((v) => Math.round(v + (255 - v) * w));
        core.addColorStop(u, `rgba(${c[0]},${c[1]},${c[2]},${a})`);
        haze.addColorStop(u, `rgba(${VIOLET[0]},${VIOLET[1]},${VIOLET[2]},${a})`);
      }
      const bar = (width: number) =>
        s.h ? ctx.fillRect(lo, s.at - width / 2, hi - lo, width) : ctx.fillRect(s.at - width / 2, lo, width, hi - lo);
      ctx.fillStyle = haze;
      for (const [w, k] of LAYERS) {
        ctx.globalAlpha = k;
        bar(w);
      }
      ctx.globalAlpha = 1;
      ctx.fillStyle = core;
      bar(1.3);

      // Junctions the light has reached gather it
      for (const c of s.cross) {
        if (c < lo || c > hi) continue;
        const a = level(c);
        if (a < 0.05) continue;
        const [cx, cy] = s.h ? [c, s.at] : [s.at, c];
        const g = ctx.createRadialGradient(cx, cy, 0, cx, cy, 16);
        g.addColorStop(0, `rgba(${VIOLET.join(",")},${0.5 * a})`);
        g.addColorStop(1, `rgba(${VIOLET.join(",")},0)`);
        ctx.fillStyle = g;
        ctx.fillRect(cx - 16, cy - 16, 32, 32);
        ctx.fillStyle = `rgba(255,255,255,${0.7 * a})`;
        ctx.fillRect(cx - 1.5, cy - 1.5, 3, 3);
      }
    };

    let time = 0;
    const draw = () => {
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.clearRect(0, 0, el.width, el.height);
      ctx.setTransform(dpr, 0, 0, dpr, 0, -scrollY * dpr);
      ctx.globalCompositeOperation = "lighter";
      for (const sp of seeps) drawSeep(sp, time);
      ctx.globalCompositeOperation = "destination-out";
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.fillStyle = "#000";
      for (const outline of occluders) {
        const pts = outline();
        if (!pts || pts.length < 3) continue;
        ctx.beginPath();
        ctx.moveTo(pts[0][0], pts[0][1]);
        for (const [x, y] of pts.slice(1)) ctx.lineTo(x, y);
        ctx.closePath();
        ctx.fill();
      }
      ctx.globalCompositeOperation = "source-over";
    };

    const frame = (now: number) => {
      const dt = Math.min(50, now - last);
      last = now;
      if (!document.hidden && !pausedRef.current) {
        time += dt;
        step(dt);
        draw();
      } else if (pausedRef.current) draw(); // hold still, but follow the scroll
      raf = requestAnimationFrame(frame);
    };

    size();
    let timer = 0;
    const rescan = () => {
      window.clearTimeout(timer);
      timer = window.setTimeout(scan, 150);
    };
    const onResize = () => {
      size();
      rescan();
    };
    addEventListener("resize", onResize);
    const ro = new ResizeObserver(rescan);
    ro.observe(page);
    document.fonts.ready.then(() => {
      scan();
      sinceSpawn = 99999;
    });
    raf = requestAnimationFrame(frame);
    return () => {
      cancelAnimationFrame(raf);
      window.clearTimeout(timer);
      removeEventListener("resize", onResize);
      ro.disconnect();
    };
  }, [root]);

  return <canvas ref={canvas} aria-hidden className="pointer-events-none fixed inset-0 z-[45] size-full" />;
};
