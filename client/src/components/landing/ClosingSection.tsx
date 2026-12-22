import { Link } from "react-router-dom";

const LINK = "transition-colors hover:text-white";

export const ClosingSection = () => (
  <section aria-labelledby="closing-title" className="relative bg-[#040406] pb-[270px] pt-28 md:pb-[350px] md:pt-36">
    {/* A picture of the hero's blades at full size, cut off by the footer. The rest glows through its glass. */}
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-x-0 top-[calc(100%-240px)] h-[480px] overflow-hidden md:top-[calc(100%-320px)] md:h-[640px]"
      style={{
        maskImage: "linear-gradient(180deg, transparent, black 16%, black 75%, transparent)",
        WebkitMaskImage: "linear-gradient(180deg, transparent, black 16%, black 75%, transparent)",
      }}
    >
      <img
        src="/hero-blades.webp"
        alt=""
        width={1440}
        height={1000}
        loading="lazy"
        style={{
          maskImage: "linear-gradient(90deg, transparent, black 14%, black 86%, transparent)",
          WebkitMaskImage: "linear-gradient(90deg, transparent, black 14%, black 86%, transparent)",
        }}
        className="absolute left-1/2 top-0 h-auto w-[860px] max-w-none -translate-x-1/2 md:w-[1150px]"
      />
    </div>

    <div className="relative mx-auto flex max-w-[760px] flex-col items-center px-5 text-center">
      <h2
        id="closing-title"
        className="text-balance font-display text-[38px] font-normal leading-[1.08] tracking-[-0.035em] text-white sm:text-[56px]"
      >
        Ship agents without handing over the keys.
      </h2>
      <Link
        to="/signin"
        className="mt-10 inline-flex h-10 items-center rounded-lg border border-black/35 bg-gradient-to-b from-white to-[#E6E9EF] px-5 text-[14px] font-medium text-[#090B10] shadow-[0_2px_8px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.95)] transition-all hover:from-white hover:to-white"
      >
        Get started
      </Link>
      <p className="mt-6 flex items-center gap-3 font-mono text-[12.5px] text-white/65">
        <a href="https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md" target="_blank" rel="noreferrer" className={LINK}>
          Read the docs
        </a>
        <span aria-hidden="true" className="h-3 w-px bg-white/40" />
        <a href="https://gitlab.com/nauri/katana-id" target="_blank" rel="noreferrer" className={LINK}>
          View the source
        </a>
      </p>
    </div>
  </section>
);
