// The WebGL2 side of the 3D map (map3d.js): one draw call for the points (instanced quads, a shape per area drawn in the
// fragment shader) and one for the links (instanced screen-space quads). Written by hand, no library, no request.
// Nothing is allocated per frame: the page-side code fills the typed arrays and the one `frame` object it owns.
// Depth is a look, not geometry: near points are large and crisp, far ones small, soft and faded (the canvas is
// transparent and premultiplied, so a far point fades into the page's own ground).
"use strict";
(function () {
  const PT_VS = `#version 300 es
layout(location=0) in vec2 a_c;
layout(location=1) in vec3 i_a;
layout(location=2) in vec3 i_b;
layout(location=3) in vec3 i_meta;   // weight 0..1, area, shape
layout(location=4) in vec4 i_dyn;    // emphasis (-1 dim, 0, 1 lit, 2 selected), found 0..1, live 0..1, live kind (0 read, 1 write)
uniform mat4 uVP;
uniform vec2 uVpx;
uniform vec3 uTint[10];
uniform float uMix, uBlur, uBase, uFocal, uFocusD, uDpr;
out vec2 vC;
out float vExt, vSoft, vFound, vEmph, vFar, vShape, vLive, vKind, vPx;
out vec3 vTint;
void main() {
  vec4 cp = uVP * vec4(mix(i_a, i_b, uMix), 1.0);
  float w = cp.w;
  if (w < 0.08) { gl_Position = vec4(2.0, 2.0, 2.0, 1.0); return; }
  float far = smoothstep(uFocusD * 0.9, uFocusD * 1.9, w);
  float near = 1.0 - smoothstep(uFocusD * 0.45, uFocusD * 0.95, w);
  float soft = clamp(uBlur + far * 0.55 * (1.0 - uBlur), 0.0, 1.0);
  float emph = i_dyn.x;
  float lit = clamp(max(emph, 0.0) + i_dyn.y, 0.0, 1.0);
  float base = uBase * (0.55 + i_meta.x * 1.2) * (1.0 + lit * 0.5 + clamp(emph - 1.0, 0.0, 1.0) * 0.35) * uFocal / w;
  base *= mix(1.0, 0.72, far) * (1.0 + near * 0.18);
  base = clamp(base, 1.3 * uDpr, 11.0 * uDpr);
  float rad = base * (1.0 + soft * 1.6 + uBlur * 1.4);
  float ext = 1.0 + i_dyn.y * 2.4 + lit * 0.9 + clamp(emph - 1.0, 0.0, 1.0) * 1.3 + i_dyn.z * 2.2;
  vec2 off = a_c * rad * ext;
  gl_Position = vec4(cp.xy + off * 2.0 / uVpx * w, cp.z, w);
  vC = a_c * ext; vExt = ext; vSoft = soft; vFound = i_dyn.y; vEmph = emph; vFar = far;
  vShape = i_meta.z; vLive = i_dyn.z; vKind = i_dyn.w; vPx = rad;
  vTint = uTint[int(i_meta.y + 0.5)];
}`;
  const PT_FS = `#version 300 es
precision mediump float;
in vec2 vC;
in float vExt, vSoft, vFound, vEmph, vFar, vShape, vLive, vKind, vPx;
in vec3 vTint;
uniform vec3 uAcc, uRead, uWrite;
uniform float uPulse, uMotion;
out vec4 o;
float shape(vec2 p, float s) {
  float ax = abs(p.x), ay = abs(p.y);
  if (s < 0.5) return length(p);
  if (s < 1.5) return (ax + ay) * 0.78;
  if (s < 2.5) return max(ax, ay) * 0.88;
  if (s < 3.5) return max(-p.y * 2.0, (ax * 0.866 + p.y * 0.5) * 2.0);
  return max(max(ax, ay), min(ax, ay) / 0.34) * 0.95;
}
void main() {
  float d = shape(vC, vShape);
  if (length(vC) > vExt) discard;
  float px = max(vPx, 1.0);
  float edge = max(vSoft, 1.25 / px);
  float core = 1.0 - smoothstep(1.0 - edge, 1.0, d);
  core *= mix(1.0, 0.5, vSoft);
  float lit = clamp(max(vEmph, 0.0) + vFound, 0.0, 1.0);
  float dr = length(vC);
  float sel = clamp(vEmph - 1.0, 0.0, 1.0);
  float edgeFade = 1.0 - smoothstep(vExt - 0.6, vExt, dr);
  float halo = vFound * exp(-max(dr - 1.0, 0.0) * 1.2) * 0.45;
  float ring = vFound * exp(-pow((dr - (1.0 + uPulse * 2.2)) * 1.7, 2.0)) * (1.0 - uPulse) * 0.6 * uMotion;
  float live = vLive * (exp(-pow((dr - (1.0 + (1.0 - vLive) * 2.4 * uMotion)) * 1.5, 2.0)) * 0.75 + exp(-max(dr - 1.0, 0.0) * 1.6) * 0.25);
  float selRing = sel * exp(-pow((dr - 1.9) * 4.0, 2.0)) * 0.9;
  float a = core * mix(1.0, 0.2, clamp(-vEmph, 0.0, 1.0)) + (halo + ring + selRing) * edgeFade;
  a *= mix(1.0, 0.32, vFar);
  vec3 col = mix(vTint, uAcc, lit * 0.5);
  vec3 ringCol = mix(col, uAcc, clamp(vFound + sel, 0.0, 1.0));
  vec3 liveCol = vKind > 0.5 ? uWrite : uRead;
  float la = live * edgeFade;
  float tot = a + la;
  o = vec4((ringCol * a + liveCol * la), tot);
}`;
  const LN_VS = `#version 300 es
layout(location=0) in vec2 a_c;
layout(location=1) in vec3 i_a0;
layout(location=2) in vec3 i_a1;
layout(location=3) in vec3 i_b0;
layout(location=4) in vec3 i_b1;
layout(location=5) in float i_e;
uniform mat4 uVP;
uniform vec2 uVpx;
uniform float uMix, uBlur, uDpr, uFocusD;
out float vY, vE, vFar, vBlur;
void main() {
  vec4 c0 = uVP * vec4(mix(i_a0, i_b0, uMix), 1.0), c1 = uVP * vec4(mix(i_a1, i_b1, uMix), 1.0);
  if (c0.w < 0.08 || c1.w < 0.08) { gl_Position = vec4(2.0, 2.0, 2.0, 1.0); return; }
  vec2 s0 = c0.xy / c0.w * uVpx * 0.5, s1 = c1.xy / c1.w * uVpx * 0.5;
  vec2 dv = s1 - s0;
  float len = max(length(dv), 0.001);
  vec2 dir = dv / len, nrm = vec2(-dir.y, dir.x);
  float w = mix(c0.w, c1.w, a_c.x);
  float width = (0.8 + max(i_e, 0.0) * 0.9) * uDpr * (1.0 + uBlur * 3.0);
  vec2 sp = mix(s0, s1, a_c.x) + nrm * a_c.y * width + dir * (a_c.x * 2.0 - 1.0) * width * 0.5;
  gl_Position = vec4(sp / (uVpx * 0.5) * w, mix(c0.z, c1.z, a_c.x), w);
  vY = a_c.y; vE = i_e; vBlur = uBlur; vFar = smoothstep(uFocusD * 0.9, uFocusD * 1.9, w);
}`;
  const LN_FS = `#version 300 es
precision mediump float;
in float vY, vE, vFar, vBlur;
uniform vec3 uFg, uAcc;
out vec4 o;
void main() {
  float soft = mix(0.5, 1.0, vBlur);
  float a = 1.0 - smoothstep(1.0 - soft, 1.0, abs(vY));
  float lvl = vE > 0.0 ? mix(0.22, 0.6, vE) : mix(0.2, 0.03, -vE);
  a *= lvl * mix(1.0, 0.45, vBlur) * mix(1.0, 0.3, vFar);
  vec3 col = mix(uFg, uAcc, clamp(vE, 0.0, 1.0));
  o = vec4(col * a, a);
}`;

  function shader(gl, type, src) {
    const s = gl.createShader(type);
    gl.shaderSource(s, src);
    gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error("shader: " + gl.getShaderInfoLog(s));
    return s;
  }
  function program(gl, vs, fs) {
    const p = gl.createProgram();
    gl.attachShader(p, shader(gl, gl.VERTEX_SHADER, vs));
    gl.attachShader(p, shader(gl, gl.FRAGMENT_SHADER, fs));
    gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error("program: " + gl.getProgramInfoLog(p));
    const u = {};
    const n = gl.getProgramParameter(p, gl.ACTIVE_UNIFORMS);
    for (let i = 0; i < n; i++) {
      const a = gl.getActiveUniform(p, i);
      u[a.name.replace("[0]", "")] = gl.getUniformLocation(p, a.name);
    }
    return { p: p, u: u };
  }

  // The renderer, or null when the browser has no WebGL2 (the caller then says so; nothing else is tried).
  function create(canvas) {
    let gl = null;
    try {
      gl = canvas.getContext("webgl2", {
        antialias: false,
        alpha: true,
        premultipliedAlpha: true,
        powerPreference: "high-performance",
        preserveDrawingBuffer: false,
      });
    } catch (_e) {
      gl = null;
    }
    if (!gl) return null;
    let name = "";
    try {
      const dbg = navigator.userAgent.includes("Firefox") ? null : gl.getExtension("WEBGL_debug_renderer_info");
      name = String(dbg ? gl.getParameter(dbg.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER));
    } catch (_e) {
      name = "unknown";
    }
    let PT, LN;
    try {
      PT = program(gl, PT_VS, PT_FS);
      LN = program(gl, LN_VS, LN_FS);
    } catch (_e) {
      return null;
    }
    const buf = function (arr, usage) {
      const b = gl.createBuffer();
      gl.bindBuffer(gl.ARRAY_BUFFER, b);
      gl.bufferData(gl.ARRAY_BUFFER, arr, usage || gl.STATIC_DRAW);
      return b;
    };
    const attr = function (loc, size, stride, offset, divisor) {
      gl.enableVertexAttribArray(loc);
      gl.vertexAttribPointer(loc, size, gl.FLOAT, false, stride, offset);
      gl.vertexAttribDivisor(loc, divisor);
    };
    const qb = buf(new Float32Array([-1, -1, 1, -1, -1, 1, 1, 1]));
    const lqb = buf(new Float32Array([0, -1, 1, -1, 0, 1, 1, 1]));
    const tint = new Float32Array(30), fg = new Float32Array(3), acc = new Float32Array(3);
    const rd = new Float32Array(3), wr = new Float32Array(3);
    let ptVao = null, lnVao = null, bufs = [], dynBuf = null, edgeBuf = null, n = 0, ne = 0;

    const r = {
      name: name,
      gl: gl,
      // (re)build the buffers: posA/posB are the two layouts the shader slides between, meta 3 floats per node,
      // edges pairs of node indexes. Called once per graph, again after a lost context.
      setGraph: function (g) {
        for (const b of bufs) gl.deleteBuffer(b);
        if (ptVao) gl.deleteVertexArray(ptVao);
        if (lnVao) gl.deleteVertexArray(lnVao);
        n = g.n;
        ne = g.ne;
        ptVao = gl.createVertexArray();
        gl.bindVertexArray(ptVao);
        gl.bindBuffer(gl.ARRAY_BUFFER, qb);
        attr(0, 2, 0, 0, 0);
        const bA = buf(g.posA, gl.DYNAMIC_DRAW);
        attr(1, 3, 0, 0, 1);
        const bB = buf(g.posB, gl.DYNAMIC_DRAW);
        attr(2, 3, 0, 0, 1);
        const bM = buf(g.meta);
        attr(3, 3, 0, 0, 1);
        dynBuf = buf(g.dyn, gl.DYNAMIC_DRAW);
        attr(4, 4, 0, 0, 1);
        lnVao = gl.createVertexArray();
        gl.bindVertexArray(lnVao);
        gl.bindBuffer(gl.ARRAY_BUFFER, lqb);
        attr(0, 2, 0, 0, 0);
        const eA = buf(g.edgeA, gl.DYNAMIC_DRAW);
        attr(1, 3, 24, 0, 1);
        attr(2, 3, 24, 12, 1);
        const eB = buf(g.edgeB, gl.DYNAMIC_DRAW);
        attr(3, 3, 24, 0, 1);
        attr(4, 3, 24, 12, 1);
        edgeBuf = buf(g.edgeLvl, gl.DYNAMIC_DRAW);
        attr(5, 1, 0, 0, 1);
        gl.bindVertexArray(null);
        bufs = [bA, bB, bM, dynBuf, eA, eB, edgeBuf];
        r.bufA = bA;
        r.bufB = bB;
        r.bufEA = eA;
        r.bufEB = eB;
      },
      // the two layouts changed (the refined one arrived); the arrays are the ones given to setGraph
      uploadPositions: function (posA, posB, edgeA, edgeB) {
        gl.bindBuffer(gl.ARRAY_BUFFER, r.bufA);
        gl.bufferSubData(gl.ARRAY_BUFFER, 0, posA);
        gl.bindBuffer(gl.ARRAY_BUFFER, r.bufB);
        gl.bufferSubData(gl.ARRAY_BUFFER, 0, posB);
        gl.bindBuffer(gl.ARRAY_BUFFER, r.bufEA);
        gl.bufferSubData(gl.ARRAY_BUFFER, 0, edgeA);
        gl.bindBuffer(gl.ARRAY_BUFFER, r.bufEB);
        gl.bufferSubData(gl.ARRAY_BUFFER, 0, edgeB);
      },
      uploadDyn: function (dyn) {
        gl.bindBuffer(gl.ARRAY_BUFFER, dynBuf);
        gl.bufferSubData(gl.ARRAY_BUFFER, 0, dyn);
      },
      uploadEdges: function (lvl) {
        gl.bindBuffer(gl.ARRAY_BUFFER, edgeBuf);
        gl.bufferSubData(gl.ARRAY_BUFFER, 0, lvl);
      },
      // tints: 10 colours as 0..1 triplets; the rest are triplets too
      setPalette: function (tints, f, a, read, write) {
        tint.set(tints);
        fg.set(f);
        acc.set(a);
        rd.set(read);
        wr.set(write);
      },
      resize: function (w, h) {
        if (canvas.width !== w) canvas.width = w;
        if (canvas.height !== h) canvas.height = h;
        gl.viewport(0, 0, w, h);
      },
      // f: { vp, mix, blur, focusD, focal, base, dpr, pulse, motion }
      draw: function (f) {
        gl.clearColor(0, 0, 0, 0);
        gl.clear(gl.COLOR_BUFFER_BIT);
        if (n === 0) return;
        gl.enable(gl.BLEND);
        gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
        const w = canvas.width, h = canvas.height;
        if (ne > 0) {
          gl.useProgram(LN.p);
          const u = LN.u;
          gl.uniformMatrix4fv(u.uVP, false, f.vp);
          gl.uniform2f(u.uVpx, w, h);
          gl.uniform1f(u.uMix, f.mix);
          gl.uniform1f(u.uBlur, f.blur);
          gl.uniform1f(u.uDpr, f.dpr);
          gl.uniform1f(u.uFocusD, f.focusD);
          gl.uniform3fv(u.uFg, fg);
          gl.uniform3fv(u.uAcc, acc);
          gl.bindVertexArray(lnVao);
          gl.drawArraysInstanced(gl.TRIANGLE_STRIP, 0, 4, ne);
        }
        gl.useProgram(PT.p);
        const u = PT.u;
        gl.uniformMatrix4fv(u.uVP, false, f.vp);
        gl.uniform2f(u.uVpx, w, h);
        gl.uniform3fv(u.uTint, tint);
        gl.uniform3fv(u.uAcc, acc);
        gl.uniform3fv(u.uRead, rd);
        gl.uniform3fv(u.uWrite, wr);
        gl.uniform1f(u.uMix, f.mix);
        gl.uniform1f(u.uBlur, f.blur);
        gl.uniform1f(u.uBase, f.base);
        gl.uniform1f(u.uFocal, f.focal);
        gl.uniform1f(u.uFocusD, f.focusD);
        gl.uniform1f(u.uDpr, f.dpr);
        gl.uniform1f(u.uPulse, f.pulse);
        gl.uniform1f(u.uMotion, f.motion);
        gl.bindVertexArray(ptVao);
        gl.drawArraysInstanced(gl.TRIANGLE_STRIP, 0, 4, n);
        gl.bindVertexArray(null);
      },
      isLost: function () {
        return gl.isContextLost();
      },
      destroy: function () {
        try {
          const ext = gl.getExtension("WEBGL_lose_context");
          if (ext) ext.loseContext();
        } catch (_e) {
          // nothing to do: the page is going away
        }
      },
    };
    return r;
  }

  globalThis.KedalioGL = { create: create };
})();
