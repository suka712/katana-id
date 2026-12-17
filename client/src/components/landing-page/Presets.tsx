import { PRESETS } from "@/lib/presets";
import { Section } from "./Section";

export const Presets = () => (
  <Section
    id="presets"
    title="Dates first. More on the way."
    lead="Each kind of text gets its own endpoint, and every endpoint answers in the same format."
  >
    <ul className="border-t border-white/15">
      {PRESETS.map((p) => (
        <li
          key={p.id}
          className="grid gap-x-10 gap-y-3 border-b border-white/15 py-7 lg:grid-cols-[minmax(0,5fr)_minmax(0,6fr)] lg:items-baseline"
        >
          <div>
            <h3 className="text-2xl font-semibold text-white">
              {p.name}
              <span className={p.live ? "ml-3 text-base font-medium text-rim" : "ml-3 text-base font-normal text-haze/70"}>
                {p.live ? "Works now" : "Planned"}
              </span>
            </h3>
            <p className="mt-1.5 max-w-md leading-relaxed text-haze">{p.description}</p>
          </div>
          <p className="flex flex-wrap items-baseline gap-x-5 gap-y-1 text-lg">
            <span className="font-script text-2xl italic text-white">“{p.example.input}”</span>
            <span className="text-haze">becomes</span>
            <span className="font-mono text-base text-rim">{p.example.output}</span>
          </p>
        </li>
      ))}
    </ul>
  </Section>
);
