import { useCallback, useEffect, useRef, useState } from "react";
import { Cpu, Database, Radio, Zap } from "lucide-react";
import { cn } from "@/lib/utils";

type EventTone = "verify" | "allow" | "deny" | "audit" | "token";

interface PopEvent {
  tone: EventTone;
  tag: string;
}

const TONE_STYLES: Record<
  EventTone,
  { border: string; bg: string; text: string; dot: string; glow: string }
> = {
  verify: {
    border: "border-[#38BDF8]/55",
    bg: "bg-[#38BDF8]/[0.13]",
    text: "text-[#7DD3FC]",
    dot: "bg-[#38BDF8]",
    glow: "shadow-[0_0_24px_-4px_rgba(56,189,248,0.45),inset_0_1px_0_rgba(125,211,252,0.35)]",
  },
  allow: {
    border: "border-[#34D399]/55",
    bg: "bg-[#34D399]/[0.12]",
    text: "text-[#6EE7B7]",
    dot: "bg-[#34D399]",
    glow: "shadow-[0_0_24px_-4px_rgba(52,211,153,0.42),inset_0_1px_0_rgba(110,231,183,0.3)]",
  },
  deny: {
    border: "border-[#F87171]/60",
    bg: "bg-[#F87171]/[0.14]",
    text: "text-[#FCA5A5]",
    dot: "bg-[#F87171]",
    glow: "shadow-[0_0_24px_-4px_rgba(248,113,113,0.45),inset_0_1px_0_rgba(252,165,165,0.3)]",
  },
  audit: {
    border: "border-[#FBBF24]/50",
    bg: "bg-[#FBBF24]/[0.12]",
    text: "text-[#FDE68A]",
    dot: "bg-[#FBBF24]",
    glow: "shadow-[0_0_24px_-4px_rgba(251,191,36,0.38),inset_0_1px_0_rgba(253,230,138,0.3)]",
  },
  token: {
    border: "border-[#A78BFA]/55",
    bg: "bg-[#A78BFA]/[0.13]",
    text: "text-[#DDD6FE]",
    dot: "bg-[#A78BFA]",
    glow: "shadow-[0_0_24px_-4px_rgba(167,139,250,0.42),inset_0_1px_0_rgba(221,214,254,0.3)]",
  },
};

const EVENTS: PopEvent[] = [
  { tone: "verify", tag: "0.17µs" },
  { tone: "allow", tag: "ALLOW" },
  { tone: "verify", tag: "ED25519" },
  { tone: "allow", tag: "200 OK" },
  { tone: "deny", tag: "REVOKE" },
  { tone: "audit", tag: "AUDIT" },
  { tone: "token", tag: "5M TTL" },
  { tone: "deny", tag: "403" },
];

type CellSpec =
  | { kind: "node"; id: number; idle: string }
  | { kind: "stat"; id: string; Icon: typeof Zap; title: string; body: string; accent: string };

// 6-column x 5-row grid (30 grid slots = 22 live-popping edge nodes + 4 col-span-2 stat tiles)
const GRID_CELLS: CellSpec[] = [
  // Row 1 (6 nodes)
  { kind: "node", id: 0, idle: "US-1" },
  { kind: "node", id: 1, idle: "US-2" },
  { kind: "node", id: 2, idle: "EU-1" },
  { kind: "node", id: 3, idle: "EU-2" },
  { kind: "node", id: 4, idle: "AP-1" },
  { kind: "node", id: 5, idle: "AP-2" },
  // Row 2 (1 node + 2 wide stats + 1 node)
  { kind: "node", id: 6, idle: "JWKS" },
  { kind: "stat", id: "s1", Icon: Zap, title: "0.17 µs.", body: "Compiled Go closures.", accent: "text-[#38BDF8]" },
  { kind: "stat", id: "s2", Icon: Cpu, title: "36M+ / s.", body: "Cached in memory.", accent: "text-[#34D399]" },
  { kind: "node", id: 7, idle: "0 B" },
  // Row 3 (6 nodes)
  { kind: "node", id: 8, idle: "EDGE" },
  { kind: "node", id: 9, idle: "NATS" },
  { kind: "node", id: 10, idle: "MESH" },
  { kind: "node", id: 11, idle: "SYNC" },
  { kind: "node", id: 12, idle: "RULE" },
  { kind: "node", id: 13, idle: "SIGHUP" },
  // Row 4 (1 node + 2 wide stats + 1 node)
  { kind: "node", id: 14, idle: "503" },
  { kind: "stat", id: "s3", Icon: Radio, title: "< 8 ms.", body: "50-node revocation.", accent: "text-[#F87171]" },
  { kind: "stat", id: "s4", Icon: Database, title: "500k / s.", body: "ClickHouse ingest.", accent: "text-[#FBBF24]" },
  { kind: "node", id: 15, idle: "90D" },
  // Row 5 (6 nodes)
  { kind: "node", id: 16, idle: "RFC" },
  { kind: "node", id: 17, idle: "TTL" },
  { kind: "node", id: 18, idle: "KEY" },
  { kind: "node", id: 19, idle: "LOG" },
  { kind: "node", id: 20, idle: "CH-1" },
  { kind: "node", id: 21, idle: "CH-2" },
];

const NODE_COUNT = 22;

export const ScaleGrid = () => {
  const [active, setActive] = useState<Record<number, PopEvent>>({
    2: { tone: "verify", tag: "0.17µs" },
    9: { tone: "allow", tag: "ALLOW" },
    11: { tone: "token", tag: "5M TTL" },
    14: { tone: "deny", tag: "REVOKE" },
    19: { tone: "audit", tag: "AUDIT" },
  });
  const timersRef = useRef<Record<number, number>>({});

  const triggerNode = useCallback((nodeId: number, ev?: PopEvent) => {
    const picked = ev ?? EVENTS[Math.floor(Math.random() * EVENTS.length)];
    setActive((prev) => ({ ...prev, [nodeId]: picked }));

    if (timersRef.current[nodeId]) {
      window.clearTimeout(timersRef.current[nodeId]);
    }
    timersRef.current[nodeId] = window.setTimeout(() => {
      setActive((prev) => {
        if (!(nodeId in prev)) return prev;
        const copy = { ...prev };
        delete copy[nodeId];
        return copy;
      });
    }, 1050);
  }, []);

  const triggerBurst = () => {
    const indices = [0, 1, 2, 3, 4, 5, 8, 9, 10, 11, 12, 13, 16, 17, 18, 19, 20, 21];
    indices.forEach((id, idx) => {
      window.setTimeout(() => {
        triggerNode(id, EVENTS[(id + idx) % EVENTS.length]);
      }, idx * 45);
    });
  };

  useEffect(() => {
    const prefersReduced =
      typeof window !== "undefined" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (prefersReduced) return;

    const interval = window.setInterval(() => {
      const a = Math.floor(Math.random() * NODE_COUNT);
      triggerNode(a);
      if (Math.random() > 0.35) {
        const b = (a + 5 + Math.floor(Math.random() * 11)) % NODE_COUNT;
        triggerNode(b);
      }
    }, 340);

    const timers = timersRef.current;
    return () => {
      window.clearInterval(interval);
      Object.values(timers).forEach((t) => window.clearTimeout(t));
    };
  }, [triggerNode]);

  return (
    <section className="relative bg-[#040406] py-24 sm:py-32">
      <div className="mx-auto grid max-w-[1100px] grid-cols-1 items-center gap-12 px-5 sm:px-8 lg:grid-cols-12">
        {/* Left: Quiet 2-line statement + CTA + burst trigger */}
        <div className="lg:col-span-4">
          <h2 className="font-display text-[22px] font-medium leading-[1.3] tracking-[-0.022em] text-white sm:text-[25px]">
            Built for massive traffic.
          </h2>
          <p className="mt-2 text-[17px] leading-[1.5] text-[#7D8596] sm:text-[18.5px]">
            Auth that stays invisible when ten thousand agents fire at once.
          </p>

          <div className="mt-7 flex flex-wrap items-center gap-3">
            <a
              href="https://gitlab.com/nauri/katana-id/-/blob/main/bench/README.md"
              target="_blank"
              rel="noreferrer"
              className="inline-flex h-9 items-center rounded-lg border border-black/35 bg-gradient-to-b from-white to-[#E6E9EF] px-4 text-[13.5px] font-medium text-[#090B10] shadow-[0_2px_8px_rgba(0,0,0,0.45),inset_0_1px_0_rgba(255,255,255,0.95)] transition-all hover:from-white hover:to-white"
            >
              Read benchmarks
            </a>

            <button
              type="button"
              onClick={triggerBurst}
              className="inline-flex h-9 items-center rounded-lg border border-white/[0.1] bg-white/[0.03] px-3.5 font-mono text-[12px] text-[#9DA7B8] transition-colors hover:border-white/[0.2] hover:bg-white/[0.06] hover:text-white"
            >
              Simulate burst
            </button>
          </div>
        </div>

        {/* Right: Dense 6x5 live-popping multi-color edge matrix */}
        <div
          className="lg:col-span-8"
          style={{
            maskImage:
              "radial-gradient(92% 84% at 50% 50%, black 46%, rgba(0,0,0,0.35) 84%, transparent 100%)",
            WebkitMaskImage:
              "radial-gradient(92% 84% at 50% 50%, black 46%, rgba(0,0,0,0.35) 84%, transparent 100%)",
          }}
        >
          <div className="grid grid-cols-2 gap-2 sm:grid-cols-6 sm:gap-2.5">
            {GRID_CELLS.map((cell) => {
              if (cell.kind === "stat") {
                return (
                  <div
                    key={cell.id}
                    className="col-span-1 flex min-h-[100px] flex-col justify-between rounded-xl border border-white/[0.085] p-3.5 shadow-[inset_0_1px_0_rgba(255,255,255,0.11)] sm:col-span-2 sm:p-4"
                    style={{
                      background:
                        "linear-gradient(137deg, #13161D 5%, #0B0D12 78%)",
                    }}
                  >
                    <cell.Icon
                      className={cn("size-4", cell.accent)}
                      strokeWidth={1.7}
                      aria-hidden="true"
                    />
                    <p className="text-[12.5px] leading-[1.4] text-[#8E96A8] sm:text-[13px]">
                      <strong className="tabular font-medium text-white">
                        {cell.title}
                      </strong>{" "}
                      {cell.body}
                    </p>
                  </div>
                );
              }

              const ev = active[cell.id];
              const style = ev ? TONE_STYLES[ev.tone] : null;

              return (
                <button
                  key={`node-${cell.id}`}
                  type="button"
                  onMouseEnter={() => triggerNode(cell.id)}
                  onClick={() => triggerNode(cell.id)}
                  aria-label={`Edge node ${cell.idle}`}
                  className={cn(
                    "hidden min-h-[82px] flex-col justify-between rounded-xl border p-2.5 text-left font-mono transition-all duration-300 sm:flex",
                    style
                      ? cn(style.border, style.bg, style.glow, "scale-[1.03]")
                      : "border-white/[0.045] bg-[#090A0D] hover:border-white/[0.12]",
                  )}
                >
                  <div className="flex w-full items-center justify-between">
                    <span
                      className={cn(
                        "size-1.5 rounded-full transition-all duration-300",
                        style ? style.dot : "bg-white/[0.1]",
                      )}
                    />
                    <span
                      className={cn(
                        "text-[9.5px] transition-colors duration-300",
                        style ? style.text : "text-white/[0.16]",
                      )}
                    >
                      {cell.idle}
                    </span>
                  </div>

                  <span
                    className={cn(
                      "tabular truncate text-[10px] font-medium tracking-tight transition-opacity duration-200",
                      style ? cn(style.text, "opacity-100") : "text-white/20 opacity-0",
                    )}
                  >
                    {ev?.tag ?? ""}
                  </span>
                </button>
              );
            })}
          </div>
        </div>
      </div>
    </section>
  );
};
