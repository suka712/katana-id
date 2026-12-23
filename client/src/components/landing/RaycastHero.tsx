import { useState } from "react";
import { Link } from "react-router-dom";
import { ArrowUpRight, Check, Copy } from "lucide-react";
import { KatanaMark } from "@/components/brand/KatanaMark";
import { BladeBackdrop } from "./BladeBackdrop";

const INSTALL_CMD = "go get gitlab.com/nauri/katana-id/server/agenttoken";

export const RaycastHero = () => {
  const [copied, setCopied] = useState(false);

  const copyInstall = () => {
    void navigator.clipboard?.writeText(INSTALL_CMD).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    });
  };

  return (
    <section
      id="top"
      className="relative flex min-h-[min(100svh,1020px)] flex-col items-center justify-center overflow-hidden bg-[#030305] px-5 pt-24 pb-16 sm:px-8"
    >
      {/* 1-for-1 Raycast matte dark blue-steel sculpted blades + slow cold-air flow */}
      <BladeBackdrop />

      {/* Subtle bottom fade into obsidian for seamless section transition */}
      <div
        aria-hidden="true"
        className="pointer-events-none absolute inset-x-0 bottom-0 h-32"
        style={{
          background:
            "linear-gradient(180deg, rgba(3,3,5,0) 0%, rgba(3,3,5,0.85) 78%, #030305 100%)",
        }}
      />

      {/* Centered, ultra-minimal Raycast-proportioned hero copy & action */}
      <div className="relative z-10 mx-auto flex max-w-[640px] flex-col items-center text-center">
        <h1 className="font-display text-[clamp(2.75rem,5.4vw,4.25rem)] font-semibold leading-[1.01] tracking-[-0.03em] text-white drop-shadow-[0_4px_14px_rgba(0,0,0,0.35)]">
          Safe boundaries
          <br />
          for AI agents.
        </h1>

        <p className="mt-5 max-w-[500px] text-balance text-[15.5px] leading-[1.55] text-white/90 drop-shadow-[0_2px_12px_rgba(0,0,0,0.55)] sm:text-[18px]">
          Short-lived tokens, compiled policies, and instant fleet revocation.
          Verified in memory, built for massive traffic.
        </p>

        {/* Crisp Raycast-style solid white tactile button (no colored outer glow) */}
        <div className="mt-9 flex flex-col items-center">
          <Link
            to="/signin"
            className="inline-flex h-10 items-center rounded-lg border border-black/35 bg-gradient-to-b from-white to-[#E6E9EF] px-5 text-[14px] font-medium text-[#090B10] shadow-[0_2px_8px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.95)] transition-all hover:from-white hover:to-white"
          >
            Get started
          </Link>

          <button
            type="button"
            onClick={copyInstall}
            className="mt-3.5 inline-flex items-center gap-1.5 font-mono text-[12.5px] text-white/70 transition-colors hover:text-white"
          >
            <span>
              {copied ? "Copied to clipboard" : "go get katana/agenttoken"}
            </span>
            {copied ? (
              <Check className="size-3 text-allow" aria-hidden="true" />
            ) : (
              <Copy className="size-3 opacity-60" aria-hidden="true" />
            )}
          </button>
        </div>

        {/* Clean Raycast-style floating dark-glass capsule */}
        <a
          href="#how-it-works"
          className="group relative mt-14 inline-flex items-center gap-3.5 rounded-2xl border border-white/[0.13] bg-[#090B10]/74 px-4 py-3 text-left shadow-[0_18px_48px_-12px_rgba(0,0,0,0.85),inset_0_1px_0_rgba(255,255,255,0.09)] backdrop-blur-xl transition-all hover:border-white/[0.24] hover:bg-[#0D1017]/84"
        >
          <span
            aria-hidden="true"
            className="pointer-events-none absolute -right-px top-3 bottom-3 w-[1.5px] rounded-full bg-gradient-to-b from-transparent via-[#7EB2E6]/75 to-transparent"
          />

          <span className="flex size-10 shrink-0 items-center justify-center rounded-xl border border-white/[0.12] bg-white/[0.05] shadow-[inset_0_1px_0_rgba(255,255,255,0.1)]">
            <KatanaMark className="h-4" />
          </span>

          <span className="pr-1">
            <span className="block text-[13.5px] font-medium text-white">
              Katana Verifier &amp; Audit Pipeline
            </span>
            <span className="mt-0.5 inline-flex items-center gap-1 text-[12.5px] text-white/60 transition-colors group-hover:text-white/85">
              See how it works
              <ArrowUpRight className="size-3.5" aria-hidden="true" />
            </span>
          </span>
        </a>
      </div>
    </section>
  );
};
