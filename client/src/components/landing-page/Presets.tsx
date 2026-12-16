import { ArrowRightIcon } from "lucide-react";
import AnimationContainer from "@/components/ui/animation-container";
import MaxWidthWrapper from "@/components/ui/max-width-container";
import { cn } from "@/lib/utils";
import { PRESETS } from "@/lib/presets";

export const Presets = () => {
  return (
    <MaxWidthWrapper id="presets" className="pt-32 md:pt-44 relative z-10 scroll-mt-16">
      <AnimationContainer delay={0.1}>
        <div className="flex flex-col w-full items-center justify-center py-4">
          <h2 className="text-center text-3xl md:text-5xl leading-tight font-heading text-white mt-6">
            One endpoint per{" "}
            <span className="italic font-serif bg-linear-to-br from-white via-zinc-300 to-zinc-500 bg-clip-text text-transparent">
              kind of text
            </span>
            .
          </h2>
          <p className="text-sm md:text-base mt-4 text-center text-zinc-400 max-w-lg leading-relaxed">
            Every preset returns the same shape: the result, a confidence score, other readings when the text is
            ambiguous, and the part of the input that was used.
          </p>
        </div>
      </AnimationContainer>

      <AnimationContainer delay={0.2}>
        <div className="grid w-full grid-cols-1 md:grid-cols-2 lg:grid-cols-3 gap-6 py-8">
          {PRESETS.map((p, idx) => (
            <div
              key={p.id}
              className={cn(
                "group relative flex flex-col justify-between overflow-hidden rounded-3xl min-h-[210px] p-7",
                "bg-zinc-900/40 backdrop-blur-md transition-all duration-200 hover:bg-zinc-900/70",
                idx === 0 && "lg:col-span-2",
              )}
            >
              <div className="absolute top-0 inset-x-0 h-px bg-linear-to-r from-transparent via-zinc-400/50 to-transparent pointer-events-none" />
              <div>
                <div className="flex items-center justify-between mb-5">
                  <div className="w-10 h-10 rounded-2xl bg-zinc-800/50 flex items-center justify-center text-zinc-300 group-hover:text-white transition-colors">
                    <p.Icon className="h-5 w-5" />
                  </div>
                  <span
                    className={cn(
                      "text-[10px] font-mono uppercase tracking-wider rounded-full px-2 py-0.5",
                      p.live ? "bg-emerald-400/10 text-emerald-300" : "bg-zinc-800/60 text-zinc-500",
                    )}
                  >
                    {p.live ? "First" : "Planned"}
                  </span>
                </div>
                <h3 className="text-xl font-semibold text-white font-heading tracking-tight">{p.name}</h3>
                <p className="text-xs md:text-sm text-zinc-400 mt-2.5 leading-relaxed">{p.description}</p>
              </div>
              <div className="pt-5 flex flex-wrap items-center gap-2 text-xs font-mono">
                <span className="rounded-lg bg-zinc-950/60 border border-zinc-800 px-2 py-1 text-zinc-300">{p.example.input}</span>
                <ArrowRightIcon className="h-3.5 w-3.5 text-zinc-500" />
                <span className="text-zinc-400">{p.example.output}</span>
              </div>
            </div>
          ))}
        </div>
      </AnimationContainer>
    </MaxWidthWrapper>
  );
};
