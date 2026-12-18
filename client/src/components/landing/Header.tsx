import { useAuth } from "@/hooks/useAuth";
import { SignInButton } from "./bits";

const nav = [
  { label: "Demo", href: "#demo" },
  { label: "API", href: "#api" },
  { label: "Docs", href: "https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md" },
  { label: "Source", href: "https://gitlab.com/nauri/katana-id" },
];

export const Wordmark = () => (
  <span className="flex items-center gap-1.5 text-[1.35rem] leading-none" aria-label="KatanaID">
    <span className="bg-ink px-1.5 pb-1 pt-0.5 font-semibold tracking-tight text-paper" style={{ fontStretch: "110%" }}>
      katana
    </span>
    <span className="font-medium tracking-[0.06em]" style={{ fontStretch: "125%" }}>
      ID
    </span>
  </span>
);

export const Header = () => {
  const { user } = useAuth();
  return (
    <header className="sticky top-0 z-40 grid h-[72px] grid-cols-[1fr_auto] border-b border-rule bg-paper lg:h-[88px] lg:grid-cols-[30%_1fr]">
      <a href="#top" className="flex items-center px-5 sm:px-8 lg:border-r lg:border-rule">
        <Wordmark />
      </a>
      <div className="flex items-center justify-end gap-8 px-5 sm:px-8">
        <nav className="hidden items-center gap-8 md:flex" aria-label="Main">
          {nav.map((n) => (
            <a key={n.label} href={n.href} className="tag text-[0.85rem] text-ink hover:text-signal">
              {n.label}
            </a>
          ))}
        </nav>
        {user ? <p className="tag max-w-48 truncate text-ink">{user.email}</p> : <SignInButton />}
      </div>
    </header>
  );
};
