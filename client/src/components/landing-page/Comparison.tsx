import AnimationContainer from "../ui/animation-container";
import MaxWidthWrapper from "../ui/max-width-container";

export const Comparison = () => {
  return (
    <MaxWidthWrapper className="flex flex-col justify-center items-center pt-16 md:pt-24 relative z-10">
      {/* Headline */}
      <AnimationContainer delay={0.1}>
        <p className="text-center text-3xl md:text-5xl leading-tight font-heading text-foreground mt-6">
          Finding a name used to take days{" "}
          <br/>
          <span className="bg-linear-to-r from-violet-400 via-indigo-400 to-cyan-400 bg-clip-text text-transparent italic">
            now it takes minutes.
          </span>
        </p>
      </AnimationContainer>

      {/* Minimal Compact Grid */}
      <AnimationContainer delay={0.2} className="w-full">
        <div className="grid grid-cols-1 md:grid-cols-2 gap-5 mt-8 max-w-3xl mx-auto">
          {/* Before */}
          <div className="rounded-2xl bg-zinc-900/30 p-5 md:p-6 space-y-4">
            <div className="text-[11px] font-mono uppercase tracking-wider text-zinc-500">
              Before KatanaID
            </div>
            <div className="text-xl md:text-2xl font-heading text-zinc-400 font-semibold">
              3.5 Hours
            </div>
            <ul className="space-y-2 text-xs text-zinc-400 font-normal">
              <li className="flex items-center gap-2">
                <span className="text-zinc-600">✗</span> 15+ tabs opened manually
              </li>
              <li className="flex items-center gap-2">
                <span className="text-zinc-600">✗</span> Fragmented WHOIS & social checks
              </li>
              <li className="flex items-center gap-2">
                <span className="text-zinc-600">✗</span> Handle conflicts discovered too late
              </li>
            </ul>
          </div>

          {/* With KatanaID */}
          <div className="rounded-2xl bg-zinc-900/70 p-5 md:p-6 space-y-4">
            <div className="text-[11px] font-mono uppercase tracking-wider text-zinc-400">
              With KatanaID
            </div>
            <div className="text-xl md:text-2xl font-heading text-white font-semibold">
              1.4 Seconds
            </div>
            <ul className="space-y-2 text-xs text-zinc-300 font-normal">
              <li className="flex items-center gap-2">
                <span className="text-white">✓</span> 1 click across 50+ platforms
              </li>
              <li className="flex items-center gap-2">
                <span className="text-white">✓</span> Instant domain & handle matrix
              </li>
              <li className="flex items-center gap-2">
                <span className="text-white">✓</span> 100% private & zero front-running
              </li>
            </ul>
          </div>
        </div>
      </AnimationContainer>
    </MaxWidthWrapper>
  );
};