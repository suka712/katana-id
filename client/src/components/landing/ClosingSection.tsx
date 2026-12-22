import { Link } from "react-router-dom";
import { ArrowUpRight } from "lucide-react";
import { FrozenBladeImage } from "./FrozenBladeImage";

export const ClosingSection = () => (
  <section className="relative overflow-hidden bg-[#040406] py-32 sm:py-44">
    {/* Panoramic Indigo-Amethyst spread-out signature emerging softly from pitch black */}
    <div
      aria-hidden="true"
      className="pointer-events-none absolute inset-0"
      style={{
        maskImage:
          "radial-gradient(76% 66% at 50% 50%, black 22%, rgba(0,0,0,0.48) 64%, transparent 100%)",
        WebkitMaskImage:
          "radial-gradient(76% 66% at 50% 50%, black 22%, rgba(0,0,0,0.48) 64%, transparent 100%)",
      }}
    >
      <FrozenBladeImage
        variant="closing"
        className="opacity-68"
        imgClassName="scale-110 brightness-[0.94]"
      />
    </div>

    <div className="relative z-10 mx-auto max-w-[680px] px-5 text-center sm:px-8">
      <h2 className="font-display text-[clamp(2.15rem,4.8vw,3.4rem)] font-medium leading-[1.06] tracking-[-0.036em] text-white">
        Ship agents without handing over the keys.
      </h2>
      <p className="mx-auto mt-4 max-w-[440px] text-[15.5px] leading-[1.6] text-[#B3BBD0]">
        Open-source Go verifier, compiled policies, and instant fleet revocation.
      </p>

      <div className="mt-9 flex flex-wrap items-center justify-center gap-4">
        <Link
          to="/signin"
          className="inline-flex h-11 items-center rounded-xl border border-black/35 bg-gradient-to-b from-white to-[#E6E9EF] px-6 text-[14.5px] font-medium text-[#090B10] shadow-[0_2px_10px_rgba(0,0,0,0.5),inset_0_1px_0_rgba(255,255,255,0.95)] transition-all hover:from-white hover:to-white"
        >
          Get started
        </Link>

        <a
          href="https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md"
          target="_blank"
          rel="noreferrer"
          className="inline-flex h-11 items-center gap-1.5 rounded-xl px-4 text-[14.5px] font-medium text-[#C8D0E0] transition-colors hover:text-white"
        >
          Read API guide
          <ArrowUpRight className="size-4 text-[#8B95AA]" aria-hidden="true" />
        </a>
      </div>
    </div>
  </section>
);
