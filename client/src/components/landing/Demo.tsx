import type { RefObject } from "react";
import { Link } from "react-router-dom";
import { usePlayground, FREE_RUNS } from "@/hooks/usePlayground";
import { USE_MOCK } from "@/lib/normalize/client";
import { cn } from "@/lib/utils";
import { DarkButton, Square, Tag } from "./bits";
import { describe, readout } from "./format";

const pct = (n: number) => `${Math.round(n * 100)}%`;

export const Demo = ({ inputRef }: { inputRef: RefObject<HTMLInputElement | null> }) => {
  const p = usePlayground();
  const res = p.response;
  const result = res?.status !== "unparsed" ? res?.result : null;

  const notes = (
    <div className="space-y-4 text-[0.9rem] leading-relaxed text-soft">
      {USE_MOCK && <p>Sample mode: the API isn't connected yet, so only these examples return answers.</p>}
      {p.triesLeft !== null && (
        <p>
          {p.triesLeft} of {FREE_RUNS} free tries left.{" "}
          <Link to="/signin" className="text-ink underline underline-offset-4 hover:text-signal">
            Sign in
          </Link>{" "}
          for 500 a day.
        </p>
      )}
    </div>
  );

  return (
    <section id="demo" className="scroll-mt-[72px] border-b border-rule lg:scroll-mt-[88px]">
      <div className="lg:grid lg:min-h-[max(720px,calc(100svh-88px))] lg:grid-cols-[30%_1fr_24%]">
        {/* Examples */}
        <div className="flex flex-col border-rule lg:border-r">
          <p className="tag border-b border-rule px-5 py-4 text-soft sm:px-8">Examples</p>
          <ul>
            {p.examples.map((ex) => {
              const on = ex === p.input && !!res;
              return (
                <li key={ex}>
                  <button
                    onClick={() => p.submit(ex)}
                    aria-pressed={on}
                    className={cn(
                      "flex h-14 w-full items-center border-b border-l-[3px] border-b-rule px-5 text-left text-[0.95rem] transition-colors sm:px-8 lg:h-[64px]",
                      on ? "border-l-signal bg-ink text-paper" : "border-l-transparent text-ink hover:bg-panel",
                    )}
                  >
                    [ {ex} ]
                  </button>
                </li>
              );
            })}
          </ul>
          <div className="hidden flex-1 flex-col justify-end px-8 pb-10 pt-10 lg:flex">{notes}</div>
        </div>

        {/* Input and raw response */}
        <div className="flex flex-col">
          <form
            onSubmit={(e) => {
              e.preventDefault();
              p.submit();
            }}
            className="flex flex-col gap-3 border-b border-rule p-5 sm:flex-row sm:items-center sm:p-8"
          >
            <label htmlFor="demo-input" className="sr-only">
              A date or time, in Vietnamese or English
            </label>
            <input
              id="demo-input"
              ref={inputRef}
              value={p.input}
              onChange={(e) => p.setInput(e.target.value)}
              placeholder="thứ 6 tuần sau lúc 9h sáng"
              autoComplete="off"
              spellCheck={false}
              className="h-14 min-w-0 flex-1 border border-rule bg-panel px-4 text-lg text-ink outline-none placeholder:text-soft/70 focus:border-ink"
            />
            <DarkButton type="submit" disabled={p.isPending || !p.input.trim()} className="h-14">
              {p.isPending ? "Reading" : "Read it"}
            </DarkButton>
          </form>

          <div className="relative flex-1 bg-panel/60" aria-live="polite">
            {p.gated ? (
              <div className="flex h-full min-h-72 flex-col items-start justify-center gap-5 bg-paper/85 p-8">
                <p className="max-w-md text-lg text-ink">
                  That was your {FREE_RUNS} free tries. Sign in with your email to get 500 a day. There's no password.
                </p>
                <Link
                  to="/signin"
                  className="tag inline-flex h-12 items-center border-l-[3px] border-signal bg-ink px-7 text-[0.8rem] text-paper"
                >
                  Sign in
                </Link>
              </div>
            ) : p.error ? (
              <p className="m-8 max-w-md bg-paper p-5 text-ink">
                The request didn't go through: {p.error.message}. Check your connection and run it again.
              </p>
            ) : res ? (
              <pre className="h-full max-h-[380px] overflow-auto lg:max-h-[620px] p-5 font-mono text-[0.78rem] leading-relaxed text-ink sm:p-8">
                {JSON.stringify(res, null, 2)}
              </pre>
            ) : (
              <p className="m-5 inline-block bg-paper px-4 py-3 text-soft sm:m-8">
                Pick an example, or type a date your own way and press “Read it”. The JSON shows up here.
              </p>
            )}
          </div>
        </div>

        {/* Reading */}
        <div className="flex flex-col border-t border-rule lg:border-l lg:border-t-0">
          <div className="border-b border-rule p-5 sm:p-8">
            <p className="wide text-[3.4rem] text-ink">{res ? pct(res.confidence) : "–"}</p>
            <Tag name="Confidence" className="mt-2" />
            <div className="relative mt-8 flex items-center gap-3">
              <span className="tag text-soft">0</span>
              <span className="relative h-px flex-1 bg-rule">
                {res && (
                  <span
                    className="absolute top-1/2 size-2.5 -translate-x-1/2 -translate-y-1/2 bg-signal transition-[left] duration-500 motion-reduce:transition-none"
                    style={{ left: pct(res.confidence) }}
                  />
                )}
              </span>
              <span className="tag text-soft">1</span>
            </div>
          </div>

          <div className="flex flex-1 flex-col bg-panel p-5 sm:p-8">
            <Square />
            <div className="mt-auto pt-10">
              {result ? (
                <>
                  <p className="wide text-[clamp(2rem,2.6vw,2.6rem)] text-ink">
                    {readout(result).map((l) => (
                      <span key={l} className="block">
                        {l}
                      </span>
                    ))}
                  </p>
                  <Tag
                    name={result.type}
                    value={result.granularity ? `to the ${result.granularity}` : undefined}
                    className="mt-4"
                  />
                  {res?.alternatives?.map((a) => (
                    <p key={JSON.stringify(a.result)} className="mt-6 border-t border-rule pt-4 text-[0.92rem] text-ink">
                      Other reading: {describe(a.result)} ({pct(a.confidence)})
                    </p>
                  ))}
                </>
              ) : (
                <p className="wide text-[clamp(1.6rem,2.2vw,2.2rem)] text-soft">{res ? "No date found" : "Waiting"}</p>
              )}
              {res?.warnings?.map((w) => (
                <p key={w} className="mt-4 text-[0.92rem] leading-relaxed text-soft">
                  {w}
                </p>
              ))}
            </div>
          </div>
        </div>
      </div>
      <div className="border-t border-rule px-5 py-8 sm:px-8 lg:hidden">{notes}</div>
    </section>
  );
};
