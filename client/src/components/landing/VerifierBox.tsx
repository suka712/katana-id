import { useEffect, useRef, useState } from "react";
import { cn } from "@/lib/utils";
import geo from "./verifier.json";

// The hero's verifier box: a rendered still (design/verifier.py) with a live layer drawn over it.
// The render's camera is orthographic, so every flat face of the box maps to the picture by one
// affine matrix built from the projected axes in verifier.json. Cards slide into the intake slot,
// the lights under the glass read them, and answers slide out of the other side. The traffic is
// simulated in the browser; the page says so.

type V = [number, number];
const X = geo.x as V, Y = geo.y as V, Z = geo.z as V, O = geo.origin as V;
const { L, D, ledZ } = geo.box;
const IN = geo.slotIn, OUT = geo.slotOut;
const at = (x: number, y: number, z: number): V => [
  O[0] + X[0] * x + Y[0] * y + Z[0] * z,
  O[1] + X[1] * x + Y[1] * y + Z[1] * z,
];
const neg = (v: V): V => [-v[0], -v[1]];

const VIOLET = "167,134,255";
const CORAL = "255,128,108";
const INK = "#ece8f4";

const traffic = [
  { agent: "scheduler-7", tool: "calendar" },
  { agent: "mailer-2", tool: "email" },
  { agent: "researcher-1", tool: "github" },
  { agent: "billing-4", tool: "stripe" },
  { agent: "support-3", tool: "tickets" },
];
const refusals = ["wrong_audience", "expired", "revoked", "bad_signature"];

type Job = { t0: number; agent: string; tool: string; ok: boolean; why: string; bits: number[]; told?: boolean };

// Timeline of one job, in ms after it starts
const T_IN = 1300, T_READ = 520, T_OUT = 1500;
const ease = (t: number) => (t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2);
const out = (t: number) => 1 - Math.pow(1 - t, 3);
const clamp = (t: number) => Math.min(1, Math.max(0, t));

const COLS = geo.leds.cols, ROWS = geo.leds.rows, PITCH = geo.leds.pitch;

export type Tally = { ok: number; refused: number; last: Job | null };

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
    let s = 1, dpr = 1, raf = 0, visible = true, last = performance.now(), clock = 0, nextJob = 400;
    const jobs: Job[] = [];
    const led = new Float32Array(COLS * ROWS);
    const tint = new Uint8Array(COLS * ROWS); // 0 violet, 1 coral
    const tally: Tally = { ok: 0, refused: 0, last: null };

    const resize = () => {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      const w = box.clientWidth;
      el.width = Math.round(w * dpr);
      el.height = Math.round((w * geo.size[1]) / geo.size[0] * dpr);
      s = (w / geo.size[0]) * dpr;
    };
    resize();
    const ro = new ResizeObserver(resize);
    ro.observe(box);
    const io = new IntersectionObserver(([e]) => (visible = e.isIntersecting));
    io.observe(box);

    // Set the drawing space to a plane through `origin` spanned by world directions u and v
    const plane = (origin: V, u: V, v: V) =>
      ctx.setTransform(s * u[0], s * u[1], s * v[0], s * v[1], s * origin[0], s * origin[1]);

    const spawn = (t: number) => {
      const pick = traffic[Math.floor(Math.random() * traffic.length)];
      const ok = Math.random() > 0.2;
      const bits = Array.from({ length: COLS }, () => Math.floor(Math.random() * 1024));
      jobs.push({ t0: t, ...pick, ok, why: ok ? "accepted" : refusals[Math.floor(Math.random() * refusals.length)], bits });
    };

    const roundRect = (x: number, y: number, w: number, h: number, r: number) => {
      ctx.beginPath();
      ctx.roundRect(x, y, w, h, r);
    };

    // An incoming card: lies flat at the slot's height, text along +x, its top toward the slot
    const drawCard = (job: Job, yc: number, alpha: number) => {
      const w = IN.w * 0.8, d = 0.78;
      ctx.save();
      plane(at(0, 0, IN.z), X, neg(Y));
      // Hide what has gone through the face: drawing y is -world y, so keep world y < -D/2
      ctx.beginPath();
      ctx.rect(-L, D / 2, 2 * L, 20);
      ctx.clip();
      ctx.translate(IN.x, -yc);
      ctx.globalAlpha = alpha;
      // thickness
      ctx.fillStyle = "#08060c";
      roundRect(-w / 2 + 0.02, -d / 2 + 0.035, w, d, 0.06);
      ctx.fill();
      ctx.fillStyle = "#1b1624";
      roundRect(-w / 2, -d / 2, w, d, 0.06);
      ctx.fill();
      ctx.lineWidth = 0.014;
      ctx.strokeStyle = `rgba(${VIOLET},0.9)`;
      ctx.stroke();
      ctx.fillStyle = `rgba(${VIOLET},1)`;
      ctx.fillRect(-w / 2 + 0.08, -d / 2 + 0.1, 0.1, 0.1);
      ctx.fillStyle = INK;
      ctx.font = "600 0.13px Archivo, sans-serif";
      ctx.fillText(job.agent, -w / 2 + 0.26, -d / 2 + 0.19);
      ctx.fillStyle = "rgba(236,232,244,0.55)";
      ctx.font = "500 0.1px Archivo, sans-serif";
      ctx.fillText(`aud ${job.tool}`, -w / 2 + 0.08, d / 2 - 0.2);
      ctx.fillText("exp 5:00", -w / 2 + 0.08, d / 2 - 0.08);
      ctx.restore();
    };

    // An answer card: slides out of the right face along +x
    const drawAnswer = (job: Job, xc: number, drop: number, alpha: number) => {
      const w = OUT.w * 0.8, d = 0.62;
      ctx.save();
      plane(at(0, 0, OUT.z - drop), Y, X);
      ctx.beginPath();
      ctx.rect(-D, L / 2, 2 * D, 20); // drawing y is world x: keep x > L/2
      ctx.clip();
      ctx.translate(OUT.y, xc);
      ctx.globalAlpha = alpha;
      const c = job.ok ? VIOLET : CORAL;
      ctx.fillStyle = "#08060c";
      roundRect(-w / 2 + 0.03, -d / 2 + 0.03, w, d, 0.06);
      ctx.fill();
      ctx.fillStyle = job.ok ? `rgba(${VIOLET},1)` : "#1b1624";
      roundRect(-w / 2, -d / 2, w, d, 0.06);
      ctx.fill();
      ctx.lineWidth = 0.014;
      ctx.strokeStyle = `rgba(${c},1)`;
      ctx.stroke();
      ctx.fillStyle = job.ok ? "#120e1a" : `rgba(${CORAL},1)`;
      ctx.font = "700 0.2px Archivo, sans-serif";
      ctx.fillText(job.ok ? "200" : "401", -w / 2 + 0.09, -d / 2 + 0.27);
      ctx.font = "500 0.105px Archivo, sans-serif";
      ctx.fillText(job.why, -w / 2 + 0.09, d / 2 - 0.12);
      ctx.restore();
    };

    // Soft light on a face around a slot
    const slotGlow = (front: boolean, k: number, rgb: string) => {
      if (k <= 0.01) return;
      ctx.save();
      if (front) plane(at(IN.x, -D / 2 - 0.01, IN.z), X, neg(Z));
      else plane(at(L / 2 + 0.01, OUT.y, OUT.z), Y, neg(Z));
      ctx.globalCompositeOperation = "lighter";
      const g = ctx.createRadialGradient(0, 0, 0, 0, 0, 1);
      g.addColorStop(0, `rgba(${rgb},${0.55 * k})`);
      g.addColorStop(1, `rgba(${rgb},0)`);
      ctx.scale(1, 0.32);
      ctx.fillStyle = g;
      ctx.fillRect(-1, -1, 2, 2);
      ctx.restore();
    };

    const drawLeds = () => {
      ctx.save();
      plane(at(0, 0, ledZ), X, neg(Y));
      ctx.globalCompositeOperation = "lighter";
      for (let i = 0; i < COLS; i++) {
        for (let j = 0; j < ROWS; j++) {
          const v = led[i * ROWS + j];
          if (v < 0.02) continue;
          const x = (i - (COLS - 1) / 2) * PITCH, y = -(j - (ROWS - 1) / 2) * PITCH;
          const rgb = tint[i * ROWS + j] ? CORAL : VIOLET;
          ctx.fillStyle = `rgba(${rgb},${0.16 * v})`;
          ctx.fillRect(x - 0.11, y - 0.11, 0.22, 0.22);
          ctx.fillStyle = `rgba(${rgb},${0.9 * v})`;
          ctx.fillRect(x - 0.045, y - 0.045, 0.09, 0.09);
          if (v > 0.6) {
            ctx.fillStyle = `rgba(255,255,255,${(v - 0.6) * 0.9})`;
            ctx.fillRect(x - 0.025, y - 0.025, 0.05, 0.05);
          }
        }
      }
      ctx.restore();
    };

    const frame = (now: number) => {
      const dt = Math.min(64, now - last);
      last = now;
      // Off screen or in a background tab: draw nothing until it comes back
      if (!visible || document.hidden) {
        raf = requestAnimationFrame(frame);
        return;
      }
      const running = !pausedRef.current && !still;
      if (running) clock += dt;
      const t = clock;

      if (running) {
        // Lights fade, a few twinkle while the box idles
        const fade = Math.exp(-dt / 260);
        for (let n = 0; n < led.length; n++) led[n] *= fade;
        for (let n = 0; n < 2; n++) {
          const k = Math.floor(Math.random() * led.length);
          if (led[k] < 0.25) { led[k] = 0.25 + Math.random() * 0.2; tint[k] = 0; }
        }
        if (t >= nextJob) {
          spawn(t);
          nextJob = t + 850 + Math.random() * 700;
        }
      }

      ctx.setTransform(1, 0, 0, 1, 0, 0);
      ctx.clearRect(0, 0, el.width, el.height);

      let inGlow = 0, outGlow = 0, outRgb = VIOLET;
      for (let n = jobs.length - 1; n >= 0; n--) {
        const job = jobs[n];
        const e = t - job.t0;
        if (e > T_IN + T_READ + T_OUT) {
          jobs.splice(n, 1);
          continue;
        }
        // In: from far out to fully inside the slot
        if (e < T_IN) {
          const p = ease(clamp(e / T_IN));
          const yc = IN.y - 4 + p * 4.6;
          drawCard(job, yc, clamp(e / 250));
          if (p > 0.7) inGlow = Math.max(inGlow, (p - 0.7) / 0.3);
        }
        // Read: a sweep crosses the lights from the intake side to the answer side
        if (running && e >= T_IN && e < T_IN + T_READ) {
          const p = (e - T_IN) / T_READ;
          const col = Math.floor(p * COLS);
          for (let i = Math.max(0, col - 1); i <= Math.min(COLS - 1, col); i++) {
            for (let j = 0; j < ROWS; j++) {
              if (job.bits[i] & (1 << j)) {
                led[i * ROWS + j] = Math.max(led[i * ROWS + j], 0.95);
                tint[i * ROWS + j] = 0;
              }
            }
          }
        }
        // Answer
        if (e >= T_IN + T_READ) {
          const q = (e - T_IN - T_READ) / T_OUT;
          if (running && q < 0.06 && !job.told) {
            job.told = true;
            if (job.ok) tally.ok++;
            else {
              tally.refused++;
              // a coral blot where the check failed
              const ci = COLS - 3 + Math.floor(Math.random() * 3);
              for (let i = ci - 1; i <= ci + 1; i++)
                for (let j = 3; j < 7; j++) { led[i * ROWS + j] = 1; tint[i * ROWS + j] = 1; }
            }
            tally.last = job;
            tallyRef.current?.({ ...tally });
          }
          const xc = OUT.x - 0.5 + out(clamp(q / 0.7)) * 1.5;
          const drop = job.ok ? 0 : Math.pow(clamp((q - 0.35) / 0.65), 2) * 1.6;
          const alpha = job.ok ? 1 - clamp((q - 0.4) / 0.45) : 1 - clamp((q - 0.4) / 0.5);
          drawAnswer(job, xc, drop, alpha);
          if (q < 0.4) {
            outGlow = Math.max(outGlow, 1 - q / 0.4);
            outRgb = job.ok ? VIOLET : CORAL;
          }
        }
      }
      drawLeds();
      slotGlow(true, inGlow, VIOLET);
      slotGlow(false, outGlow, outRgb);
      raf = requestAnimationFrame(frame);
    };

    if (still) {
      // One finished moment: a card going in, a row of lights read, an answer coming out
      const a: Job = { t0: -800, ...traffic[0], ok: true, why: "accepted", bits: [] };
      const b: Job = { t0: 0, ...traffic[1], ok: true, why: "accepted", bits: [] };
      for (let i = 0; i < COLS; i++) for (let j = 0; j < ROWS; j++) led[i * ROWS + j] = (i * 7 + j * 3) % 5 === 0 ? 0.8 : 0.15;
      const paint = () => {
        resize();
        ctx.setTransform(1, 0, 0, 1, 0, 0);
        ctx.clearRect(0, 0, el.width, el.height);
        drawCard(b, IN.y - 1.1, 1);
        drawAnswer(a, OUT.x + 0.45, 0, 1);
        drawLeds();
      };
      document.fonts.ready.then(paint);
      return () => { ro.disconnect(); io.disconnect(); };
    }

    document.fonts.ready.then(() => (raf = requestAnimationFrame(frame)));
    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
      io.disconnect();
    };
  }, [still]);

  return (
    <div ref={wrap} className={cn("relative", className)} style={{ aspectRatio: `${geo.size[0]} / ${geo.size[1]}` }}>
      <img
        src="/verifier.webp"
        alt="A dark violet box with a glass top over a grid of lights. Token cards slide into a slot on its front and answers slide out of its side."
        width={geo.size[0]}
        height={geo.size[1]}
        className="absolute inset-0 size-full"
      />
      <canvas ref={canvas} aria-hidden className="pointer-events-none absolute inset-0 size-full" />
    </div>
  );
};
