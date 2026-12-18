import { Link } from "react-router-dom";
import { useAuth } from "@/hooks/useAuth";
import { Tag } from "./bits";

const Wires = ({ flip }: { flip?: boolean }) => (
  <svg viewBox="0 0 380 560" className={`h-full w-full ${flip ? "-scale-x-100" : ""}`} fill="none" aria-hidden>
    <g stroke="#6b696a" strokeWidth="1.5">
      <path d="M0 100h190q14 0 14 14v178q0 14 14 14h162" />
      <path d="M0 180h150q14 0 14 14v108" />
      <path d="M0 260h110q14 0 14 14v30" />
    </g>
    <g fill="#6b696a">
      <rect x="185" y="95" width="10" height="10" />
      <rect x="145" y="175" width="10" height="10" />
      <rect x="105" y="255" width="10" height="10" />
    </g>
  </svg>
);

export const Closing = () => {
  const { user } = useAuth();
  return (
    <section className="relative overflow-hidden border-b border-rule">
      <div className="grid lg:grid-cols-[25%_1fr_25%]">
        <div className="relative hidden border-r border-rule lg:block">
          <Tag name="Token in" className="absolute left-8 top-14" />
          <div className="absolute inset-x-0 top-14 h-[460px]">
            <Wires />
          </div>
          <div className="hatch absolute inset-x-0 bottom-0 h-40 border-t border-rule" />
        </div>
        <div className="flex flex-col items-center px-5 pt-24 text-center sm:px-8 lg:pt-32">
          <h2 className="wide text-[clamp(2.4rem,5.6vw,6rem)] text-ink">
            Run it
            <br />
            yourself
          </h2>
          <p className="mt-8 max-w-sm text-[1.02rem] leading-relaxed text-soft">
            The issuer, the verifier and the benchmarks are open source, with a guide to the API.
          </p>
          <div className="mt-10 flex flex-col items-center gap-4 sm:flex-row">
            <a
              href="https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md"
              className="tag inline-flex h-14 items-center border-l-[3px] border-signal bg-ink px-12 text-[0.8rem] text-paper hover:bg-black"
            >
              Read the guide
            </a>
            {!user && (
              <Link to="/signin" className="tag inline-flex h-14 items-center border border-ink px-12 text-[0.8rem] text-ink hover:bg-panel">
                Sign in
              </Link>
            )}
          </div>
          <img
            src="/module-front.webp"
            alt=""
            width={1071}
            height={730}
            className="mt-16 -mb-[22%] w-[min(92vw,640px)] translate-x-[-6%]"
          />
        </div>
        <div className="relative hidden border-l border-rule lg:block">
          <Tag name="Answer out" className="absolute right-8 top-14 text-right" />
          <div className="absolute inset-x-0 top-14 h-[460px]">
            <Wires flip />
          </div>
          <div className="hatch absolute inset-x-0 bottom-0 h-40 border-t border-rule" />
        </div>
      </div>
    </section>
  );
};
