import { useEffect, useRef, type RefObject } from "react";

// Light running along the page's grid. It reads the 1px rule borders of everything under `root`,
// merges them into long lines, and sends pulses along them; a pulse may turn where two lines
// meet, and the junction flashes as it does. One canvas, fixed to the viewport; nothing runs
// under reduced motion, while paused, or in a background tab.

type Seg = { h: boolean; at: number; a: number; b: number; cross: number[] };
type Pulse = { seg: number; dir: 1 | -1; pos: number; speed: number; len: number; trail: [number, number][]; run: number; max: number };
type Flash = { x: number; y: number; k: number };

const RGB = "167,134,255";
const TARGET = 7; // pulses on screen at once

export const GridPulses = ({ root, paused }: { root: RefObject<HTMLElement | null>; paused: boolean }) => {
  const canvas = useRef<HTMLCanvasElement>(null);
  const pausedRef = useRef(paused);
  useEffect(() => {
    pausedRef.current = paused;
  });

  useEffect(() => {
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
    const el = canvas.current!, page = root.current!;
    const ctx = el.getContext("2d")!;
    let segs: Seg[] = [], pulses: Pulse[] = [];
    const flashes: Flash[] = [];
    let dpr = 1, raf = 0, last = performance.now(), rule = "";

    const size = () => {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      el.width = Math.round(innerWidth * dpr);
      el.height = Math.round(innerHeight * dpr);
    };

    // Collect the rule-coloured 1px borders, in page coordinates, merged into long lines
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
      segs = merged.filter((s) => s.b - s.a > 60);
      // Where each line crosses or meets a line the other way
      for (const s of segs) {
        for (const t of segs) {
          if (t.h === s.h) continue;
          if (t.at >= s.a - 2 && t.at <= s.b + 2 && s.at >= t.a - 2 && s.at <= t.b + 2) s.cross.push(t.at);
        }
        s.cross.sort((p, q) => p - q);
      }
      pulses = [];
    };

    const point = (s: Seg, pos: number): [number, number] => (s.h ? [pos, s.at] : [s.at, pos]);
    const onScreen = (s: Seg) => {
      const top = scrollY, bottom = scrollY + innerHeight;
      return s.h ? s.at > top && s.at < bottom : s.b > top && s.a < bottom;
    };

    const spawn = () => {
      const seen = segs.map((s, i) => [s, i] as const).filter(([s]) => onScreen(s));
      if (!seen.length) return;
      const total = seen.reduce((n, [s]) => n + (s.b - s.a), 0);
      let pick = Math.random() * total;
      let found = seen[0];
      for (const c of seen) {
        pick -= c[0].b - c[0].a;
        if (pick <= 0) {
          found = c;
          break;
        }
      }
      const [s, i] = found;
      const dir: 1 | -1 = Math.random() < 0.5 ? 1 : -1;
      // Start at a junction when there is one on screen, else at the line's end
      const starts = s.cross.length ? s.cross : [dir > 0 ? s.a : s.b];
      const pos = starts[Math.floor(Math.random() * starts.length)];
      pulses.push({ seg: i, dir, pos, speed: 380 + Math.random() * 520, len: 70 + Math.random() * 110, trail: [point(s, pos)], run: 0, max: 700 + Math.random() * 1400 });
    };

    // At a junction, the line going the other way through it
    const turnAt = (s: Seg, pos: number) =>
      segs.findIndex((t) => t.h !== s.h && Math.abs(t.at - pos) < 2.5 && s.at >= t.a - 2 && s.at <= t.b + 2);

    const step = (dt: number) => {
      const sec = dt / 1000;
      let onScreenCount = 0;
      for (let n = pulses.length - 1; n >= 0; n--) {
        const p = pulses[n];
        let s = segs[p.seg];
        const move = p.speed * sec;
        const from = p.pos;
        p.pos += p.dir * move;
        p.run += move;
        // Passing a junction: sometimes turn onto the crossing line
        const passed = s.cross.find((c) => (p.dir > 0 ? c > from && c <= p.pos : c < from && c >= p.pos));
        const atEnd = p.pos <= s.a || p.pos >= s.b;
        if (passed !== undefined && (atEnd || Math.random() < 0.22)) {
          const next = turnAt(s, passed);
          if (next >= 0) {
            const corner = point(s, passed);
            p.trail.push(corner);
            flashes.push({ x: corner[0], y: corner[1], k: 1 });
            const t = segs[next];
            const room = (d: 1 | -1) => (d > 0 ? t.b - s.at : s.at - t.a);
            p.dir = room(1) > 40 && room(-1) > 40 ? (Math.random() < 0.5 ? 1 : -1) : room(1) > room(-1) ? 1 : -1;
            p.seg = next;
            p.pos = s.at + p.dir * (Math.abs(p.pos - passed));
            s = t;
          }
        }
        p.trail.push(point(s, Math.max(s.a, Math.min(s.b, p.pos))));
        if (p.trail.length > 40) p.trail.splice(1, p.trail.length - 40);
        const gone = p.run > p.max + p.len || p.pos < s.a - p.len || p.pos > s.b + p.len;
        if (gone) pulses.splice(n, 1);
        else if (onScreen(s)) onScreenCount++;
      }
      if (onScreenCount < TARGET && Math.random() < 0.12) spawn();
      for (let n = flashes.length - 1; n >= 0; n--) {
        flashes[n].k *= Math.exp(-dt / 260);
        if (flashes[n].k < 0.03) flashes.splice(n, 1);
      }
    };

    // Draw a pulse's last `len` pixels, brightest at the head
    const drawPulse = (p: Pulse) => {
      const fadeOut = Math.max(0, Math.min(1, (p.max + p.len - p.run) / p.len));
      const pts = p.trail;
      let left = p.len;
      for (let n = pts.length - 1; n > 0 && left > 0; n--) {
        const [x1, y1] = pts[n], [x0, y0] = pts[n - 1];
        const d = Math.hypot(x1 - x0, y1 - y0);
        if (d < 0.01) continue;
        const use = Math.min(d, left);
        const xs = x1 - ((x1 - x0) * use) / d, ys = y1 - ((y1 - y0) * use) / d;
        const aHead = (left / p.len) * fadeOut, aTail = ((left - use) / p.len) * fadeOut;
        const g = ctx.createLinearGradient(x1, y1, xs, ys);
        g.addColorStop(0, `rgba(${RGB},${aHead})`);
        g.addColorStop(1, `rgba(${RGB},${aTail})`);
        ctx.strokeStyle = g;
        ctx.lineWidth = 1.6;
        ctx.beginPath();
        ctx.moveTo(x1, y1);
        ctx.lineTo(xs, ys);
        ctx.stroke();
        left -= use;
      }
      const [hx, hy] = pts[pts.length - 1];
      const g = ctx.createRadialGradient(hx, hy, 0, hx, hy, 14);
      g.addColorStop(0, `rgba(${RGB},${0.55 * fadeOut})`);
      g.addColorStop(1, `rgba(${RGB},0)`);
      ctx.fillStyle = g;
      ctx.fillRect(hx - 14, hy - 14, 28, 28);
      ctx.fillStyle = `rgba(255,255,255,${0.9 * fadeOut})`;
      ctx.fillRect(hx - 1.2, hy - 1.2, 2.4, 2.4);
    };

    const draw = () => {
      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.clearRect(0, 0, el.width, el.height);
      ctx.setTransform(dpr, 0, 0, dpr, 0, -scrollY * dpr);
      ctx.globalCompositeOperation = "lighter";
      for (const p of pulses) drawPulse(p);
      for (const f of flashes) {
        ctx.fillStyle = `rgba(${RGB},${f.k})`;
        ctx.fillRect(f.x - 3.5, f.y - 3.5, 7, 7);
        ctx.fillStyle = `rgba(${RGB},${0.18 * f.k})`;
        ctx.fillRect(f.x - 10, f.y - 10, 20, 20);
      }
    };

    const frame = (now: number) => {
      const dt = Math.min(50, now - last);
      last = now;
      if (!document.hidden && !pausedRef.current) {
        step(dt);
        draw();
      }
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
    document.fonts.ready.then(scan);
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
