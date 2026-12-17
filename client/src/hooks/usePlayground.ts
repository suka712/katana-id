import { useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { useAuth } from "@/hooks/useAuth";
import { normalize } from "@/lib/normalize/client";
import { DATETIME_SAMPLES } from "@/lib/normalize/mock";
import type { DatetimeResult } from "@/lib/normalize/types";

// Tries before visitors are asked to sign in. This only shapes the UI; the server has the real limit.
export const FREE_RUNS = 3;
const RUNS_KEY = "katana.playground.runs";
const TIMEZONE = "Asia/Ho_Chi_Minh";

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

/** Everything the demo does, with no opinion on how it looks. */
export const usePlayground = () => {
  const { user } = useAuth();
  const [input, setInput] = useState(DATETIME_SAMPLES[0].input);
  const [runs, setRuns] = useState(readRuns);
  const [gated, setGated] = useState(false);

  const run = useMutation({
    mutationFn: (text: string) =>
      normalize<DatetimeResult>("datetime", {
        input: text,
        context: { reference_time: new Date().toISOString(), timezone: TIMEZONE, locales: ["vi", "en"] },
      }),
  });

  const submit = (text = input) => {
    if (!text.trim()) return;
    setInput(text);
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

  return {
    examples: DATETIME_SAMPLES.map((s) => s.input),
    input,
    setInput,
    submit,
    response: run.data,
    error: run.error,
    isPending: run.isPending,
    /** True once the free tries are used up: show the sign-in prompt. */
    gated,
    /** Null when signed in. */
    triesLeft: user ? null : Math.max(0, FREE_RUNS - runs),
  };
};
