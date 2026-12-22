import { Box, Flat, Label, Path } from "./iso";
import { LINE_SOFT, proj, type P3 } from "./isoMath";

/** Fit a viewBox around world points, with room above for labels. */
const viewBox = (corners: P3[], padX = 24, padTop = 70, padBottom = 64) => {
  const xs = corners.map((c) => proj(c)[0]);
  const ys = corners.map((c) => proj(c)[1]);
  const x0 = Math.min(...xs) - padX;
  const y0 = Math.min(...ys) - padTop;
  const w = Math.max(...xs) - x0 + padX;
  const h = Math.max(...ys) - y0 + padBottom;
  return `${x0.toFixed(0)} ${y0.toFixed(0)} ${w.toFixed(0)} ${h.toFixed(0)}`;
};

/** FIG_01: the whole system on one plate. The token is the only thing in colour. */
export const FigSystem = () => {
  const plate: P3 = [12.6, 5.4, 0.22];
  return (
    <svg
      viewBox={viewBox([
        [0, 0, 0],
        [plate[0], 0, 0],
        [0, plate[1], -plate[2]],
        [plate[0], plate[1], -plate[2]],
        [0, 0, 1.6],
      ])}
      className="h-auto w-full"
      role="img"
      aria-label="A user's grant goes to an agent, which gets a short-lived token, which a verifier checks before the tool runs. A revocation feed runs to the verifier."
    >
      {/* Plate */}
      <Box at={[0, 0, -plate[2]]} size={plate} />

      {/* The route a request takes, drawn on the plate */}
      <Path through={[[3.2, 3.0, 0], [4.0, 3.0, 0]]} stroke={LINE_SOFT} dash="3 4" />
      <Path through={[[5.6, 3.0, 0], [8.0, 3.0, 0]]} stroke={LINE_SOFT} dash="3 4" />
      <Path through={[[9.9, 3.0, 0], [10.6, 3.0, 0]]} stroke={LINE_SOFT} dash="3 4" />

      {/* Grant: a thin card with its fields */}
      <Box at={[0.8, 2.2, 0]} size={[2.4, 1.6, 0.1]} />
      {[2.6, 3.0, 3.4].map((y) => (
        <Path key={y} through={[[1.1, y, 0.1], [y === 2.6 ? 2.9 : 2.3, y, 0.1]]} stroke={LINE_SOFT} />
      ))}

      {/* Agent: a cube with a screen on its face */}
      <Box at={[4.0, 2.0, 0]} size={[1.6, 1.6, 1.6]} />
      <Path
        through={[
          [4.3, 3.6, 0.45],
          [5.3, 3.6, 0.45],
          [5.3, 3.6, 1.3],
          [4.3, 3.6, 1.3],
          [4.3, 3.6, 0.45],
        ]}
        stroke={LINE_SOFT}
      />

      {/* Token: floating over the route, its footprint dashed on the plate */}
      <Flat points={[[7.0, 2.6], [7.9, 2.6], [7.9, 3.5], [7.0, 3.5]]} z={0} stroke={LINE_SOFT} dash="2 3" />
      <Path through={[[7.45, 3.05, 0], [7.45, 3.05, 1.1]]} stroke={LINE_SOFT} dash="2 3" />
      <Box at={[7.0, 2.6, 1.1]} size={[0.9, 0.9, 0.12]} tone="blue" stroke="rgba(160,205,245,0.75)" />

      {/* Verifier: a low block with cooling slots */}
      <Box at={[8.4, 1.8, 0]} size={[1.9, 2.0, 0.9]} />
      {[2.25, 2.6, 2.95, 3.3].map((y) => (
        <Path key={y} through={[[8.7, y, 0.9], [10.0, y, 0.9]]} stroke={LINE_SOFT} />
      ))}

      {/* Tool */}
      <Box at={[10.9, 2.1, 0]} size={[1.3, 1.3, 1.3]} />

      {/* Revocation feed along the front edge, with a drop to the verifier */}
      <Path through={[[9.35, 3.8, 0], [9.35, 4.55, 0]]} stroke={LINE_SOFT} dash="2 3" />
      <Box at={[5.4, 4.55, 0]} size={[6.8, 0.32, 0.18]} />

      <Label at={[2.0, 3.0, 0.1]} clear={[0.8, 2.2, 0.1]}>GRANT</Label>
      <Label at={[4.8, 2.8, 1.6]} clear={[4.0, 2.0, 1.6]}>AGENT</Label>
      <Label at={[7.45, 3.05, 1.22]} clear={[7.0, 2.6, 1.22]}>TOKEN</Label>
      <Label at={[9.35, 2.8, 0.9]} clear={[8.4, 1.8, 0.9]}>VERIFIER</Label>
      <Label at={[11.55, 2.75, 1.3]} clear={[10.9, 2.1, 1.3]}>TOOL</Label>
      <Label at={[11.0, 4.87, 0]} clear={[12.6, 5.4, -0.22]} below>
        REVOCATION FEED
      </Label>
    </svg>
  );
};
