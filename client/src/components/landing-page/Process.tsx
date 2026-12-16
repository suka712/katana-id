import { Send, Braces, ShieldCheck } from "lucide-react";
import AnimationContainer from "../ui/animation-container";
import MaxWidthWrapper from "../ui/max-width-container";

const STEPS = [
  {
    number: "01",
    Icon: Send,
    title: "Send the text",
    description: "The raw string as typed, plus a reference time and time zone.",
  },
  {
    number: "02",
    Icon: Braces,
    title: "Get structured JSON",
    description: "ISO 8601 values, a confidence score, and other readings if the text could mean two things.",
  },
  {
    number: "03",
    Icon: ShieldCheck,
    title: "Trust the shape",
    description: "Every response matches the preset's published schema, so your code can rely on it.",
  },
];

export const Process = () => {
  return (
    <MaxWidthWrapper className="flex flex-col justify-center items-center pt-24 md:pt-32 relative z-10">
      {/* Headline */}
      <AnimationContainer delay={0.1}>
        <p className="text-center text-3xl md:text-5xl leading-tight font-heading text-white mt-6">
          Stop writing date parsers{" "}
          <br />
          <span className="italic font-serif bg-linear-to-br from-white via-zinc-300 to-zinc-500 bg-clip-text text-transparent">
            for every project.
          </span>
        </p>
      </AnimationContainer>

      {/* Process rail */}
      <AnimationContainer delay={0.2} className="w-full">
        <div className="relative mt-16 md:mt-20 max-w-3xl mx-auto">
          <div className="hidden md:block absolute top-8 left-0 right-0 h-px bg-linear-to-r from-transparent via-zinc-800 to-transparent" />
          <div className="grid grid-cols-1 md:grid-cols-3 gap-10 md:gap-6">
            {STEPS.map((step) => (
              <div
                key={step.number}
                className="relative flex flex-col items-center text-center gap-4"
              >
                <div className="relative z-10 flex items-center justify-center w-16 h-16 rounded-full bg-zinc-950 border border-zinc-800">
                  <step.Icon className="w-5 h-5 text-zinc-300" />
                </div>
                <div className="text-[11px] font-mono uppercase tracking-wider text-zinc-500">
                  {step.number}
                </div>
                <h3 className="font-heading text-xl text-white">{step.title}</h3>
                <p className="text-sm text-zinc-400 leading-relaxed max-w-[220px]">
                  {step.description}
                </p>
              </div>
            ))}
          </div>
        </div>
      </AnimationContainer>
    </MaxWidthWrapper>
  );
};
