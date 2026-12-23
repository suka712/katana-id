import type { ReactNode } from "react";
import { cn } from "@/lib/utils";

/** Two quiet centered lines: a white statement and a grey follow-up. */
export const SectionIntro = ({
  id,
  title,
  children,
  className,
}: {
  id?: string;
  title: string;
  children: ReactNode;
  className?: string;
}) => (
  <div className={cn("mx-auto max-w-[520px] text-center", className)}>
    <h2
      id={id}
      className="font-display text-[20px] font-medium leading-[1.3] tracking-[-0.015em] text-white sm:text-[22px]"
    >
      {title}
    </h2>
    <p className="mt-1 text-balance text-[17px] leading-[1.4] text-[#7C8494] sm:text-[19px]">
      {children}
    </p>
  </div>
);
