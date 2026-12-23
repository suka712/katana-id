import { useRef, useState, type KeyboardEvent } from "react";
import { Check, Copy } from "lucide-react";
import { AnimatePresence, motion, useReducedMotion } from "framer-motion";
import { FrozenBladeImage } from "./FrozenBladeImage";
import { SectionIntro } from "./SectionIntro";
import { highlightLine, type Lang } from "./highlight";
import { cn } from "@/lib/utils";

type Way = {
  id: string;
  label: string;
  file: string;
  lang: Lang;
  where: string;
  lead: string;
  body: string;
  code: string;
};

const WAYS: Way[] = [
  {
    id: "go",
    label: "Go",
    file: "tool.go",
    lang: "go",
    where: "Inside your Go service",
    lead: "No network call.",
    body: "Keys are fetched once and cached, so a check runs in your process in tens of nanoseconds.",
    code: `keys, _ := agenttoken.NewRemoteKeys(ctx,
    "https://api.katanaid.com/.well-known/jwks.json")

v := agenttoken.NewVerifier(agenttoken.Config{
    Issuer: "https://api.katanaid.com",
    Keys:   keys,
})

claims, err := v.Verify(token, "calendar")
if err != nil {
    return err // expired, revoked, wrong audience
}`,
  },
  {
    id: "http",
    label: "HTTP",
    file: "verify.sh",
    lang: "sh",
    where: "From any language",
    lead: "Forward the header you already have.",
    body: "Pass the tool call's Authorization header to /v1/verify and read one field: active.",
    code: `curl -X POST https://api.katanaid.com/v1/verify \\
  -H "Authorization: Bearer $AGENT_TOKEN" \\
  -H "Katana-Audience: calendar"

# 200 {"active":true,"sub":"u_123","act":{"sub":"scheduler-7"}}
# 401 {"active":false,"error":"revoked"}`,
  },
  {
    id: "sidecar",
    label: "Sidecar",
    file: "run.sh",
    lang: "sh",
    where: "Next to the tool",
    lead: "Tokens and policy in one call.",
    body: "Run katana-verifier beside any service. It caches keys, follows revocations, and reloads rules on SIGHUP.",
    code: `katana-verifier \\
  -issuer    https://api.katanaid.com \\
  -jwks      https://api.katanaid.com/.well-known/jwks.json \\
  -audience  calendar \\
  -policy    calendar.policy \\
  -nats      nats://bus.internal:4222 \\
  -max-stale 30s`,
  },
];

export const IntegrateSection = () => {
  const [index, setIndex] = useState(0);
  const [copied, setCopied] = useState(false);
  const tabRefs = useRef<(HTMLButtonElement | null)[]>([]);
  const reduce = useReducedMotion();
  const way = WAYS[index];

  const copy = () => {
    void navigator.clipboard?.writeText(way.code).then(() => {
      setCopied(true);
      window.setTimeout(() => setCopied(false), 1600);
    });
  };

  const onTabKey = (e: KeyboardEvent) => {
    if (e.key !== "ArrowRight" && e.key !== "ArrowLeft") return;
    e.preventDefault();
    const next = (index + (e.key === "ArrowRight" ? 1 : WAYS.length - 1)) % WAYS.length;
    setIndex(next);
    tabRefs.current[next]?.focus();
  };

  return (
    <section
      id="integrate"
      aria-labelledby="integrate-title"
      className="relative scroll-mt-24 pb-28 pt-12 sm:pb-36 sm:pt-16"
    >
      <div className="mx-auto max-w-[1040px] px-5 sm:px-8">
        <SectionIntro id="integrate-title" title="Check the token where the tool runs.">
          In your Go code, over HTTP, or from a sidecar.
        </SectionIntro>

        <div className="relative mt-12 overflow-hidden rounded-[22px] border border-white/[0.08] bg-[#07090C]">
          <FrozenBladeImage
            variant="integrate"
            className="opacity-80"
            imgClassName="scale-[1.06] brightness-[0.9]"
          />
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 bg-gradient-to-b from-black/10 via-black/30 to-[#06070A]/85"
          />

          <div className="relative z-10 px-4 pb-8 pt-10 sm:px-10 sm:pb-10 sm:pt-14">
            <div className="mx-auto max-w-[760px] overflow-hidden rounded-2xl border border-white/[0.11] bg-[#080A0E]/85 shadow-[0_40px_100px_-20px_rgba(0,0,0,0.9),inset_0_1px_0_rgba(255,255,255,0.1)] backdrop-blur-2xl">
              <div className="flex items-center justify-between border-b border-white/[0.07] px-4 py-2.5 sm:px-5">
                <div className="flex items-center gap-3 text-[12.5px]">
                  <span className="font-mono text-white/90">{way.file}</span>
                  <span className="hidden text-white/40 sm:inline">{way.where}</span>
                </div>
                <button
                  type="button"
                  onClick={copy}
                  className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 text-[12px] text-white/55 transition-colors hover:bg-white/[0.06] hover:text-white"
                >
                  {copied ? (
                    <Check className="size-3.5 text-allow" aria-hidden="true" />
                  ) : (
                    <Copy className="size-3.5" aria-hidden="true" />
                  )}
                  <span>{copied ? "Copied" : "Copy"}</span>
                </button>
              </div>

              <div
                id="integrate-panel"
                role="tabpanel"
                aria-labelledby={`integrate-tab-${way.id}`}
                className="code-scroll min-h-[290px] overflow-x-auto px-4 py-5 sm:px-6 sm:py-6"
              >
                <AnimatePresence mode="wait" initial={false}>
                  <motion.pre
                    key={way.id}
                    initial={reduce ? false : { opacity: 0, y: 4 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={reduce ? undefined : { opacity: 0, y: -4 }}
                    transition={{ duration: 0.16, ease: "easeOut" }}
                    className="font-mono text-[12.5px] leading-[1.8] text-[#B8C0CC] sm:text-[13px]"
                  >
                    <code>
                      {way.code.split("\n").map((line, i) => (
                        <div key={i} className="flex">
                          <span
                            aria-hidden="true"
                            className="tabular mr-5 w-5 shrink-0 select-none text-right text-white/20"
                          >
                            {i + 1}
                          </span>
                          <span className="whitespace-pre">{highlightLine(line, way.lang)}</span>
                        </div>
                      ))}
                    </code>
                  </motion.pre>
                </AnimatePresence>
              </div>
            </div>

            <div className="mt-7 flex justify-center">
              <div
                role="tablist"
                aria-label="Ways to check a token"
                onKeyDown={onTabKey}
                className="inline-flex items-center gap-1 rounded-2xl border border-white/[0.1] bg-[#080A0E]/85 p-1.5 backdrop-blur-xl"
              >
                {WAYS.map((item, i) => {
                  const active = i === index;
                  return (
                    <button
                      key={item.id}
                      ref={(el) => {
                        tabRefs.current[i] = el;
                      }}
                      id={`integrate-tab-${item.id}`}
                      role="tab"
                      type="button"
                      aria-selected={active}
                      aria-controls="integrate-panel"
                      tabIndex={active ? 0 : -1}
                      onClick={() => setIndex(i)}
                      className={cn(
                        "h-9 rounded-xl px-4 text-[13px] font-medium transition-colors",
                        active
                          ? "bg-white/[0.13] text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.18)]"
                          : "text-white/55 hover:bg-white/[0.06] hover:text-white/90",
                      )}
                    >
                      {item.label}
                    </button>
                  );
                })}
              </div>
            </div>
          </div>
        </div>

        <p className="mx-auto mt-7 max-w-[500px] text-center text-[14px] leading-[1.6] text-[#7C8494]">
          <strong className="font-medium text-white">{way.lead}</strong> {way.body}
        </p>
      </div>
    </section>
  );
};
