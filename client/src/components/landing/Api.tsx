const request = `curl https://api.katanaid.com/v1/normalize/datetime \\
  -H "Authorization: Bearer $KATANA_KEY" \\
  -H "Content-Type: application/json" \\
  -d '{
    "input": "thứ 2 tuần sau lúc 3h chiều",
    "context": {
      "reference_time": "2026-12-16T17:00:00+07:00",
      "timezone": "Asia/Ho_Chi_Minh",
      "locales": ["vi", "en"]
    }
  }'`;

const response = `{
  "normalizer": "datetime",
  "status": "ok",
  "result": {
    "type": "instant",
    "start": "2026-12-21T15:00:00+07:00",
    "granularity": "hour",
    "timezone": "Asia/Ho_Chi_Minh",
    "language": "vi"
  },
  "confidence": 0.94,
  "alternatives": []
}`;

const Cube = () => (
  <svg viewBox="0 0 100 104" className="w-24" aria-hidden>
    <path d="M50 2 92 22 50 42 8 22Z" fill="#f0915a" />
    <path d="M8 22 50 42v60L8 82Z" fill="#e86f2c" />
    <path d="M92 22 50 42v60l42-20Z" fill="#d55f20" />
  </svg>
);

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
  <div className={`flex min-w-0 flex-col justify-between gap-12 p-6 sm:p-10 ${dark ? "bg-ink text-paper" : "text-ink"} ${className}`}>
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
      <h2 className="wide text-[clamp(2.2rem,4.4vw,4.5rem)] text-ink">One call</h2>
      <p className="mt-6 max-w-xl text-[1.02rem] leading-relaxed text-soft">
        Send the text with the moment it was written and where. Get back the time it means.
      </p>
    </div>
    <div className="grid border-t border-rule lg:min-h-[600px] lg:grid-cols-3">
      <Panel dark title="Request" note="POST">
        <Code label="Example request">{request}</Code>
      </Panel>
      <Panel title="Response" note="200" className="border-rule max-lg:border-b lg:border-r">
        <Code label="Example response">{response}</Code>
      </Panel>
      <Panel title="API keys" note="Soon" className="bg-panel">
        <div className="flex flex-col items-center gap-10 pt-6">
          <Cube />
          <p className="max-w-xs text-center text-[0.95rem] leading-relaxed text-soft">
            Keys for your own apps are on the way. Until then, the demo gives you 500 tries a day once you sign in.
          </p>
        </div>
      </Panel>
    </div>
  </section>
);
