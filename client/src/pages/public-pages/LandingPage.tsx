import { useRef } from "react";
import { Header } from "@/components/landing/Header";
import { Hero } from "@/components/landing/Hero";
import { Statement } from "@/components/landing/Statement";
import { TokenDemo } from "@/components/landing/TokenDemo";
import { Api } from "@/components/landing/Api";
import { Closing } from "@/components/landing/Closing";
import { Footer } from "@/components/landing/Footer";

const LandingPage = () => {
  const demoRef = useRef<HTMLButtonElement>(null);
  const tryDemo = () => {
    document.getElementById("demo")?.scrollIntoView({
      behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth",
    });
    demoRef.current?.focus({ preventScroll: true });
  };

  return (
    <div className="lp min-h-svh bg-paper font-archivo text-ink antialiased selection:bg-signal selection:text-paper">
      <a
        href="#demo"
        className="tag sr-only z-50 bg-ink px-4 py-3 text-paper focus:not-sr-only focus:fixed focus:left-4 focus:top-4"
      >
        Skip to the demo
      </a>
      <Header />
      <main>
        <Hero onTry={tryDemo} />
        <Statement />
        <TokenDemo focusRef={demoRef} />
        <Api />
        <Closing />
      </main>
      <Footer />
    </div>
  );
};

export default LandingPage;
