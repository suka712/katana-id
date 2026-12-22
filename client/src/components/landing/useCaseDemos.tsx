import { useEffect, useRef, useState, type RefObject } from "react";
import { Check, Circle, Diamond, Hexagon, Lock, Octagon, Pentagon, Plus, Square, Star, Triangle, X } from "lucide-react";
import { useInView, useReducedMotion } from "framer-motion";
import { cn } from "@/lib/utils";

const EASE = "duration-700 ease-[cubic-bezier(0.22,1,0.36,1)] motion-reduce:transition-none";
const FADE = "linear-gradient(180deg, transparent, black 30%, black 70%, transparent)";
const usd = (n: number) => `$${n.toLocaleString("en-US")}`;

/** Counts up while the demo is on screen. `from` is also the still shown for reduced motion. */
const useSteps = (ms: number, from = 0): [RefObject<HTMLDivElement | null>, number] => {
  const ref = useRef<HTMLDivElement>(null);
  const inView = useInView(ref, { amount: 0.5 });
  const reduce = useReducedMotion();
  const [step, setStep] = useState(from);
  useEffect(() => {
    if (!inView || reduce) return;
    const id = window.setInterval(() => setStep((s) => s + 1), ms);
    return () => window.clearInterval(id);
  }, [inView, reduce, ms]);
  return [ref, step];
};

const Tick = () => (
  <span className="flex size-7 items-center justify-center rounded-full bg-white text-[#0A1124]">
    <Check className="size-4" strokeWidth={2.6} />
  </span>
);
const Stop = ({ children }: { children: string }) => (
  <span className="rounded-full border border-[#FB7185]/40 bg-[#FB7185]/[0.14] px-2.5 py-1 text-[13px] font-medium text-[#FDA4AF]">{children}</span>
);

/* Support bots: refunds roll by, and one over the limit is refused. */
const REFUNDS = [120, 48, 1420, 64, 200, 86, 560, 12];
export const SupportDemo = () => {
  const [ref, step] = useSteps(2000, 7);
  return (
    <div ref={ref} aria-hidden="true" className="relative flex-1 overflow-hidden" style={{ maskImage: FADE, WebkitMaskImage: FADE }}>
      {Array.from({ length: 8 }, (_, k) => step - 1 + k).map((abs) => {
        const amount = REFUNDS[(abs + REFUNDS.length) % REFUNDS.length];
        const pos = abs - step;
        return (
          <div
            key={abs}
            className={cn("absolute inset-x-0 top-1/2 flex h-[54px] items-center px-6 transition-[transform,opacity]", EASE)}
            style={{ transform: `translateY(${(pos - 3) * 54 - 27}px)`, opacity: pos === 3 ? 1 : 0.32 }}
          >
            <span className="tabular font-display text-[30px] font-medium tracking-[-0.025em] text-white">{usd(amount)}</span>
            <span className="ml-auto">{amount <= 200 ? <Tick /> : <Stop>Refused</Stop>}</span>
          </div>
        );
      })}
    </div>
  );
};

/* Coding agents: a branch grows beside main and opens a pull request. Secrets stay shut. */
export const CodingDemo = () => {
  const [ref, step] = useSteps(1100, 4);
  const n = Math.min(step % 6, 3);
  return (
    <div ref={ref} aria-hidden="true" className="relative flex-1">
      <svg viewBox="0 0 360 340" className="absolute inset-0 size-full" fill="none" strokeWidth={2}>
        <path d="M72 0V340" stroke="rgba(255,255,255,0.22)" />
        {[40, 120, 200, 280].map((y) => (
          <circle key={y} cx={72} cy={y} r={8} fill="#15152F" stroke="rgba(255,255,255,0.4)" />
        ))}
        <path
          d="M72 280C72 236 168 262 168 214V64"
          stroke="#A5A1FF"
          strokeWidth={3}
          pathLength={1}
          strokeDasharray="1 1"
          strokeDashoffset={1 - [0, 0.5, 0.74, 1][n]}
          className={cn("transition-[stroke-dashoffset]", n ? EASE : "")}
        />
        {[206, 135, 64].map((y, i) => (
          <circle key={y} cx={168} cy={y} r={10} fill="#fff" className={cn("transition-opacity", EASE)} opacity={n > i ? 1 : 0} />
        ))}
      </svg>
      <span
        className={cn("absolute left-[54%] top-[14%] rounded-full bg-white px-3 py-1.5 text-[14px] font-medium text-[#14142F] transition-opacity", EASE)}
        style={{ opacity: n === 3 ? 1 : 0 }}
      >
        Open PR
      </span>
      <span className="absolute bottom-6 right-6 flex items-center gap-2 rounded-full border border-white/[0.14] px-3 py-1.5 text-[14px] text-white/55">
        <Lock className="size-3.5" /> Secrets
      </span>
    </div>
  );
};

/* Sales outreach: the day's sends fill up, then stop at the cap. */
const CAP = 50;
export const SalesDemo = () => {
  const [ref, step] = useSteps(420, 34);
  const sent = Math.min(step % (CAP + 8), CAP);
  return (
    <div ref={ref} aria-hidden="true" className="flex flex-1 flex-col justify-end px-6 pb-7">
      <div className="mb-6 flex items-end justify-between">
        <p className="tabular font-display text-[64px] font-medium leading-none tracking-[-0.045em] text-white">
          {sent}
          <span className="text-[28px] tracking-[-0.02em] text-white/45"> / {CAP}</span>
        </p>
        <span className={cn("mb-1 transition-opacity", EASE)} style={{ opacity: sent === CAP ? 1 : 0 }}>
          <Stop>Daily cap</Stop>
        </span>
      </div>
      <div className="grid grid-cols-10 gap-2">
        {Array.from({ length: CAP }, (_, i) => (
          <span key={i} className={cn("aspect-square rounded-[6px] transition-colors duration-300", i < sent ? "bg-[#A5E3EC]" : "bg-white/[0.08]")} />
        ))}
      </div>
    </div>
  );
};

/* Fintech assistants: the balance is open to read. The payment waits for you. */
export const FintechDemo = () => {
  const [paid, setPaid] = useState(false);
  useEffect(() => {
    if (!paid) return;
    const t = window.setTimeout(() => setPaid(false), 3200);
    return () => window.clearTimeout(t);
  }, [paid]);
  return (
    <div className="flex flex-1 flex-col justify-between px-6 pb-6 pt-10">
      <p className="tabular font-display text-[54px] font-medium leading-none tracking-[-0.045em] text-white">{usd(paid ? 11920 : 12480)}</p>
      <div className="rounded-2xl border border-white/[0.14] bg-black/25 p-4 shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]">
        <p className="flex items-baseline justify-between text-white">
          <span className="text-[15px] text-white/60">Rent</span>
          <span className="tabular font-display text-[24px] font-medium tracking-[-0.025em]">$560</span>
        </p>
        <button
          type="button"
          onClick={() => setPaid(true)}
          disabled={paid}
          className={cn(
            "mt-4 flex h-11 w-full items-center justify-center gap-2 rounded-xl text-[15px] font-medium transition-colors",
            paid ? "bg-white/[0.12] text-white" : "bg-white text-[#0A1124] hover:bg-white/85",
          )}
        >
          <span aria-live="polite" className="flex items-center gap-2">
            {paid && <Check className="size-4" strokeWidth={2.6} aria-hidden="true" />}
            {paid ? "Paid once" : "Approve"}
          </span>
        </button>
      </div>
    </div>
  );
};

/* Personal assistants: switch access off and everything it could see is gone. */
const BOOKED = new Set([3, 8, 9, 16, 20, 25]);
export const PersonalDemo = () => {
  const [on, setOn] = useState(true);
  return (
    <div className="flex flex-1 flex-col justify-between px-6 pb-6 pt-8">
      <div aria-hidden="true" className="tabular grid grid-cols-7 gap-y-1.5 text-center text-[15px]">
        {Array.from({ length: 30 }, (_, i) => i + 1).map((d) => (
          <span
            key={d}
            className={cn(
              "mx-auto flex size-9 items-center justify-center rounded-full transition-colors duration-200",
              on && BOOKED.has(d) ? "bg-[#D6C2FF] font-medium text-[#1C1033]" : on ? "text-white/60" : "text-white/20",
            )}
          >
            {d}
          </span>
        ))}
      </div>
      <button
        type="button"
        role="switch"
        aria-checked={on}
        onClick={() => setOn(!on)}
        className="flex items-center justify-between rounded-2xl border border-white/[0.14] bg-black/25 px-4 py-3.5 text-[16px] font-medium text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]"
      >
        Access
        <span aria-hidden="true" className={cn("flex h-7 w-12 rounded-full p-0.5 transition-colors duration-200", on ? "bg-[#B794FF]" : "bg-white/[0.16]")}>
          <span className={cn("size-6 rounded-full bg-white transition-transform duration-200 motion-reduce:transition-none", on && "translate-x-5")} />
        </span>
      </button>
    </div>
  );
};

/* Internal ops: one service drops, the bot restarts it. */
const SERVICES = ["api", "queue", "search", "billing"];
export const OpsDemo = () => {
  const [ref, step] = useSteps(480, 27);
  const beat = step % 24;
  const down = (i: number) => i % 24 >= 14 && i % 24 <= 18;
  const restarted = beat > 18;
  return (
    <div ref={ref} aria-hidden="true" className="flex flex-1 flex-col justify-end gap-5 px-6 pb-7">
      {SERVICES.map((name, row) => (
        <div key={name}>
          <p className="flex h-7 items-center justify-between text-[15px] text-white/75">
            {name}
            {row === 1 && down(step) && <Stop>Down</Stop>}
            {row === 1 && restarted && <span className="rounded-full bg-white px-2.5 py-1 text-[13px] font-medium text-[#0D1826]">Restarted</span>}
          </p>
          <div className="mt-2 flex h-7 gap-[5px]">
            {Array.from({ length: 24 }, (_, k) => {
              const i = step - 23 + k;
              return <span key={i} className={cn("flex-1 rounded-[3px]", row === 1 && i >= 0 && down(i) ? "bg-[#FB7185]" : "bg-[#9CC3EE]/70")} />;
            })}
          </div>
        </div>
      ))}
    </div>
  );
};

/* Agent marketplaces: each agent shows its identity. One has none. */
const SHAPES = [Circle, Triangle, Hexagon, Square, Star, Octagon, Diamond, Pentagon, Plus];
const ORDER = [4, 2, 6, 7, 0, 5, 3, 8, 1];
const UNKNOWN = 7;
export const MarketplaceDemo = () => {
  const [ref, step] = useSteps(1500);
  const focus = ORDER[step % ORDER.length];
  return (
    <div ref={ref} aria-hidden="true" className="flex flex-1 items-end px-6 pb-7">
      <div className="grid w-full grid-cols-3 gap-3.5">
        {SHAPES.map((Shape, i) => {
          const on = i === focus;
          const bad = i === UNKNOWN;
          return (
            <span
              key={i}
              className={cn(
                "relative flex aspect-square items-center justify-center rounded-[22px] border transition-colors duration-500",
                !on && "border-white/[0.1] bg-white/[0.05] text-white/40",
                on && !bad && "border-white bg-white text-[#0A1124]",
                on && bad && "border-[#FB7185]/50 bg-[#FB7185]/[0.14] text-[#FDA4AF]",
              )}
            >
              <Shape className="size-8" strokeWidth={1.7} />
              <span
                className={cn(
                  "absolute -right-1.5 -top-1.5 flex size-7 items-center justify-center rounded-full transition-opacity duration-300",
                  on ? "opacity-100" : "opacity-0",
                  bad ? "bg-[#FB7185] text-[#2A0B12]" : "bg-[#5B9DF0] text-white",
                )}
              >
                {bad ? <X className="size-4" strokeWidth={2.6} /> : <Check className="size-4" strokeWidth={2.6} />}
              </span>
            </span>
          );
        })}
      </div>
    </div>
  );
};
