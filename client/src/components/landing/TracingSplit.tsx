import { useCallback, useEffect, useRef, useState } from "react";
import { motion, AnimatePresence } from "framer-motion";
import { ShieldAlert, Zap } from "lucide-react";
import { cn } from "@/lib/utils";

type PacketOutcome = "allow" | "policy_deny" | "revoked";

interface LivePacket {
  id: number;
  action: string;
  actor: string;
  outcome: PacketOutcome;
  meta: string;
}

interface TraceRow {
  id: number;
  time: string;
  action: string;
  actor: string;
  status: "allow" | "deny";
  meta: string;
}

const INITIAL_ROWS: TraceRow[] = [
  { id: 1, time: "14:02:19", action: "refunds.create", actor: "billing-agent", status: "allow", meta: "0.17 µs" },
  { id: 2, time: "14:02:18", action: "git.force_push", actor: "code-pilot-3", status: "deny", meta: "403 · rule:5" },
  { id: 3, time: "14:02:16", action: "tickets.reply", actor: "support-triage", status: "allow", meta: "0.15 µs" },
  { id: 4, time: "14:02:14", action: "transfers.wire", actor: "treasury-ai", status: "deny", meta: "403 · cap" },
  { id: 5, time: "14:02:11", action: "mail.send", actor: "outreach-4", status: "allow", meta: "0.16 µs" },
];

const AUTO_POOL: { action: string; actor: string; defaultOutcome: PacketOutcome; meta: string }[] = [
  { action: "refunds.create", actor: "billing-agent", defaultOutcome: "allow", meta: "0.17 µs" },
  { action: "mail.send", actor: "outreach-4", defaultOutcome: "allow", meta: "0.16 µs" },
  { action: "git.force_push", actor: "code-pilot-3", defaultOutcome: "policy_deny", meta: "403 · main" },
  { action: "tickets.reply", actor: "support-triage", defaultOutcome: "allow", meta: "0.15 µs" },
  { action: "transfers.wire", actor: "treasury-ai", defaultOutcome: "policy_deny", meta: "403 · >$500" },
];

const nowStamp = () => new Date().toTimeString().slice(0, 8);

/**
 * Helper to draw a crisp 3D isometric extruded prism centered at (cx, cy)
 * with top diamond width 2*rx, top diamond height 2*ry, and vertical depth h.
 */
const IsoBox = ({
  cx,
  cy,
  rx = 52,
  ry = 26,
  h = 26,
  topFill,
  leftFill,
  rightFill,
  stroke,
  label,
  sublabel,
  glowColor,
}: {
  cx: number;
  cy: number;
  rx?: number;
  ry?: number;
  h?: number;
  topFill: string;
  leftFill: string;
  rightFill: string;
  stroke: string;
  label: string;
  sublabel: string;
  glowColor?: string;
}) => {
  const top = `${cx},${cy - ry} ${cx + rx},${cy} ${cx},${cy + ry} ${cx - rx},${cy}`;
  const left = `${cx - rx},${cy} ${cx},${cy + ry} ${cx},${cy + ry + h} ${cx - rx},${cy + h}`;
  const right = `${cx + rx},${cy} ${cx},${cy + ry} ${cx},${cy + ry + h} ${cx + rx},${cy + h}`;

  return (
    <g>
      {glowColor && (
        <ellipse
          cx={cx}
          cy={cy + h + 6}
          rx={rx * 0.95}
          ry={ry * 0.8}
          fill={glowColor}
          opacity="0.16"
        />
      )}
      <polygon points={left} fill={leftFill} stroke={stroke} strokeWidth="0.9" />
      <polygon points={right} fill={rightFill} stroke={stroke} strokeWidth="0.9" />
      <polygon points={top} fill={topFill} stroke={stroke} strokeWidth="1.05" />
      {/* Top specular highlight rim */}
      <polyline
        points={`${cx - rx + 1},${cy} ${cx},${cy - ry + 1} ${cx + rx - 1},${cy}`}
        fill="none"
        stroke="rgba(255,255,255,0.22)"
        strokeWidth="0.9"
      />
      <text
        x={cx}
        y={cy - 1}
        textAnchor="middle"
        fill="#F8FAFC"
        fontSize="10.5"
        fontWeight="600"
        fontFamily="ui-monospace, SFMono-Regular, Menlo, monospace"
      >
        {label}
      </text>
      <text
        x={cx}
        y={cy + 12}
        textAnchor="middle"
        fill="rgba(186,198,216,0.62)"
        fontSize="8.5"
        fontFamily="ui-monospace, SFMono-Regular, Menlo, monospace"
      >
        {sublabel}
      </text>
    </g>
  );
};

// Coordinates of the 5 isometric 3D nodes in our 680x390 stage
const P_AGENT = { x: 102, y: 118 };
const P_REVBUS = { x: 258, y: 158 };
const P_POLICY = { x: 422, y: 198 };
const P_TOOLS = { x: 582, y: 238 };
const P_AUDIT = { x: 298, y: 318 };

export const TracingSplit = () => {
  const [rows, setRows] = useState<TraceRow[]>(INITIAL_ROWS);
  const [revoked, setRevoked] = useState(false);
  const [packets, setPackets] = useState<LivePacket[]>([]);
  const [auditPulse, setAuditPulse] = useState(false);
  const [toolPulse, setToolPulse] = useState(false);
  const seqRef = useRef(100);
  const revokedRef = useRef(false);

  useEffect(() => {
    revokedRef.current = revoked;
  }, [revoked]);

  const spawnPacket = useCallback(
    (spec: { action: string; actor: string; outcome: PacketOutcome; meta: string }) => {
      const id = ++seqRef.current;
      const pkt: LivePacket = { id, ...spec };
      setPackets((prev) => [...prev.slice(-5), pkt]);

      // Trigger ClickHouse audit log + pulse as the packet reaches its decision gate
      const logDelay = spec.outcome === "revoked" ? 620 : 1150;
      window.setTimeout(() => {
        setAuditPulse(true);
        window.setTimeout(() => setAuditPulse(false), 380);
        setRows((prev) => [
          {
            id,
            time: nowStamp(),
            action: spec.action,
            actor: spec.actor,
            status: spec.outcome === "allow" ? "allow" : "deny",
            meta: spec.meta,
          },
          ...prev.slice(0, 4),
        ]);
      }, logDelay);

      if (spec.outcome === "allow") {
        window.setTimeout(() => {
          setToolPulse(true);
          window.setTimeout(() => setToolPulse(false), 380);
        }, 1680);
      }

      // Clean up finished packet
      window.setTimeout(() => {
        setPackets((prev) => prev.filter((p) => p.id !== id));
      }, 2250);
    },
    [],
  );

  // Automatic ambient traffic flowing through the 3D pipeline
  useEffect(() => {
    const prefersReduced =
      typeof window !== "undefined" &&
      window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    if (prefersReduced) return;

    let idx = 0;
    const fireNext = () => {
      const item = AUTO_POOL[idx % AUTO_POOL.length];
      idx += 1;
      const isRevokedAgent = revokedRef.current && item.actor === "outreach-4";
      spawnPacket({
        action: item.action,
        actor: item.actor,
        outcome: isRevokedAgent ? "revoked" : item.defaultOutcome,
        meta: isRevokedAgent ? "401 · revoked" : item.meta,
      });
    };

    const startTimer = window.setTimeout(fireNext, 450);
    const interval = window.setInterval(fireNext, 1650);
    return () => {
      window.clearTimeout(startTimer);
      window.clearInterval(interval);
    };
  }, [spawnPacket]);

  const handleToggleRevoke = () => {
    const next = !revoked;
    setRevoked(next);
    const id = ++seqRef.current;
    setRows((prev) => [
      {
        id,
        time: nowStamp(),
        action: next ? "fleet.revoke" : "fleet.restore",
        actor: "outreach-4",
        status: next ? "deny" : "allow",
        meta: next ? "6.4 ms · 50/50" : "re-issued",
      },
      ...prev.slice(0, 4),
    ]);
    if (next) {
      spawnPacket({
        action: "mail.send",
        actor: "outreach-4",
        outcome: "revoked",
        meta: "401 · revoked",
      });
    }
  };

  const handleInjectViolation = () => {
    spawnPacket({
      action: "git.force_push",
      actor: "code-pilot-3",
      outcome: "policy_deny",
      meta: "403 · main",
    });
  };

  return (
    <section id="tracing" className="relative bg-[#040406] py-24 sm:py-32">
      <div className="mx-auto max-w-[1100px] px-5 sm:px-8">
        {/* Quiet centered header */}
        <div className="mx-auto max-w-[560px] text-center">
          <h2 className="font-display text-[26px] font-medium tracking-[-0.028em] text-white sm:text-[32px]">
            Trace everything. Cut off anything.
          </h2>
          <p className="mt-2.5 text-[15.5px] leading-[1.6] text-[#7D8596] sm:text-[16.5px]">
            Every agent call passes signature verification, revocation check, and compiled policy before touching a tool—and streams into ClickHouse off the hot path.
          </p>
        </div>

        {/* Main 12-col split: 3D Isometric Pipeline (7 cols) + Live Audit & Cutoff Control (5 cols) */}
        <div className="mt-14 grid grid-cols-1 items-center gap-10 lg:grid-cols-12 lg:gap-12">
          {/* Left: 3D Isometric Request Flow Stage */}
          <div className="relative lg:col-span-7">
            <div
              className="relative overflow-hidden rounded-[22px] border border-white/[0.06] bg-[#07080B] px-2 py-4 shadow-[inset_0_1px_0_rgba(255,255,255,0.07)] sm:px-4"
              style={{
                background:
                  "radial-gradient(80% 70% at 50% 44%, rgba(56,189,248,0.06), transparent 72%), linear-gradient(137deg, #0D0F14 5%, #07080B 80%)",
              }}
            >
              <svg
                viewBox="0 0 680 390"
                className="h-auto w-full select-none"
                role="img"
                aria-label="3D isometric pipeline showing AI agent requests flowing through Ed25519 revocation gate, compiled policy guard, protected tools, and ClickHouse audit sink"
              >
                <defs>
                  <pattern
                    id="isoGrid"
                    width="36"
                    height="20.78"
                    patternUnits="userSpaceOnUse"
                  >
                    <path
                      d="M 18 0 L 36 10.39 L 18 20.78 L 0 10.39 Z"
                      fill="none"
                      stroke="rgba(255,255,255,0.028)"
                      strokeWidth="0.7"
                    />
                  </pattern>
                  <radialGradient id="gridMaskGrad" cx="50%" cy="50%" r="52%">
                    <stop offset="0%" stopColor="white" stopOpacity="1" />
                    <stop offset="75%" stopColor="white" stopOpacity="0.45" />
                    <stop offset="100%" stopColor="white" stopOpacity="0" />
                  </radialGradient>
                  <mask id="isoGridMask">
                    <rect width="680" height="390" fill="url(#gridMaskGrad)" />
                  </mask>
                </defs>

                {/* Perspective isometric floor grid dissolving into black */}
                <rect
                  width="680"
                  height="390"
                  fill="url(#isoGrid)"
                  mask="url(#isoGridMask)"
                />

                {/* Main 3D request rails: Agent -> RevBus -> Policy -> Tools */}
                <g strokeLinecap="round">
                  {/* Agent -> RevBus */}
                  <line
                    x1={P_AGENT.x}
                    y1={P_AGENT.y}
                    x2={P_REVBUS.x}
                    y2={P_REVBUS.y}
                    stroke="rgba(125,211,252,0.28)"
                    strokeWidth="2"
                  />
                  {/* RevBus -> Policy */}
                  <line
                    x1={P_REVBUS.x}
                    y1={P_REVBUS.y}
                    x2={P_POLICY.x}
                    y2={P_POLICY.y}
                    stroke={revoked ? "rgba(248,113,113,0.32)" : "rgba(125,211,252,0.28)"}
                    strokeWidth="2"
                    strokeDasharray={revoked ? "5 5" : undefined}
                  />
                  {/* Policy -> Tools */}
                  <line
                    x1={P_POLICY.x}
                    y1={P_POLICY.y}
                    x2={P_TOOLS.x}
                    y2={P_TOOLS.y}
                    stroke="rgba(52,211,153,0.28)"
                    strokeWidth="2"
                  />

                  {/* Async off-hot-path NATS telemetry rails -> ClickHouse Audit */}
                  <path
                    d={`M ${P_REVBUS.x} ${P_REVBUS.y + 24} L ${P_REVBUS.x} ${P_REVBUS.y + 84} L ${P_AUDIT.x} ${P_AUDIT.y}`}
                    fill="none"
                    stroke="rgba(251,191,36,0.22)"
                    strokeWidth="1.5"
                    strokeDasharray="4 4"
                  />
                  <path
                    d={`M ${P_POLICY.x} ${P_POLICY.y + 24} L ${P_POLICY.x} ${P_POLICY.y + 72} L ${P_AUDIT.x + 22} ${P_AUDIT.y - 6}`}
                    fill="none"
                    stroke="rgba(251,191,36,0.22)"
                    strokeWidth="1.5"
                    strokeDasharray="4 4"
                  />
                </g>

                {/* 3D Isometric Blocks */}
                {/* 1. AI Agents */}
                <IsoBox
                  cx={P_AGENT.x}
                  cy={P_AGENT.y}
                  rx={54}
                  ry={27}
                  h={26}
                  topFill="#151924"
                  leftFill="#0D1018"
                  rightFill="#111520"
                  stroke="rgba(148,163,184,0.26)"
                  label="AI AGENTS"
                  sublabel="5m Ed25519"
                />

                {/* 2. RevBus + Verifier Gate */}
                <IsoBox
                  cx={P_REVBUS.x}
                  cy={P_REVBUS.y}
                  rx={58}
                  ry={29}
                  h={30}
                  topFill={revoked ? "#251117" : "#121B28"}
                  leftFill={revoked ? "#180A0E" : "#0B111A"}
                  rightFill={revoked ? "#1E0D12" : "#0F1622"}
                  stroke={revoked ? "rgba(248,113,113,0.68)" : "rgba(56,189,248,0.48)"}
                  label="REVBUS GATE"
                  sublabel={revoked ? "401 CUTOFF ON" : "0.17 µs verify"}
                  glowColor={revoked ? "#F87171" : "#38BDF8"}
                />

                {/* 3D Holographic Laser Shield Plane on RevBus Gate when Revoked */}
                <AnimatePresence>
                  {revoked && (
                    <motion.g
                      initial={{ opacity: 0, y: -14 }}
                      animate={{ opacity: 1, y: 0 }}
                      exit={{ opacity: 0, y: -10 }}
                      transition={{ duration: 0.22 }}
                    >
                      <polygon
                        points={`${P_REVBUS.x + 12},${P_REVBUS.y - 46} ${P_REVBUS.x + 56},${P_REVBUS.y - 24} ${P_REVBUS.x + 56},${P_REVBUS.y + 8} ${P_REVBUS.x + 12},${P_REVBUS.y - 14}`}
                        fill="rgba(248,113,113,0.22)"
                        stroke="rgba(248,113,113,0.85)"
                        strokeWidth="1.2"
                      />
                    </motion.g>
                  )}
                </AnimatePresence>

                {/* 3. Policy Guard */}
                <IsoBox
                  cx={P_POLICY.x}
                  cy={P_POLICY.y}
                  rx={58}
                  ry={29}
                  h={30}
                  topFill="#161524"
                  leftFill="#0D0C17"
                  rightFill="#12111E"
                  stroke="rgba(167,139,250,0.42)"
                  label="POLICY GUARD"
                  sublabel=".policy · 0 alloc"
                  glowColor="#A78BFA"
                />

                {/* 4. Protected Tools */}
                <IsoBox
                  cx={P_TOOLS.x}
                  cy={P_TOOLS.y}
                  rx={54}
                  ry={27}
                  h={26}
                  topFill={toolPulse ? "#122922" : "#111A18"}
                  leftFill="#0A110F"
                  rightFill="#0E1714"
                  stroke={toolPulse ? "rgba(52,211,153,0.85)" : "rgba(52,211,153,0.38)"}
                  label="TOOLS"
                  sublabel="refunds · git"
                  glowColor="#34D399"
                />

                {/* 5. ClickHouse Audit Sink (stacked 3D disc look) */}
                <g>
                  <IsoBox
                    cx={P_AUDIT.x}
                    cy={P_AUDIT.y + 14}
                    rx={62}
                    ry={28}
                    h={14}
                    topFill="#16140F"
                    leftFill="#0E0D0A"
                    rightFill="#12100C"
                    stroke="rgba(251,191,36,0.25)"
                    label=""
                    sublabel=""
                  />
                  <IsoBox
                    cx={P_AUDIT.x}
                    cy={P_AUDIT.y}
                    rx={62}
                    ry={28}
                    h={15}
                    topFill={auditPulse ? "#282011" : "#19150E"}
                    leftFill="#100D09"
                    rightFill="#15110B"
                    stroke={auditPulse ? "rgba(251,191,36,0.88)" : "rgba(251,191,36,0.42)"}
                    label="CLICKHOUSE"
                    sublabel="90d SQL audit"
                    glowColor="#FBBF24"
                  />
                </g>

                {/* Async NATS label */}
                <text
                  x="216"
                  y="272"
                  fill="rgba(251,191,36,0.55)"
                  fontSize="9"
                  fontFamily="ui-monospace, SFMono-Regular, Menlo, monospace"
                >
                  NATS async
                </text>

                {/* Live Animated 3D Request Packets + Off-Path Audit Sparks */}
                {packets.map((pkt) => {
                  const isRevoked = pkt.outcome === "revoked";
                  const isDenied = pkt.outcome === "policy_deny";
                  const color = isRevoked
                    ? "#F87171"
                    : isDenied
                      ? "#FBBF24"
                      : "#34D399";

                  const xFrames = isRevoked
                    ? [P_AGENT.x, P_REVBUS.x - 10, P_REVBUS.x - 18]
                    : isDenied
                      ? [P_AGENT.x, P_REVBUS.x, P_POLICY.x - 8, P_POLICY.x - 16]
                      : [P_AGENT.x, P_REVBUS.x, P_POLICY.x, P_TOOLS.x];

                  const yFrames = isRevoked
                    ? [P_AGENT.y - 8, P_REVBUS.y - 10, P_REVBUS.y - 26]
                    : isDenied
                      ? [P_AGENT.y - 8, P_REVBUS.y - 8, P_POLICY.y - 10, P_POLICY.y - 28]
                      : [P_AGENT.y - 8, P_REVBUS.y - 8, P_POLICY.y - 8, P_TOOLS.y - 8];

                  const auditOrigin = isRevoked ? P_REVBUS : P_POLICY;

                  return (
                    <g key={pkt.id}>
                      {/* Main glowing request packet riding the 3D rail */}
                      <motion.g
                        initial={{ x: xFrames[0], y: yFrames[0], opacity: 0 }}
                        animate={{
                          x: xFrames,
                          y: yFrames,
                          opacity: [0, 1, 1, 0],
                        }}
                        transition={{
                          duration: isRevoked ? 1.15 : isDenied ? 1.55 : 1.9,
                          ease: "easeInOut",
                        }}
                      >
                        <circle
                          r="6.5"
                          fill={color}
                          opacity="0.24"
                        />
                        <circle
                          r="3.6"
                          fill={color}
                          stroke="#FFFFFF"
                          strokeWidth="0.9"
                        />
                        <text
                          x="0"
                          y="-10"
                          textAnchor="middle"
                          fill={color}
                          fontSize="8.5"
                          fontWeight="600"
                          fontFamily="ui-monospace, SFMono-Regular, Menlo, monospace"
                        >
                          {isRevoked ? "401" : isDenied ? "403" : pkt.action.split(".")[0]}
                        </text>
                      </motion.g>

                      {/* Off-hot-path telemetry spark dropping into ClickHouse Audit */}
                      <motion.circle
                        r="3"
                        fill="#FBBF24"
                        initial={{
                          cx: auditOrigin.x,
                          cy: auditOrigin.y + 24,
                          opacity: 0,
                        }}
                        animate={{
                          cx: [auditOrigin.x, auditOrigin.x, P_AUDIT.x],
                          cy: [auditOrigin.y + 24, auditOrigin.y + 78, P_AUDIT.y - 4],
                          opacity: [0, 1, 1, 0],
                        }}
                        transition={{
                          delay: isRevoked ? 0.55 : 1.05,
                          duration: 0.72,
                          ease: "easeOut",
                        }}
                      />
                    </g>
                  );
                })}
              </svg>

              {/* Compact Interactive Controls Footer inside Stage */}
              <div className="mt-2 flex flex-wrap items-center justify-between gap-3 border-t border-white/[0.06] px-3 pt-3.5 sm:px-4">
                <div className="flex items-center gap-2 font-mono text-[11px] text-[#7D8596]">
                  <span
                    className={cn(
                      "size-1.5 rounded-full",
                      revoked ? "bg-revoke" : "bg-allow",
                    )}
                  />
                  <span>
                    {revoked
                      ? "outreach-4 severed · 50/50 nodes"
                      : "50/50 edge verifiers synced"}
                  </span>
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={handleInjectViolation}
                    className="inline-flex items-center gap-1.5 rounded-lg border border-white/[0.1] bg-white/[0.04] px-3 py-1.5 font-mono text-[11.5px] text-[#CBD5E1] transition-colors hover:border-white/[0.2] hover:bg-white/[0.08] hover:text-white"
                  >
                    <Zap className="size-3 text-amber-300" aria-hidden="true" />
                    Test deny
                  </button>

                  <button
                    type="button"
                    role="switch"
                    aria-checked={revoked}
                    onClick={handleToggleRevoke}
                    className={cn(
                      "inline-flex items-center gap-1.5 rounded-lg border px-3 py-1.5 font-mono text-[11.5px] font-medium transition-all",
                      revoked
                        ? "border-white/[0.15] bg-white/[0.08] text-white hover:bg-white/[0.12]"
                        : "border-revoke/40 bg-revoke/15 text-[#FCA5A5] hover:bg-revoke/25",
                    )}
                  >
                    <ShieldAlert className="size-3.5" aria-hidden="true" />
                    {revoked ? "Restore outreach-4" : "Revoke outreach-4"}
                  </button>
                </div>
              </div>
            </div>
          </div>

          {/* Right: Borderless Live ClickHouse Audit Stream */}
          <div className="lg:col-span-5">
            <div className="mb-3 flex items-center justify-between px-1">
              <span className="font-mono text-[11.5px] text-[#666F82]">
                clickhouse · audit_events
              </span>
              <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-amber-300/80">
                <span className="size-1.5 rounded-full bg-amber-300" />
                streaming
              </span>
            </div>

            <div
              className="h-[268px] overflow-hidden"
              style={{
                maskImage:
                  "linear-gradient(to bottom, black 68%, rgba(0,0,0,0.3) 90%, transparent 100%)",
                WebkitMaskImage:
                  "linear-gradient(to bottom, black 68%, rgba(0,0,0,0.3) 90%, transparent 100%)",
              }}
            >
              <ul className="space-y-2">
                {rows.map((row, idx) => (
                  <li
                    key={row.id}
                    className={cn(
                      "flex items-center justify-between gap-2.5 rounded-xl border px-3.5 py-2.5 font-mono text-[11.5px] transition-colors",
                      idx === 0
                        ? "border-white/[0.11] bg-[#0F1117] text-white"
                        : "border-white/[0.045] bg-[#090A0D] text-white/65",
                    )}
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <span
                        className={cn(
                          "size-1.5 shrink-0 rounded-full",
                          row.status === "allow" ? "bg-allow" : "bg-revoke",
                        )}
                      />
                      <span className="tabular hidden text-[10.5px] text-white/30 sm:inline">
                        {row.time}
                      </span>
                      <span className="truncate">{row.action}</span>
                      <span className="truncate text-[10.5px] text-white/35">
                        {row.actor}
                      </span>
                    </div>
                    <span
                      className={cn(
                        "tabular shrink-0 text-[10.5px]",
                        row.status === "allow" ? "text-white/45" : "text-revoke/95",
                      )}
                    >
                      {row.meta}
                    </span>
                  </li>
                ))}
              </ul>
            </div>

            <div className="mt-6 grid grid-cols-1 gap-5 sm:grid-cols-2 lg:grid-cols-1">
              <div>
                <h3 className="font-display text-[16px] font-medium tracking-[-0.015em] text-white">
                  Non-blocking SQL audit
                </h3>
                <p className="mt-1 text-[13.5px] leading-[1.6] text-[#7D8596]">
                  Every allow, policy deny, and revocation streams over NATS into ClickHouse with 90-day compliance history.
                </p>
              </div>
              <div>
                <h3 className="font-display text-[16px] font-medium tracking-[-0.015em] text-white">
                  Fail-closed fleet cutoff
                </h3>
                <p className="mt-1 text-[13.5px] leading-[1.6] text-[#7D8596]">
                  Cut any compromised agent across every verifier in under 8 ms; stale nodes reject automatically with 503.
                </p>
              </div>
            </div>
          </div>
        </div>
      </div>
    </section>
  );
};
