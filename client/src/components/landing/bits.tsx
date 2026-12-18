import { Link } from "react-router-dom";
import { cn } from "@/lib/utils";

export const Square = ({ className }: { className?: string }) => (
  <span aria-hidden className={cn("inline-block size-3.5 shrink-0 bg-signal", className)} />
);

/** Small uppercase note: a name, then a value after the slashes. */
export const Tag = ({ name, value, className }: { name: string; value?: string; className?: string }) => (
  <p className={cn("tag text-soft", className)}>
    {name}
    {value && (
      <>
        <br />
        {"// "}
        {value}
      </>
    )}
  </p>
);

const darkButton =
  "tag inline-flex h-12 items-center justify-center border-l-[3px] border-signal bg-ink px-7 text-[0.8rem] text-paper transition-colors hover:bg-black";

export const SignInButton = ({ className }: { className?: string }) => (
  <Link to="/signin" className={cn(darkButton, className)}>
    Sign in
  </Link>
);

export const DarkButton = ({ className, ...props }: React.ButtonHTMLAttributes<HTMLButtonElement>) => (
  <button className={cn(darkButton, "disabled:opacity-60", className)} {...props} />
);
