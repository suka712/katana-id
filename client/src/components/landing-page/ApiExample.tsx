import { Section } from "./Section";

const REQUEST = `curl https://api.katanaid.com/v1/normalize/datetime \\
  -H "Authorization: Bearer $KATANA_KEY" \\
  -d '{
    "input": "15h30 thứ 6",
    "context": { "timezone": "Asia/Ho_Chi_Minh" }
  }'`;

const RESPONSE = `{
  "status": "ok",
  "result": {
    "type": "instant",
    "start": "2026-12-18T15:30:00+07:00",
    "granularity": "minute"
  },
  "confidence": 0.88,
  "alternatives": []
}`;

const POINTS = [
  {
    title: "It knows what “tomorrow” means",
    body: "Send the time zone, and a reference time if it isn't now. “Ngày mai” is worked out from there.",
  },
  {
    title: "It won't guess in silence",
    body: "“Next Fri” can mean two days. You get the likelier one, the other as an alternative, and a confidence score.",
  },
  {
    title: "Your code can rely on the format",
    body: "Every answer follows a published schema. Text it can't read comes back marked “unparsed”, never made up.",
  },
];

export const ApiExample = () => (
  <Section id="api" title="Stop writing date parsers" lead="One HTTP request with the text as it was typed. API keys are coming soon.">
    <div className="grid grid-cols-1 gap-x-16 gap-y-12 lg:grid-cols-[minmax(0,6fr)_minmax(0,5fr)]">
      <div className="min-w-0 overflow-hidden rounded-lg bg-ink-raised font-mono text-sm leading-relaxed">
        <pre tabIndex={0} aria-label="Example request" className="overflow-x-auto p-6 text-white">{REQUEST}</pre>
        <pre tabIndex={0} aria-label="Example response" className="overflow-x-auto border-t border-white/10 p-6 text-rim">{RESPONSE}</pre>
      </div>
      <dl className="flex flex-col gap-9">
        {POINTS.map((p) => (
          <div key={p.title}>
            <dt className="text-xl font-semibold text-white">{p.title}</dt>
            <dd className="mt-2 max-w-md leading-relaxed text-haze">{p.body}</dd>
          </div>
        ))}
      </dl>
    </div>
  </Section>
);
