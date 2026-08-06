import { Link } from "react-router-dom";
import { Button } from "@/components/ui/button";
import logo from "/logo.svg";

const NotFoundPage = () => {
  return (
    <div className="min-h-screen bg-zinc-950 text-zinc-100 font-sans antialiased flex flex-col">
      {/* Minimal brand bar */}
      <div className="px-6 py-5">
        <Link to="/" className="inline-flex items-center gap-2.5 group w-fit">
          <img src={logo} className="w-6 opacity-90 group-hover:opacity-100 transition-opacity" />
          <span className="font-heading text-base font-bold tracking-tight text-white group-hover:text-zinc-300 transition-colors">
            KatanaID
          </span>
        </Link>
      </div>

      <div className="relative flex flex-1 flex-col items-center justify-center px-4 text-center overflow-hidden">
        {/* Ambient spotlight glow, matching the hero */}
        <div className="absolute top-0 left-1/2 -translate-x-1/2 w-[700px] h-[400px] bg-gradient-to-b from-zinc-800/20 via-zinc-900/10 to-transparent pointer-events-none blur-3xl" />

        <h1 className="relative font-heading text-8xl md:text-9xl italic bg-linear-to-br from-white via-zinc-300 to-zinc-500 bg-clip-text text-transparent">
          404
        </h1>
        <p className="relative text-zinc-400 text-base mt-4 max-w-xs leading-relaxed">
          This page doesn't exist.{" "}
          <a
            href="https://github.com/suka712/katana-id"
            className="text-zinc-500 hover:text-white underline underline-offset-4 transition-colors"
          >
            Report issue.
          </a>
        </p>

        <Button
          asChild
          className="relative mt-8 rounded-full bg-white text-zinc-950 hover:bg-zinc-200 font-medium transition-colors px-6"
        >
          <Link to="/">Go home</Link>
        </Button>
      </div>
    </div>
  );
};

export default NotFoundPage;
