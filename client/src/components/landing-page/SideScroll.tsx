import AnimationContainer from "../ui/animation-container";

export const SideScroll = () => {
  const TickerItem = ({ name, available }: { name: string; available: boolean }) => (
    <div
      className={`flex items-center gap-2 rounded-full border px-4 py-1.5 shrink-0 backdrop-blur-md transition-colors cursor-default ${
        available
          ? "border-zinc-700/80 bg-zinc-900/90 text-zinc-200"
          : "border-zinc-800/60 bg-zinc-950/40 text-zinc-500"
      }`}
    >
      <span className={`text-xs font-semibold ${available ? "text-zinc-100" : "text-zinc-500"}`}>
        {available ? "✓" : "✗"}
      </span>
      <span className="text-xs font-medium whitespace-nowrap">{name}</span>
    </div>
  );

  return (
    <AnimationContainer delay={0.3} className="flex flex-col items-center justify-center w-full pt-20 md:pt-28 overflow-hidden">
      {/* Ticker Row 1 */}
      <div className="relative overflow-hidden py-1.5 w-full max-w-7xl">
        <div className="absolute left-0 top-0 bottom-0 w-24 bg-gradient-to-r from-zinc-950 to-transparent z-10 pointer-events-none" />
        <div className="absolute right-0 top-0 bottom-0 w-24 bg-gradient-to-l from-zinc-950 to-transparent z-10 pointer-events-none" />
        <div className="flex animate-[scroll_45s_linear_infinite] hover:[animation-play-state:paused] w-max gap-2.5">
          {[...Array(2)].map((_, dupeIdx) => (
            <div key={dupeIdx} className="flex gap-2.5 shrink-0">
              <TickerItem name="Tinder for petshop owners" available />
              <TickerItem name="AI powered Voicenote" available />
              <TickerItem name="Agentic LifeOS for Mobile" available />
              <TickerItem name="Webhook as a service" available />
              <TickerItem name="QR payment for small business" available />
              <TickerItem name="Hypervisualized productivity tracking" available />
              <TickerItem name="Edge ML for healthcare" available />
              <TickerItem name="Data labelling for gestures" available />
              <TickerItem name="Tinder + Spotify" available />
              <TickerItem name="Collaborative file storage" available />
              <TickerItem name="Productivity suite" available />
              <TickerItem name="Auth0 but for Indie devs" available />
            </div>
          ))}
        </div>
      </div>

      {/* Ticker Row 2 */}
      <div className="relative overflow-hidden py-1.5 w-full max-w-6xl mt-1">
        <div className="absolute left-0 top-0 bottom-0 w-24 bg-gradient-to-r from-zinc-950 to-transparent z-10 pointer-events-none" />
        <div className="absolute right-0 top-0 bottom-0 w-24 bg-gradient-to-l from-zinc-950 to-transparent z-10 pointer-events-none" />
        <div className="flex animate-[scroll_55s_linear_infinite_reverse] hover:[animation-play-state:paused] w-max gap-2.5">
          {[...Array(2)].map((_, dupeIdx) => (
            <div key={dupeIdx} className="flex gap-2.5 shrink-0">
              <TickerItem name="ruffle.com" available />
              <TickerItem name="awwmatch.com" available />
              <TickerItem name="@ruffle" available={false} />
              <TickerItem name="pawmatch.io" available />
              <TickerItem name="r/ruffle" available={false} />
              <TickerItem name="PawwMatch on Google" available />
              <TickerItem name="ig/@pawwmates" available />
              <TickerItem name="pawmatch VS ruffle" available={false} />
              <TickerItem name="tiktok/@ruffle" available />
              <TickerItem name="ruffle.co" available />
              <TickerItem name="ig/@ruffle" available={false} />
              <TickerItem name="Ruffle on Google" available />
            </div>
          ))}
        </div>
      </div>

      {/* Ticker Row 3 */}
      <div className="relative overflow-hidden py-1.5 w-full max-w-5xl mt-1">
        <div className="absolute left-0 top-0 bottom-0 w-24 bg-gradient-to-r from-zinc-950 to-transparent z-10 pointer-events-none" />
        <div className="absolute right-0 top-0 bottom-0 w-24 bg-gradient-to-l from-zinc-950 to-transparent z-10 pointer-events-none" />
        <div className="flex animate-[scroll_50s_linear_infinite] hover:[animation-play-state:paused] w-max gap-2.5">
          {[...Array(2)].map((_, dupeIdx) => (
            <div key={dupeIdx} className="flex gap-2.5 shrink-0">
              <TickerItem name="ParrotHint" available />
              <TickerItem name="Caphene" available />
              <TickerItem name="KagiHomes" available={false} />
              <TickerItem name="AZX.org" available />
              <TickerItem name="Wayfare" available={false} />
              <TickerItem name="RizzHub" available />
              <TickerItem name="QuestCV" available />
              <TickerItem name="MyCentry" available={false} />
              <TickerItem name="RoundTrip.com" available />
              <TickerItem name="kunai.co" available />
              <TickerItem name="TypeOS" available={false} />
              <TickerItem name="CZ.cloud" available />
            </div>
          ))}
        </div>
      </div>
    </AnimationContainer>
  );
};
