import type { ReactNode } from "react";
import { AuditFigure } from "./AuditFigure";
import { DotCell, GridRow, LineGrid } from "./LineGrid";
import { ServicesFigure } from "./ServicesFigure";
import { SetupPicker } from "./SetupPicker";
import { StackFigure } from "./StackFigure";
import { cn } from "@/lib/utils";

const DIVIDER = "border-white/[0.08] max-lg:border-t";

/** One drawing with its caption. `width` caps the drawing. */
const Box = ({ title, text, width, className, children }: { title: string; text: string; width: string; className?: string; children: ReactNode }) => (
  <div className={cn("flex flex-col", className)}>
    <DotCell className="flex-1">
      <div className={cn("w-full", width)}>{children}</div>
    </DotCell>
    <div className="px-6 pb-6 pt-2 sm:px-8">
      <h3 className="text-balance font-display text-[20px] font-medium leading-[1.25] tracking-[-0.02em] text-white">{title}</h3>
      <p className="mt-2 max-w-[420px] text-[15px] leading-[1.55] text-[#98A1B2]">{text}</p>
    </div>
  </div>
);

export const DeveloperSection = () => (
  <LineGrid id="how-it-works" labelledBy="developer-title" splits={{ "50%": "max-lg:hidden" }}>
    <GridRow className="lg:grid-cols-2">
      <div id="integrate" className="flex min-w-0 scroll-mt-28 flex-col justify-between gap-8 px-6 py-7 sm:px-8 sm:py-8">
        <div>
          <h2
            id="developer-title"
            className="max-w-[400px] font-display text-[42px] font-normal leading-[1.08] tracking-[-0.035em] text-white sm:text-[50px]"
          >
            Add Katana to your stack.
          </h2>
          <p className="mt-4 max-w-[340px] text-[16px] leading-[1.6] text-[#98A1B2]">
            One check in your tool and one request from your agent. Katana does the rest.
          </p>
        </div>
        <SetupPicker />
      </div>
      <Box
        title="Sits in front of your tools"
        text="A call that breaks a rule never reaches them."
        width="max-w-[350px]"
        className={DIVIDER}
      >
        <StackFigure />
      </Box>
    </GridRow>

    <GridRow className="lg:grid-cols-2">
      <Box title="An audit trail you can follow" text="Kept for 90 days. Pick one to pull its card." width="max-w-[490px]">
        <AuditFigure />
      </Box>
      <Box
        title="One checkpoint between services"
        text="Run one verifier or a hundred as traffic grows."
        width="max-w-[440px]"
        className={DIVIDER}
      >
        <ServicesFigure />
      </Box>
    </GridRow>
  </LineGrid>
);
