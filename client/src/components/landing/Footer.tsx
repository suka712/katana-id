import { Link } from "react-router-dom";
import { Wordmark } from "./Header";

const link = "hover:text-signal underline-offset-4 hover:underline";

export const Footer = () => (
  <footer className="grid gap-10 px-5 py-12 text-[0.92rem] text-ink sm:px-8 lg:grid-cols-[30%_1fr_auto] lg:items-center lg:px-0 lg:py-0">
    <div className="lg:flex lg:h-28 lg:items-center lg:border-r lg:border-rule lg:px-8">
      <Wordmark />
    </div>
    <nav aria-label="Footer" className="tag flex flex-wrap gap-x-8 gap-y-3 text-[0.8rem] lg:px-8">
      <Link to="/signin" className={link}>Sign in</Link>
      <a href="https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md" className={link}>Docs</a>
      <a href="https://gitlab.com/nauri/katana-id" className={link}>Source</a>
    </nav>
    <p className="text-soft lg:px-8">
      Made by{" "}
      <a href="https://github.com/trnahnh" className={`text-ink ${link}`}>Anh Tran</a> and{" "}
      <a href="https://github.com/suka712" className={`text-ink ${link}`}>Khiem Nguyen</a>
    </p>
  </footer>
);
