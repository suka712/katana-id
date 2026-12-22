import { useEffect, useState } from "react";
import { Check, Copy } from "lucide-react";
import { highlightLine } from "./highlight";
import { DOCS, OPTIONS, PROMPT } from "./setupCode";
import { cn } from "@/lib/utils";

const AGENT = "agent";
const CHOICES = [{ id: AGENT, label: "Have your agent set it up" }, ...OPTIONS.map(({ id, label }) => ({ id, label }))];

const CopyButton = ({ text, label, compact }: { text: string; label: string; compact: boolean }) => {
  const [copied, setCopied] = useState(false);
  useEffect(() => {
    if (!copied) return;
    const t = window.setTimeout(() => setCopied(false), 1600);
    return () => window.clearTimeout(t);
  }, [copied]);
  const Icon = copied ? Check : Copy;
  return (
    <button
      type="button"
      onClick={() => void navigator.clipboard?.writeText(text).then(() => setCopied(true))}
      className="inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg bg-white px-2.5 text-[13px] font-medium text-[#050507] transition-colors hover:bg-white/85"
    >
      <Icon className="size-3.5" aria-hidden="true" />
      <span aria-live="polite" className={cn(compact && "max-sm:sr-only")}>{copied ? "Copied" : label}</span>
    </button>
  );
};

/** A prompt that hands the job to your agent, or the one-line check in your language. */
export const SetupPicker = () => {
  const [picked, setPicked] = useState(AGENT);
  const option = OPTIONS.find((o) => o.id === picked);
  return (
    <div>
      <div role="group" aria-label="Choose how to add it" className="flex flex-wrap">
        {CHOICES.map((o) => (
          <button
            key={o.id}
            type="button"
            aria-pressed={picked === o.id}
            onClick={() => setPicked(o.id)}
            className={cn(
              "h-9 whitespace-nowrap rounded-lg px-2.5 text-[14px] font-medium transition-colors",
              picked === o.id ? "bg-[#3F7FBF]/[0.22] text-[#A9D3F8]" : "text-white/60 hover:text-white",
            )}
          >
            {o.label}
          </button>
        ))}
      </div>

      <div className="mt-3 flex h-14 items-center max-sm:h-[68px] justify-between gap-3 rounded-xl border border-white/[0.12] bg-[#0A0C10] pl-4 pr-3">
        {option ? (
          <code className="code-scroll min-w-0 overflow-x-auto font-mono text-[13px] leading-[1.6] sm:whitespace-pre text-[#D5DBE4] xl:text-[14px]">
            {highlightLine(option.line, option.lang)}
          </code>
        ) : (
          <p className="min-w-0 text-[14px] leading-[1.3] text-white sm:text-[15px]">Set up Katana in this project.</p>
        )}
        <CopyButton key={picked} text={option ? option.line : PROMPT} label={option ? "Copy" : "Copy prompt"} compact={!!option} />
      </div>

      <p className="mt-3 text-[14px] text-[#7D8596]">
        {option ? "SDK in preview." : "Copies the full prompt."}{" "}
        <a
          href={DOCS}
          target="_blank"
          rel="noreferrer"
          className="text-white/80 underline decoration-white/30 underline-offset-4 transition-colors hover:text-white"
        >
          Read the docs
        </a>
      </p>
    </div>
  );
};
