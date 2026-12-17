import { PRESETS } from "@/lib/presets";

const FACTS = [
  "Reads Vietnamese and English",
  "Tells you when a phrase is ambiguous",
  "Same JSON format every time",
  "3 free tries, no sign-up",
];

const live = PRESETS.filter((p) => p.live);
const next = PRESETS.filter((p) => !p.live);

const Headline = ({ big, small }: { big: string; small: string }) => (
  <span className="block">
    <span className="hero-poster block font-poster uppercase leading-[0.98]">{big}</span>
    <span className="hero-poster block font-script italic leading-none">
      <span className="block text-[0.56em] -mt-[0.3em] leading-[1.15]">{small}</span>
    </span>
  </span>
);

export const Hero = () => (
  <section className="hero-field relative isolate flex min-h-svh flex-col overflow-hidden text-white">
    <div className="pointer-events-none hero-katana absolute inset-x-0 bottom-[-9svh] z-10 flex justify-end lg:justify-center">
      <div className="relative aspect-[590/1700] h-full shrink-0 max-lg:mr-[3vw]">
        <img src="/katana.webp" alt="" fetchPriority="high" className="absolute inset-0 size-full" />
        <div className="katana-glint absolute inset-0" />
      </div>
    </div>
    <div className="pointer-events-none absolute inset-x-0 bottom-0 z-10 h-[30svh] bg-linear-to-b from-transparent to-ink" />

    <div className="relative mx-auto grid w-full content-start max-w-[1760px] flex-1 grid-cols-1 px-5 pt-24 sm:px-10 lg:grid-cols-2 lg:content-normal lg:px-12 lg:pt-[15svh]">
      <h1 aria-label="Messy text in. Clean JSON out." className="contents">
        <span aria-hidden className="lg:col-start-1 lg:row-start-1">
          <Headline big="Messy" small="text in" />
        </span>
        <span aria-hidden className="mt-[1svh] justify-self-end text-right lg:col-start-2 lg:row-start-1 lg:mt-[8svh]">
          <Headline big="Clean" small="JSON out" />
        </span>
      </h1>

      <div className="relative z-20 mt-8 max-w-[13.5rem] sm:max-w-sm lg:col-start-1 lg:row-start-2 lg:mt-6">
        <p className="text-lg font-medium leading-snug text-pretty">
          People type “thứ 2 tuần sau lúc 3h chiều”. Your database needs a timestamp.
        </p>
        <a
          href="#playground"
          className="mt-6 inline-flex h-12 items-center rounded-full bg-white px-7 font-semibold text-ink transition-colors hover:bg-rim focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-white"
        >
          Try it
        </a>
      </div>

      <ul className="relative z-20 hidden w-full max-w-[19rem] divide-y divide-white/25 text-[0.9375rem] lg:block lg:col-start-2 lg:row-start-2 lg:mt-6 lg:justify-self-end">
        {FACTS.map((f) => (
          <li key={f} className="py-2.5 first:pt-0">
            {f}
          </li>
        ))}
      </ul>
    </div>

    <p className="relative z-20 flex flex-wrap gap-x-7 gap-y-1 px-5 sm:px-10 lg:justify-center pb-8 pt-12 text-[0.9375rem] text-haze">
      <span>
        Works now: <span className="font-semibold text-white">{live.map((p) => p.name).join(", ")}</span>
      </span>
      <span>Coming: {next.map((p, i) => (i ? p.name.toLowerCase() : p.name)).join(", ")}</span>
    </p>
  </section>
);
