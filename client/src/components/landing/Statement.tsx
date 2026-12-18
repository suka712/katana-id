import { Square, Tag } from "./bits";

export const Statement = () => (
  <section className="relative border-b border-rule lg:grid lg:min-h-[760px] lg:grid-cols-[18%_1fr_20%] lg:grid-rows-[1fr_auto_1fr]">
    <div className="hidden border-r border-rule lg:block" />
    <div className="space-y-6 px-5 pt-16 text-[1.05rem] leading-relaxed text-ink sm:px-8 lg:max-w-[36rem] lg:pb-16 lg:pt-24 lg:text-[1.02rem]">
      <p>
        Send a phrase like “thứ 2 tuần sau lúc 3h chiều” or “next Fri 3pm”. Get back an exact time your code can store,
        how sure the reading is, and the other reading when there is one.
      </p>
      <p className="text-soft">Dates and times work today. Addresses, phone numbers, money and company names come next.</p>
    </div>
    <div className="hidden lg:flex lg:justify-end lg:gap-4 lg:border-l lg:border-rule lg:px-8 lg:pt-24">
      <Tag name="Works today" value="Dates, times" className="text-right" />
      <Square />
    </div>

    <div className="relative mt-14 border-y border-rule lg:col-span-3 lg:mt-0 lg:grid lg:grid-cols-[18%_1fr_20%]">
      <div className="hatch hidden border-r border-rule lg:block" />
      <h2 className="wide px-5 py-8 text-[clamp(2rem,7.4vw,3.2rem)] text-ink sm:px-8 lg:py-12 lg:text-[clamp(2.8rem,4.4vw,5.2rem)]">
        Reads dates the way people type them
      </h2>
      <div className="cells hidden border-l border-rule lg:block" />
    </div>

    <div className="hidden border-r border-rule lg:block" />
    <div className="flex flex-col justify-end px-5 pb-12 pt-10 sm:px-8 lg:border-b-0">
      <Square className="mb-5" />
      <Tag name="Coming next" value="Addresses, phone numbers, money, company names" />
    </div>
    <div className="hidden border-l border-rule lg:block" />
  </section>
);
