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
          x1="50"
          y1="48"
          x2="80"
          y2="82"
        >
          <stop offset="0" stopColor="#D6F1FF" />
          <stop offset="0.14" stopColor="#6CC0F5" />
          <stop offset="0.42" stopColor="#1C74DC" />
          <stop offset="1" stopColor="#0A2C93" />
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
