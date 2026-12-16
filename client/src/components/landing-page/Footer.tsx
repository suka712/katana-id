import AnimationContainer from "@/components/ui/animation-container";
import logo from "/logo.svg";

const Footer = () => {
  return (
    <footer className="flex flex-col relative items-center justify-center pt-20 pb-16 px-6 lg:px-8 w-full mx-auto bg-zinc-950">
      <div className="grid gap-10 xl:grid-cols-3 xl:gap-8 w-full px-4 max-w-6xl">
        <AnimationContainer delay={0.1}>
          <div className="flex flex-col items-start justify-start md:max-w-xs">
            <div className="flex items-center gap-2.5">
              <img src={logo} className="p-0.5 hover:bg-accent/90 rounded-md transition-all" />
              <span className="font-heading text-xl font-bold tracking-tight text-white">
                KatanaID
              </span>
            </div>
            <p className="mt-4 text-zinc-400 text-sm leading-relaxed">
              KatanaID by{" "}
              <a
                href="https://github.com/trnahnh"
                target="_blank"
                rel="noreferrer"
                className="font-medium text-zinc-200 hover:text-white underline underline-offset-4 transition-colors"
              >
                Anh Tran
              </a>{" "}
              &{" "}
              <a
                href="https://github.com/suka712"
                target="_blank"
                rel="noreferrer"
                className="font-medium text-zinc-200 hover:text-white underline underline-offset-4 transition-colors"
              >
                Khiem Nguyen
              </a>
            </p>
          </div>
        </AnimationContainer>

        <div className="grid grid-cols-2 gap-8 mt-8 xl:col-span-2 xl:mt-0">
          <div className="grid grid-cols-2 gap-8">
            <AnimationContainer delay={0.2}>
              <div>
                <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-200 font-mono">
                  Product
                </h3>
                <ul className="mt-4 space-y-2.5 text-sm text-zinc-400">
                  <li>
                    <a href="#playground" className="hover:text-white transition-colors">
                      Playground
                    </a>
                  </li>
                  <li>
                    <a href="#presets" className="hover:text-white transition-colors">
                      Presets
                    </a>
                  </li>
                  <li>
                    <a href="/signin" className="hover:text-white transition-colors">
                      Sign in
                    </a>
                  </li>
                </ul>
              </div>
            </AnimationContainer>

            <AnimationContainer delay={0.3}>
              <div>
                <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-200 font-mono">
                  Developers
                </h3>
                <ul className="mt-4 space-y-2.5 text-sm text-zinc-400">
                  <li>
                    <a href="https://gitlab.com/nauri/katana-id" target="_blank" rel="noreferrer" className="hover:text-white transition-colors">
                      Source
                    </a>
                  </li>
                  <li>
                    <a href="https://gitlab.com/nauri/katana-id/-/blob/main/server/api/openapi.yaml" target="_blank" rel="noreferrer" className="hover:text-white transition-colors">
                      OpenAPI spec
                    </a>
                  </li>
                </ul>
              </div>
            </AnimationContainer>
          </div>

          <div className="grid grid-cols-2 gap-8">
            <AnimationContainer delay={0.4}>
              <div>
                <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-200 font-mono">
                  Resources
                </h3>
                <ul className="mt-4 space-y-2.5 text-sm text-zinc-400">
                  <li>
                    <a href="https://docs.katanaid.com/" target="_blank" rel="noreferrer" className="hover:text-white transition-colors">
                      Docs
                    </a>
                  </li>
                  <li>
                    <a href="https://docs.katanaid.com/" target="_blank" rel="noreferrer" className="hover:text-white transition-colors">
                      Support
                    </a>
                  </li>
                </ul>
              </div>
            </AnimationContainer>

            <AnimationContainer delay={0.5}>
              <div>
                <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-200 font-mono">
                  Company
                </h3>
                <ul className="mt-4 space-y-2.5 text-sm text-zinc-400">
                  <li>
                    <a href="/" className="hover:text-white transition-colors">
                      KatanaID
                    </a>
                  </li>
                </ul>
              </div>
            </AnimationContainer>
          </div>
        </div>
      </div>

      <div className="mt-16 pt-6 flex items-center justify-between w-full max-w-6xl px-4 text-xs text-zinc-500 font-mono">
        <AnimationContainer delay={0.6} className="flex flex-col sm:flex-row items-center justify-between w-full gap-4">
          <p>&copy; {new Date().getFullYear()} KatanaID. All rights reserved.</p>
        </AnimationContainer>
      </div>
    </footer>
  );
};

export default Footer;
