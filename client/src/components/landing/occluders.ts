// Things in front of the grid (the verifier box) register their outline here, in viewport
// pixels; GridLight erases its light inside them, so the light passes behind, not over.
export const occluders = new Set<() => [number, number][] | null>();
