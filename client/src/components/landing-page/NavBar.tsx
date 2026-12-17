import { useState } from "react";
import { Menu, X } from "lucide-react";
import { Link } from "react-router-dom";
import { useScrollNavbar } from "@/hooks/useScrollNavbar";
import { useAuth } from "@/hooks/useAuth";
import { cn } from "@/lib/utils";
import logo from "/logo.svg";

const LINKS = [
  { label: "Playground", href: "/#playground" },
  { label: "What it reads", href: "/#presets" },
  { label: "API", href: "/#api" },
  { label: "Docs", href: "https://docs.katanaid.com/" },
];

const focus = "rounded-sm focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-white";

const NavBar = () => {
  const { showNavbar: scrolled } = useScrollNavbar();
  const { user, isLoading, signOut } = useAuth();
  const [open, setOpen] = useState(false);

  const account = isLoading ? null : user ? (
    <button type="button" onClick={() => signOut()} className={cn("cursor-pointer hover:text-rim", focus)}>
      Sign out
    </button>
  ) : (
    <Link to="/signin" className={cn("hover:text-rim", focus)}>
      Sign in
    </Link>
  );

  return (
    <header
      className={cn(
        "sticky top-0 z-50 -mb-16 font-text text-[0.9375rem] font-medium text-white transition-colors duration-300",
        (scrolled || open) && "bg-ink/90 backdrop-blur-md",
      )}
    >
      <nav className="mx-auto flex h-16 max-w-[1760px] items-center justify-between px-5 sm:px-10 lg:px-12">
        <Link to="/" className={cn("flex items-center gap-2.5 text-xl font-semibold tracking-tight", focus)}>
          <img src={logo} alt="" className="h-6 w-auto" />
          KatanaID
        </Link>
        <div className="hidden items-center gap-9 md:flex">
          {LINKS.map((l) => (
            <a key={l.href} href={l.href} className={cn("hover:text-rim", focus)}>
              {l.label}
            </a>
          ))}
        </div>
        <div className="hidden min-w-28 justify-end md:flex">{account}</div>
        <button
          type="button"
          aria-label={open ? "Close menu" : "Open menu"}
          aria-expanded={open}
          onClick={() => setOpen(!open)}
          className={cn("-mr-2 p-2 md:hidden", focus)}
        >
          {open ? <X className="size-6" /> : <Menu className="size-6" />}
        </button>
      </nav>
      {open && (
        <div className="flex flex-col gap-5 px-5 pb-7 pt-3 text-lg sm:px-10 md:hidden" onClick={() => setOpen(false)}>
          {LINKS.map((l) => (
            <a key={l.href} href={l.href} className={focus}>
              {l.label}
            </a>
          ))}
          {account}
        </div>
      )}
    </header>
  );
};

export default NavBar;
