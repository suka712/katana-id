import { cn } from "@/lib/utils";

interface Props {
  id?: string;
  title: string;
  lead: string;
  className?: string;
  children: React.ReactNode;
}

export const Section = ({ id, title, lead, className, children }: Props) => (
  <section id={id} className={cn("mx-auto w-full max-w-[1760px] scroll-mt-16 px-5 pt-28 sm:px-10 lg:px-12 lg:pt-40", className)}>
    <h2 className="max-w-[16ch] font-poster text-5xl uppercase leading-[1.04] text-balance text-white md:text-7xl">{title}</h2>
    <p className="mt-5 max-w-xl text-lg leading-relaxed text-pretty text-haze">{lead}</p>
    <div className="mt-12">{children}</div>
  </section>
);
