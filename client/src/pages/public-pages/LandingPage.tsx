import { Header } from "@/components/landing/Header";
import { RaycastHero } from "@/components/landing/RaycastHero";
import { IntegrateSection } from "@/components/landing/IntegrateSection";
import { WorkloadsReel } from "@/components/landing/WorkloadsReel";
import { ScaleGrid } from "@/components/landing/ScaleGrid";
import { TracingSplit } from "@/components/landing/TracingSplit";
import { ClosingSection } from "@/components/landing/ClosingSection";
import { Footer } from "@/components/landing/Footer";

const LandingPage = () => {
  return (
    <div className="min-h-svh bg-[#040406] text-[#F5F7FA]">
      <a
        href="#integrate"
        className="sr-only z-50 rounded-lg bg-white px-4 py-2 text-[13.5px] font-medium text-[#050507] focus:not-sr-only focus:fixed focus:left-4 focus:top-4"
      >
        Skip to integration
      </a>

      <Header />

      <main>
        <RaycastHero />
        <IntegrateSection />
        <WorkloadsReel />
        <ScaleGrid />
        <TracingSplit />
        <ClosingSection />
      </main>

      <Footer />
    </div>
  );
};

export default LandingPage;
