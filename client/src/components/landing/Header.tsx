import { Link } from "react-router-dom";
import { useAuth } from "@/hooks/useAuth";
import { KatanaWordmark } from "@/components/brand/KatanaMark";

const NAV_LINKS = [
  { label: "Integrate", href: "#integrate" },
  { label: "Tracing", href: "#tracing" },
  { label: "Use Cases", href: "#use-cases" },
  {
    label: "Docs",
    href: "https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md",
    external: true,
  },
  {
    label: "Source",
    href: "https://gitlab.com/nauri/katana-id",
    external: true,
  },
];

export const Header = () => {
  const { user } = useAuth();

  return (
    <header className="fixed inset-x-0 top-0 z-50 px-4 pt-4 sm:px-6">
      <div className="mx-auto flex h-[56px] max-w-[1140px] items-center justify-between rounded-2xl border border-white/[0.1] bg-[#080A0F]/68 px-4 shadow-[0_12px_40px_rgba(0,0,0,0.55),inset_0_1px_0_rgba(255,255,255,0.08)] backdrop-blur-xl sm:px-5">
        <a
          href="#top"
          className="inline-flex items-center"
          aria-label="KatanaID home"
        >
          <KatanaWordmark />
        </a>

        <nav className="hidden items-center gap-7 md:flex" aria-label="Main">
          {NAV_LINKS.map((item) => (
            <a
              key={item.label}
              href={item.href}
              target={item.external ? "_blank" : undefined}
              rel={item.external ? "noreferrer" : undefined}
              className="text-[13.5px] font-medium text-[#9DA7B8] transition-colors hover:text-white"
            >
              {item.label}
            </a>
          ))}
        </nav>

        <div className="flex items-center gap-4">
          {user ? (
            <span className="max-w-44 truncate rounded-lg border border-white/[0.1] bg-white/[0.04] px-3 py-1 font-mono text-[12px] text-ink">
              {user.email}
            </span>
          ) : (
            <>
              <Link
                to="/signin"
                className="hidden text-[13.5px] font-medium text-[#9DA7B8] transition-colors hover:text-white sm:inline-flex"
              >
                Sign in
              </Link>
              <Link
                to="/signin"
                className="inline-flex h-8 items-center rounded-lg bg-[#F5F7FA] px-3.5 text-[13px] font-medium text-[#050507] shadow-[0_1px_2px_rgba(0,0,0,0.45)] transition-all hover:bg-white"
              >
                Get started
              </Link>
            </>
          )}
        </div>
      </div>
    </header>
  );
};
