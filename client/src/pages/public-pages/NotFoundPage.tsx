import { Link } from "react-router-dom";
import { ArrowLeft, ArrowUpRight } from "lucide-react";
import { KatanaWordmark } from "@/components/brand/KatanaMark";
import { FrozenBladeImage } from "@/components/landing/FrozenBladeImage";

const NotFoundPage = () => {
  return (
    <div className="relative flex min-h-svh flex-col overflow-hidden bg-[#040406] text-[#F5F7FA]">
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-0"
        style={{
          maskImage:
            "radial-gradient(76% 68% at 50% 44%, black 22%, rgba(0,0,0,0.4) 66%, transparent 100%)",
          WebkitMaskImage:
            "radial-gradient(76% 68% at 50% 44%, black 22%, rgba(0,0,0,0.4) 66%, transparent 100%)",
        }}
      >
        <FrozenBladeImage
          variant="auth"
          className="opacity-52"
          imgClassName="scale-110 brightness-[0.84]"
        />
      </div>

      <header className="relative z-10 px-4 pt-4 sm:px-6">
        <div className="mx-auto flex h-[56px] max-w-[1140px] items-center justify-between rounded-2xl border border-white/[0.1] bg-[#080A0F]/68 px-4 shadow-[0_12px_40px_rgba(0,0,0,0.55),inset_0_1px_0_rgba(255,255,255,0.08)] backdrop-blur-xl sm:px-5">
          <Link to="/" aria-label="Back to KatanaID">
            <KatanaWordmark />
          </Link>
        </div>
      </header>

      <main className="relative z-10 flex flex-1 flex-col items-center justify-center px-5 text-center">
        <span className="font-mono text-[12px] text-revoke">404</span>

        <h1 className="mt-4 font-display text-[clamp(2.15rem,5vw,3.4rem)] font-medium leading-[1.06] tracking-[-0.036em] text-white">
          This page doesn&apos;t exist.
        </h1>

        <p className="mt-3.5 max-w-sm text-[15px] leading-relaxed text-[#838C9E]">
          Check the address or head back to the KatanaID overview.
        </p>

        <div className="mt-8 flex flex-wrap items-center justify-center gap-3.5">
          <Link
            to="/"
            className="inline-flex h-10 items-center gap-2 rounded-xl border border-black/35 bg-gradient-to-b from-white to-[#E6E9EF] px-5 text-[14px] font-medium text-[#090B10] shadow-[0_2px_8px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.95)] transition-all hover:from-white hover:to-white"
          >
            <ArrowLeft className="size-3.5" aria-hidden="true" />
            Return home
          </Link>

          <a
            href="https://gitlab.com/nauri/katana-id"
            target="_blank"
            rel="noreferrer"
            className="inline-flex h-10 items-center gap-1.5 rounded-xl px-4 text-[14px] font-medium text-[#B8C1D1] transition-colors hover:text-white"
          >
            Report issue
            <ArrowUpRight className="size-3.5 text-[#7D8596]" aria-hidden="true" />
          </a>
        </div>
      </main>
    </div>
  );
};

export default NotFoundPage;
