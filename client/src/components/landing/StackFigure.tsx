import { proj, S, type P3 } from "./isoMath";
import { Callout, Figure, Mark, Move, Slab } from "./lineParts";
import { BLUE, facePath, GREY, LIT, RED, REPLY, sidePath, type Rect } from "./slabMath";

const PLATE: Rect = { x: 0, y: 0, w: 7.2, d: 4.8, r: 0.45 };
const TOOL_H = 0.6;
const PAD_H = 0.1;
const KATANA_Z = 2.95;
const KATANA_H = 0.24;
const KATANA_TOP = KATANA_Z + KATANA_H;
const AGENT_Z = 5.6;
const AGENT_H = 0.12;
const AGENT_TOP = AGENT_Z + AGENT_H;
const TILE = 0.56;
const TILE_H = 0.11;

const LOOP = 8.4;
const COLS = 7;
const REFUSED = new Set([4, 9]);

/** Two rows of slots along the front, where the layers above don't hide them. */
const LANES = Array.from({ length: COLS * 2 }, (_, i) => ({
  x: 0.42 + (i % COLS) * 0.97,
  y: i < COLS ? 3.24 : 4.02,
  ok: !REFUSED.has(i),
  // Steps of 5 through 14 lanes spread the traffic so neighbours never move together.
  at: (((i * 5) % (COLS * 2)) * LOOP) / (COLS * 2),
}));

type Lane = (typeof LANES)[number];
const tile = ({ x, y }: Lane, grow = 0): Rect => ({
  x: x - grow,
  y: y - grow,
  w: TILE + grow * 2,
  d: TILE + grow * 2,
  r: 0.14 + grow,
});
const pill = (x: number, y: number, w: number, d = 0.24): Rect => ({ x, y, w, d, r: d / 2 });
const corner = (z: number) => proj([PLATE.w - 0.13, 0.13, z] as P3);

export const StackFigure = () => (
  <Figure
    viewBox="-205 -262 640 552"
    loop={LOOP}
    vars={{
      "--label": "22px",
      "--upper": `${-(AGENT_Z - KATANA_TOP - TILE_H) * S}px`,
      "--lower": `${(KATANA_Z - TOOL_H - PAD_H - TILE_H) * S}px`,
    }}
    label="Three layers. Your agents are on top, Katana is in the middle and your tools are at the bottom. Many requests fall through Katana’s slots to the tools, and replies come back up. Refused requests turn red and stop at Katana."
  >
    {/* Your tools */}
    <Slab rect={PLATE} z={0} h={TOOL_H} skin={GREY} seams />
    {[0.65, 1.2, 1.75, 2.3].map((y) => (
      <Mark key={y} rect={pill(5.5, y, 1)} z={TOOL_H} stroke={GREY.soft} />
    ))}
    {LANES.map((l, i) => (
      <g key={i}>
        <Slab rect={tile(l, 0.08)} z={TOOL_H} h={PAD_H} skin={GREY} />
        {l.ok && (
          <Move name="pad-lit" at={l.at}>
            <Slab rect={tile(l, 0.08)} z={TOOL_H} h={PAD_H} skin={{ line: LIT.top, top: "#123D6E", side: "#0E335F" }} />
          </Move>
        )}
      </g>
    ))}

    {/* Between Katana and the tools */}
    {LANES.map(
      (l, i) =>
        l.ok && (
          <g key={i}>
            <Move name="ask-lower" at={l.at}>
              <Slab rect={tile(l)} z={KATANA_Z - TILE_H} h={TILE_H} skin={LIT} />
            </Move>
            <Move name="reply-lower" at={l.at}>
              <Slab rect={tile(l)} z={KATANA_Z - TILE_H} h={TILE_H} skin={REPLY} />
            </Move>
          </g>
        ),
    )}

    {/* Katana: a rule at the back, seen through the frame, and the slots at the front */}
    <Slab rect={PLATE} z={KATANA_Z} h={KATANA_H} skin={BLUE} seams />
    <Mark rect={pill(0.95, 0.24, 0.7)} z={KATANA_TOP} stroke={BLUE.line} fill="#154274" />
    <Mark rect={pill(1.9, 0.24, 1.9)} z={KATANA_TOP} stroke={BLUE.line} />
    {LANES.map((l, i) => (
      <g key={i}>
        <Mark rect={tile(l, 0.08)} z={KATANA_TOP} stroke={BLUE.line} fill="#051223" />
        <Move name={l.ok ? "slot-lit" : "slot-refused"} at={l.at}>
          <Mark rect={tile(l, 0.08)} z={KATANA_TOP} stroke={l.ok ? LIT.line : RED.line} fill={l.ok ? "#2B6BAA" : "#2A1018"} />
        </Move>
      </g>
    ))}

    {/* Between the agents and Katana */}
    {LANES.map((l, i) => (
      <g key={i}>
        <Move name={l.ok ? "ask-upper" : "ask-refused"} at={l.at}>
          <Slab rect={tile(l)} z={KATANA_TOP} h={TILE_H} skin={LIT} />
          {!l.ok && (
            <Move name="ask-red" at={l.at}>
              <Slab rect={tile(l)} z={KATANA_TOP} h={TILE_H} skin={RED} />
            </Move>
          )}
        </Move>
        {l.ok && (
          <Move name="reply-upper" at={l.at}>
            <Slab rect={tile(l)} z={KATANA_TOP} h={TILE_H} skin={REPLY} />
          </Move>
        )}
      </g>
    ))}

    {/* Your agents: an open frame, so Katana shows through it */}
    <g stroke={GREY.line} strokeLinejoin="round">
      <path d={sidePath(PLATE, AGENT_Z, AGENT_H)} fill={GREY.side} />
      <path
        d={facePath(PLATE, AGENT_TOP) + facePath({ x: 0.4, y: 0.9, w: 6.4, d: 1.98, r: 0.25 }, AGENT_TOP)}
        fill={GREY.top}
        fillRule="evenodd"
      />
    </g>
    <Mark rect={pill(0.5, 0.34, 0.26)} z={AGENT_TOP} stroke={GREY.line} />
    <Mark rect={pill(1.0, 0.34, 2.2, 0.26)} z={AGENT_TOP} stroke={GREY.soft} />
    {LANES.map((l, i) => (
      <Mark key={i} rect={tile(l)} z={AGENT_TOP} stroke={GREY.soft} />
    ))}

    <Callout at={corner(AGENT_TOP)} to="right">
      Your agents
    </Callout>
    <Callout at={corner(KATANA_TOP)} to="right" strong>
      Katana
    </Callout>
    <Callout at={corner(TOOL_H)} to="right">
      Your tools
    </Callout>
  </Figure>
);
