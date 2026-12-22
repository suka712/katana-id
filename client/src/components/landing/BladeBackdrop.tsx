import { useEffect, useRef } from "react";
import { BLADE_FRAG_SRC, BLADE_VERT_SRC } from "./bladeShader";

// Critically-damped spring (matches Raycast's exact organic mouse tilt inertia)
function stepSpring(
  s: { value: number; velocity: number },
  target: number,
  smoothTime: number,
  dt: number,
) {
  if (dt <= 0) return;
  const omega = 2 / smoothTime;
  const x = omega * dt;
  const exp = 1 / (1 + x + 0.48 * x * x + 0.235 * x * x * x);
  const diff = s.value - target;
  const temp = (s.velocity + omega * diff) * dt;
  s.velocity = (s.velocity - omega * temp) * exp;
  s.value = target + (diff + temp) * exp;
}

export const BladeBackdrop = () => {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    const canvas = canvasRef.current;
    if (!canvas) return;

    const gl = canvas.getContext("webgl", {
      alpha: false,
      antialias: true,
      powerPreference: "high-performance",
    });
    if (!gl) return;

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
    const fs = compile(gl.FRAGMENT_SHADER, BLADE_FRAG_SRC);
    if (!vs || !fs) return;

    const prog = gl.createProgram();
    if (!prog) return;
    gl.attachShader(prog, vs);
    gl.attachShader(prog, fs);
    gl.linkProgram(prog);
    if (!gl.getProgramParameter(prog, gl.LINK_STATUS)) return;

    gl.useProgram(prog);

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

    const uRes = gl.getUniformLocation(prog, "u_res");
    const uTime = gl.getUniformLocation(prog, "u_time");
    const uTurn = gl.getUniformLocation(prog, "u_turn");
    const uScale = gl.getUniformLocation(prog, "u_scale");
    const uDriftAmp = gl.getUniformLocation(prog, "u_driftAmp");

    const pointer = { x: 0, y: 0 };
    const turnX = { value: 0.14, velocity: 0 };
    const turnY = { value: -0.18, velocity: 0 };
    const scale = { value: 0.88, velocity: 0 };

    const onMove = (e: MouseEvent) => {
      pointer.x = (e.clientX / Math.max(window.innerWidth, 1)) * 2 - 1;
      pointer.y = 1 - (e.clientY / Math.max(window.innerHeight, 1)) * 2;
    };
    const onLeave = () => {
      pointer.x = 0;
      pointer.y = 0;
    };
    window.addEventListener("mousemove", onMove, { passive: true });
    document.addEventListener("mouseleave", onLeave);

    const resize = () => {
      const dpr = Math.min(window.devicePixelRatio || 1, 2);
      const rect = canvas.getBoundingClientRect();
      canvas.width = Math.max(1, Math.round(rect.width * dpr));
      canvas.height = Math.max(1, Math.round(rect.height * dpr));
      gl.viewport(0, 0, canvas.width, canvas.height);
    };

    resize();
    const ro = new ResizeObserver(resize);
    ro.observe(canvas);

    let visible = true;
    const io = new IntersectionObserver(([entry]) => {
      visible = entry?.isIntersecting ?? true;
    });
    io.observe(canvas);

    const reduced = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
    let raf = 0;
    let last = performance.now();
    let elapsed = 0;

    const render = (now: number) => {
      const dt = Math.min((now - last) / 1000, 0.1);
      last = now;

      if (visible && !document.hidden) {
        if (reduced) {
          turnX.value = 0.12;
          turnY.value = -0.16;
          scale.value = 1;
        } else {
          elapsed += dt;
          stepSpring(scale, 1.0, 0.65, dt);
          stepSpring(turnX, 0.12 + pointer.y * -0.34, 0.22, dt);
          stepSpring(turnY, -0.14 + pointer.x * 0.34, 0.22, dt);
        }

        const r = Math.min((elapsed + 6.0) / 18.0, 1.0);
        const driftAmp = reduced ? 0.35 : r * r * (3 - 2 * r);

        gl.uniform2f(uRes, canvas.width, canvas.height);
        gl.uniform1f(uTime, reduced ? 0 : elapsed);
        gl.uniform2f(uTurn, turnX.value, turnY.value);
        gl.uniform1f(uScale, scale.value);
        gl.uniform1f(uDriftAmp, driftAmp);
        gl.drawArrays(gl.TRIANGLES, 0, 6);
      }

      if (!reduced) {
        raf = requestAnimationFrame(render);
      }
    };

    render(last);

    return () => {
      cancelAnimationFrame(raf);
      ro.disconnect();
      io.disconnect();
      window.removeEventListener("mousemove", onMove);
      document.removeEventListener("mouseleave", onLeave);
      gl.deleteProgram(prog);
      gl.deleteShader(vs);
      gl.deleteShader(fs);
      gl.deleteBuffer(buf);
    };
  }, []);

  return (
    <canvas
      ref={canvasRef}
      aria-hidden="true"
      className="pointer-events-none absolute inset-0 size-full"
    />
  );
};
