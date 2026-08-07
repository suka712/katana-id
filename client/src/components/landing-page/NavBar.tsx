import { useState } from "react";
import { Menu, X, Globe } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { useScrollNavbar } from "@/hooks/useScrollNavbar";
import { useAuth } from "@/hooks/useAuth";
import { ContactDialog } from "./ContactDialog";
import { NavigationMenu, NavigationMenuContent, NavigationMenuItem, NavigationMenuLink, NavigationMenuList, NavigationMenuTrigger } from "../ui/navigation-menu";
import { Button } from "../ui/button";
import logo from "/logo.svg";

const NavBar = () => {
  const navigate = useNavigate();
  const { showNavbar } = useScrollNavbar();
  const { user, loading, signOut } = useAuth();
  const [mobileMenuOpen, setMobileMenuOpen] = useState(false);

  return (
    <header className="sticky top-0 z-50 transition-all duration-300">
      {/* Translucent backdrop without bottom border */}
      <div className="absolute inset-0 bg-zinc-950/80 backdrop-blur-md pointer-events-none" />

      <nav
        className={`relative flex items-center justify-between mx-auto max-w-7xl px-6 py-3.5 transition-all duration-500 ${
          showNavbar ? "opacity-100 translate-y-0" : "opacity-0 -translate-y-2 pointer-events-none"
        }`}
      >
        {/* Brand Logo & Name */}
        <div className="flex items-center gap-3 cursor-pointer group" onClick={() => navigate("/")}>
          <img src={logo} className="p-0.5 hover:bg-accent/90 rounded-md transition-all" />
          <span className="font-heading text-xl font-bold tracking-tight text-white group-hover:text-zinc-300 transition-colors">
            KatanaID
          </span>
        </div>

        {/* Desktop Navigation Links */}
        <div className="hidden lg:flex items-center gap-1 bg-zinc-900/60 border border-zinc-800 rounded-full px-2 py-1 backdrop-blur-md">
          <Button variant="ghost" size="sm" className="rounded-full text-xs font-medium text-zinc-400 hover:text-white hover:bg-zinc-800/60">
            Development
          </Button>
          <Button variant="ghost" size="sm" className="rounded-full text-xs font-medium text-zinc-400 hover:text-white hover:bg-zinc-800/60">
            Donate
          </Button>
          <Button variant="ghost" size="sm" className="rounded-full text-xs font-medium text-zinc-400 hover:text-white hover:bg-zinc-800/60">
            Support
          </Button>
          <Button variant="ghost" size="sm" className="rounded-full text-xs font-medium text-zinc-400 hover:text-white hover:bg-zinc-800/60" asChild>
            <a href="https://docs.katanaid.com/" target="_blank" rel="noreferrer">
              Docs
            </a>
          </Button>
          <ContactDialog>
            <Button variant="ghost" size="sm" className="rounded-full text-xs font-medium text-zinc-400 hover:text-white hover:bg-zinc-800/60">
              Contact
            </Button>
          </ContactDialog>
        </div>

        {/* Desktop Right Action Controls */}
        <div className="hidden lg:flex items-center gap-3">
          <NavigationMenu>
            <NavigationMenuList>
              <NavigationMenuItem>
                <NavigationMenuTrigger className="bg-zinc-900 hover:bg-zinc-800 border border-zinc-800 text-zinc-300 rounded-full h-9 px-3">
                  <Globe className="w-4 h-4 text-zinc-400" />
                </NavigationMenuTrigger>
                <NavigationMenuContent>
                  <div className="p-2 min-w-32 bg-zinc-900 border border-zinc-800 rounded-xl shadow-xl">
                    <NavigationMenuLink asChild>
                      <button className="block w-full px-3 py-1.5 text-xs rounded-lg hover:bg-zinc-800 text-left font-medium text-zinc-200">
                        English
                      </button>
                    </NavigationMenuLink>
                    <NavigationMenuLink asChild>
                      <button className="block w-full px-3 py-1.5 text-xs rounded-lg hover:bg-zinc-800 text-left font-medium text-zinc-200">
                        Vietnamese
                      </button>
                    </NavigationMenuLink>
                  </div>
                </NavigationMenuContent>
              </NavigationMenuItem>
            </NavigationMenuList>
          </NavigationMenu>

          {loading ? (
            <div className="h-8 w-20 rounded-full bg-zinc-900/60 animate-pulse" />
          ) : user ? (
            <Button variant="secondary" size="sm" className="rounded-full text-xs font-medium cursor-pointer border border-zinc-800" onClick={() => signOut()}>
              Sign out
            </Button>
          ) : (
            <Button
              size="sm"
              onClick={() => navigate("/signin")}
              className="rounded-full text-xs font-medium cursor-pointer bg-white text-zinc-950 hover:bg-zinc-200 transition-colors"
            >
              Sign in
            </Button>
          )}
        </div>

        {/* Mobile Hamburger Button */}
        <div className="flex lg:hidden">
          <Button
            variant="ghost"
            size="icon"
            className="rounded-full text-zinc-300"
            onClick={() => setMobileMenuOpen(!mobileMenuOpen)}
          >
            {mobileMenuOpen ? <X className="size-5" /> : <Menu className="size-5" />}
          </Button>
        </div>
      </nav>

      {/* Mobile Drawer */}
      {mobileMenuOpen && (
        <div className="lg:hidden relative z-50 bg-zinc-950/95 backdrop-blur-xl">
          <div className="flex flex-col gap-1.5 px-6 py-4">
            <Button variant="ghost" className="justify-start text-sm text-zinc-300" asChild>
              <a href="https://docs.katanaid.com/">Docs</a>
            </Button>
            <ContactDialog>
              <Button variant="ghost" className="justify-start text-sm text-zinc-300">
                Contact
              </Button>
            </ContactDialog>
            <div className="border-t border-zinc-800 my-2" />
            <p className="text-xs text-zinc-500 px-3 font-mono">Language</p>
            <Button variant="ghost" className="justify-start text-sm text-zinc-300">
              English
            </Button>
            <Button variant="ghost" className="justify-start text-sm text-zinc-300">
              Vietnamese
            </Button>
            <div className="border-t border-zinc-800 my-2" />
            {loading ? (
              <div className="w-full h-9 rounded-full bg-zinc-900/60 animate-pulse" />
            ) : user ? (
              <Button
                className="w-full rounded-full"
                variant="secondary"
                onClick={() => {
                  setMobileMenuOpen(false);
                  signOut();
                }}
              >
                Sign out
              </Button>
            ) : (
              <Button
                className="w-full rounded-full bg-white text-zinc-950 hover:bg-zinc-200"
                onClick={() => {
                  setMobileMenuOpen(false);
                  navigate("/signin");
                }}
              >
                Sign in
              </Button>
            )}
          </div>
        </div>
      )}
    </header>
  );
};

export default NavBar;
