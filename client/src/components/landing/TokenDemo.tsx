import { useEffect, useState, type RefObject } from "react";
import { cn } from "@/lib/utils";
import { DarkButton, Square, Tag } from "./bits";

// Example tasks. The tokens below are built in the browser to show what a
// token says and how a tool's check answers; they are not signed.
const tasks = [
  { agent: "scheduler-7", doing: "books a meeting", aud: "calendar", other: "email", scope: "events:create", task: "book-standup" },
  { agent: "mailer-2", doing: "drafts a reply", aud: "email", other: "calendar", scope: "drafts:write", task: "reply-to-anh" },
  { agent: "researcher-1", doing: "reads a repository", aud: "github", other: "email", scope: "repo:read", task: "summarize-katana" },
];

const LIFE = 300; // seconds
const USER = "3f6e2a1c-8b0d-4c57-9e21-6a4f0d2b7c93";

type Outcome = { tool: string; code: "accepted" | "wrong_audience" | "revoked" | "expired" };

const b64url = (s: string) =>
  btoa(String.fromCharCode(...new TextEncoder().encode(s)))
    .replace(/\+/g, "-")
    .replace(/\//g, "_")
    .replace(/=+$/, "");

const nowSec = () => Math.floor(Date.now() / 1000);

const newId = () => crypto.randomUUID().replace(/-/g, "").slice(0, 26).toUpperCase();

const verdicts: Record<Outcome["code"], { title: string; detail: (tool: string, agent: string) => string }> = {
  accepted: { title: "Accepted", detail: (tool, agent) => `${tool} lets ${agent} go ahead, for this user and this scope only.` },
  wrong_audience: { title: "Wrong tool", detail: (tool) => `The token was issued for another tool, so ${tool} refuses it.` },
  revoked: { title: "Revoked", detail: () => "The user revoked it, so every check fails from now on." },
  expired: { title: "Expired", detail: () => "Five minutes are up. The agent asks for a new token if the task goes on." },
};

export const TokenDemo = ({ focusRef }: { focusRef: RefObject<HTMLButtonElement | null> }) => {
  const [pick, setPick] = useState(0);
  const [iat, setIat] = useState(() => nowSec());
  const [jti, setJti] = useState(newId);
  const [now, setNow] = useState(() => nowSec());
  const [revoked, setRevoked] = useState(false);
  const [outcome, setOutcome] = useState<Outcome | null>(null);

  const t = tasks[pick];
  const left = Math.max(0, iat + LIFE - now);

  useEffect(() => {
    if (left === 0) return;
    const id = window.setInterval(() => setNow(nowSec()), 1000);
    return () => window.clearInterval(id);
  }, [left]);

  const issue = (i: number) => {
    const at = nowSec();
    setPick(i);
    setIat(at);
    setNow(at);
    setJti(newId());
    setRevoked(false);
    setOutcome(null);
  };

  const check = (tool: string) => {
    const code = revoked ? "revoked" : left === 0 ? "expired" : tool !== t.aud ? "wrong_audience" : "accepted";
    setOutcome({ tool, code });
  };

  const claims = {
    iss: "https://api.katanaid.com",
    sub: USER,
    aud: t.aud,
    client_id: t.agent,
    scope: t.scope,
    task_id: t.task,
    act: { sub: t.agent },
    iat,
    exp: iat + LIFE,
    jti,
  };
  const header = { alg: "EdDSA", kid: "Mwo8G0sCufTq…", typ: "at+jwt" };
  const token = `${b64url(JSON.stringify(header))}.${b64url(JSON.stringify(claims))}.<signature>`;
  const v = outcome && verdicts[outcome.code];

  const notes = (
    <p className="text-[0.9rem] leading-relaxed text-soft">
      These tokens are made in your browser to show how it works, and aren't signed. Real ones come from the token
      endpoint below.
    </p>
  );

  return (
    <section id="demo" className="scroll-mt-[72px] border-b border-rule lg:scroll-mt-[88px]">
      <div className="lg:grid lg:min-h-[max(720px,calc(100svh-88px))] lg:grid-cols-[30%_1fr_24%]">
        {/* Tasks */}
        <div className="flex flex-col border-rule lg:border-r">
          <p className="tag border-b border-rule px-5 py-4 text-soft sm:px-8">An agent asks for a token</p>
          <ul>
            {tasks.map((task, i) => (
              <li key={task.agent}>
                <button
                  ref={i === 0 ? focusRef : undefined}
                  onClick={() => issue(i)}
                  aria-pressed={i === pick}
                  className={cn(
                    "flex min-h-14 w-full flex-col justify-center border-b border-l-[3px] border-b-rule px-5 py-3 text-left text-[0.95rem] transition-colors sm:px-8 lg:min-h-[76px]",
                    i === pick ? "border-l-signal bg-ink text-paper" : "border-l-transparent text-ink hover:bg-panel",
                  )}
                >
                  <span>
                    {task.agent} {task.doing}
                  </span>
                  <span className={cn("tag mt-1", i === pick ? "text-paper/60" : "text-soft")}>
                    {task.aud} {"// "} {task.scope}
                  </span>
                </button>
              </li>
            ))}
          </ul>
          <div className="hidden flex-1 flex-col justify-end px-8 pb-10 pt-10 lg:flex">{notes}</div>
        </div>

        {/* The token */}
        <div className="flex min-w-0 flex-col">
          <div className="border-b border-rule p-5 sm:p-8">
            <Tag name="The token" value="what the agent sends" />
            <p className="mt-3 break-all font-mono text-[0.72rem] leading-relaxed text-soft">{token}</p>
          </div>
          <div className="relative flex-1 bg-panel/60">
            <pre className="h-full overflow-auto p-5 font-mono text-[0.78rem] leading-relaxed text-ink sm:p-8" aria-label="What the token says">
              {JSON.stringify(claims, null, 2)}
            </pre>
          </div>
        </div>

        {/* The check */}
        <div className="flex flex-col border-t border-rule lg:border-l lg:border-t-0">
          <div className="border-b border-rule p-5 sm:p-8">
            <p className="wide text-[3.4rem] text-ink" aria-live="off">
              {Math.floor(left / 60)}:{String(left % 60).padStart(2, "0")}
            </p>
            <Tag name="Until it expires" className="mt-2" />
            <div className="relative mt-8 flex items-center gap-3">
              <span className="tag text-soft">0</span>
              <span className="relative h-px flex-1 bg-rule">
                <span
                  className="absolute top-1/2 size-2.5 -translate-x-1/2 -translate-y-1/2 bg-signal"
                  style={{ left: `${(left / LIFE) * 100}%` }}
                />
              </span>
              <span className="tag text-soft">5:00</span>
            </div>
          </div>

          <div className="flex flex-1 flex-col bg-panel p-5 sm:p-8">
            <Square />
            <div className="mt-6 flex flex-col gap-2">
              <DarkButton onClick={() => check(t.aud)} className="h-11 justify-start px-5">
                Check at {t.aud}
              </DarkButton>
              <DarkButton onClick={() => check(t.other)} className="h-11 justify-start px-5">
                Check at {t.other}
              </DarkButton>
              <button
                onClick={() => {
                  setRevoked(true);
                  setOutcome(null);
                }}
                disabled={revoked}
                className="tag h-11 border border-ink px-5 text-left text-[0.8rem] text-ink hover:bg-paper disabled:opacity-50"
              >
                {revoked ? "Revoked" : "Revoke it"}
              </button>
            </div>
            <div className="mt-auto pt-10" aria-live="polite">
              {v && outcome ? (
                <>
                  <p className={cn("wide text-[clamp(2rem,2.6vw,2.6rem)]", outcome.code === "accepted" ? "text-ink" : "text-signal")}>
                    {v.title}
                  </p>
                  <Tag name={`At ${outcome.tool}`} value={outcome.code === "accepted" ? "200" : `401 ${outcome.code}`} className="mt-3" />
                  <p className="mt-4 text-[0.92rem] leading-relaxed text-soft">{v.detail(outcome.tool, t.agent)}</p>
                  {(revoked || left === 0) && (
                    <button onClick={() => issue(pick)} className="mt-4 text-[0.92rem] text-ink underline underline-offset-4 hover:text-signal">
                      Get a new token
                    </button>
                  )}
                </>
              ) : (
                <p className="wide text-[clamp(1.6rem,2.2vw,2.2rem)] text-soft">Check it</p>
              )}
            </div>
          </div>
        </div>
      </div>
      <div className="border-t border-rule px-5 py-8 sm:px-8 lg:hidden">{notes}</div>
    </section>
  );
};
