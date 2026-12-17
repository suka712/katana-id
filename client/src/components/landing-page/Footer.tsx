const LINKS = [
  { label: "Docs", href: "https://docs.katanaid.com/" },
  { label: "OpenAPI spec", href: "https://gitlab.com/nauri/katana-id/-/blob/main/server/api/openapi.yaml" },
  { label: "Source", href: "https://gitlab.com/nauri/katana-id" },
];

const link = "text-white underline-offset-4 hover:underline";

const Footer = () => (
  <footer className="mx-auto flex w-full max-w-[1760px] flex-col justify-between gap-5 px-5 py-12 font-text text-[0.9375rem] text-haze sm:px-10 md:flex-row lg:px-12">
    <p>
      © {new Date().getFullYear()} KatanaID, by{" "}
      <a href="https://github.com/trnahnh" target="_blank" rel="noreferrer" className={link}>
        Anh Tran
      </a>{" "}
      and{" "}
      <a href="https://github.com/suka712" target="_blank" rel="noreferrer" className={link}>
        Khiem Nguyen
      </a>
    </p>
    <div className="flex gap-7">
      {LINKS.map((l) => (
        <a key={l.href} href={l.href} target="_blank" rel="noreferrer" className={link}>
          {l.label}
        </a>
      ))}
    </div>
  </footer>
);

export default Footer;
