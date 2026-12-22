import type { CSSProperties, ReactNode } from "react";
import { cn } from "@/lib/utils";

const FADE_Y = "linear-gradient(180deg, transparent, black 70px, black calc(100% - 70px), transparent)";
const COLUMN = "mx-auto max-w-[1136px] px-5 sm:px-8";
const DOTS: CSSProperties = {
  backgroundImage: "radial-gradient(rgba(255,255,255,0.07) 1px, transparent 1.3px)",
  backgroundSize: "18px 18px",
};

/** A section drawn on hairlines that run past its edges and fade out. `splits` places the inner column lines, each with the class that says when it shows. */
export const LineGrid = ({ id, labelledBy, splits, children }: { id: string; labelledBy: string; splits: Record<string, string>; children: ReactNode }) => (
  <section id={id} aria-labelledby={labelledBy} className="relative scroll-mt-6 py-12">
    <div aria-hidden="true" className="pointer-events-none absolute inset-0" style={{ maskImage: FADE_Y, WebkitMaskImage: FADE_Y }}>
      <div className={cn(COLUMN, "h-full")}>
        <div className="relative h-full border-x border-white/[0.08]">
          {Object.entries(splits).map(([left, when]) => (
            <div key={left} className={cn("absolute inset-y-0 w-px bg-white/[0.08]", when)} style={{ left }} />
          ))}
        </div>
      </div>
    </div>
    <div className="relative">
      {children}
      <Hairline />
    </div>
  </section>
);

const Hairline = () => (
  <div
    aria-hidden="true"
    className="h-px w-full bg-[linear-gradient(90deg,transparent,rgba(255,255,255,0.08)_14%,rgba(255,255,255,0.08)_86%,transparent)]"
  />
);

export const GridRow = ({ className, children }: { className: string; children: ReactNode }) => (
  <>
    <Hairline />
    <div className={COLUMN}>
      <div className={cn("grid", className)}>{children}</div>
    </div>
  </>
);

/** The dotted ground a drawing sits on. */
export const DotCell = ({ className, children }: { className?: string; children: ReactNode }) => (
  <div className={cn("flex items-center justify-center px-3 py-4", className)} style={DOTS}>
    {children}
  </div>
);
