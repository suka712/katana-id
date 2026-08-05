import { buttonVariants } from "@/components/ui/button";
import { cn } from "@/lib/utils";
import {
  ArrowRightIcon,
  SparklesIcon,
  GlobeIcon,
  AtSignIcon,
  SearchIcon,
  FileTextIcon,
} from "lucide-react";
import type { ReactNode } from "react";

export const CARDS = [
  // First row
  {
    Icon: SparklesIcon,
    name: "Generate the perfect name",
    description:
      "Describe what you're building and we'll generate brand name candidates that are memorable, available, and ready to claim.",
    href: "/signin",
    cta: "Describe your idea",
    className: "col-span-3 lg:col-span-2",
  },
  {
    Icon: GlobeIcon,
    name: "Domain Availability",
    description:
      "Check .com, .dev, .io, and dozens more TLDs instantly. See what's taken, what's premium, and what's yours.",
    href: "/signin",
    cta: "Check and claim now",
    className: "col-span-3 lg:col-span-1",
  },
  // Second row
  {
    Icon: AtSignIcon,
    name: "Social Handles",
    description:
      "Twitter/X, Instagram, TikTok, Reddit — check handle availability across every platform in one shot.",
    href: "/signin",
    cta: "Grab them all",
    className: "col-span-3 lg:col-span-1",
  },
  {
    Icon: SearchIcon,
    name: "Search Presence",
    description:
      "See how crowded your name is on Google, the App Store, and Play Store before you commit to it.",
    className: "col-span-3 lg:col-span-1",
    href: "/signin",
    cta: "See how you rank",
  },
  {
    Icon: FileTextIcon,
    name: "Summary report",
    description:
      "Get a shareable summary and comparison of every check — availability, conflicts, and top picks — to share with your team.",
    className: "col-span-3 lg:col-span-1",
    href: "/signin",
    cta: "Learn more",
  },
];

const BentoGrid = ({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) => {
  return (
    <div
      className={cn(
        "grid w-full grid-cols-3 gap-6",
        className
      )}
    >
      {children}
    </div>
  );
};

const BentoCard = ({
  name,
  className,
  Icon,
  description,
  href,
  cta,
}: {
  name: string;
  className: string;
  background?: ReactNode;
  Icon: any;
  description: string;
  href: string;
  cta: string;
}) => (
  <div
    key={name}
    className={cn(
      "group relative col-span-3 flex flex-col justify-between overflow-hidden rounded-3xl min-h-[210px] p-7",
      "bg-zinc-900/40 backdrop-blur-md transition-all duration-200 hover:bg-zinc-900/70",
      className
    )}
  >
    {/* Top inset silver gradient line */}
    <div className="absolute top-0 inset-x-0 h-px bg-linear-to-r from-transparent via-zinc-400/50 to-transparent pointer-events-none" />

    <div className="relative z-10 flex flex-col justify-between h-full space-y-4">
      <div>
        <div className="w-10 h-10 rounded-2xl bg-zinc-800/50 flex items-center justify-center text-zinc-300 group-hover:text-white transition-colors mb-5">
          <Icon className="h-5 w-5" />
        </div>
        <h3 className="text-xl font-semibold text-white font-heading tracking-tight">
          {name}
        </h3>
        <p className="text-xs md:text-sm text-zinc-400 mt-2.5 leading-relaxed">
          {description}
        </p>
      </div>

      <div className="pt-3 flex items-center justify-between">
        <a
          href={href}
          className={buttonVariants({
            size: "sm",
            variant: "ghost",
            className: "cursor-pointer text-zinc-300 hover:text-white p-0 hover:bg-transparent text-xs font-medium flex items-center gap-1.5",
          })}
        >
          <span>{cta}</span>
          <ArrowRightIcon className="h-3.5 w-3.5 group-hover:translate-x-1 transition-transform" />
        </a>
      </div>
    </div>
  </div>
);

export { BentoCard, BentoGrid };
