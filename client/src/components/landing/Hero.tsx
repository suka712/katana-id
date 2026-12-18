import { Square, Tag } from "./bits";

const Line = ({ children, delay, className }: { children: string; delay: number; className?: string }) => (
  <span className={`block overflow-hidden pb-[0.06em] ${className ?? ""}`}>
    <span className="rise block" style={{ animationDelay: `${delay}ms` }}>
      {children}
    </span>
  </span>
);

const Intro = () => (
  <p className="tag max-w-[17rem] text-[0.85rem] text-ink">
    Short-lived, scoped tokens for AI agents acting for people. Every tool checks them before it does anything.
  </p>
);

export const Hero = ({ onTry }: { onTry: () => void }) => (
  <section id="top" className="relative overflow-hidden border-b border-rule">
    {/* Desktop: three columns, a band across the middle, the module sitting over it */}
    <div className="hidden min-h-[max(760px,calc(100svh-88px))] grid-cols-[30%_1fr_16%] grid-rows-[1fr_160px_1fr] lg:grid">
      <div className="border-r border-rule px-8 pt-[12vh]">
        <Square className="mb-8" />
        <Intro />
      </div>
      <h1 className="wide self-end pb-10 pl-1 text-[clamp(3.6rem,6.5vw,8rem)] text-ink">
        <span className="sr-only">Scoped tokens for AI agents</span>
        <span aria-hidden>
          <Line delay={150}>Scoped</Line>
          <Line delay={260} className="pl-[15vw]">tokens</Line>
        </span>
      </h1>
      <div className="border-l border-rule px-6 pt-[12vh]">
        <Tag name="Signed" value="Ed25519" />
      </div>

      <div className="col-span-3 grid grid-cols-[30%_1fr_16%] border-y border-rule">
        <div className="cells draw border-r border-rule" style={{ animationDelay: "100ms" }} />
        <div className="hatch draw" style={{ animationDelay: "250ms" }} />
        <div className="border-l border-rule px-6 pt-5">
          <Tag name="Lives" value="5 minutes" />
        </div>
      </div>

      <div className="relative border-r border-rule">
        <button
          onClick={onTry}
          className="group absolute inset-x-0 bottom-0 flex h-[106px] items-stretch border-t border-rule bg-panel text-left"
        >
          <span className="flex w-[94px] items-center justify-center bg-signal text-paper">
            <svg width="16" height="12" viewBox="0 0 16 12" fill="none" aria-hidden>
              <path d="M0 6h14M9 1l5 5-5 5" stroke="currentColor" strokeWidth="1.6" />
            </svg>
          </span>
          <span className="tag flex flex-1 items-center justify-center text-[0.95rem] text-ink group-hover:text-signal">
            See a token
          </span>
        </button>
      </div>
      <div className="flex flex-col justify-between pt-6">
        <p aria-hidden className="wide pl-[15vw] text-[clamp(3.6rem,6.5vw,8rem)] text-ink">
          <Line delay={380}>For AI</Line>
          <Line delay={480}>agents</Line>
        </p>
        <div className="mb-9 ml-[15vw] flex items-center gap-0">
          <Square />
          <span className="draw h-px flex-1 bg-rule" style={{ animationDelay: "700ms" }} />
          <Tag name="Exchange" value="RFC 8693" className="pl-4 pr-10" />
        </div>
      </div>
      <div className="relative border-l border-rule">
        <Square className="absolute bottom-20 right-8" />
      </div>

      <img
        src="/module.webp"
        alt="An off-white hardware module with an orange face and a flip clock reading 05:00, cables running out to the left"
        width={1600}
        height={1008}
        className="arrive pointer-events-none absolute left-[-3%] top-[30%] w-[min(48vw,940px)]"
        style={{ animationDelay: "200ms" }}
      />
    </div>

    {/* Phones and tablets: one column */}
    <div className="px-5 pb-0 pt-12 sm:px-8 lg:hidden">
      <Square className="mb-6" />
      <h1 className="wide text-[clamp(2.9rem,14.5vw,6.5rem)] text-ink">
        <Line delay={150}>Scoped</Line>
        <Line delay={240}>tokens</Line>
      </h1>
      <img
        src="/module.webp"
        alt="An off-white hardware module with an orange face and a flip clock reading 05:00, cables running out to the left"
        width={1600}
        height={1008}
        className="arrive -ml-5 my-2 w-[110%] max-w-[640px] sm:-ml-8"
      />
      <p className="wide text-right text-[clamp(2.9rem,14.5vw,6.5rem)] text-ink">
        <Line delay={330}>For AI</Line>
        <Line delay={420}>agents</Line>
      </p>
      <div className="mt-10 grid gap-8 border-t border-rule pt-8 sm:grid-cols-2">
        <Intro />
        <Tag name="Lives" value="5 minutes" />
      </div>
      <button onClick={onTry} className="mt-10 -mx-5 flex h-[76px] w-[calc(100%+2.5rem)] items-stretch border-t border-rule bg-panel sm:-mx-8 sm:w-[calc(100%+4rem)]">
        <span className="flex w-[76px] items-center justify-center bg-signal text-paper">
          <svg width="16" height="12" viewBox="0 0 16 12" fill="none" aria-hidden>
            <path d="M0 6h14M9 1l5 5-5 5" stroke="currentColor" strokeWidth="1.6" />
          </svg>
        </span>
        <span className="tag flex flex-1 items-center justify-center text-[0.95rem] text-ink">See a token</span>
      </button>
    </div>
  </section>
);
