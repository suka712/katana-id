import type { ReactNode } from "react";

export type Lang = "go" | "sh" | "policy" | "ts" | "py" | "rs";

const KEYWORDS: Record<Lang, Set<string>> = {
  go: new Set(["if", "err", "nil", "return", "func", "var"]),
  sh: new Set(["curl", "katana-verifier"]),
  ts: new Set(["import", "from", "const", "new", "await", "async", "if", "return"]),
  py: new Set(["from", "import", "def", "if", "not", "raise", "return"]),
  rs: new Set(["let", "await", "fn", "return"]),
  policy: new Set(["allow", "deny", "if", "and", "or", "not", "in"]),
};

const TONE = {
  kw: "text-[#9CC3EE]",
  str: "text-[#B9E4CF]",
  num: "text-[#D7C4F5]",
  cm: "text-[#596273]",
  attr: "text-[#E8ECF2]",
} as const;

// strings | comments | numbers/durations | words
const TOKEN = /("(?:[^"\\]|\\.)*"|\/\/.*$|#.*$|\b\d+(?:\.\d+)?[smhd]?\b|[A-Za-z_][\w.-]*)/g;

/** A tiny line highlighter for the snippet languages on the page. */
export function highlightLine(line: string, lang: Lang): ReactNode[] {
  const out: ReactNode[] = [];
  let last = 0;
  for (const m of line.matchAll(TOKEN)) {
    const text = m[0];
    const at = m.index ?? 0;
    // In shell, '#' only starts a comment at a word boundary.
    if (text.startsWith("#") && lang === "sh" && at > 0 && line[at - 1] !== " ") continue;
    if (text.startsWith("//") && (lang === "sh" || lang === "py" || lang === "policy")) continue;
    if (at > last) out.push(line.slice(last, at));
    let tone: string | undefined;
    if (text.startsWith('"')) tone = TONE.str;
    else if (text.startsWith("#") || text.startsWith("//")) tone = TONE.cm;
    else if (/^\d/.test(text)) tone = TONE.num;
    else if (KEYWORDS[lang].has(text)) tone = TONE.kw;
    else if (lang === "policy" && /^(resource|user|agent|scopes|audience|task)\b/.test(text))
      tone = TONE.attr;
    out.push(
      tone ? (
        <span key={at} className={tone}>
          {text}
        </span>
      ) : (
        text
      ),
    );
    last = at + text.length;
  }
  if (last < line.length) out.push(line.slice(last));
  return out;
}
