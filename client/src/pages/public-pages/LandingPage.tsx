import { Link } from "react-router-dom";
import { ApiExample } from "@/components/landing-page/ApiExample";
import Footer from "@/components/landing-page/Footer";
import { Hero } from "@/components/landing-page/Hero";
import NavBar from "@/components/landing-page/NavBar";
import { Playground } from "@/components/landing-page/Playground";
import { Presets } from "@/components/landing-page/Presets";

const LandingPage = () => (
  <div className="min-h-screen bg-ink font-text text-white antialiased selection:bg-rim selection:text-ink">
    <NavBar />
    <main>
      <Hero />
      <Playground />
      <Presets />
      <ApiExample />

      <section className="mt-28 bg-volt lg:mt-40">
        <div className="mx-auto flex max-w-[1760px] flex-col items-start gap-10 px-5 py-20 sm:px-10 lg:flex-row lg:items-end lg:justify-between lg:px-12 lg:py-24">
          <h2 className="leading-none">
            <span className="block font-poster text-7xl uppercase md:text-9xl">Three tries</span>{" "}
            <span className="-mt-1 block font-script text-5xl italic md:-mt-3 md:text-7xl">not enough?</span>
          </h2>
          <div className="max-w-sm">
            <p className="text-lg leading-relaxed">Sign in with your email and get 500 a day. No password needed.</p>
            <Link
              to="/signin"
              className="mt-6 inline-flex h-12 items-center rounded-full bg-white px-7 font-semibold text-ink transition-colors hover:bg-rim focus-visible:outline-2 focus-visible:outline-offset-4 focus-visible:outline-white"
            >
              Sign in
            </Link>
          </div>
        </div>
      </section>
    </main>
    <Footer />
  </div>
);

export default LandingPage;
