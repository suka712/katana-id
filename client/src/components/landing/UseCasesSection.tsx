import { useEffect, useRef, useState, type ReactNode } from "react";
import { useInView, useReducedMotion } from "framer-motion";
import { ArrowUpRight, Check, ChevronLeft, ChevronRight, ChevronRight as Flip } from "lucide-react";
import { cn } from "@/lib/utils";

const POLICY_DOC = "https://gitlab.com/nauri/katana-id/-/blob/main/server/policy/doc.go";

/* ── Card shell ─────────────────────────────────────────────────────────── */

/** Card tints: one cool family taken from the hero's blades. */
const HUES = {
  cobalt: {
    face: "radial-gradient(120% 75% at 72% 105%, rgba(56,120,230,0.55), transparent 62%), linear-gradient(180deg, #101A34 0%, #0A1124 100%)",
    back: "linear-gradient(180deg, #0C1429 0%, #080D1C 100%)",
  },
  indigo: {
    face: "radial-gradient(120% 75% at 30% 105%, rgba(98,92,230,0.5), transparent 62%), linear-gradient(180deg, #14142F 0%, #0C0C20 100%)",
    back: "linear-gradient(180deg, #111127 0%, #0A0A1A 100%)",
  },
  teal: {
    face: "radial-gradient(120% 75% at 60% 105%, rgba(34,150,170,0.45), transparent 62%), linear-gradient(180deg, #0D1C22 0%, #081317 100%)",
    back: "linear-gradient(180deg, #0B171C 0%, #071012 100%)",
  },
} as const;

type Hue = keyof typeof HUES;

const IconTile = ({ children }: { children: ReactNode }) => (
  <span className="flex size-12 items-center justify-center rounded-[13px] border border-white/[0.14] bg-gradient-to-b from-white/[0.12] to-white/[0.03] text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.18),0_6px_16px_-6px_rgba(0,0,0,0.6)]">
    {children}
  </span>
);

const CardTop = ({
  icon,
  name,
  flipped,
  onFlip,
}: {
  icon: ReactNode;
  name: string;
  flipped?: boolean;
  onFlip?: () => void;
}) => (
  <div className="flex items-center gap-4 px-6 pt-6">
    <IconTile>{icon}</IconTile>
    <h3 className="flex-1 text-[19px] font-medium tracking-[-0.01em] text-white">{name}</h3>
    {onFlip && (
      <button
        type="button"
        onClick={onFlip}
        aria-label={flipped ? `Back to the ${name} example` : `Show the ${name} rules`}
        className="flex size-10 items-center justify-center rounded-[10px] border border-white/[0.14] bg-white/[0.06] text-white/80 shadow-[inset_0_1px_0_rgba(255,255,255,0.1)] transition-colors hover:bg-white/[0.12] hover:text-white"
      >
        <Flip className={cn("size-4 transition-transform duration-300", flipped && "rotate-180")} aria-hidden="true" />
      </button>
    )}
  </div>
);

const Face = ({
  background,
  hidden,
  back,
  children,
}: {
  background: string;
  hidden: boolean;
  back?: boolean;
  children: ReactNode;
}) => (
  <div
    inert={hidden}
    className="absolute inset-0 flex flex-col overflow-hidden rounded-[20px] border border-white/[0.09] shadow-[inset_0_1px_0_rgba(255,255,255,0.08)] [backface-visibility:hidden]"
    style={{ background, transform: back ? "rotateY(180deg)" : undefined }}
  >
    {children}
  </div>
);

const CARD = "relative h-[540px] w-[min(85vw,360px)] shrink-0 snap-start [perspective:1400px]";

/* ── Payments ───────────────────────────────────────────────────────────── */

const PAYMENTS = [
  { amount: 120, kind: "refund" },
  { amount: 48, kind: "payout" },
  { amount: 1420, kind: "refund" },
  { amount: 200, kind: "payout" },
  { amount: 86, kind: "refund" },
  { amount: 560, kind: "payout" },
  { amount: 12, kind: "refund" },
];
const CAP = 200;
const ROW = 54;
const usd = (n: number) => `$${n.toLocaleString("en-US")}`;

const POLICY = [
  "allow payments.send",
  "  if resource.amount <= 200",
  '  and "payments:send" in scopes',
  "",
  "deny payments.send",
  "  if resource.new_payee == true",
];

const PaymentsGlyph = () => (
  <svg viewBox="0 0 24 24" className="size-[22px]" fill="none" stroke="currentColor" strokeWidth={1.6} aria-hidden="true">
    <rect x="3" y="6" width="18" height="12" rx="2.5" />
    <path d="M3 10h18" />
    <path d="M7 14.5h4" strokeLinecap="round" />
  </svg>
);

const PaymentsCard = () => {
  const ref = useRef<HTMLDivElement>(null);
  const inView = useInView(ref, { amount: 0.5 });
  const reduce = useReducedMotion();
  const [step, setStep] = useState(0);
  const [flipped, setFlipped] = useState(false);

  useEffect(() => {
    if (!inView || reduce || flipped) return;
    const id = window.setInterval(() => setStep((s) => s + 1), 2200);
    return () => window.clearInterval(id);
  }, [inView, reduce, flipped]);

  // The row in focus sits in the middle of the window, two rows down.
  const focus = PAYMENTS[(step + 2) % PAYMENTS.length];
  const allowed = focus.amount <= CAP;
  const rows = Array.from({ length: 7 }, (_, k) => step - 1 + k);

  return (
    <div ref={ref} className={CARD}>
      <div
        className={cn(
          "relative size-full [transform-style:preserve-3d]",
          !reduce && "transition-transform duration-700 ease-[cubic-bezier(0.22,1,0.36,1)]",
        )}
        style={{ transform: flipped ? "rotateY(180deg)" : undefined }}
      >
        <Face background={HUES.cobalt.face} hidden={flipped}>
          <CardTop icon={<PaymentsGlyph />} name="Payments" flipped={false} onFlip={() => setFlipped(true)} />
          <p className="px-6 pt-8 text-[16px] leading-[1.5] text-white">
            Send refunds and payouts up to $200. Anything larger waits for a person.
          </p>

          <div
            className="relative mt-auto h-[300px] overflow-hidden"
            style={{
              maskImage: "linear-gradient(180deg, transparent, black 30%, black 70%, transparent)",
              WebkitMaskImage: "linear-gradient(180deg, transparent, black 30%, black 70%, transparent)",
            }}
            aria-hidden="true"
          >
            {rows.map((abs) => {
              const p = PAYMENTS[((abs % PAYMENTS.length) + PAYMENTS.length) % PAYMENTS.length];
              const pos = abs - step; // 0..6, focus at 2
              const on = pos === 2;
              const ok = p.amount <= CAP;
              return (
                <div
                  key={abs}
                  className={cn(
                    "absolute inset-x-0 flex h-[54px] items-center gap-3 px-6",
                    !reduce && "transition-[transform,opacity] duration-700 ease-[cubic-bezier(0.22,1,0.36,1)]",
                  )}
                  style={{
                    transform: `translateY(${pos * ROW + 15}px)`,
                    opacity: on ? 1 : 0.32,
                  }}
                >
                  <span className="tabular font-display text-[28px] font-medium tracking-[-0.025em] text-white">
                    {usd(p.amount)}
                  </span>
                  <span className="text-[14px] text-white/45">{p.kind}</span>
                  <span className="ml-auto">
                    {ok ? (
                      <span className="flex size-7 items-center justify-center rounded-full bg-white text-[#0A1124]">
                        <Check className="size-4" strokeWidth={2.6} />
                      </span>
                    ) : (
                      <span className="rounded-full border border-[#FB7185]/40 bg-[#FB7185]/[0.14] px-2.5 py-1 text-[13px] font-medium text-[#FDA4AF]">
                        Held
                      </span>
                    )}
                  </span>
                </div>
              );
            })}
          </div>
          <p className="sr-only" aria-live="polite">
            {usd(focus.amount)} {focus.kind}: {allowed ? "sent" : "held for a person"}
          </p>
        </Face>

        <Face background={HUES.cobalt.back} hidden={!flipped} back>
          <CardTop icon={<PaymentsGlyph />} name="Payments" flipped onFlip={() => setFlipped(false)} />
          <p className="px-6 pt-8 font-mono text-[12px] text-white/45">payments.policy</p>
          <pre className="mt-3 font-mono text-[13px] leading-[1.85] text-white/80">
            <code>
              {POLICY.map((line, i) => {
                const lit = allowed && i <= 2;
                return (
                  <div
                    key={i}
                    className={cn("relative px-6 transition-colors", lit && "bg-white/[0.06] text-white")}
                  >
                    {lit && <span aria-hidden="true" className="absolute inset-y-0 left-0 w-[2px] bg-[#9CC3EE]" />}
                    {line || " "}
                  </div>
                );
              })}
            </code>
          </pre>
          <p className="mt-auto px-6 pb-6 text-[14px] leading-[1.55] text-white/55">
            {allowed ? (
              <>
                The {usd(focus.amount)} {focus.kind} went through on line 1.
              </>
            ) : (
              <>
                No rule allows a {usd(focus.amount)} {focus.kind}, so it was refused. Nothing is allowed
                unless a rule says so.
              </>
            )}
          </p>
        </Face>
      </div>
    </div>
  );
};

/* ── Cards still to draw: shown with their tint and copy only ─────────── */

const DraftCard = ({ hue, name, icon, body }: { hue: Hue; name: string; icon: ReactNode; body: string }) => (
  <div className={CARD}>
    <Face background={HUES[hue].face} hidden={false}>
      <CardTop icon={icon} name={name} />
      <p className="px-6 pt-8 text-[16px] leading-[1.5] text-white">{body}</p>
    </Face>
  </div>
);

const BranchGlyph = () => (
  <svg viewBox="0 0 24 24" className="size-[22px]" fill="none" stroke="currentColor" strokeWidth={1.6} aria-hidden="true">
    <circle cx="6" cy="5.5" r="2" />
    <circle cx="6" cy="18.5" r="2" />
    <circle cx="18" cy="8" r="2" />
    <path d="M6 7.5v9M18 10c0 4-5 4.5-10.5 7" />
  </svg>
);

const InboxGlyph = () => (
  <svg viewBox="0 0 24 24" className="size-[22px]" fill="none" stroke="currentColor" strokeWidth={1.6} aria-hidden="true">
    <rect x="3" y="5.5" width="18" height="13" rx="2.5" />
    <path d="m3.5 7 8.5 6 8.5-6" />
  </svg>
);

/* ── Section ────────────────────────────────────────────────────────────── */

const FILTERS = [
  { label: "Finance", card: 0 },
  { label: "Engineering", card: 1 },
  { label: "Support", card: 2 },
];

export const UseCasesSection = () => {
  const track = useRef<HTMLDivElement>(null);
  const [active, setActive] = useState(0);
  const reduce = useReducedMotion();

  const scrollToCard = (i: number) => {
    const el = track.current?.children[i] as HTMLElement | undefined;
    if (!el || !track.current) return;
    track.current.scrollTo({ left: el.offsetLeft - track.current.offsetLeft - getPad(track.current), behavior: reduce ? "auto" : "smooth" });
    setActive(i);
  };

  const page = (dir: 1 | -1) => {
    const t = track.current;
    if (!t) return;
    const card = t.children[0] as HTMLElement | undefined;
    const stepPx = card ? card.offsetWidth + 40 : 400;
    t.scrollBy({ left: dir * stepPx, behavior: reduce ? "auto" : "smooth" });
  };

  return (
    <section id="use-cases" aria-labelledby="use-cases-title" className="relative scroll-mt-24 pb-28 sm:pb-36">
      <div className="mx-auto flex max-w-[1072px] flex-col gap-6 px-5 md:flex-row md:items-end md:justify-between md:px-0">
        <div>
          <h2 id="use-cases-title" className="font-display text-[20px] font-medium tracking-[-0.015em] text-white sm:text-[22px]">
            Put a boundary on any tool.
          </h2>
          <p className="mt-0.5 max-w-[380px] text-[19px] leading-[1.3] text-[#7C8494] sm:text-[21px]">
            Your agents keep their tools. Katana decides what they may do with them.
          </p>
        </div>

        <div className="flex gap-1 self-start overflow-x-auto rounded-full border border-white/[0.08] bg-white/[0.025] p-1.5 md:self-auto">
          {FILTERS.map((f, i) => (
            <button
              key={f.label}
              type="button"
              aria-pressed={active === i}
              onClick={() => scrollToCard(f.card)}
              className={cn(
                "h-9 shrink-0 rounded-full px-4 text-[13.5px] font-medium transition-colors",
                active === i
                  ? "bg-white/[0.1] text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.14)]"
                  : "text-white/50 hover:text-white/85",
              )}
            >
              {f.label}
            </button>
          ))}
        </div>
      </div>

      <div
        ref={track}
        className="mt-14 flex snap-x snap-mandatory gap-10 overflow-x-auto px-5 pb-4 [scrollbar-width:none] md:scroll-px-[max(0px,calc((100vw-1072px)/2))] md:px-[max(20px,calc((100vw-1072px)/2))] [&::-webkit-scrollbar]:hidden"
        aria-label="Tools agents use"
      >
        <PaymentsCard />
        <DraftCard
          hue="indigo"
          name="Repository"
          icon={<BranchGlyph />}
          body="Push to its own branches and open merge requests. Main stays with people."
        />
        <DraftCard
          hue="teal"
          name="Inbox"
          icon={<InboxGlyph />}
          body="Reply to customers on your domain. Nothing with attachments leaves it."
        />
      </div>

      <div className="mx-auto mt-10 flex max-w-[1072px] items-center justify-between px-5 md:px-0">
        <a
          href={POLICY_DOC}
          target="_blank"
          rel="noreferrer"
          className="inline-flex items-center gap-1 text-[15px] text-white/60 transition-colors hover:text-white"
        >
          Write your own policy
          <ArrowUpRight className="size-4" aria-hidden="true" />
        </a>
        <div className="flex gap-3">
          {([-1, 1] as const).map((dir) => (
            <button
              key={dir}
              type="button"
              onClick={() => page(dir)}
              aria-label={dir < 0 ? "Previous tools" : "Next tools"}
              className="flex size-14 items-center justify-center rounded-full border border-white/[0.06] bg-white/[0.04] text-white/75 transition-colors hover:bg-white/[0.08] hover:text-white"
            >
              {dir < 0 ? <ChevronLeft className="size-4" /> : <ChevronRight className="size-4" />}
            </button>
          ))}
        </div>
      </div>
    </section>
  );
};

function getPad(el: HTMLElement) {
  return parseFloat(getComputedStyle(el).paddingLeft) || 0;
}
