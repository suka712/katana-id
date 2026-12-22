import { useId } from "react";
import { cn } from "@/lib/utils";

export function KatanaMark({ className }: { className?: string }) {
  const gradId = useId();
  return (
    <svg
      xmlns="http://www.w3.org/2000/svg"
      viewBox="13 19 74 64"
      fill="none"
      className={cn("h-5 w-auto shrink-0", className)}
      aria-hidden="true"
    >
      <defs>
        <linearGradient
          id={gradId}
          gradientUnits="userSpaceOnUse"
          x1="44"
          y1="26"
          x2="82"
          y2="82"
        >
          <stop offset="0" stopColor="#FFFFFF" />
          <stop offset="0.52" stopColor="#D4D8E2" />
          <stop offset="1" stopColor="#727888" />
        </linearGradient>
      </defs>
      <path
        d="M82 24 Q58 61 18 78 L72 78 A10 10 0 0 0 82 68 Z"
        fill={`url(#${gradId})`}
      />
    </svg>
  );
}

export function KatanaWordmark({
  className,
  markClassName,
}: {
  className?: string;
  markClassName?: string;
}) {
  return (
    <span className={cn("inline-flex items-center gap-2.5 select-none", className)}>
      <KatanaMark className={markClassName} />
      <span className="text-[15px] font-medium tracking-[-0.025em] text-ink">
        Katana<span className="text-steel">ID</span>
      </span>
    </span>
  );
}
