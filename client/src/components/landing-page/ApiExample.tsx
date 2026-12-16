import AnimationContainer from "@/components/ui/animation-container";
import MaxWidthWrapper from "@/components/ui/max-width-container";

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

export const ApiExample = () => {
  return (
    <MaxWidthWrapper className="pt-32 md:pt-44 relative z-10">
      <AnimationContainer delay={0.1}>
        <div className="flex flex-col w-full items-center justify-center py-4">
          <h2 className="text-center text-3xl md:text-5xl leading-tight font-heading text-white mt-6">
            One request,{" "}
            <span className="italic font-serif bg-linear-to-br from-white via-zinc-300 to-zinc-500 bg-clip-text text-transparent">
              typed output
            </span>
            .
          </h2>
          <p className="text-sm md:text-base mt-4 text-center text-zinc-400 max-w-lg leading-relaxed">
            Plain HTTP and JSON. Results are checked against a published schema before they are returned.
          </p>
        </div>
      </AnimationContainer>

      <AnimationContainer delay={0.2}>
        <div className="grid md:grid-cols-2 gap-6 py-8 max-w-5xl mx-auto">
          {[
            { label: "Request", body: REQUEST },
            { label: "Response", body: RESPONSE },
          ].map((b) => (
            <div key={b.label} className="relative rounded-3xl bg-zinc-900/40 backdrop-blur-md overflow-hidden">
              <div className="absolute top-0 inset-x-0 h-px bg-linear-to-r from-transparent via-zinc-400/50 to-transparent pointer-events-none" />
              <p className="px-5 pt-4 text-[11px] font-mono uppercase tracking-wider text-zinc-500">{b.label}</p>
              <pre className="p-5 text-[12px] leading-relaxed font-mono text-zinc-300 overflow-x-auto">{b.body}</pre>
            </div>
          ))}
        </div>
      </AnimationContainer>
    </MaxWidthWrapper>
  );
};
