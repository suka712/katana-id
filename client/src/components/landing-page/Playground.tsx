import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { ArrowRightIcon, CornerDownLeftIcon, Loader2Icon } from "lucide-react";
import { useAuth } from "@/hooks/useAuth";
import { cn } from "@/lib/utils";
import { PRESETS } from "@/lib/presets";
import { normalize, USE_MOCK } from "@/lib/normalize/client";
import { DATETIME_SAMPLES } from "@/lib/normalize/mock";
import type { NormalizeResponse } from "@/lib/normalize/types";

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
          ? "text-zinc-400"
          : p.startsWith('"')
            ? "text-emerald-300"
            : /^(true|false|null)$/.test(p)
              ? "text-sky-300"
              : "text-amber-300";
        return (
          <span key={i} className={cls}>
            {p}
          </span>
        );
      })}
    </>
  );
};

export const Playground = () => {
  const [presetId, setPresetId] = useState("datetime");
  const [input, setInput] = useState(DATETIME_SAMPLES[0].input);
  const [runs, setRuns] = useState(readRuns);
  const [gated, setGated] = useState(false);
  const { user } = useAuth();
  const triesLeft = Math.max(0, FREE_RUNS - runs);

  const run = useMutation({
    mutationFn: (text: string) =>
      normalize(presetId, {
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

  const response: NormalizeResponse | undefined = run.data;

  return (
    <div id="playground" className="w-full max-w-4xl scroll-mt-24">
      <div className="relative rounded-3xl bg-zinc-900/40 backdrop-blur-xl overflow-hidden text-left">
        <div className="absolute top-0 inset-x-0 h-px bg-linear-to-r from-transparent via-zinc-400/50 to-transparent pointer-events-none" />

        {/* Preset tabs */}
        <div className="flex gap-1.5 overflow-x-auto px-4 pt-4 pb-2">
          {PRESETS.map((p) => (
            <button
              key={p.id}
              type="button"
              disabled={!p.live}
              onClick={() => setPresetId(p.id)}
              className={cn(
                "flex items-center gap-1.5 shrink-0 rounded-full px-3 py-1.5 text-xs font-medium transition-colors",
                p.id === presetId
                  ? "bg-zinc-100 text-zinc-950"
                  : p.live
                    ? "text-zinc-300 hover:bg-zinc-800/70 cursor-pointer"
                    : "text-zinc-600 cursor-not-allowed",
              )}
            >
              <p.Icon className="w-3.5 h-3.5" />
              {p.name}
              {!p.live && <span className="text-[10px] font-mono uppercase tracking-wider">soon</span>}
            </button>
          ))}
        </div>

        <div className="grid md:grid-cols-2">
          {/* Input */}
          <div className="p-4 md:border-r border-zinc-800/80 flex flex-col gap-3">
            <form
              onSubmit={(e) => {
                e.preventDefault();
                submit();
              }}
              className="flex flex-col gap-3"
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
                rows={3}
                maxLength={2000}
                spellCheck={false}
                aria-label="Text to normalize"
                className="w-full resize-none rounded-2xl bg-zinc-950/60 border border-zinc-800 px-4 py-3 text-sm text-zinc-100 placeholder:text-zinc-600 focus:outline-none focus:border-zinc-600"
                placeholder="Type a date or time"
              />
              <div className="flex items-center justify-between gap-3">
                <span className="text-[11px] font-mono text-zinc-500">
                  Reference: now, {TIMEZONE}
                  {!user && (
                    <>
                      <br />
                      {triesLeft === 1 ? "1 free try left" : `${triesLeft} free tries left`}
                    </>
                  )}
                </span>
                <button
                  type="submit"
                  disabled={run.isPending || !input.trim()}
                  className="flex items-center gap-1.5 rounded-full bg-white text-zinc-950 px-4 py-1.5 text-xs font-medium hover:bg-zinc-200 disabled:opacity-50 cursor-pointer"
                >
                  {run.isPending ? <Loader2Icon className="w-3.5 h-3.5 animate-spin" /> : <CornerDownLeftIcon className="w-3.5 h-3.5" />}
                  Normalize
                </button>
              </div>
            </form>

            <div>
              <p className="text-[11px] font-mono uppercase tracking-wider text-zinc-500 mb-2">Try</p>
              <div className="flex flex-wrap gap-1.5">
                {DATETIME_SAMPLES.map((s) => (
                  <button
                    key={s.input}
                    type="button"
                    onClick={() => {
                      setInput(s.input);
                      submit(s.input);
                    }}
                    className="rounded-full border border-zinc-800 bg-zinc-950/40 px-3 py-1 text-xs text-zinc-300 hover:border-zinc-600 hover:text-white transition-colors cursor-pointer"
                  >
                    {s.input}
                  </button>
                ))}
              </div>
            </div>
          </div>

          {/* Output */}
          <div className="p-4 flex flex-col gap-2 min-h-[280px]">
            <div className="flex items-center justify-between">
              <span className="text-[11px] font-mono uppercase tracking-wider text-zinc-500">
                POST /v1/normalize/{presetId}
              </span>
              {USE_MOCK && (
                <span className="text-[10px] font-mono uppercase tracking-wider text-amber-300/80">Sample responses</span>
              )}
            </div>
            {gated ? (
              <div className="flex-1 flex flex-col items-center justify-center gap-4 rounded-2xl bg-zinc-950/60 border border-zinc-800 p-6 text-center">
                <p className="text-sm text-zinc-300 max-w-xs leading-relaxed">
                  That's your {FREE_RUNS} free tries. Sign in with your email to keep using the playground.
                </p>
                <Link
                  to="/signin?redirect=/%23playground"
                  className="flex items-center gap-1.5 rounded-full bg-white text-zinc-950 px-4 py-1.5 text-xs font-medium hover:bg-zinc-200"
                >
                  Sign in
                  <ArrowRightIcon className="w-3.5 h-3.5" />
                </Link>
              </div>
            ) : (
            <pre className="flex-1 overflow-auto rounded-2xl bg-zinc-950/60 border border-zinc-800 p-4 text-[12px] leading-relaxed font-mono text-zinc-300">
              {run.isError ? (
                <span className="text-red-300">{(run.error as Error).message}</span>
              ) : response ? (
                <Json value={response} />
              ) : (
                <span className="text-zinc-600">Press Normalize or pick an example.</span>
              )}
            </pre>
            )}
          </div>
        </div>
      </div>
    </div>
  );
};
