const request = `curl https://api.katanaid.com/v1/token \\
  -d grant_type=urn:ietf:params:oauth:grant-type:token-exchange \\
  -d subject_token=$GRANT \\
  -d subject_token_type=urn:katana:token-type:grant \\
  -d actor_token=scheduler-7 \\
  -d actor_token_type=urn:katana:token-type:agent-id \\
  -d audience=calendar \\
  -d scope=events:create \\
  -d task_id=book-standup`;

const response = `{
  "access_token": "eyJhbGciOiJFZERTQSIs...",
  "issued_token_type":
    "urn:ietf:params:oauth:token-type:access_token",
  "token_type": "Bearer",
  "expires_in": 300,
  "scope": "events:create",
  "task_id": "book-standup"
}`;

const check = `curl -X POST https://api.katanaid.com/v1/verify \\
  -H "Authorization: Bearer $TOKEN" \\
  -H "Katana-Audience: calendar"

{"active":true,
 "act":{"sub":"scheduler-7"},
 "scope":"events:create", ...}`;

const Panel = ({
  dark,
  title,
  note,
  children,
  className = "",
}: {
  dark?: boolean;
  title: string;
  note: string;
  children: React.ReactNode;
  className?: string;
}) => (
  <div className={`flex min-w-0 flex-col justify-between gap-12 p-6 sm:p-10 ${dark ? "border-t-2 border-t-signal bg-panel text-ink" : "text-ink"} ${className}`}>
    <div className="min-w-0">{children}</div>
    <div>
      <h3 className="wide text-[clamp(1.6rem,2.3vw,2.1rem)]">
        {title}
        <span className="tag ml-2 align-middle text-[0.7rem] font-normal opacity-70">{"// " + note}</span>
      </h3>
    </div>
  </div>
);

const Code = ({ children, label }: { children: string; label: string }) => (
  <pre aria-label={label} tabIndex={0} className="overflow-x-auto font-mono text-[0.76rem] leading-relaxed">
    {children}
  </pre>
);

export const Api = () => (
  <section id="api" className="scroll-mt-[72px] border-b border-rule lg:scroll-mt-[88px]">
    <div className="px-5 pb-12 pt-20 sm:px-8 lg:px-[30%] lg:pb-16 lg:pt-28">
      <h2 className="wide text-[clamp(2.2rem,4.4vw,4.5rem)] text-ink">Two calls</h2>
      <p className="mt-6 max-w-xl text-[1.02rem] leading-relaxed text-soft">
        The agent trades the user's grant for a token. The tool checks the token, in Go with no network call or over HTTP from any language.
      </p>
    </div>
    <div className="grid border-t border-rule lg:min-h-[600px] lg:grid-cols-3">
      <Panel dark title="Ask" note="POST /v1/token">
        <Code label="Token request">{request}</Code>
      </Panel>
      <Panel title="Get" note="200" className="border-rule max-lg:border-b lg:border-r">
        <Code label="Token response">{response}</Code>
      </Panel>
      <Panel title="Check" note="POST /v1/verify">
        <Code label="Checking a token">{check}</Code>
      </Panel>
    </div>
  </section>
);
