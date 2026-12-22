import { Link } from "react-router-dom";
import { KatanaWordmark } from "@/components/brand/KatanaMark";

const linkCls = "text-[13px] text-[#7D8596] transition-colors hover:text-white";

export const Footer = () => (
  <footer className="border-t border-white/[0.06] bg-[#040406]">
    <div className="mx-auto max-w-[1060px] px-5 py-14 sm:px-8">
      <div className="grid grid-cols-2 gap-10 md:grid-cols-12">
        <div className="col-span-2 md:col-span-5">
          <KatanaWordmark />
          <p className="mt-3.5 max-w-[260px] text-[13px] leading-[1.6] text-[#666F82]">
            Short-lived tokens, compiled policies, and instant revocation for autonomous agents.
          </p>
        </div>

        <div className="md:col-span-2 md:col-start-7">
          <p className="text-[12.5px] font-medium text-white/90">Product</p>
          <ul className="mt-3.5 space-y-2.5">
            <li><a href="#integrate" className={linkCls}>Integrate</a></li>
            <li><a href="#tracing" className={linkCls}>Tracing</a></li>
            <li><a href="#use-cases" className={linkCls}>Use Cases</a></li>
          </ul>
        </div>

        <div className="md:col-span-2">
          <p className="text-[12.5px] font-medium text-white/90">Docs</p>
          <ul className="mt-3.5 space-y-2.5">
            <li>
              <a
                href="https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md"
                target="_blank"
                rel="noreferrer"
                className={linkCls}
              >
                API Guide
              </a>
            </li>
            <li>
              <a
                href="https://gitlab.com/nauri/katana-id/-/blob/main/bench/README.md"
                target="_blank"
                rel="noreferrer"
                className={linkCls}
              >
                Benchmarks
              </a>
            </li>
            <li>
              <a
                href="https://gitlab.com/nauri/katana-id/-/blob/main/server/policy/doc.go"
                target="_blank"
                rel="noreferrer"
                className={linkCls}
              >
                Policy Spec
              </a>
            </li>
          </ul>
        </div>

        <div className="md:col-span-2">
          <p className="text-[12.5px] font-medium text-white/90">Project</p>
          <ul className="mt-3.5 space-y-2.5">
            <li><Link to="/signin" className={linkCls}>Sign in</Link></li>
            <li>
              <a
                href="https://gitlab.com/nauri/katana-id"
                target="_blank"
                rel="noreferrer"
                className={linkCls}
              >
                GitLab
              </a>
            </li>
            <li>
              <a
                href="https://github.com/trnahnh"
                target="_blank"
                rel="noreferrer"
                className={linkCls}
              >
                Anh Tran
              </a>
            </li>
            <li>
              <a
                href="https://github.com/suka712"
                target="_blank"
                rel="noreferrer"
                className={linkCls}
              >
                Khiem Nguyen
              </a>
            </li>
          </ul>
        </div>
      </div>

      <div className="mt-12 flex flex-col items-start justify-between gap-3 border-t border-white/[0.05] pt-7 text-[12px] text-[#555E70] sm:flex-row sm:items-center">
        <p>© 2026 KatanaID</p>
        <p className="font-mono text-[11px]">RFC 8693 · Ed25519 · NATS · ClickHouse</p>
      </div>
    </div>
  </footer>
);
