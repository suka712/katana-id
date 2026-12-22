import type { Lang } from "./highlight";

export const DOCS = "https://gitlab.com/nauri/katana-id/-/blob/main/server/api/AGENTS.md";

/** Illustrative: the shape of the check in each language, not a released SDK. */
export const OPTIONS: { id: string; label: string; lang: Lang; line: string }[] = [
  { id: "go", label: "Go", lang: "go", line: `katana.Verify(r, "calendar")` },
  { id: "node", label: "Node.js", lang: "ts", line: `await katana.verify(req, "calendar")` },
  { id: "python", label: "Python", lang: "py", line: `katana.verify(request, "calendar")` },
  { id: "rust", label: "Rust", lang: "rs", line: `katana.verify(&req, "calendar").await?` },
];

/** Asks for the documented HTTP API, so it works without an SDK. */
export const PROMPT = `Set up Katana in this project: ${DOCS}
Check the caller's token before any tool runs, and get a new one for each task. Keep the grant in KATANA_GRANT, out of code and logs. List the grants I need to create, then show me the diff.`;
