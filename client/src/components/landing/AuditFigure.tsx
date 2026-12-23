import { useId, useState, type CSSProperties } from "react";
import { cn } from "@/lib/utils";
import { proj, S, type P3 } from "./isoMath";
import { Figure, Move, Slab } from "./lineParts";
import { BLUE, cardPath, facePath, GREY, LIT, RED, risePath, type Rect } from "./slabMath";

const BOX: Rect = { x: 0, y: 0, w: 4.4, d: 6.6, r: 0.35 };
const HOLE: Rect = { x: 0.22, y: 0.22, w: 3.96, d: 6.16, r: 0.2 };
const BOX_H = 1.5;
const CARD = { x: 0.5, w: 3.4, h: 2, z: 0.12 };
const COUNT = 12;
const GAP = 0.48;
const LIFT = 1.3;

const at = (i: number) => 0.6 + i * GAP;
const line = (x0: number, x1: number, y: number, z: number) => {
  const [ax, ay] = proj([x0, y, z] as P3);
  const [bx, by] = proj([x1, y, z] as P3);
  return `M${ax.toFixed(1)} ${ay.toFixed(1)}L${bx.toFixed(1)} ${by.toFixed(1)}`;
};

const Card = ({ i, tone }: { i: number; tone: "plain" | "lit" | "red" }) => {
  const y = at(i);
  const skin = { plain: { line: "#4A5568", face: "#0B0E13", ink: "#39414E" }, lit: { line: LIT.line, face: "#4F93D3", ink: "#D8ECFC" }, red: { line: RED.line, face: RED.top, ink: "#FDA4AF" } }[tone];
  const head = CARD.z + CARD.h;
  return (
    <g strokeLinejoin="round" strokeLinecap="round">
      <path d={cardPath(CARD.x, CARD.w, y - 0.07, CARD.z, CARD.h, 0.18)} fill={skin.face} stroke={skin.line} />
      <path d={cardPath(CARD.x, CARD.w, y, CARD.z, CARD.h, 0.18)} fill={skin.face} stroke={skin.line} style={{ transition: "fill .3s, stroke .3s" }} />
      <path
        d={line(CARD.x + 0.35, CARD.x + 1.5, y, head - 0.36) + line(CARD.x + 2.55, CARD.x + 3.05, y, head - 0.36)}
        stroke={skin.ink}
        strokeWidth={3}
      />
      <path d={line(CARD.x + 0.35, CARD.x + 2.6, y, head - 0.78) + line(CARD.x + 0.35, CARD.x + 2.0, y, head - 1.12)} stroke={skin.ink} strokeWidth={1.5} />
    </g>
  );
};

/** Sample decisions, back of the drawer first. `card` is where each one sits. */
const RECORDS = [
  { card: 2, agent: "Support", call: "Refund $1,420", ok: false },
  { card: 4, agent: "Scheduler", call: "Create event", ok: true },
  { card: 6, agent: "Code review", call: "Push to main", ok: false },
  { card: 8, agent: "Support", call: "Refund $48", ok: true },
];

/** The drawer's own frame. The labels sit to its right, past the edge of the drawing. */
const VIEW = { x: -262, y: -125, w: 440, h: 375 };
const labelY = (k: number) => 6 + k * 60;

/** From the rim beside a card, along and across to its label. */
const Leader = ({ k, on }: { k: number; on: boolean }) => {
  const { card, ok } = RECORDS[k];
  const [x, y] = proj([BOX.w - 0.11, at(card), BOX_H] as P3);
  const stroke = !on ? "rgba(255,255,255,0.22)" : ok ? LIT.top : RED.line;
  return (
    <g className="transition-colors">
      <path d={`M${x} ${y}H128L172 ${labelY(k)}H200`} fill="none" stroke={stroke} strokeLinejoin="round" />
      <circle cx={x} cy={y} r={2.5} fill={on ? stroke : "rgba(255,255,255,0.55)"} />
    </g>
  );
};

/** A drawer of decisions. Each record is wired to its card; picking one pulls the card up. */
export const AuditFigure = () => {
  const id = useId();
  const [picked, setPicked] = useState(6);
  const record = RECORDS.find((r) => r.card === picked);
  return (
    <div className="relative">
      <div className="mx-auto w-[78%] sm:mx-0 sm:w-[63%] [&>svg]:overflow-visible">
        <Figure
          viewBox={`${VIEW.x} ${VIEW.y} ${VIEW.w} ${VIEW.h}`}
          loop={4.5}
          label="A drawer of cards, one for each decision Katana makes. New cards keep being filed at the front, and the record you picked is lifted out."
        >
          <Slab rect={BOX} z={0} h={BOX_H} skin={GREY} seams />
          <path d={facePath(HOLE, BOX_H)} fill="#040507" stroke={GREY.soft} />
          <clipPath id={id}>
            <path d={facePath(HOLE, BOX_H)} />
            <path d={risePath(HOLE, BOX_H, 6)} />
          </clipPath>
          <g clipPath={`url(#${id})`}>
            {Array.from({ length: COUNT }, (_, i) => (
              <g
                key={i}
                className="transition-transform duration-500 ease-[cubic-bezier(0.22,1,0.36,1)] motion-reduce:transition-none"
                style={{ transform: `translateY(${i === picked ? -LIFT * S : 0}px)` } as CSSProperties}
              >
                <Card i={i} tone={i !== picked ? "plain" : record?.ok ? "lit" : "red"} />
              </g>
            ))}
            <Move name="card-file" at={0.9}>
              <Card i={COUNT - 1} tone="lit" />
            </Move>
          </g>
          {/* A label holder on the drawer front */}
          <path d={cardPath(1.5, 1.4, BOX.d, 0.5, 0.5, 0.1)} fill={BLUE.top} stroke={BLUE.line} />
          <g className="max-sm:hidden">
            {RECORDS.map((r, k) => (
              <Leader key={r.card} k={k} on={r.card === picked} />
            ))}
          </g>
        </Figure>
      </div>

      <ul className="grid grid-cols-2 gap-x-2 max-sm:mt-3 max-sm:px-1 sm:contents">
        {RECORDS.map((r, k) => {
          const on = picked === r.card;
          return (
            <li
              key={r.card}
              className="sm:absolute sm:left-[67%] sm:top-[var(--y)] sm:-translate-y-1/2"
              style={{ "--y": `${(((labelY(k) - VIEW.y) / VIEW.h) * 100).toFixed(2)}%` } as CSSProperties}
            >
              <button
                type="button"
                aria-pressed={on}
                onClick={() => setPicked(r.card)}
                className="group w-full whitespace-nowrap rounded-md px-2 py-1 text-left leading-[1.3] max-sm:py-2"
              >
                <span className={cn("block text-[14px] font-medium transition-colors", on ? "text-white" : "text-white/65 group-hover:text-white")}>
                  {r.call}
                </span>
                <span className="block text-[13px] text-[#7D8596]">
                  {r.agent},{" "}
                  <span className={cn("transition-colors", on && (r.ok ? "text-[#7DB8F0]" : "text-[#FDA4AF]"))}>{r.ok ? "allowed" : "refused"}</span>
                </span>
              </button>
            </li>
          );
        })}
      </ul>
    </div>
  );
};
