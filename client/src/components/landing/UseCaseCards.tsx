import { useRef, type ComponentType } from "react";
import { CalendarDays, ChevronLeft, ChevronRight, GitBranch, LayoutGrid, Mail, MessageCircle, Server, Wallet, type LucideIcon } from "lucide-react";
import { useReducedMotion } from "framer-motion";
import { CodingDemo, FintechDemo, MarketplaceDemo, OpsDemo, PersonalDemo, SalesDemo, SupportDemo } from "./useCaseDemos";

/** The grain is overlaid on the colour, so like the hero's it shows in the light and sinks into the dark. */
const GRAIN = "url(/grain.png) 0 0 / 192px 192px";

const tint = (glow: string, at: string, top: string, bottom: string) =>
  `${GRAIN}, radial-gradient(120% 75% at ${at} 105%, rgba(${glow}), transparent 62%), linear-gradient(180deg, ${top} 0%, ${bottom} 100%)`;

/** One cool family taken from the hero's blades. */
const COBALT = tint("56,120,230,0.55", "72%", "#101A34", "#0A1124");
const INDIGO = tint("98,92,230,0.5", "30%", "#14142F", "#0C0C20");
const TEAL = tint("34,150,170,0.45", "60%", "#0D1C22", "#081317");
const VIOLET = tint("140,86,220,0.45", "68%", "#1A1330", "#100B1F");
const STEEL = tint("70,120,170,0.45", "35%", "#111B27", "#0A111A");

const CARDS: { name: string; icon: LucideIcon; background: string; Demo: ComponentType }[] = [
  { name: "Support bots", icon: MessageCircle, background: COBALT, Demo: SupportDemo },
  { name: "Coding agents", icon: GitBranch, background: INDIGO, Demo: CodingDemo },
  { name: "Sales outreach", icon: Mail, background: TEAL, Demo: SalesDemo },
  { name: "Fintech assistants", icon: Wallet, background: COBALT, Demo: FintechDemo },
  { name: "Personal assistants", icon: CalendarDays, background: VIOLET, Demo: PersonalDemo },
  { name: "Internal ops", icon: Server, background: STEEL, Demo: OpsDemo },
  { name: "Agent marketplaces", icon: LayoutGrid, background: INDIGO, Demo: MarketplaceDemo },
];

export const UseCaseCards = () => {
  const track = useRef<HTMLUListElement>(null);
  const reduce = useReducedMotion();
  const page = (dir: 1 | -1) => {
    const t = track.current;
    const card = t?.children[0] as HTMLElement | undefined;
    if (t && card) t.scrollBy({ left: dir * (card.offsetWidth + 24), behavior: reduce ? "auto" : "smooth" });
  };

  return (
    <section id="use-cases" aria-labelledby="use-cases-title" className="relative scroll-mt-24 py-24 sm:py-28">
      <div className="mx-auto flex max-w-[1072px] items-end justify-between gap-6 px-5 md:px-0 max-xl:md:px-8">
        <h2
          id="use-cases-title"
          className="font-display text-[34px] font-normal leading-[1.1] tracking-[-0.035em] text-white sm:text-[44px]"
        >
          One boundary for every agent.
        </h2>
        <div className="flex gap-2 max-sm:hidden">
          {([-1, 1] as const).map((dir) => (
            <button
              key={dir}
              type="button"
              onClick={() => page(dir)}
              aria-label={dir < 0 ? "Previous use cases" : "More use cases"}
              className="flex size-12 items-center justify-center rounded-full border border-white/[0.06] bg-white/[0.04] text-white/75 transition-colors hover:bg-white/[0.08] hover:text-white"
            >
              {dir < 0 ? <ChevronLeft className="size-4" /> : <ChevronRight className="size-4" />}
            </button>
          ))}
        </div>
      </div>

      <ul
        ref={track}
        className="mt-10 flex snap-x snap-mandatory scroll-px-5 gap-6 overflow-x-auto px-5 pb-4 [scrollbar-width:none] md:scroll-px-[max(32px,calc((100vw-1072px)/2))] md:px-[max(32px,calc((100vw-1072px)/2))] [&::-webkit-scrollbar]:hidden"
      >
        {CARDS.map(({ name, icon: Icon, background, Demo }) => (
          <li
            key={name}
            className="flex h-[460px] w-[min(82vw,341px)] shrink-0 snap-start flex-col overflow-hidden rounded-[20px] border border-white/[0.09] shadow-[inset_0_1px_0_rgba(255,255,255,0.08)]"
            style={{ background, backgroundOrigin: "border-box", backgroundBlendMode: "overlay, normal, normal" }}
          >
            <div className="flex items-center gap-4 px-6 pt-6">
              <span className="flex size-12 items-center justify-center rounded-[13px] border border-white/[0.14] bg-gradient-to-b from-white/[0.12] to-white/[0.03] text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.18),0_6px_16px_-6px_rgba(0,0,0,0.6)]">
                <Icon className="size-[22px]" strokeWidth={1.6} aria-hidden="true" />
              </span>
              <h3 className="text-[19px] font-medium tracking-[-0.01em] text-white">{name}</h3>
            </div>
            <Demo />
          </li>
        ))}
      </ul>
    </section>
  );
};
