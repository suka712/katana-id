import { ArrowRightIcon } from "lucide-react";
import { Link } from "react-router-dom";
import AnimationContainer from "@/components/ui/animation-container";
import MaxWidthWrapper from "@/components/ui/max-width-container";
import { Button } from "@/components/ui/button";
import Footer from "@/components/landing-page/Footer";
import NavBar from "@/components/landing-page/NavBar";
import { Playground } from "@/components/landing-page/Playground";
import { Presets } from "@/components/landing-page/Presets";
import { Process } from "@/components/landing-page/Process";
import { ApiExample } from "@/components/landing-page/ApiExample";

const LandingPage = () => {
  return (
    <div className="min-h-screen bg-zinc-950 text-zinc-100 selection:bg-zinc-800 selection:text-white font-sans antialiased">
      {/* ----------------------------------NavBar---------------------------------- */}
      <NavBar />

      {/* ----------------------------------Hero Section---------------------------------- */}
      <div className="relative flex flex-col justify-center items-center pt-20 md:pt-32 px-4 overflow-hidden">
        {/* Subtle top spotlight glow */}
        <div className="absolute top-0 left-1/2 -translate-x-1/2 w-[800px] h-[300px] bg-gradient-to-b from-zinc-800/20 via-zinc-900/10 to-transparent pointer-events-none blur-3xl" />
        <h1 className="font-heading text-4xl sm:text-6xl md:text-7xl leading-[1.08] text-center mt-6 max-w-4xl tracking-tight text-white">
          Messy text in.{" "}
          <span className="italic font-serif bg-linear-to-br from-white via-zinc-300 to-zinc-500 bg-clip-text text-transparent">
            Clean JSON out.
          </span>
        </h1>

        <p className="text-base md:text-lg text-zinc-400 mt-6 text-center max-w-xl leading-relaxed">
          A normalization API for Vietnamese and English. It starts with dates and times, so "thứ 2 tuần sau lúc 3h
          chiều" comes back as a timestamp you can store.
        </p>

        <AnimationContainer delay={0.1} className="mt-10 w-full flex justify-center">
          <Playground />
        </AnimationContainer>
      </div>

      {/* ----------------------------------Presets---------------------------------- */}
      <Presets />

      {/* ----------------------------------Process---------------------------------- */}
      <Process />

      {/* ----------------------------------API example---------------------------------- */}
      <ApiExample />

      {/* ----------------------------------CTA Section---------------------------------- */}
      <MaxWidthWrapper className="mt-36 md:mt-48 pb-24 relative z-10">
        <AnimationContainer delay={0.1}>
          <div className="relative rounded-3xl bg-zinc-900/40 backdrop-blur-xl p-10 md:p-16 text-center overflow-hidden max-w-4xl mx-auto">
            {/* Top inset silver gradient line */}
            <div className="absolute top-0 inset-x-0 h-px bg-linear-to-r from-transparent via-zinc-400/50 to-transparent pointer-events-none" />

            <h2 className="text-3xl md:text-5xl font-heading text-white tracking-tight leading-tight">
              Get a key when the API opens.
            </h2>
            <p className="text-base md:text-lg text-zinc-400 mt-4 max-w-md mx-auto leading-relaxed">
              The API is still being built. Sign in with your email and you'll be first to get a key.
            </p>
            <div className="mt-8 flex items-center justify-center">
              <Button
                size="lg"
                className="rounded-full px-8 py-3 text-sm font-medium bg-white text-zinc-950 hover:bg-zinc-200 transition-colors shadow-lg cursor-pointer"
                asChild
              >
                <Link to="/signin" className="flex items-center gap-2">
                  Sign in
                  <ArrowRightIcon className="w-4 h-4" />
                </Link>
              </Button>
            </div>
          </div>
        </AnimationContainer>
      </MaxWidthWrapper>

      {/* ----------------------------------Footer---------------------------------- */}
      <Footer />
    </div>
  );
};

export default LandingPage;
