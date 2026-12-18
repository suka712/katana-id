import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { cn } from "@/lib/utils";

// "Two calls": how an agent gets a token and how a tool checks it, as a live flow between the
// three parties and the real requests and answers. The examples follow server/api/AGENTS.md and
// the verifier's error codes; values such as the user id and jti are made up.

type Step = 0 | 1;
type Mode = "http" | "go";
type Outcome = "valid" | "expired" | "wrong_audience" | "revoked";

// ---------------------------------------------------------------------------------------------
// Code, highlighted by a few rules per language

type Lang = "sh" | "json" | "go" | "http";
const RULES: Record<Lang, RegExp> = {
  sh: /(?<c>#.*$)|(?<s>"[^"]*")|(?<k>^curl\b)|(?<u>https?:\/\/[^\s"\\]+)|(?<f>(?<=\s)-[A-Za-z]\b)|(?<v>\$[A-Z_]+)|(?<p>[\w.-]+(?==))/gm,
  json: /(?<p>"[^"]*"(?=\s*:))|(?<s>"[^"]*")|(?<n>-?\d+(?:\.\d+)?)|(?<k>\b(?:true|false|null)\b)/g,
  go: /(?<c>\/\/.*$)|(?<s>"[^"]*")|(?<k>\b(?:import|func|return|if|nil|err|ctx|token)\b(?!\.))|(?<p>\bagenttoken\b)|(?<f>(?<=\.)\w+(?=\(|\{))/gm,
  http: /(?<k>^HTTP\/1\.1 \d+ [A-Za-z ]+$)|(?<p>^[A-Za-z-]+(?=:))|(?<s>"[^"]*")/gm,
};
const TONE: Record<string, string> = {
  c: "text-soft",
  s: "text-[#9fe3c4]",
  k: "text-signal",
  u: "text-ink",
  f: "text-[#cdbdff]",
  v: "text-[#ffc38a]",
  p: "text-[#cdbdff]",
  n: "text-signal",
};

const highlight = (code: string, lang: Lang, refused = false): ReactNode[] => {
  const out: ReactNode[] = [];
  let at = 0, n = 0;
  for (const m of code.matchAll(RULES[lang])) {
    const kind = Object.entries(m.groups ?? {}).find(([, v]) => v !== undefined)?.[0];
    if (!kind || m.index === undefined) continue;
    if (m.index > at) out.push(code.slice(at, m.index));
    const bad = refused && (kind === "s" || (kind === "k" && lang === "http"));
    out.push(
      <span key={n++} className={bad ? "text-[#ff806c]" : TONE[kind]}>
        {m[0]}
      </span>,
    );
    at = m.index + m[0].length;
  }
  if (at < code.length) out.push(code.slice(at));
  return out;
};

const Code = ({ code, lang, label, refused }: { code: string; lang: Lang; label: string; refused?: boolean }) => (
  <pre
    aria-label={label}
    tabIndex={0}
    className="overflow-x-auto whitespace-pre font-mono text-[0.78rem] leading-[1.7] text-ink/90 lg:whitespace-pre-wrap lg:[overflow-wrap:anywhere] focus-visible:outline focus-visible:outline-1 focus-visible:outline-signal"
  >
    {highlight(code, lang, refused)}
  </pre>
);

// ---------------------------------------------------------------------------------------------
// The examples

const USER = "3f6e2a1c-8b0d-4c57-9e21-6a4f0d2b7c93";
const JTI = "8QZK3T1M6V0R4XN2C7HDP5WJ9A";

const tokenRequest = `curl -X POST https://api.katanaid.com/v1/token \\
  -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \\
  -d subject_token=$GRANT \\
  -d subject_token_type=urn:katana:token-type:grant \\
  -d actor_token=scheduler-7 \\
  -d actor_token_type=urn:katana:token-type:agent-id \\
  -d audience=calendar \\
  -d scope=events:create \\
  -d task_id=book-standup`;

const tokenResponse = `{
  "access_token": "eyJhbGciOiJFZERTQSIsImtpZCI6Ik13bzhHMHNDdWZUcSIsInR5cCI6ImF0K2p3dCJ9...",
  "issued_token_type": "urn:ietf:params:oauth:token-type:access_token",
  "token_type": "Bearer",
  "expires_in": 300,
  "scope": "events:create",
  "task_id": "book-standup"
}`;

const httpRequest = `curl -X POST https://api.katanaid.com/v1/verify \\
  -H "Authorization: Bearer $TOKEN" \\
  -H "Katana-Audience: calendar"`;

const goRequest = `import "gitlab.com/nauri/katana-id/server/agenttoken"

// Once, at start-up: the keys are fetched, then cached
keys, err := agenttoken.NewRemoteKeys(ctx, "https://api.katanaid.com/.well-known/jwks.json")
v := agenttoken.NewVerifier(agenttoken.Config{Issuer: "https://api.katanaid.com", Keys: keys})

// On every call, in process: no network
claims, err := v.Verify(token, "calendar")
if err != nil {
	return err
}`;

const refusal: Record<Exclude<Outcome, "valid">, string> = {
  expired: "the token has expired",
  wrong_audience: "the token was issued for another tool",
  revoked: "the token has been revoked",
};

const httpAnswer = (o: Outcome) =>
  o === "valid"
    ? {
        head: `HTTP/1.1 200 OK\nKatana-User: ${USER}\nKatana-Agent: scheduler-7\nKatana-Scope: events:create\nKatana-Task: book-standup`,
        body: `{
  "active": true,
  "sub": "${USER}",
  "act": { "sub": "scheduler-7" },
  "aud": "calendar",
  "scope": "events:create",
  "task_id": "book-standup",
  "jti": "${JTI}",
  "iat": 1797610037,
  "exp": 1797610337
}`,
      }
    : {
        head: `HTTP/1.1 401 Unauthorized\nWWW-Authenticate: Bearer error="invalid_token", error_description="${refusal[o]}"`,
        body: `{ "active": false, "error": "${o}" }`,
      };

const goAnswer = (o: Outcome) =>
  o === "valid"
    ? `// err == nil
claims.Subject        "${USER}"
claims.Actor.Subject  "scheduler-7"
claims.Audience       "calendar"
claims.Scope          "events:create"
claims.TaskID         "book-standup"`
    : `// err.Error()
"agenttoken: ${refusal[o]}"

// var e *agenttoken.Error; errors.As(err, &e)
e.Code == "${o}"`;

const outcomes: { id: Outcome; label: string }[] = [
  { id: "valid", label: "A good token" },
  { id: "expired", label: "Expired" },
  { id: "wrong_audience", label: "For another tool" },
  { id: "revoked", label: "Revoked" },
];

const steps = [
  {
    title: "The agent gets a token",
    route: "POST /v1/token",
    text: "It trades the grant its user gave it for a token for one tool, one scope and one task. The token lasts five minutes.",
  },
  {
    title: "The tool checks it",
    route: "In Go, or POST /v1/verify",
    text: "Before it does anything, the tool checks the token: inside its own process in Go, or by asking Katana over HTTP from any language.",
  },
];

// ---------------------------------------------------------------------------------------------
// The flow: Katana, the agent and the tool, with each call running between them

type Pt = [number, number];
type Leg = { from: "agent" | "katana" | "tool"; to: "agent" | "katana" | "tool"; t: number; dur: number; bad?: boolean };
const VIOLET = "167,134,255", CORAL = "255,128,108";

const plan = (step: Step, mode: Mode, outcome: Outcome): { legs: Leg[]; loop: number; checkAt: number } => {
  const bad = outcome !== "valid";
  if (step === 0)
    return {
      legs: [
        { from: "agent", to: "katana", t: 0, dur: 420 },
        { from: "katana", to: "agent", t: 620, dur: 420 },
      ],
      loop: 1500,
      checkAt: 520,
    };
  if (mode === "go") return { legs: [{ from: "agent", to: "tool", t: 0, dur: 420, bad }], loop: 1300, checkAt: 420 };
  return {
    legs: [
      { from: "agent", to: "tool", t: 0, dur: 380 },
      { from: "tool", to: "katana", t: 430, dur: 420 },
      { from: "katana", to: "tool", t: 950, dur: 420, bad },
    ],
    loop: 1900,
    checkAt: 860,
  };
};

const Node = ({
  name,
  value,
  ref,
  className,
}: {
  name: string;
  value: string;
  ref: React.Ref<HTMLDivElement>;
  className?: string;
}) => (
  <div ref={ref} className={cn("relative z-10 min-w-0 border border-rule bg-paper px-3 py-3 sm:px-5 sm:py-4", className)}>
    <p className="wide truncate text-[clamp(0.85rem,1.6vw,1.45rem)] text-ink">{name}</p>
    <p className="tag mt-1 hidden truncate text-[0.68rem] text-soft sm:block">{value}</p>
  </div>
);

const Flow = ({ step, mode, outcome, paused }: { step: Step; mode: Mode; outcome: Outcome; paused: boolean }) => {
  const box = useRef<HTMLDivElement>(null);
  const canvas = useRef<HTMLCanvasElement>(null);
  const agent = useRef<HTMLDivElement>(null);
  const katana = useRef<HTMLDivElement>(null);
  const tool = useRef<HTMLDivElement>(null);
  const state = useRef({ step, mode, outcome, paused, restart: 0 });
  useEffect(() => {
    const s = state.current;
    if (s.step !== step || s.mode !== mode || s.outcome !== outcome) s.restart++;
    Object.assign(s, { step, mode, outcome, paused });
  });

  useLayoutEffect(() => {
    const el = canvas.current!, wrap = box.current!;
    const ctx = el.getContext("2d")!;
    const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    let dpr = 1, raf = 0, last = performance.now(), clock = 0, seen = -1, visible = true;
    const g = { agent: [0, 0] as Pt, katana: [0, 0] as Pt, tool: [0, 0] as Pt, ka: [0, 0, 0, 0], at: [0, 0, 0, 0], arc: [0, 0, 0, 0, 0, 0] };
    const nodes = { agent: agent.current!, katana: katana.current!, tool: tool.current! };

    const measure = () => {
      dpr = Math.min(window.devicePixelRatio || 1, 2);
      const r = wrap.getBoundingClientRect();
      el.width = Math.round(r.width * dpr);
      el.height = Math.round(r.height * dpr);
      const rel = (n: HTMLElement) => {
        const b = n.getBoundingClientRect();
        return { l: b.left - r.left, r: b.right - r.left, t: b.top - r.top, b: b.bottom - r.top, cx: (b.left + b.right) / 2 - r.left, cy: (b.top + b.bottom) / 2 - r.top };
      };
      const k = rel(nodes.katana), a = rel(nodes.agent), t = rel(nodes.tool);
      g.ka = [k.r, k.cy, a.l, a.cy];
      g.at = [a.r, a.cy, t.l, t.cy];
      const top = Math.min(k.t, t.t) - Math.max(56, (t.cx - k.cx) * 0.16);
      g.arc = [t.cx, t.t, (k.cx + t.cx) / 2, top, k.cx, k.t];
    };

    // A point on a leg's path at u in 0..1
    const pathOf = (from: string, to: string) => {
      const key = from + to;
      if (key === "katanaagent" || key === "agentkatana") {
        const [x0, y0, x1, y1] = g.ka;
        return key === "agentkatana" ? (u: number): Pt => [x1 + (x0 - x1) * u, y1 + (y0 - y1) * u] : (u: number): Pt => [x0 + (x1 - x0) * u, y0 + (y1 - y0) * u];
      }
      if (key === "agenttool") {
        const [x0, y0, x1, y1] = g.at;
        return (u: number): Pt => [x0 + (x1 - x0) * u, y0 + (y1 - y0) * u];
      }
      const [x0, y0, cx, cy, x1, y1] = g.arc;
      const q = (u: number): Pt => [
        (1 - u) * (1 - u) * x0 + 2 * (1 - u) * u * cx + u * u * x1,
        (1 - u) * (1 - u) * y0 + 2 * (1 - u) * u * cy + u * u * y1,
      ];
      return key === "toolkatana" ? q : (u: number) => q(1 - u);
    };

    const rails = (http: boolean) => {
      ctx.lineWidth = 1;
      ctx.strokeStyle = `rgba(${VIOLET},0.28)`;
      ctx.setLineDash([]);
      for (const [x0, y0, x1, y1] of [g.ka, g.at]) {
        ctx.beginPath();
        ctx.moveTo(x0, y0);
        ctx.lineTo(x1, y1);
        ctx.stroke();
      }
      const [x0, y0, cx, cy, x1, y1] = g.arc;
      ctx.setLineDash([3, 5]);
      ctx.strokeStyle = `rgba(${VIOLET},${http ? 0.32 : 0.1})`;
      ctx.beginPath();
      ctx.moveTo(x0, y0);
      ctx.quadraticCurveTo(cx, cy, x1, y1);
      ctx.stroke();
      ctx.setLineDash([]);
    };

    const streak = (path: (u: number) => Pt, u: number, rgb: string) => {
      const len = 0.28, pieces = 10;
      for (let i = 0; i < pieces; i++) {
        const a = Math.max(0, u - (len * (i + 1)) / pieces), b = Math.max(0, u - (len * i) / pieces);
        if (b <= 0) break;
        const p0 = path(a), p1 = path(b), alpha = 1 - i / pieces;
        ctx.strokeStyle = i === 0 ? `rgba(255,255,255,${alpha})` : `rgba(${rgb},${alpha})`;
        ctx.lineWidth = 2.4;
        ctx.beginPath();
        ctx.moveTo(p0[0], p0[1]);
        ctx.lineTo(p1[0], p1[1]);
        ctx.stroke();
        ctx.strokeStyle = `rgba(${rgb},${0.12 * alpha})`;
        ctx.lineWidth = 9;
        ctx.stroke();
      }
    };

    const flash = (n: HTMLElement, rgb: string) =>
      n.animate(
        [
          { borderColor: `rgb(${rgb})`, backgroundColor: `rgba(${rgb},0.1)` },
          { borderColor: "rgb(42,38,51)", backgroundColor: "rgb(14,12,18)" },
        ],
        { duration: 700, easing: "cubic-bezier(.2,.7,.1,1)" },
      );

    const frame = (now: number) => {
      const dt = Math.min(50, now - last);
      last = now;
      const s = state.current;
      if (visible && !document.hidden && !s.paused) {
        if (seen !== s.restart) {
          seen = s.restart;
          clock = 0;
        }
        const p = plan(s.step, s.mode, s.outcome);
        const before = clock % p.loop;
        clock += dt;
        const t = clock % p.loop;
        const crossed = (at: number) => (before <= t ? before < at && t >= at : before < at || t >= at);
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
        ctx.clearRect(0, 0, el.width, el.height);
        rails(s.step === 1 && s.mode === "http");
        ctx.globalCompositeOperation = "lighter";
        ctx.lineCap = "round";
        for (const leg of p.legs) {
          const u = (t - leg.t) / leg.dur;
          if (u > 0 && u < 1.28) streak(pathOf(leg.from, leg.to), Math.min(u, 1), leg.bad ? CORAL : VIOLET);
          if (crossed(leg.t + leg.dur)) flash(nodes[leg.to], leg.bad ? CORAL : VIOLET);
        }
        if (s.step === 1 && crossed(p.checkAt)) flash(nodes.tool, s.outcome === "valid" ? VIOLET : CORAL);
        ctx.globalCompositeOperation = "source-over";
      }
      raf = requestAnimationFrame(frame);
    };

    measure();
    const ro = new ResizeObserver(() => {
      measure();
      if (still) {
        ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
        rails(true);
      }
    });
    ro.observe(wrap);
    const io = new IntersectionObserver(([e]) => (visible = e.isIntersecting));
    io.observe(wrap);
    if (still) {
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      rails(true);
    } else raf = requestAnimationFrame(frame);
    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
      io.disconnect();
    };
  }, []);

  const http = step === 1 && mode === "http";
  return (
    <div ref={box} className="relative flex flex-col justify-center px-5 pb-10 pt-20 sm:px-8 lg:px-12 lg:pb-12 lg:pt-28">
      <canvas ref={canvas} aria-hidden className="pointer-events-none absolute inset-0 size-full" />
      <div className="relative grid grid-cols-3 items-center gap-[clamp(1.25rem,6vw,7rem)]">
        <Node ref={katana} name="Katana" value="api.katanaid.com" />
        <Node ref={agent} name="Agent" value="scheduler-7" />
        <Node ref={tool} name="Tool" value="calendar" />
      </div>
      <div className="tag relative mt-4 grid grid-cols-3 gap-[clamp(1.25rem,6vw,7rem)] text-[0.62rem] sm:text-[0.68rem]">
        <span className={cn("col-start-1 transition-colors", step === 0 ? "text-signal" : "text-soft")}>Issues 5-minute tokens</span>
        <span className="col-start-2 text-soft">Acts for one user</span>
        <span className={cn("col-start-3 transition-colors", step === 1 ? (outcome === "valid" ? "text-signal" : "text-[#ff806c]") : "text-soft")}>
          {step === 1 ? (outcome === "valid" ? "Accepted" : `Refused // ${outcome}`) : "Checks every call"}
        </span>
      </div>
      <p className={cn("tag absolute left-1/2 top-8 -translate-x-1/2 text-[0.68rem] transition-opacity lg:top-10", http ? "text-signal opacity-100" : "opacity-0")}>
        POST /v1/verify
      </p>
    </div>
  );
};

// ---------------------------------------------------------------------------------------------

const Copy = ({ text }: { text: string }) => {
  const [done, setDone] = useState(false);
  return (
    <button
      onClick={() => {
        void navigator.clipboard?.writeText(text).then(() => {
          setDone(true);
          window.setTimeout(() => setDone(false), 1400);
        });
      }}
      className="tag h-8 border border-rule px-3 text-[0.68rem] text-soft transition-colors hover:border-signal hover:text-ink"
    >
      {done ? "Copied" : "Copy"}
    </button>
  );
};

const Tab = ({ on, onClick, children }: { on: boolean; onClick: () => void; children: ReactNode }) => (
  <button
    onClick={onClick}
    aria-pressed={on}
    className={cn(
      "tag h-8 border px-3 text-[0.68rem] transition-colors",
      on ? "border-signal bg-signal text-paper" : "border-rule text-soft hover:border-signal hover:text-ink",
    )}
  >
    {children}
  </button>
);

export const Api = ({ paused = false }: { paused?: boolean }) => {
  const [step, setStep] = useState<Step>(0);
  const [mode, setMode] = useState<Mode>("http");
  const [outcome, setOutcome] = useState<Outcome>("valid");
  const [touched, setTouched] = useState(false);
  const [inView, setInView] = useState(false);
  const section = useRef<HTMLElement>(null);
  useEffect(() => {
    const io = new IntersectionObserver(([e]) => setInView(e.isIntersecting), { threshold: 0.35 });
    io.observe(section.current!);
    return () => io.disconnect();
  }, []);

  // Until someone picks, the section walks through both calls
  useEffect(() => {
    if (touched || paused || !inView) return;
    const id = window.setTimeout(() => setStep((s) => (s === 0 ? 1 : 0)), 7000);
    return () => window.clearTimeout(id);
  }, [step, touched, paused, inView]);

  const pick = (s: Step) => {
    setTouched(true);
    setStep(s);
  };
  const request = step === 0 ? tokenRequest : mode === "http" ? httpRequest : goRequest;
  const refused = step === 1 && outcome !== "valid";
  const status = step === 0 ? "200 OK" : mode === "go" ? (refused ? "err != nil" : "err == nil") : refused ? "401 Unauthorized" : "200 OK";
  const answer = httpAnswer(outcome);

  return (
    <section ref={section} id="api" className="scroll-mt-[72px] border-b border-rule lg:scroll-mt-[88px]">
      <div className="lg:grid lg:grid-cols-[30%_1fr]">
        <div className="border-rule px-5 pb-6 pt-20 sm:px-8 lg:border-r lg:pb-12 lg:pt-28">
          <h2 className="wide text-[clamp(2.2rem,4.4vw,4.5rem)] text-ink">Two calls</h2>
          <p className="mt-6 max-w-sm text-[1.02rem] leading-relaxed text-soft">
            One to get a token, one to check it. Everything else is the token itself.
          </p>
        </div>
        <Flow step={step} mode={mode} outcome={outcome} paused={paused} />
      </div>

      <div className="border-t border-rule lg:grid lg:grid-cols-[30%_1fr]">
        <ol className="border-rule lg:border-r">
          {steps.map((s, i) => (
            <li key={s.title} className="border-b border-rule last:max-lg:border-b-0">
              <button
                onClick={() => pick(i as Step)}
                aria-pressed={step === i}
                className={cn(
                  "relative block w-full px-5 py-7 text-left transition-colors sm:px-8",
                  step === i ? "bg-panel" : "hover:bg-panel/60",
                )}
              >
                <span className="flex items-baseline gap-4">
                  <span className={cn("wide text-[1.6rem]", step === i ? "text-signal" : "text-soft")}>{i + 1}</span>
                  <span>
                    <span className="block text-[1.05rem] text-ink">{s.title}</span>
                    <span className="tag mt-1 block text-[0.68rem] text-soft">{s.route}</span>
                  </span>
                </span>
                <span
                  className={cn(
                    "mt-4 block pl-10 text-[0.92rem] leading-relaxed transition-colors duration-500",
                    step === i ? "text-soft" : "text-soft/45",
                  )}
                >
                  {s.text}
                </span>
                {step === i && !touched && !paused && inView && (
                  <span aria-hidden className="absolute inset-x-0 bottom-0 h-px overflow-hidden">
                    <span key={step} className="block h-full origin-left animate-[draw_7s_linear_both] bg-signal" />
                  </span>
                )}
              </button>
            </li>
          ))}
        </ol>

        <div className="min-w-0 border-t border-rule lg:border-t-0">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-rule px-5 py-4 sm:px-8">
            <div className="flex flex-wrap gap-2">
              {step === 0 ? (
                <span className="tag flex h-8 items-center text-[0.68rem] text-soft">Request // the agent</span>
              ) : (
                <>
                  <Tab on={mode === "http"} onClick={() => { setTouched(true); setMode("http"); }}>Over HTTP</Tab>
                  <Tab on={mode === "go"} onClick={() => { setTouched(true); setMode("go"); }}>In Go</Tab>
                </>
              )}
            </div>
            <Copy text={request} />
          </div>
          <div className="px-5 py-7 sm:px-8">
            <Code code={request} lang={step === 1 && mode === "go" ? "go" : "sh"} label="Request" />
          </div>

          <div className="flex flex-wrap items-center justify-between gap-3 border-y border-rule px-5 py-4 sm:px-8">
            <p className="tag text-[0.68rem] text-soft">
              {step === 1 && mode === "go" ? "Result" : "Response"} //{" "}
              <span className={refused ? "text-[#ff806c]" : "text-signal"}>{status}</span>
            </p>
            {step === 1 && (
              <div className="flex flex-wrap gap-2" role="group" aria-label="Which token to check">
                {outcomes.map((o) => (
                  <Tab key={o.id} on={outcome === o.id} onClick={() => { setTouched(true); setOutcome(o.id); }}>
                    {o.label}
                  </Tab>
                ))}
              </div>
            )}
          </div>
          <div className="space-y-4 px-5 py-7 sm:px-8" aria-live="polite">
            {step === 0 ? (
              <Code code={tokenResponse} lang="json" label="Token response" />
            ) : mode === "go" ? (
              <Code code={goAnswer(outcome)} lang="go" label="Result in Go" refused={refused} />
            ) : (
              <>
                <Code code={answer.head} lang="http" label="Response headers" refused={refused} />
                <Code code={answer.body} lang="json" label="Response body" refused={refused} />
              </>
            )}
            <p className="pt-2 text-[0.85rem] text-soft">
              {step === 0
                ? "$GRANT is the secret from the user's grant (ktg_…). Scope and audience must fit inside it."
                : mode === "go"
                  ? "No network call: the keys are fetched once and cached, and they rotate daily."
                  : "Any language can do this. Or run katana-verifier next to the tool, with its own cache."}
            </p>
          </div>
        </div>
      </div>
    </section>
  );
};
