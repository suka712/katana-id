import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { useAuth } from "@/hooks/useAuth";
import { normalize, USE_MOCK } from "@/lib/normalize/client";
import { DATETIME_SAMPLES } from "@/lib/normalize/mock";
import type { DatetimeResult, NormalizeResponse } from "@/lib/normalize/types";
import { Section } from "./Section";

const PRESET = "datetime";
const TIMEZONE = "Asia/Ho_Chi_Minh";

// Tries before anonymous visitors are asked to sign in. This only shapes the UI;
// the real limit has to live on the server (see server/api/DESIGN.md).
const FREE_RUNS = 3;
const RUNS_KEY = "katana.playground.runs";

const readRuns = () => {
  try {
    return Number(localStorage.getItem(RUNS_KEY)) || 0;
  } catch {
    return 0;
  }
};

const saveRuns = (n: number) => {
  try {
    localStorage.setItem(RUNS_KEY, String(n));
  } catch {
    // Storage blocked: the server limit still applies.
  }
};

// Minimal JSON highlighting: keys, strings, numbers, literals.
const Json = ({ value }: { value: unknown }) => {
  const text = JSON.stringify(value, null, 2);
  const parts = text.split(/("(?:\\.|[^"\\])*"(?=\s*:)|"(?:\\.|[^"\\])*"|-?\d+(?:\.\d+)?(?:e[+-]?\d+)?|\btrue\b|\bfalse\b|\bnull\b)/g);
  return (
    <>
      {parts.map((p, i) => {
        if (i % 2 === 0) return p;
        const isKey = p.startsWith('"') && /^\s*:/.test(parts[i + 1] ?? "");
        const cls = isKey
          ? "text-haze"
          : p.startsWith('"')
            ? "text-white"
            : /^(true|false|null)$/.test(p)
              ? "text-rim"
              : "text-rim";
        return (
          <span key={i} className={cls}>
            {p}
          </span>
        );
      })}
    </>
  );
};

// The one value most people came for, shown above the full JSON.
const headline = ({ result }: NormalizeResponse<DatetimeResult>) => {
  if (!result) return "Couldn't read that as a date or time";
  return result.duration ?? [result.start, result.end].filter(Boolean).join(" to ");
};

export const Playground = () => {
  const [input, setInput] = useState(DATETIME_SAMPLES[0].input);
  const [runs, setRuns] = useState(readRuns);
  const [gated, setGated] = useState(false);
  const { user } = useAuth();
  const triesLeft = Math.max(0, FREE_RUNS - runs);

  const run = useMutation({
    mutationFn: (text: string) =>
      normalize<DatetimeResult>(PRESET, {
        input: text,
        context: { reference_time: new Date().toISOString(), timezone: TIMEZONE, locales: ["vi", "en"] },
      }),
  });

  const submit = (text = input) => {
    if (!text.trim()) return;
    if (!user) {
      if (runs >= FREE_RUNS) {
        setGated(true);
        return;
      }
      setRuns(runs + 1);
      saveRuns(runs + 1);
    }
    setGated(false);
    run.mutate(text);
  };

  const response = run.data;

  return (
    <Section id="playground" title="Type it like a person" lead="Pick an example or write your own. Times are worked out from right now in Vietnam.">
      <div className="grid grid-cols-1 overflow-hidden rounded-lg bg-ink-raised lg:grid-cols-2">
        <div className="flex min-w-0 flex-col gap-8 p-6 md:p-8">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              submit();
            }}
          >
            <textarea
              value={input}
              onChange={(e) => setInput(e.target.value)}
              onKeyDown={(e) => {
                if (e.key === "Enter" && !e.shiftKey) {
                  e.preventDefault();
                  submit();
                }
              }}
              rows={2}
              maxLength={2000}
              spellCheck={false}
              aria-label="Text to convert"
              placeholder="Type a date or time"
              className="w-full resize-none border-b-2 border-white/30 bg-transparent pb-3 font-script text-3xl italic leading-snug text-white placeholder:text-haze/50 focus:border-rim focus:outline-none md:text-4xl"
            />
            <div className="mt-5 flex items-center gap-5">
              <button
                type="submit"
                disabled={run.isPending || !input.trim()}
                className="h-12 cursor-pointer rounded-full bg-volt px-7 font-semibold text-white transition-colors hover:bg-[#5f36ff] focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-white disabled:cursor-default disabled:opacity-50"
              >
                {run.isPending ? "Converting" : "Convert"}
              </button>
              {!user && <span className="text-haze">{triesLeft === 1 ? "1 free try left" : `${triesLeft} free tries left`}</span>}
            </div>
          </form>

          <ul className="flex flex-wrap gap-2" aria-label="Examples">
            {DATETIME_SAMPLES.map((s) => (
              <li key={s.input}>
                <button
                  type="button"
                  onClick={() => {
                    setInput(s.input);
                    submit(s.input);
                  }}
                  className="min-h-10 cursor-pointer rounded-full border border-white/25 px-4 text-[0.9375rem] text-white transition-colors hover:border-rim hover:text-rim focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-white"
                >
                  {s.input}
                </button>
              </li>
            ))}
          </ul>
        </div>

        <div aria-live="polite" className="flex min-h-96 min-w-0 flex-col border-t border-white/10 p-6 md:p-8 lg:border-l lg:border-t-0">
          {gated ? (
            <div className="my-auto flex flex-col items-start gap-6">
              <p className="max-w-sm text-xl leading-relaxed">
                You've used your {FREE_RUNS} free tries. Sign in with your email to keep going.
              </p>
              <Link
                to="/signin?redirect=/%23playground"
                className="inline-flex h-12 items-center rounded-full bg-white px-7 font-semibold text-ink transition-colors hover:bg-rim"
              >
                Sign in
              </Link>
            </div>
          ) : run.isError ? (
            <p className="my-auto text-lg text-red-300">{(run.error as Error).message}</p>
          ) : response ? (
            <>
              <p className="font-mono text-xl text-white [overflow-wrap:anywhere] md:text-2xl">{headline(response)}</p>
              <pre tabIndex={0} aria-label="Full response" className="mt-6 max-h-96 flex-1 overflow-auto font-mono text-sm leading-relaxed text-haze">
                <Json value={response} />
              </pre>
            </>
          ) : (
            <p className="my-auto max-w-xs text-xl leading-relaxed text-haze">The JSON your code would get shows up here.</p>
          )}
          {USE_MOCK && (
            <p className="mt-6 text-sm text-haze">This is a preview with sample answers, so only the examples work for now.</p>
          )}
        </div>
      </div>
    </Section>
  );
};
