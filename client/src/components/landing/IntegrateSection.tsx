import { useState } from "react";
import { Check, Copy } from "lucide-react";
import { AnimatePresence, motion } from "framer-motion";
import { KatanaMark } from "@/components/brand/KatanaMark";
import { FrozenBladeImage } from "./FrozenBladeImage";
import { cn } from "@/lib/utils";

type SdkId = "go" | "ts" | "python" | "mcp" | "rust" | "sidecar";

interface CodeLine {
  tokens: { text: string; tone?: "kw" | "str" | "fn" | "cm" | "num" }[];
}

const SDKS: {
  id: SdkId;
  label: string;
  badge: string;
  file: string;
  latency: string;
  captionLead: string;
  captionBody: string;
  raw: string;
  code: CodeLine[];
}[] = [
  {
    id: "go",
    label: "Go",
    badge: "Go",
    file: "verify.go",
    latency: "0.17 µs · 0 allocs",
    captionLead: "In-process by default.",
    captionBody:
      "Cached Ed25519 checks and compiled policies run inside your Go binary with zero network hops.",
    raw: `v, err := agenttoken.NewVerifier(ctx, agenttoken.Config{
    JWKSURL:  "https://id.acme.dev/.well-known/jwks.json",
    Audience: "ledger",
    NATSURL:  "nats://revbus.internal:4222",
    MaxStale: 30 * time.Second,
})

claims, err := v.Verify(ctx, bearerToken)
if err != nil {
    return ErrUnauthorized
}
// 0.17 µs cached · 0 allocs`,
    code: [
      { tokens: [{ text: "v, err := agenttoken." }, { text: "NewVerifier", tone: "fn" }, { text: "(ctx, agenttoken.Config{" }] },
      { tokens: [{ text: "    JWKSURL:  " }, { text: '"https://id.acme.dev/.well-known/jwks.json"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: "    Audience: " }, { text: '"ledger"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: "    NATSURL:  " }, { text: '"nats://revbus.internal:4222"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: "    MaxStale: " }, { text: "30", tone: "num" }, { text: " * time.Second," }] },
      { tokens: [{ text: "})" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "claims, err := v." }, { text: "Verify", tone: "fn" }, { text: "(ctx, bearerToken)" }] },
      { tokens: [{ text: "if", tone: "kw" }, { text: " err != " }, { text: "nil", tone: "kw" }, { text: " {" }] },
      { tokens: [{ text: "    " }, { text: "return", tone: "kw" }, { text: " ErrUnauthorized" }] },
      { tokens: [{ text: "}" }] },
      { tokens: [{ text: "// 0.17 µs cached · 0 allocs", tone: "cm" }] },
    ],
  },
  {
    id: "ts",
    label: "TypeScript",
    badge: "TS",
    file: "tool.ts",
    latency: "Edge & Node 22",
    captionLead: "Drop into any API route.",
    captionBody:
      "Verify five-minute agent leases and enforce scoped limits directly inside your TypeScript handlers.",
    raw: `import { Katana } from "@katana-id/sdk";

const katana = new Katana({
  issuer: "https://id.acme.dev",
  audience: "billing",
});

export async function issueRefund(req: Request, amount: number) {
  const agent = await katana.verify(req.headers.get("authorization"));
  await agent.require("refunds:write", { amount });
  return stripe.refunds.create({ amount });
}`,
    code: [
      { tokens: [{ text: "import", tone: "kw" }, { text: " { Katana } " }, { text: "from", tone: "kw" }, { text: " " }, { text: '"@katana-id/sdk"', tone: "str" }, { text: ";" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "const", tone: "kw" }, { text: " katana = " }, { text: "new", tone: "kw" }, { text: " " }, { text: "Katana", tone: "fn" }, { text: "({" }] },
      { tokens: [{ text: "  issuer: " }, { text: '"https://id.acme.dev"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: "  audience: " }, { text: '"billing"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: "});" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "export async function", tone: "kw" }, { text: " " }, { text: "issueRefund", tone: "fn" }, { text: "(req: Request, amount: number) {" }] },
      { tokens: [{ text: "  " }, { text: "const", tone: "kw" }, { text: " agent = " }, { text: "await", tone: "kw" }, { text: " katana." }, { text: "verify", tone: "fn" }, { text: "(req.headers.get(" }, { text: '"authorization"', tone: "str" }, { text: "));" }] },
      { tokens: [{ text: "  " }, { text: "await", tone: "kw" }, { text: " agent." }, { text: "require", tone: "fn" }, { text: "(" }, { text: '"refunds:write"', tone: "str" }, { text: ", { amount });" }] },
      { tokens: [{ text: "  " }, { text: "return", tone: "kw" }, { text: " stripe.refunds." }, { text: "create", tone: "fn" }, { text: "({ amount });" }] },
      { tokens: [{ text: "}" }] },
    ],
  },
  {
    id: "python",
    label: "Python",
    badge: "Py",
    file: "agent.py",
    latency: "FastAPI & Crew",
    captionLead: "One decorator per tool.",
    captionBody:
      "Guard Python agent actions with verified subject identity and automatic ClickHouse audit logging.",
    raw: `from katana_id import Verifier

verifier = Verifier(
    issuer="https://id.acme.dev",
    audience="support-desk",
)

@verifier.guard("tickets:reply")
def reply_to_ticket(ticket_id: str, body: str, *, agent):
    return helpdesk.post_reply(
        ticket_id, body, actor=agent.subject
    )`,
    code: [
      { tokens: [{ text: "from", tone: "kw" }, { text: " katana_id " }, { text: "import", tone: "kw" }, { text: " Verifier" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "verifier = " }, { text: "Verifier", tone: "fn" }, { text: "(" }] },
      { tokens: [{ text: "    issuer=" }, { text: '"https://id.acme.dev"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: "    audience=" }, { text: '"support-desk"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: ")" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "@verifier." }, { text: "guard", tone: "fn" }, { text: "(" }, { text: '"tickets:reply"', tone: "str" }, { text: ")" }] },
      { tokens: [{ text: "def", tone: "kw" }, { text: " " }, { text: "reply_to_ticket", tone: "fn" }, { text: "(ticket_id: str, body: str, *, agent):" }] },
      { tokens: [{ text: "    " }, { text: "return", tone: "kw" }, { text: " helpdesk." }, { text: "post_reply", tone: "fn" }, { text: "(" }] },
      { tokens: [{ text: "        ticket_id, body, actor=agent.subject" }] },
      { tokens: [{ text: "    )" }] },
    ],
  },
  {
    id: "mcp",
    label: "MCP",
    badge: "MCP",
    file: "mcp-server.ts",
    latency: "Model Context",
    captionLead: "Wrap any MCP tool.",
    captionBody:
      "Attach compiled .policy guardrails directly to Model Context Protocol servers without altering prompts.",
    raw: `import { withKatana } from "@katana-id/mcp";

server.tool(
  "git.push",
  { branch: z.string(), sha: z.string() },
  withKatana({ policy: "repo.policy" }, async ({ branch, sha }, ctx) => {
    // Denied automatically when branch == "main"
    return git.push(branch, sha, { actor: ctx.agent.id });
  }),
);`,
    code: [
      { tokens: [{ text: "import", tone: "kw" }, { text: " { withKatana } " }, { text: "from", tone: "kw" }, { text: " " }, { text: '"@katana-id/mcp"', tone: "str" }, { text: ";" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "server." }, { text: "tool", tone: "fn" }, { text: "(" }] },
      { tokens: [{ text: "  " }, { text: '"git.push"', tone: "str" }, { text: "," }] },
      { tokens: [{ text: "  { branch: z.string(), sha: z.string() }," }] },
      { tokens: [{ text: "  " }, { text: "withKatana", tone: "fn" }, { text: "({ policy: " }, { text: '"repo.policy"', tone: "str" }, { text: " }, " }, { text: "async", tone: "kw" }, { text: " ({ branch, sha }, ctx) => {" }] },
      { tokens: [{ text: '    // Denied automatically when branch == "main"', tone: "cm" }] },
      { tokens: [{ text: "    " }, { text: "return", tone: "kw" }, { text: " git." }, { text: "push", tone: "fn" }, { text: "(branch, sha, { actor: ctx.agent.id });" }] },
      { tokens: [{ text: "  })," }] },
      { tokens: [{ text: ");" }] },
    ],
  },
  {
    id: "rust",
    label: "Rust",
    badge: "Rs",
    file: "verify.rs",
    latency: "Zero-copy Tokio",
    captionLead: "Sub-microsecond in Rust.",
    captionBody:
      "Fail-closed token verification and strict order policy checks built for high-frequency services.",
    raw: `let verifier = katana::Verifier::builder()
    .jwks_url("https://id.acme.dev/.well-known/jwks.json")
    .audience("trading-engine")
    .max_stale(Duration::from_secs(30))
    .build()
    .await?;

let claims = verifier.verify(bearer).await?;
claims.enforce("orders:submit", &order)?;`,
    code: [
      { tokens: [{ text: "let", tone: "kw" }, { text: " verifier = katana::Verifier::" }, { text: "builder", tone: "fn" }, { text: "()" }] },
      { tokens: [{ text: "    ." }, { text: "jwks_url", tone: "fn" }, { text: "(" }, { text: '"https://id.acme.dev/.well-known/jwks.json"', tone: "str" }, { text: ")" }] },
      { tokens: [{ text: "    ." }, { text: "audience", tone: "fn" }, { text: "(" }, { text: '"trading-engine"', tone: "str" }, { text: ")" }] },
      { tokens: [{ text: "    ." }, { text: "max_stale", tone: "fn" }, { text: "(Duration::from_secs(" }, { text: "30", tone: "num" }, { text: "))" }] },
      { tokens: [{ text: "    ." }, { text: "build", tone: "fn" }, { text: "()" }] },
      { tokens: [{ text: "    ." }, { text: "await", tone: "kw" }, { text: "?;" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "let", tone: "kw" }, { text: " claims = verifier." }, { text: "verify", tone: "fn" }, { text: "(bearer)." }, { text: "await", tone: "kw" }, { text: "?;" }] },
      { tokens: [{ text: "claims." }, { text: "enforce", tone: "fn" }, { text: "(" }, { text: '"orders:submit"', tone: "str" }, { text: ", &order)?;" }] },
    ],
  },
  {
    id: "sidecar",
    label: "Sidecar",
    badge: "SH",
    file: "sidecar.sh",
    latency: "Any language · Envoy",
    captionLead: "Run beside any container.",
    captionBody:
      "Deploy katana-verifier locally as a loopback sidecar or Envoy ext_authz filter with live SIGHUP reloads.",
    raw: `# Run next to any language or container
katana-verifier \\
  -jwks      https://id.acme.dev/.well-known/jwks.json \\
  -policy    /etc/katana/edge.policy \\
  -nats      nats://revbus.internal:4222 \\
  -max-stale 30s \\
  -listen    :9090

# Loopback verify check
curl -s http://127.0.0.1:9090/verify \\
  -H "Authorization: Bearer $AGENT_TOKEN"`,
    code: [
      { tokens: [{ text: "# Run next to any language or container", tone: "cm" }] },
      { tokens: [{ text: "katana-verifier", tone: "fn" }, { text: " \\" }] },
      { tokens: [{ text: "  -jwks      " }, { text: "https://id.acme.dev/.well-known/jwks.json", tone: "str" }, { text: " \\" }] },
      { tokens: [{ text: "  -policy    " }, { text: "/etc/katana/edge.policy", tone: "str" }, { text: " \\" }] },
      { tokens: [{ text: "  -nats      " }, { text: "nats://revbus.internal:4222", tone: "str" }, { text: " \\" }] },
      { tokens: [{ text: "  -max-stale " }, { text: "30s", tone: "num" }, { text: " \\" }] },
      { tokens: [{ text: "  -listen    " }, { text: ":9090", tone: "num" }] },
      { tokens: [{ text: "" }] },
      { tokens: [{ text: "# Loopback verify check", tone: "cm" }] },
      { tokens: [{ text: "curl", tone: "fn" }, { text: " -s http://127.0.0.1:9090/verify \\" }] },
      { tokens: [{ text: "  -H " }, { text: '"Authorization: Bearer $AGENT_TOKEN"', tone: "str" }] },
    ],
  },
];

const TONE: Record<NonNullable<CodeLine["tokens"][number]["tone"]>, string> = {
  kw: "text-[#67E8F9]",
  str: "text-[#A7F3D0]",
  fn: "text-[#F1F5F9]",
  cm: "text-[#5B6779]",
  num: "text-[#C4B5FD]",
};

export const IntegrateSection = () => {
  const [sdkId, setSdkId] = useState<SdkId>("go");
  const [copied, setCopied] = useState(false);

  const sdk = SDKS.find((s) => s.id === sdkId) ?? SDKS[0];

  const handleCopy = () => {
    navigator.clipboard?.writeText(sdk.raw);
    setCopied(true);
    window.setTimeout(() => setCopied(false), 1600);
  };

  return (
    <section id="integrate" className="relative bg-[#040406] pb-24 pt-10 sm:pb-32 sm:pt-14">
      <div className="mx-auto max-w-[1040px] px-5 sm:px-8">
        {/* Raycast-style quiet centered 2-line lead */}
        <div className="mx-auto max-w-[480px] text-center">
          <h2 className="font-display text-[20px] font-medium tracking-[-0.02em] text-white sm:text-[23px]">
            Integrate this afternoon.
          </h2>
          <p className="mt-1 text-[17px] text-[#7D8596] sm:text-[19px]">
            One verifier inside your runtime, zero detours.
          </p>
        </div>

        {/* Floating Hardware Frame over our spread-out Glacial Teal-Cyan frozen signature */}
        <div className="relative mt-10 overflow-hidden rounded-[22px] border border-white/[0.08] bg-[#07090C] shadow-[0_40px_120px_-24px_rgba(0,0,0,0.95),inset_0_1px_0_rgba(255,255,255,0.09)]">
          {/* Distinct glacial cyan-teal, spread-out low-angle WebGL signature */}
          <FrozenBladeImage
            variant="integrate"
            className="opacity-85"
            imgClassName="scale-[1.06] brightness-[0.94]"
          />
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-0 bg-gradient-to-b from-black/15 via-black/28 to-[#06070A]/82"
          />

          {/* Subtle top hardware bar */}
          <div className="relative z-10 flex items-center justify-between border-b border-white/[0.06] bg-black/35 px-5 py-2.5 font-mono text-[11px] text-white/50 backdrop-blur-md">
            <div className="flex items-center gap-2">
              <KatanaMark className="h-3 opacity-85" />
              <span>katana-sdk</span>
            </div>
            <span className="tabular">{sdk.latency}</span>
          </div>

          {/* Floating Translucent Raycast-Style Code Window inside the Frame */}
          <div className="relative z-10 px-4 py-9 sm:px-10 sm:py-12">
            <div className="mx-auto max-w-[780px] overflow-hidden rounded-2xl border border-white/[0.11] bg-[#080B0F]/82 shadow-[0_32px_90px_-12px_rgba(0,0,0,0.88),inset_0_1px_0_rgba(255,255,255,0.13)] backdrop-blur-2xl">
              {/* Editor Titlebar */}
              <div className="flex items-center justify-between border-b border-white/[0.07] px-4 py-2.5 sm:px-5">
                <div className="flex items-center gap-2.5 font-mono text-[12px]">
                  <span className="size-1.5 rounded-full bg-[#22D3EE]" aria-hidden="true" />
                  <span className="text-white/90">{sdk.file}</span>
                  <span className="hidden text-white/30 sm:inline">· {sdk.label}</span>
                </div>

                <button
                  type="button"
                  onClick={handleCopy}
                  className="inline-flex items-center gap-1.5 rounded-md px-2 py-1 font-mono text-[11.5px] text-white/55 transition-colors hover:bg-white/[0.06] hover:text-white"
                >
                  {copied ? (
                    <>
                      <Check className="size-3.5 text-allow" aria-hidden="true" />
                      <span>Copied</span>
                    </>
                  ) : (
                    <>
                      <Copy className="size-3.5" aria-hidden="true" />
                      <span>Copy</span>
                    </>
                  )}
                </button>
              </div>

              {/* Animated Code Pane */}
              <div className="min-h-[276px] overflow-x-auto px-4 py-5 sm:px-6 sm:py-6">
                <AnimatePresence mode="wait">
                  <motion.pre
                    key={sdk.id}
                    initial={{ opacity: 0, y: 4 }}
                    animate={{ opacity: 1, y: 0 }}
                    exit={{ opacity: 0, y: -4 }}
                    transition={{ duration: 0.16, ease: "easeOut" }}
                    className="font-mono text-[12.5px] leading-[1.75] text-[#CBD5E1] sm:text-[13px]"
                  >
                    <code>
                      {sdk.code.map((line, i) => (
                        <div key={`${sdk.id}-${i}`} className="flex">
                          <span
                            aria-hidden="true"
                            className="tabular mr-5 w-5 shrink-0 select-none text-right text-white/[0.22]"
                          >
                            {i + 1}
                          </span>
                          <span className="whitespace-pre">
                            {line.tokens.map((tok, j) => (
                              <span key={j} className={tok.tone ? TONE[tok.tone] : undefined}>
                                {tok.text}
                              </span>
                            ))}
                          </span>
                        </div>
                      ))}
                    </code>
                  </motion.pre>
                </AnimatePresence>
              </div>
            </div>

            {/* Floating Raycast-Style Runtime Dock */}
            <div className="mt-7 flex justify-center">
              <div
                role="tablist"
                aria-label="SDKs and runtimes"
                className="inline-flex flex-wrap items-center justify-center gap-1.5 rounded-2xl border border-white/[0.1] bg-[#080B0F]/82 p-1.5 shadow-[0_12px_36px_rgba(0,0,0,0.75)] backdrop-blur-xl"
              >
                {SDKS.map((item) => {
                  const active = item.id === sdkId;
                  return (
                    <button
                      key={item.id}
                      role="tab"
                      type="button"
                      aria-selected={active}
                      onClick={() => setSdkId(item.id)}
                      className={cn(
                        "relative flex h-9 items-center rounded-xl px-3.5 text-[12.5px] font-medium transition-all",
                        active
                          ? "bg-white/[0.14] text-white shadow-[inset_0_1px_0_rgba(255,255,255,0.22)]"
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

        {/* Single quiet caption underneath */}
        <p className="mx-auto mt-7 max-w-[490px] text-center text-[14px] leading-[1.6] text-[#7D8596]">
          <strong className="font-medium text-white">{sdk.captionLead}</strong>{" "}
          {sdk.captionBody}
        </p>
      </div>
    </section>
  );
};
