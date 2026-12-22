export const BLADE_VERT_SRC = `
  attribute vec2 a_pos;
  varying vec2 v_uv;
  void main() {
    v_uv = a_pos * 0.5 + 0.5;
    gl_Position = vec4(a_pos, 0.0, 1.0);
  }
`;

export type BladeVariant = "hero" | "integrate" | "closing" | "auth";

interface BladePreset {
  deep: [number, number, number];
  mid: [number, number, number];
  frost: [number, number, number];
  fresnel: [number, number, number];
  angleDeg: number;
  ribsPerHeight: number;
  halfSize: number;
  turn: [number, number];
  time: number;
  driftAmp: number;
}

const PRESETS: Record<BladeVariant, BladePreset> = {
  // Approved live Hero palette & geometry — DO NOT ALTER
  hero: {
    deep: [0.018, 0.082, 0.205],
    mid: [0.082, 0.265, 0.515],
    frost: [0.46, 0.715, 0.915],
    fresnel: [0.26, 0.64, 0.92],
    angleDeg: 42.0,
    ribsPerHeight: 8.0,
    halfSize: 3.85,
    turn: [0.14, -0.18],
    time: 4.2,
    driftAmp: 0.72,
  },
  // Integrate frame: Glacial Teal-Cyan, wider spread-out ribbons at a lower diagonal
  integrate: {
    deep: [0.01, 0.13, 0.165],
    mid: [0.048, 0.37, 0.435],
    frost: [0.42, 0.87, 0.89],
    fresnel: [0.24, 0.84, 0.86],
    angleDeg: 26.0,
    ribsPerHeight: 5.4,
    halfSize: 5.35,
    turn: [-0.28, 0.36],
    time: 8.8,
    driftAmp: 0.95,
  },
  // Closing horizon: Deep Indigo-Amethyst, panoramic spread-out opposing diagonal
  closing: {
    deep: [0.072, 0.032, 0.205],
    mid: [0.235, 0.118, 0.54],
    frost: [0.68, 0.58, 0.97],
    fresnel: [0.58, 0.46, 0.96],
    angleDeg: -22.0,
    ribsPerHeight: 4.8,
    halfSize: 5.75,
    turn: [0.34, -0.44],
    time: 14.6,
    driftAmp: 1.05,
  },
  // Auth / 404: Deep Emerald-Slate, tall architectural spread
  auth: {
    deep: [0.012, 0.125, 0.105],
    mid: [0.055, 0.345, 0.275],
    frost: [0.42, 0.86, 0.72],
    fresnel: [0.24, 0.82, 0.66],
    angleDeg: 58.0,
    ribsPerHeight: 5.9,
    halfSize: 4.95,
    turn: [0.22, 0.31],
    time: 6.4,
    driftAmp: 0.85,
  },
};

const vec3Str = ([r, g, b]: [number, number, number]) =>
  `vec3(${r.toFixed(3)}, ${g.toFixed(3)}, ${b.toFixed(3)})`;

export function buildBladeFragSrc(variant: BladeVariant = "hero"): string {
  const p = PRESETS[variant];
  return `
  precision highp float;

  varying vec2 v_uv;
  uniform vec2 u_res;
  uniform float u_time;
  uniform vec2 u_turn;
  uniform float u_scale;
  uniform float u_driftAmp;

  const float PI = 3.14159265359;

  float hash12(vec2 p) {
    vec3 p3 = fract(vec3(p.xyx) * 0.1031);
    p3 += dot(p3, p3.yzx + 33.33);
    return fract((p3.x + p3.y) * p3.z);
  }

  vec2 coldAirWave(vec2 p, float t) {
    float a = cos(p.x * 0.83 * 2.0 * PI + t * 0.7) * 1.3;
    float b = cos(p.y * 0.71 * 2.0 * PI - t * 0.6) * 1.3;
    return vec2(
      cos(p.y * 2.0 * PI + a + t),
      cos(p.x * 2.0 * PI + b - t * 0.9 + 2.0)
    );
  }

  float ribRefract(float d, float curvature, float ior, float thickness, float distanceBehind) {
    float sinI = clamp(d * curvature, -0.995, 0.995);
    float sinI2 = sinI * sinI;
    float cosI = sqrt(max(1.0 - sinI2, 0.0001));
    float invIor = 1.0 / ior;
    float cosT = sqrt(max(1.0 - invIor * invIor * sinI2, 0.0001));
    float k = invIor * cosI - cosT;
    float rx = k * sinI;
    float rz = k * cosI - invIor;
    float exitSin = clamp(rx * ior, -0.98, 0.98);
    float exitCos = sqrt(max(1.0 - exitSin * exitSin, 0.0001));
    return (rx / max(-rz, 0.001)) * thickness + (exitSin / exitCos) * distanceBehind;
  }

  mat3 transpose3(mat3 m) {
    return mat3(
      m[0][0], m[1][0], m[2][0],
      m[0][1], m[1][1], m[2][1],
      m[0][2], m[1][2], m[2][2]
    );
  }

  mat3 rotXYZ(float rx, float ry) {
    float cx = cos(rx), sx = sin(rx);
    float cy = cos(ry), sy = sin(ry);
    mat3 mx = mat3(
      1.0, 0.0, 0.0,
      0.0,  cx, -sx,
      0.0,  sx,  cx
    );
    mat3 my = mat3(
       cy, 0.0, sy,
      0.0, 1.0, 0.0,
      -sy, 0.0, cy
    );
    return mx * my;
  }

  vec4 intersectBox(vec3 ro, vec3 rd, float halfSize, out vec3 hitNormal) {
    vec3 invRd = 1.0 / rd;
    vec3 t0 = (-vec3(halfSize) - ro) * invRd;
    vec3 t1 = ( vec3(halfSize) - ro) * invRd;
    vec3 tmin = min(t0, t1);
    vec3 tmax = max(t0, t1);

    float tNear = max(max(tmin.x, tmin.y), tmin.z);
    float tFar  = min(min(tmax.x, tmax.y), tmax.z);

    hitNormal = vec3(0.0, 0.0, 1.0);
    if (tFar < max(tNear, 0.0)) {
      return vec4(-1.0);
    }

    vec3 eps = vec3(0.0001);
    vec3 s = step(vec3(tNear) - eps, tmin);
    hitNormal = -sign(rd) * s;
    float lenN = length(hitNormal);
    hitNormal = lenN > 0.0 ? hitNormal / lenN : vec3(0.0, 0.0, 1.0);

    vec3 hitPos = ro + rd * tNear;
    return vec4(hitPos, tNear);
  }

  vec3 sampleScene(vec2 uv, float phase, mat3 invRot, mat3 fwdRot) {
    vec3 bgCol = vec3(0.016, 0.019, 0.026);

    if (uv.x < -0.15 || uv.x > 1.15 || uv.y < -0.15 || uv.y > 1.15) {
      return bgCol;
    }

    float aspect = u_res.x / max(u_res.y, 1.0);
    vec2 ndc = uv * 2.0 - 1.0;
    float tanHalfFov = tan(radians(35.0) * 0.5);
    vec3 rayDirW = normalize(vec3(ndc.x * aspect * tanHalfFov, ndc.y * tanHalfFov, -1.0));
    vec3 rayOrigW = vec3(0.0, 0.0, 16.54);

    vec3 cubeCenter = vec3(0.0, 0.0, -9.0);
    vec3 roL = invRot * (rayOrigW - cubeCenter);
    vec3 rdL = invRot * rayDirW;

    float halfSize = ${p.halfSize.toFixed(2)} * max(u_scale, 0.001);
    vec3 localNormal;
    vec4 hit = intersectBox(roL, rdL, halfSize, localNormal);
    if (hit.w < 0.0) {
      return bgCol;
    }

    vec3 hitPosL = hit.xyz;
    vec3 hitPosW = fwdRot * hitPosL + cubeCenter;
    vec3 normalW = normalize(fwdRot * localNormal);

    vec2 faceUv;
    vec3 absN = abs(localNormal);
    if (absN.z > 0.5) {
      faceUv = hitPosL.xy / (2.0 * halfSize) + 0.5;
    } else if (absN.x > 0.5) {
      faceUv = hitPosL.zy / (2.0 * halfSize) + 0.5;
    } else {
      faceUv = hitPosL.xz / (2.0 * halfSize) + 0.5;
    }

    vec2 gUv = (faceUv - 0.5) * 0.96 + 0.5;
    float w1 = sin(gUv.x * 3.0 + phase);
    float w2 = sin(gUv.x * sin(phase) + gUv.y * 5.0 * cos(phase) + phase);
    float sx = gUv.x * 0.3 - 0.5 + sin(phase);
    float sy = gUv.y * 0.3 - 0.5 + cos(phase * 0.5);
    float w3 = cos(sqrt(sx * sx + sy * sy + 1.0) * 18.0 + phase);
    float band = clamp((w1 + w2 + w3) / 6.0 + 0.5, 0.0, 1.0);

    vec3 cDeep  = ${vec3Str(p.deep)};
    vec3 cMid   = ${vec3Str(p.mid)};
    vec3 cFrost = ${vec3Str(p.frost)};

    vec3 surf = mix(
      mix(cDeep, cMid, clamp(band * 2.0, 0.0, 1.0)),
      cFrost,
      clamp(band * 2.0 - 1.0, 0.0, 1.0)
    );
    surf = pow(max(surf, 0.0), vec3(1.75));

    vec3 lightPos = vec3(-4.5, 5.0, 1.0);
    vec3 toLight = lightPos - hitPosW;
    float dist = length(toLight);
    float ndotl = max(dot(normalW, toLight / max(dist, 0.001)), 0.0);
    float atten = 1.0 / (pow(dist / 7.2, 2.0) + 1.0);
    float lighting = ndotl * 3.8 * atten + 0.24;

    return surf * lighting;
  }

  void main() {
    vec2 res = u_res;
    float aspect = res.x / max(res.y, 1.0);
    vec2 s = (v_uv - 0.5) * res;

    float ribs = ${p.ribsPerHeight.toFixed(2)} * aspect;
    float ribWidth = res.x / ribs;

    float angleRad = radians(${p.angleDeg.toFixed(1)});
    vec2 kDir = vec2(cos(angleRad), sin(angleRad));
    vec2 eDir = vec2(-kDir.y, kDir.x);

    float proj = dot(s, kDir) / ribWidth;
    float d = fract(proj) * 2.0 - 1.0;

    float disp = ribRefract(d, 1.0, 1.48, 2.0, 0.25) * ribWidth;

    float driftTime = u_time * 0.42;
    vec2 hNorm = s / max(res.y, 1.0);
    vec2 wave = (
      coldAirWave(hNorm * 0.6, driftTime * 0.17) * 0.65 +
      coldAirWave(hNorm * 1.7 + 5.0, driftTime * 0.41) * 0.35
    ) * (1.55 * u_driftAmp);
    vec2 distOffset = wave * ribWidth * 0.42;

    vec2 scCell = floor(gl_FragCoord.xy / 1.5);
    vec2 scatter = vec2(
      hash12(scCell) - hash12(scCell + 19.3),
      hash12(scCell + 47.1) - hash12(scCell + 83.7)
    ) * (0.14 * ribWidth / (1.0 + dot(wave, wave) * 0.8));

    vec2 baseSample = s + distOffset + scatter;
    vec2 uvMain = (baseSample + kDir * disp) / res + 0.5;

    float phase = mod(12.4 + u_time * 0.11, 4.0 * PI);
    mat3 fwdRot = rotXYZ(u_turn.x, u_turn.y);
    mat3 invRot = transpose3(fwdRot);

    float streakLen = 0.22 * ribWidth;
    float aberration = 1.05;
    vec2 streakStep = (eDir * streakLen) / res;
    vec2 abStep = (kDir * disp * aberration * 0.26) / res;

    vec3 acc = vec3(0.0);
    float wSum = 0.0;
    for (int i = -2; i <= 2; i++) {
      float fi = float(i) * 0.5;
      float wt = exp(-fi * fi * 0.85);
      vec2 uTap = uvMain + streakStep * fi;

      float cR = sampleScene(uTap - abStep * 0.45, phase, invRot, fwdRot).r;
      float cG = sampleScene(uTap + abStep * 0.12, phase, invRot, fwdRot).g;
      float cB = sampleScene(uTap + abStep * 0.65, phase, invRot, fwdRot).b;

      acc += vec3(cR, cG, cB) * wt;
      wSum += wt;
    }
    vec3 col = acc / wSum;

    float seamEdge = smoothstep(0.955, 0.998, abs(d));
    vec3 cObsidian = vec3(0.014, 0.016, 0.022);
    col = mix(col, cObsidian, seamEdge * 0.92);

    float lumRaw = dot(col, vec3(0.2126, 0.7152, 0.0722));
    float ribFresnel = smoothstep(0.76, 0.955, abs(d)) * (1.0 - seamEdge) * smoothstep(0.04, 0.35, lumRaw);
    col += ${vec3Str(p.fresnel)} * ribFresnel * 0.24;

    col = max(col, 0.0);
    col = (col * (2.51 * col + 0.03)) / (col * (2.43 * col + 0.59) + 0.14);

    vec2 gBig  = floor(gl_FragCoord.xy / 2.0);
    vec2 gFine = floor(gl_FragCoord.xy / 1.15);
    float n1 = hash12(gBig) - 0.5;
    float n2 = hash12(gFine + vec2(37.0, 91.0)) - 0.5;
    float g = n1 * 0.72 + n2 * 0.28;
    float crispGrain = sign(g) * pow(abs(g * 2.0), 0.80) * 0.5;

    float maxCh = max(max(col.r, col.g), col.b);
    float lum = dot(col, vec3(0.2126, 0.7152, 0.0722));
    float gateDark = smoothstep(0.025, 0.22, maxCh);
    float gateHi   = mix(1.0, 0.38, smoothstep(0.45, 0.92, lum));
    col += vec3(crispGrain * 0.22 * gateDark * gateHi);

    float edgeFadeX = smoothstep(0.0, 0.09, v_uv.x) * (1.0 - smoothstep(0.91, 1.0, v_uv.x));
    float edgeFadeY = smoothstep(0.0, 0.12, v_uv.y);
    col = mix(cObsidian, col, edgeFadeX * edgeFadeY);

    gl_FragColor = vec4(max(col, cObsidian), 1.0);
  }
`;
}

// Default hero fragment shader (used by live BladeBackdrop.tsx)
export const BLADE_FRAG_SRC = buildBladeFragSrc("hero");

const cachedFrozenUrls = new Map<BladeVariant, string>();

/**
 * Renders ONE authentic frozen frame of our WebGL optical fluted-glass shader for the given
 * color/layout variant onto an offscreen canvas, caches the PNG data URL, and immediately
 * releases the WebGL context.
 */
export function getFrozenBladeDataUrl(variant: BladeVariant = "hero"): string | null {
  const existing = cachedFrozenUrls.get(variant);
  if (existing) return existing;
  if (typeof document === "undefined") return null;

  const p = PRESETS[variant];
  const canvas = document.createElement("canvas");
  canvas.width = 1440;
  canvas.height = 840;

  const gl = canvas.getContext("webgl", {
    alpha: false,
    antialias: true,
    preserveDrawingBuffer: true,
  });
  if (!gl) return null;

  const compile = (type: number, src: string) => {
    const sh = gl.createShader(type);
    if (!sh) return null;
    gl.shaderSource(sh, src);
    gl.compileShader(sh);
    if (!gl.getShaderParameter(sh, gl.COMPILE_STATUS)) {
      gl.deleteShader(sh);
      return null;
    }
    return sh;
  };

  const vs = compile(gl.VERTEX_SHADER, BLADE_VERT_SRC);
  const fs = compile(gl.FRAGMENT_SHADER, buildBladeFragSrc(variant));
  if (!vs || !fs) return null;

  const prog = gl.createProgram();
  if (!prog) return null;
  gl.attachShader(prog, vs);
  gl.attachShader(prog, fs);
  gl.linkProgram(prog);
  if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return null;

  gl.useProgram(prog);
  gl.viewport(0, 0, canvas.width, canvas.height);

  const buf = gl.createBuffer();
  gl.bindBuffer(gl.ARRAY_BUFFER, buf);
  gl.bufferData(
    gl.ARRAY_BUFFER,
    new Float32Array([-1, -1, 1, -1, -1, 1, -1, 1, 1, -1, 1, 1]),
    gl.STATIC_DRAW,
  );

  const aPos = gl.getAttribLocation(prog, "a_pos");
  gl.enableVertexAttribArray(aPos);
  gl.vertexAttribPointer(aPos, 2, gl.FLOAT, false, 0, 0);

  gl.uniform2f(gl.getUniformLocation(prog, "u_res"), canvas.width, canvas.height);
  gl.uniform1f(gl.getUniformLocation(prog, "u_time"), p.time);
  gl.uniform2f(gl.getUniformLocation(prog, "u_turn"), p.turn[0], p.turn[1]);
  gl.uniform1f(gl.getUniformLocation(prog, "u_scale"), 1.0);
  gl.uniform1f(gl.getUniformLocation(prog, "u_driftAmp"), p.driftAmp);
  gl.drawArrays(gl.TRIANGLES, 0, 6);

  let dataUrl: string | null = null;
  try {
    dataUrl = canvas.toDataURL("image/png");
    cachedFrozenUrls.set(variant, dataUrl);
  } catch {
    dataUrl = null;
  }

  gl.deleteProgram(prog);
  gl.deleteShader(vs);
  gl.deleteShader(fs);
  gl.deleteBuffer(buf);
  gl.getExtension("WEBGL_lose_context")?.loseContext();

  return dataUrl;
}
