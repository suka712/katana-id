import { useEffect, useState } from "react";
import { motion } from "framer-motion";
import { cn } from "@/lib/utils";

const FintechGraphic = () => {
  const [tick, setTick] = useState(0);

  useEffect(() => {
    const id = window.setInterval(() => setTick((t) => (t + 1) % 2), 2600);
    return () => window.clearInterval(id);
  }, []);

  const isBlocked = tick === 1;

  return (
    <div className="flex h-full w-full flex-col justify-center gap-3 px-2 sm:px-4">
      <div
        className={cn(
          "flex items-center justify-between gap-2 rounded-xl border px-3.5 py-2.5 font-mono text-[11.5px] transition-all duration-500",
          !isBlocked
            ? "border-allow/35 bg-allow/[0.08] text-white shadow-[0_0_24px_-8px_rgba(52,211,153,0.45)]"
            : "border-white/[0.06] bg-black/35 text-white/55",
        )}
      >
        <span className="truncate">refunds.create</span>
        <span className="tabular shrink-0 whitespace-nowrap text-allow">$420 · 200</span>
      </div>

      {/* Live cap meter */}
      <div className="space-y-1.5 px-0.5">
        <div className="flex items-center justify-between font-mono text-[10px] text-white/40">
          <span>cap · $500</span>
          <span className={cn("tabular transition-colors", isBlocked ? "text-revoke" : "text-allow")}>
            {isBlocked ? "limit exceeded" : "within policy"}
          </span>
        </div>
        <div className="relative h-1.5 w-full overflow-hidden rounded-full bg-white/[0.06]">
          <motion.div
            className={cn(
              "h-full rounded-full",
              isBlocked
                ? "bg-gradient-to-r from-[#34D399]/70 via-[#FBBF24]/80 to-[#F87171]"
                : "bg-gradient-to-r from-[#34D399]/60 to-[#6EE7B7]",
            )}
            animate={{ width: isBlocked ? "100%" : "68%" }}
            transition={{ duration: 0.65, ease: [0.22, 1, 0.36, 1] }}
          />
          <span
            aria-hidden="true"
            className="absolute bottom-0 top-0 left-[74%] w-px bg-white/55"
          />
        </div>
      </div>

      <div
        className={cn(
          "flex items-center justify-between gap-2 rounded-xl border px-3.5 py-2.5 font-mono text-[11.5px] transition-all duration-500",
          isBlocked
            ? "border-revoke/40 bg-revoke/[0.11] text-white shadow-[0_0_24px_-8px_rgba(248,113,113,0.5)]"
            : "border-revoke/20 bg-revoke/[0.04] text-white/55",
        )}
      >
        <span className="truncate">transfers.wire</span>
        <span className="tabular shrink-0 whitespace-nowrap text-revoke">$1,420 · 403</span>
      </div>
    </div>
  );
};

const CodingGraphic = () => (
  <div className="flex h-full w-full items-center justify-center px-2">
    <svg viewBox="0 0 320 124" className="w-full max-w-[310px]" aria-hidden="true">
      {/* Protected main line */}
      <line x1="22" y1="36" x2="296" y2="36" stroke="rgba(255,255,255,0.16)" strokeWidth="1.5" />
      {/* Allowed feat/pr branch */}
      <path
        d="M 78 36 C 110 36, 114 88, 152 88 L 274 88"
        fill="none"
        stroke="rgba(125,211,252,0.72)"
        strokeWidth="1.6"
      />

      {/* Animated allowed packet riding feat/pr */}
      <motion.circle
        r="4"
        fill="#7DD3FC"
        filter="drop-shadow(0 0 6px #7DD3FC)"
        initial={{ cx: 78, cy: 36, opacity: 0 }}
        animate={{
          cx: [78, 114, 152, 274],
          cy: [36, 62, 88, 88],
          opacity: [0, 1, 1, 0],
        }}
        transition={{ duration: 2.6, repeat: Infinity, ease: "easeInOut" }}
      />

      {/* Animated blocked force_push pulse stopping cold at main guard */}
      <motion.circle
        r="3.8"
        fill="#F87171"
        filter="drop-shadow(0 0 6px #F87171)"
        initial={{ cx: 92, cy: 36, opacity: 0 }}
        animate={{
          cx: [92, 206, 206, 194],
          opacity: [0, 1, 1, 0],
        }}
        transition={{ duration: 2.6, repeat: Infinity, delay: 1.1, ease: "easeOut" }}
      />

      {/* Static nodes */}
      <circle cx="38" cy="36" r="4" fill="#64748B" />
      <circle cx="78" cy="36" r="4.5" fill="#7DD3FC" />

      {/* Main branch guard gate */}
      <rect
        x="212"
        y="24"
        width="24"
        height="24"
        rx="6"
        fill="#0D0F14"
        stroke="rgba(248,113,113,0.65)"
        strokeWidth="1.4"
      />
      <line x1="220" y1="32" x2="228" y2="40" stroke="#F87171" strokeWidth="1.6" />
      <line x1="228" y1="32" x2="220" y2="40" stroke="#F87171" strokeWidth="1.6" />

      <circle cx="274" cy="88" r="5" fill="#0B0D12" stroke="#7DD3FC" strokeWidth="1.8" />

      <text x="202" y="15" fill="rgba(248,113,113,0.88)" fontSize="9.5" fontFamily="monospace">
        main · denied
      </text>
      <text x="164" y="109" fill="rgba(125,211,252,0.85)" fontSize="9.5" fontFamily="monospace">
        feat/pr · 200 OK
      </text>
    </svg>
  </div>
);

const SupportGraphic = () => (
  <div className="relative flex h-full w-full items-center justify-center">
    <div className="relative flex size-40 items-center justify-center rounded-full border border-white/[0.05] bg-white/[0.01]">
      {/* Rotating perimeter scanner arc */}
      <motion.div
        className="pointer-events-none absolute inset-3 rounded-full border border-transparent border-t-[#818CF8]/60"
        animate={{ rotate: 360 }}
        transition={{ duration: 9, repeat: Infinity, ease: "linear" }}
      />
      <div className="flex size-24 items-center justify-center rounded-full border border-[#818CF8]/30 bg-[#818CF8]/[0.06]">
        <div className="rounded-lg border border-white/[0.12] bg-[#0B0D12] px-3 py-1.5 font-mono text-[11px] text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.14)]">
          org_9a2f
        </div>
      </div>

      {/* Deflected cross-tenant probe outside the boundary */}
      <motion.div
        animate={{ opacity: [0.35, 0.95, 0.35], x: [0, -3, 0] }}
        transition={{ duration: 2.8, repeat: Infinity, ease: "easeInOut" }}
        className="absolute -right-2 top-5 rounded-md border border-revoke/30 bg-[#120A0D] px-2 py-0.5 font-mono text-[9.5px] text-revoke"
      >
        org_4b1c · 403
      </motion.div>
    </div>
  </div>
);

const OutreachGraphic = () => {
  const [phase, setPhase] = useState(0);

  useEffect(() => {
    const id = window.setInterval(() => setPhase((p) => (p + 1) % 3), 1500);
    return () => window.clearInterval(id);
  }, []);

  const sets = [
    [32, 48, 62, 54, 70, 68, 92, 44],
    [40, 58, 46, 74, 88, 60, 52, 64],
    [28, 64, 72, 94, 52, 66, 70, 48],
  ];
  const heights = sets[phase];

  return (
    <div className="relative flex h-full w-full flex-col justify-center px-3">
      <div className="relative flex h-28 items-end justify-between gap-2 pt-5">
        <div
          aria-hidden="true"
          className="pointer-events-none absolute inset-x-0 top-8 border-t border-dashed border-amber-400/50"
        />
        <span className="absolute right-0 top-2 font-mono text-[10px] text-amber-300/85">
          cap · 10 / hr
        </span>
        {heights.map((h, i) => {
          const over = h > 76;
          return (
            <motion.div
              key={i}
              animate={{ height: `${h}%` }}
              transition={{ duration: 0.55, ease: [0.22, 1, 0.36, 1] }}
              className="w-full rounded-t-sm"
              style={{
                background: over
                  ? "linear-gradient(to top, rgba(248,113,113,0.45), rgba(248,113,113,0.9))"
                  : "linear-gradient(to top, rgba(255,255,255,0.08), rgba(255,255,255,0.24))",
              }}
            />
          );
        })}
      </div>
    </div>
  );
};

const AssistantsGraphic = () => {
  const [secs, setSecs] = useState(298);

  useEffect(() => {
    const id = window.setInterval(() => {
      setSecs((s) => (s <= 240 ? 299 : s - 1));
    }, 1000);
    return () => window.clearInterval(id);
  }, []);

  const mm = String(Math.floor(secs / 60)).padStart(2, "0");
  const ss = String(secs % 60).padStart(2, "0");
  const progress = 264 * (1 - secs / 300);

  return (
    <div className="flex h-full w-full flex-col items-center justify-center gap-3">
      <div className="relative flex size-24 items-center justify-center">
        <svg viewBox="0 0 100 100" className="size-full -rotate-90" aria-hidden="true">
          <circle cx="50" cy="50" r="42" fill="none" stroke="rgba(255,255,255,0.07)" strokeWidth="2.5" />
          <circle
            cx="50"
            cy="50"
            r="42"
            fill="none"
            stroke="rgba(167,139,250,0.85)"
            strokeWidth="2.5"
            strokeDasharray="264"
            strokeDashoffset={progress}
            strokeLinecap="round"
            className="transition-[stroke-dashoffset] duration-700"
          />
        </svg>
        <div className="absolute flex flex-col items-center">
          <span className="tabular font-mono text-[14px] font-medium text-white">
            {mm}:{ss}
          </span>
          <span className="mt-0.5 font-mono text-[9.5px] text-white/40">Ed25519</span>
        </div>
      </div>

      <div className="flex items-center gap-1.5 font-mono text-[10px]">
        <span className="rounded-md border border-white/[0.08] bg-white/[0.03] px-2 py-0.5 text-white/75">
          mail.draft
        </span>
        <span className="rounded-md border border-revoke/25 bg-revoke/[0.06] px-2 py-0.5 text-revoke/85 line-through">
          mail.delete
        </span>
      </div>
    </div>
  );
};

interface WorkloadSpec {
  id: string;
  title: string;
  body: string;
  rule: string;
  span: string;
  tint: string;
  graphic: React.ReactNode;
}

const WORKLOADS: WorkloadSpec[] = [
  {
    id: "fintech",
    title: "Fintech",
    body: "Cap every refund and wire by amount, currency, and live account freeze state.",
    rule: "deny wire if amount > 500 || frozen",
    span: "lg:col-span-3",
    tint: "radial-gradient(85% 60% at 50% 0%, rgba(16,185,129,0.14), transparent 72%)",
    graphic: <FintechGraphic />,
  },
  {
    id: "coding",
    title: "Coding Agents",
    body: "Allow draft pull requests while blocking force-pushes to protected branches.",
    rule: 'deny git.* if branch == "main"',
    span: "lg:col-span-3",
    tint: "radial-gradient(85% 60% at 50% 0%, rgba(125,211,252,0.15), transparent 72%)",
    graphic: <CodingGraphic />,
  },
  {
    id: "support",
    title: "Customer Support",
    body: "Bind every reply and account lookup strictly to the active customer tenant.",
    rule: "require claim.org == ticket.org",
    span: "lg:col-span-2",
    tint: "radial-gradient(90% 60% at 50% 0%, rgba(129,140,248,0.15), transparent 72%)",
    graphic: <SupportGraphic />,
  },
  {
    id: "outreach",
    title: "Sales & Outreach",
    body: "Throttle outbound volume and sever compromised sequences fleet-wide.",
    rule: "deny mail.send if rate_1h > 10",
    span: "lg:col-span-2",
    tint: "radial-gradient(90% 60% at 50% 0%, rgba(245,158,11,0.13), transparent 72%)",
    graphic: <OutreachGraphic />,
  },
  {
    id: "assistants",
    title: "Personal Assistants",
    body: "Grant five-minute scoped access to mail and calendar without static keys.",
    rule: "ttl 5m · scope mail:draft cal:write",
    span: "lg:col-span-2",
    tint: "radial-gradient(90% 60% at 50% 0%, rgba(167,139,250,0.14), transparent 72%)",
    graphic: <AssistantsGraphic />,
  },
];

export const WorkloadsReel = () => (
  <section id="use-cases" className="relative bg-[#040406] py-24 sm:py-32">
    <div className="mx-auto max-w-[1060px] px-5 sm:px-8">
      {/* Quiet left-aligned 2-line heading */}
      <div className="max-w-[500px]">
        <h2 className="font-display text-[22px] font-medium leading-[1.3] tracking-[-0.022em] text-white sm:text-[26px]">
          Built for every autonomous fleet.
        </h2>
        <p className="mt-1.5 text-[17px] leading-[1.5] text-[#7D8596] sm:text-[18.5px]">
          Compiled policy boundaries tailored to each production risk surface.
        </p>
      </div>

      {/* Editorial 6-column bento: 2 flagship cards on row 1, 3 focused cards on row 2 */}
      <div className="mt-11 grid grid-cols-1 gap-5 md:grid-cols-2 lg:grid-cols-6">
        {WORKLOADS.map((card) => (
          <article
            key={card.id}
            className={cn(
              "group relative flex min-h-[328px] flex-col justify-between overflow-hidden rounded-[22px] border border-white/[0.065] p-6 transition-colors duration-300 hover:border-white/[0.13]",
              "shadow-[inset_0_1px_0_rgba(255,255,255,0.09)]",
              card.span,
            )}
            style={{
              background: `${card.tint}, linear-gradient(137deg, #111214 4.87%, #0c0d0f 75.88%)`,
            }}
          >
            {/* Subtle inline .policy rule tag */}
            <div className="flex items-center justify-between gap-3">
              <span className="font-mono text-[10.5px] text-white/35 transition-colors group-hover:text-white/60">
                {card.rule}
              </span>
            </div>

            {/* Bespoke living schematic */}
            <div className="my-4 flex h-[168px] items-center justify-center">
              {card.graphic}
            </div>

            {/* Clean title + concise description */}
            <div>
              <h3 className="font-display text-[17.5px] font-medium tracking-[-0.015em] text-white">
                {card.title}
              </h3>
              <p className="mt-1.5 text-[14px] leading-[1.55] text-[#838C9E]">
                {card.body}
              </p>
            </div>
          </article>
        ))}
      </div>
    </div>
  </section>
);
