import type { ReactNode } from "react";
import { Link } from "react-router-dom";
import { ArrowUpRight } from "lucide-react";
import { FigSystem } from "./figures";
import { cn } from "@/lib/utils";

const DOCS = "https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md";
const WIDTH = "mx-auto w-full max-w-[1072px]";

const fadeX = {
  maskImage: "linear-gradient(90deg, transparent, black 12%, black 88%, transparent)",
  WebkitMaskImage: "linear-gradient(90deg, transparent, black 12%, black 88%, transparent)",
};
const fadeY = {
  maskImage: "linear-gradient(180deg, transparent, black 140px, black calc(100% - 140px), transparent)",
  WebkitMaskImage: "linear-gradient(180deg, transparent, black 140px, black calc(100% - 140px), transparent)",
};
const dots = {
  backgroundImage: "radial-gradient(rgba(255,255,255,0.075) 1px, transparent 1.3px)",
  backgroundSize: "14px 14px",
  backgroundColor: "#040406",
};

/** A band of the blueprint: a full-bleed hairline on top, cells snapped to four columns. */
const Row = ({ children, className }: { children?: ReactNode; className?: string }) => (
  <div className="relative">
    <span aria-hidden="true" className="absolute inset-x-0 top-0 z-10 h-px bg-white/[0.07]" style={fadeX} />
    <div className={cn(WIDTH, "grid grid-cols-1 md:grid-cols-4", className)}>{children}</div>
  </div>
);

const FigCell = ({ n, children, className }: { n: number; children: ReactNode; className?: string }) => (
  <div
    className={cn("relative flex items-center justify-center border-white/[0.07] px-6 pb-8 pt-12 md:border-x", className)}
    style={dots}
  >
    <span className="absolute left-3 top-3 font-mono text-[10px] tracking-[0.06em] text-white/35">
      FIG_{String(n).padStart(2, "0")}
    </span>
    {children}
  </div>
);

export const HowItWorksSection = () => (
  <section id="how-it-works" aria-labelledby="how-it-works-title" className="relative scroll-mt-24 py-24 sm:py-32">
    {/* Column rules, running past the content and fading out top and bottom */}
    <div aria-hidden="true" className="pointer-events-none absolute inset-0 px-5 md:px-0" style={fadeY}>
      <div className={cn(WIDTH, "grid h-full grid-cols-1 border-x border-white/[0.07] md:grid-cols-4")}>
        <span className="hidden md:block" />
        <span className="hidden border-l border-white/[0.07] md:block" />
        <span className="hidden border-l border-white/[0.07] md:block" />
        <span className="hidden border-l border-white/[0.07] md:block" />
      </div>
    </div>

    <div className="relative px-5 md:px-0">
      <Row className="h-14" />

      <Row>
        <div className="flex flex-col justify-between gap-10 px-6 py-8 md:min-h-[520px]">
          <h2
            id="how-it-works-title"
            className="font-display text-[48px] font-normal leading-[1.04] tracking-[-0.035em] text-white lg:text-[60px]"
          >
            Access that expires.
          </h2>
          <div>
            <p className="font-mono text-[13px] leading-[1.7] text-white/45">
              Every agent token lasts five minutes and covers one task. This is what happens between
              the grant and the cutoff.
            </p>
            <a
              href={DOCS}
              target="_blank"
              rel="noreferrer"
              className="mt-8 inline-flex items-center gap-1.5 font-mono text-[13px] text-white transition-colors hover:text-[#9CC3EE]"
            >
              Read the docs
              <ArrowUpRight className="size-3.5 text-white/60" aria-hidden="true" />
            </a>
          </div>
        </div>
        <FigCell n={1} className="border-t border-white/[0.07] md:col-span-3 md:border-t-0">
          <div className="w-full max-w-[720px]">
            <FigSystem />
          </div>
        </FigCell>
      </Row>

      <Row className="h-14" />

      <Row>
        <div className="md:col-span-2 md:col-start-2">
          <Link
            to="/signin"
            className="flex h-16 items-center justify-center gap-1.5 font-mono text-[13px] text-white transition-colors hover:text-[#9CC3EE]"
          >
            Get started
            <ArrowUpRight className="size-3.5 text-white/60" aria-hidden="true" />
          </Link>
        </div>
      </Row>

      <Row />
    </div>
  </section>
);
