// The 3D map of the memory (window.KedalioMap), written for the local page: the points are the pages, the colour and the
// shape are the area, near points are large and crisp and far ones small and soft. It draws with gl.js (WebGL2, by hand),
// lays the points out in a worker (map3d-worker.js) and keeps the result per fingerprint of the data.
//
// It never makes a request: the page hands it the data. Texts of pages (titles, paths, area names) reach the page only
// as textContent. Nothing is read back from the worker or the cache without a check of its length and its numbers.
"use strict";
(function () {
  const SRC = (document.currentScript && document.currentScript.src) || "";
  const MAX_NODES = 60000;
  const MAX_LINKS = 400000;
  const FOV = 1.15; // vertical, radians: wide enough that the near side is clearly bigger than the far side

  // Ten colours per theme, picked from a grid of colours by the farthest-first rule: at least 3.4:1 against the light
  // ground (#fbfbfd), 5.5:1 against the dark one (#0d0d0f), and the most distinct under normal sight, protanopia,
  // deuteranopia and tritanopia (the numbers are in docs/ui-states.md). The first colours go to the largest areas.
  const PALETTE = {
    light: [
      "#353fc1",
      "#e64a1b",
      "#823b4f",
      "#198ce2",
      "#648e50",
      "#a45f83",
      "#5e4784",
      "#b23f09",
      "#8459b3",
      "#4163e4",
    ],
    dark: [
      "#9d6df9",
      "#ef5326",
      "#26e9ec",
      "#ffc336",
      "#c1758d",
      "#7ab0f9",
      "#b0dd9c",
      "#ee8d9f",
      "#6193cb",
      "#c0af4d",
    ],
  };
  const THEME = {
    light: {
      fg: "#8a8a93",
      acc: "#1b3cc4",
      read: "#0e7490",
      write: "#b45309",
      text: "#1d1d1f",
      pill: "rgba(251,251,253,0.84)",
      halo: "rgba(251,251,253,0.95)",
    },
    dark: {
      fg: "#9d9da6",
      acc: "#afbeff",
      read: "#67e8f9",
      write: "#fbbf24",
      text: "#f3f3f5",
      pill: "rgba(13,13,15,0.8)",
      halo: "rgba(13,13,15,0.95)",
    },
  };

  // ---- small numbers ----
  function rgb(hex) {
    return [
      parseInt(hex.slice(1, 3), 16) / 255,
      parseInt(hex.slice(3, 5), 16) / 255,
      parseInt(hex.slice(5, 7), 16) / 255,
    ];
  }
  function hash(s) { // FNV-1a
    let h = 0x811c9dc5;
    for (let i = 0; i < s.length; i++) {
      h ^= s.charCodeAt(i);
      h = Math.imul(h, 0x01000193) >>> 0;
    }
    return h >>> 0;
  }
  function unit(h, salt) { // a number in [0, 1) from a hash, stable
    h = Math.imul(h ^ salt, 0x9e3779b1) >>> 0;
    h ^= h >>> 15;
    h = Math.imul(h, 0x85ebca6b) >>> 0;
    h ^= h >>> 13;
    h = Math.imul(h, 0xc2b2ae35) >>> 0;
    h ^= h >>> 16;
    return (h >>> 0) / 4294967296;
  }
  const smooth = (u) => u * u * (3 - 2 * u);
  const clamp = (v, a, b) => v < a ? a : v > b ? b : v;
  const fillFor = (n) => clamp(0.38 + 0.62 * Math.sqrt(n / 40), 0.38, 1); // few points do not fill the whole view

  function prettify(key) {
    const s = key.replace(/[-_]+/g, " ").trim();
    return s ? s.charAt(0).toUpperCase() + s.slice(1) : key;
  }

  // centre the cloud and scale it so that 97 % of the points are inside the unit sphere (times `fill`)
  function normalise(pos, n, fill) {
    if (n === 0) return;
    let cx = 0, cy = 0, cz = 0;
    for (let i = 0; i < n; i++) {
      cx += pos[i * 3];
      cy += pos[i * 3 + 1];
      cz += pos[i * 3 + 2];
    }
    cx /= n;
    cy /= n;
    cz /= n;
    const r = new Float32Array(n);
    for (let i = 0; i < n; i++) {
      pos[i * 3] -= cx;
      pos[i * 3 + 1] -= cy;
      pos[i * 3 + 2] -= cz;
      r[i] = Math.hypot(pos[i * 3], pos[i * 3 + 1], pos[i * 3 + 2]);
    }
    r.sort();
    const q = r[Math.floor(0.97 * (n - 1))];
    const s = q > 1e-9 ? fill / q : 1;
    for (let i = 0; i < n * 3; i++) pos[i] *= s;
  }

  // The first layout, cheap (a few ms for 5000 points) and deterministic: each area has its place on a sphere, each
  // point is scattered inside its area where the hash of its path says, then linked points are drawn a little together.
  function quickLayout(n, area, A, size, seed, links) {
    const pos = new Float32Array(n * 3);
    if (n === 0) return pos;
    const GOLD = 2.399963229728653;
    const order = Array.from({ length: A }, (_, i) => i).sort((a, b) => size[b] - size[a] || a - b);
    const cx = new Float64Array(A), cy = new Float64Array(A), cz = new Float64Array(A), rad = new Float64Array(A);
    const big = A > 1 ? 1.2 * Math.cbrt(n) : 0;
    for (let r = 0; r < A; r++) {
      const a = order[r];
      const y = A > 1 ? 1 - 2 * (r + 0.5) / A : 0, ring = Math.sqrt(Math.max(0, 1 - y * y));
      const shell = big * (0.72 + 0.28 * ((r * 0.6180339887) % 1)); // a little depth between areas
      cx[a] = Math.cos(r * GOLD) * ring * shell;
      cy[a] = y * shell;
      cz[a] = Math.sin(r * GOLD) * ring * shell;
      rad[a] = 0.42 * Math.cbrt(size[a]);
    }
    for (let i = 0; i < n; i++) {
      const a = area[i], s = seed[i];
      const z = 2 * unit(s, 1) - 1, phi = 6.283185307179586 * unit(s, 2), ring = Math.sqrt(1 - z * z);
      const rr = rad[a] * Math.cbrt(unit(s, 3));
      pos[i * 3] = cx[a] + rr * ring * Math.cos(phi);
      pos[i * 3 + 1] = cy[a] + rr * z;
      pos[i * 3 + 2] = cz[a] + rr * ring * Math.sin(phi);
    }
    const m = links.length >> 1;
    for (let sweep = 0; sweep < 2; sweep++) {
      for (let e = 0; e < m; e++) {
        const ia = links[e * 2], ja = links[e * 2 + 1];
        if (area[ia] !== area[ja]) continue; // a link between areas does not pull them together
        const i = ia * 3, j = ja * 3;
        for (let c = 0; c < 3; c++) {
          const d = (pos[j + c] - pos[i + c]) * 0.14;
          pos[i + c] += d;
          pos[j + c] -= d;
        }
      }
    }
    normalise(pos, n, fillFor(n));
    return pos;
  }

  // ---- the cache: numbers only, in sessionStorage under ONE key, the last three pairs of `cacheKey|fingerprint` ----
  const CACHE_KEY = "kedalio.map3d.2";
  function bytesToB64(f32) {
    const u8 = new Uint8Array(f32.buffer, f32.byteOffset, f32.byteLength);
    let s = "";
    for (let i = 0; i < u8.length; i += 8192) s += String.fromCharCode.apply(null, u8.subarray(i, i + 8192));
    return btoa(s);
  }
  // all the points on one spot (or nearly) is a layout that went wrong: it is not kept and not used
  function degenerate(f, n) {
    if (n < 2) return false;
    const lo = [1e30, 1e30, 1e30], hi = [-1e30, -1e30, -1e30];
    for (let i = 0; i < n; i++) {
      for (let c = 0; c < 3; c++) {
        const v = f[i * 3 + c];
        if (v < lo[c]) lo[c] = v;
        if (v > hi[c]) hi[c] = v;
      }
    }
    return hi[0] - lo[0] + (hi[1] - lo[1]) + (hi[2] - lo[2]) < 1e-3;
  }
  function b64ToFloats(b64, n) {
    if (typeof b64 !== "string" || b64.length > 8 * n * 12) return null;
    const s = atob(b64);
    if (s.length !== n * 12) return null; // the length is the check on a changed or cut entry
    const u8 = new Uint8Array(n * 12);
    for (let i = 0; i < s.length; i++) u8[i] = s.charCodeAt(i);
    const f = new Float32Array(u8.buffer);
    for (let i = 0; i < f.length; i++) if (!Number.isFinite(f[i]) || Math.abs(f[i]) > 1e4) return null;
    return degenerate(f, n) ? null : f;
  }
  function cacheRead(key, fp, n) {
    try {
      const raw = sessionStorage.getItem(CACHE_KEY);
      if (!raw) return null;
      const o = JSON.parse(raw);
      if (!o || typeof o !== "object" || !o.e || typeof o.e !== "object") return null;
      const e = o.e[key + "|" + fp];
      if (!e || e.n !== n) return null;
      return b64ToFloats(e.b, n);
    } catch (_e) {
      return null; // an entry that does not read is the same as no entry
    }
  }
  function cacheWrite(key, fp, n, pos) {
    try {
      if (degenerate(pos, n)) return;
      let o = null;
      try {
        o = JSON.parse(sessionStorage.getItem(CACHE_KEY) || "null");
      } catch (_e) {
        o = null;
      }
      if (!o || typeof o !== "object" || !Array.isArray(o.order) || !o.e || typeof o.e !== "object") {
        o = { order: [], e: {} };
      }
      const k = key + "|" + fp;
      o.order = o.order.filter((x) => x !== k);
      o.order.push(k);
      o.e[k] = { n: n, b: bytesToB64(pos) };
      while (o.order.length > 3) delete o.e[o.order.shift()];
      for (const x of Object.keys(o.e)) if (!o.order.includes(x)) delete o.e[x];
      sessionStorage.setItem(CACHE_KEY, JSON.stringify(o));
      // the first version kept one key per memory state, and they piled up
      for (let i = sessionStorage.length - 1; i >= 0; i--) {
        const x = sessionStorage.key(i);
        if (x && x.startsWith("kedalio.map3d.1.")) sessionStorage.removeItem(x);
      }
    } catch (_e) {
      // storage full or not available: the map is simply laid out again next time
    }
  }

  // ---- matrices (column-major, as WebGL wants them), written into arrays made once ----
  function perspective(o, fovy, aspect, near, far) {
    o.fill(0);
    const f = 1 / Math.tan(fovy / 2);
    o[0] = f / aspect;
    o[5] = f;
    o[10] = (far + near) / (near - far);
    o[11] = -1;
    o[14] = 2 * far * near / (near - far);
  }
  function lookAt(o, ex, ey, ez, tx, ty, tz) { // the up vector is +y
    let zx = ex - tx, zy = ey - ty, zz = ez - tz;
    const zl = Math.hypot(zx, zy, zz) || 1;
    zx /= zl;
    zy /= zl;
    zz /= zl;
    let xx = zz, xz = -zx;
    const xl = Math.hypot(xx, xz) || 1;
    xx /= xl;
    xz /= xl;
    const yx = zy * xz, yy = zz * xx - zx * xz, yz = -zy * xx;
    o[0] = xx;
    o[1] = yx;
    o[2] = zx;
    o[3] = 0;
    o[4] = 0;
    o[5] = yy;
    o[6] = zy;
    o[7] = 0;
    o[8] = xz;
    o[9] = yz;
    o[10] = zz;
    o[11] = 0;
    o[12] = -(xx * ex + xz * ez);
    o[13] = -(yx * ex + yy * ey + yz * ez);
    o[14] = -(zx * ex + zy * ey + zz * ez);
    o[15] = 1;
  }
  function mul(o, a, b) { // o = a * b
    for (let c = 0; c < 4; c++) {
      for (let r = 0; r < 4; r++) {
        o[c * 4 + r] = a[r] * b[c * 4] + a[4 + r] * b[c * 4 + 1] + a[8 + r] * b[c * 4 + 2] + a[12 + r] * b[c * 4 + 3];
      }
    }
  }

  function engineError(code, text) {
    const e = new Error(text);
    e.name = "KedalioMapError";
    e.code = code;
    return e;
  }

  // ---- the data, checked: whatever the page passes, the engine only ever sees well-formed numbers and strings ----
  function readData(data) {
    const rawNodes = data && Array.isArray(data.nodes) ? data.nodes : [];
    const n = Math.min(rawNodes.length, MAX_NODES);
    const g = {
      n: n,
      path: new Array(n),
      title: new Array(n),
      upd: new Array(n),
      deg: new Int32Array(n),
      area: new Int32Array(n),
      seed: new Uint32Array(n),
    };
    const keyIdx = new Map(), keys = [], cnt = [];
    for (let i = 0; i < n; i++) {
      const r = Array.isArray(rawNodes[i]) ? rawNodes[i] : [];
      const path = typeof r[0] === "string" ? r[0] : String(i);
      g.path[i] = path;
      g.title[i] = typeof r[1] === "string" && r[1] ? r[1] : path;
      g.upd[i] = typeof r[2] === "string" ? r[2] : "";
      g.deg[i] = Number.isFinite(r[3]) ? clamp(r[3] | 0, 0, 1e6) : 0;
      g.seed[i] = hash(path);
      const s = path.indexOf("/"), key = s > 0 ? path.slice(0, s) : "";
      let a = keyIdx.get(key);
      if (a === undefined) {
        a = keys.length;
        keyIdx.set(key, a);
        keys.push(key);
        cnt.push(0);
      }
      cnt[a]++;
      g.area[i] = a;
    }
    // the areas by size, the largest first: it has the first colour
    const rank = keys.map((_, i) => i).sort((a, b) =>
      cnt[b] - cnt[a] || (keys[a] < keys[b] ? -1 : keys[a] > keys[b] ? 1 : 0)
    );
    const newIdx = new Int32Array(keys.length);
    g.areas = rank.map((old, r) => {
      newIdx[old] = r;
      return { key: keys[old], count: cnt[old], color: r % 10 };
    });
    for (let i = 0; i < n; i++) g.area[i] = newIdx[g.area[i]];
    g.size = Int32Array.from(g.areas, (a) => a.count);
    const rawLinks = data && Array.isArray(data.links) ? data.links : [];
    const tmp = [];
    for (let k = 0; k < rawLinks.length && tmp.length < MAX_LINKS * 2; k++) {
      const l = rawLinks[k];
      if (!Array.isArray(l) || l.length !== 2) continue;
      const a = l[0], b = l[1];
      if (!Number.isInteger(a) || !Number.isInteger(b) || a === b || a < 0 || b < 0 || a >= n || b >= n) continue;
      tmp.push(a, b);
    }
    g.links = Int32Array.from(tmp);
    const m = g.links.length >> 1;
    // adjacency (CSR) and the degree: what the page says, or what the links say if that is more
    const dcount = new Int32Array(n + 1);
    for (let e = 0; e < m * 2; e++) dcount[g.links[e] + 1]++;
    for (let i = 0; i < n; i++) dcount[i + 1] += dcount[i];
    g.adjOff = dcount;
    g.adj = new Int32Array(m * 2);
    const cur = dcount.slice(0, n);
    for (let e = 0; e < m; e++) {
      const a = g.links[e * 2], b = g.links[e * 2 + 1];
      g.adj[cur[a]++] = b;
      g.adj[cur[b]++] = a;
    }
    let maxd = 1;
    for (let i = 0; i < n; i++) {
      g.deg[i] = Math.max(g.deg[i], g.adjOff[i + 1] - g.adjOff[i]);
      if (g.deg[i] > maxd) maxd = g.deg[i];
    }
    g.maxDeg = maxd;
    // what a change in the pages or links would change: the fingerprint of the cache
    let h1 = 0x811c9dc5, h2 = 0x1234567;
    for (let i = 0; i < n; i++) {
      h1 = Math.imul(h1 ^ g.seed[i], 0x01000193) >>> 0;
      h2 = Math.imul(h2 + g.seed[i] + i, 0x85ebca6b) >>> 0;
    }
    for (let e = 0; e < m * 2; e++) {
      h1 = Math.imul(h1 ^ (g.links[e] + 1), 0x01000193) >>> 0;
      h2 = Math.imul(h2 + g.links[e] * 31 + e, 0xc2b2ae35) >>> 0;
    }
    g.fp = n + "." + m + "." + h1.toString(16) + h2.toString(16);
    return g;
  }

  // ---------------------------------------------------------------------------------------------------------------
  function create(canvas, opts) {
    opts = opts || {};
    const strings = opts.strings && typeof opts.strings === "object" ? opts.strings : {};
    const t0 = performance.now();
    const g = readData(opts.data);
    const n = g.n, m = g.links.length >> 1;
    let theme = opts.theme === "dark" ? "dark" : "light";
    let reduced = !!opts.reducedMotion;
    const cacheKey = typeof opts.cacheKey === "string" && opts.cacheKey ? opts.cacheKey.slice(0, 120) : null;
    const rootName = typeof strings.root === "string" && strings.root ? strings.root : "Root";
    for (const a of g.areas) a.name = a.key ? prettify(a.key) : rootName;
    if (!canvas.hasAttribute("role")) canvas.setAttribute("role", "img");
    canvas.setAttribute("aria-label", typeof strings.label === "string" ? strings.label : "Map of the memory");
    canvas.style.touchAction = "none";

    const stats = { nodes: n, links: m, fps: 0, layoutMs: null, firstFrameMs: null, renderer: null, draws: 0 };
    const extra = { quickMs: 0, cached: false, refined: false, dpr: 1, cpuMs: 0, cpuMaxMs: 0 };
    let destroyed = false;

    const areasOut = () =>
      g.areas.map((a) => ({
        key: a.key,
        name: a.name,
        color: PALETTE[theme][a.color],
        count: a.count,
      }));
    const api = {
      areas: areasOut,
      stats: () => stats,
    };

    // ---- no WebGL2: the page is told, in a way it can recognise, and shows its list ----
    const renderer0 = globalThis.KedalioGL ? globalThis.KedalioGL.create(canvas) : null;
    if (!renderer0) {
      const none = function () {};
      const rej = Promise.reject(engineError("no-webgl2", "WebGL2 is not available"));
      rej.catch(none); // the page reads `ready`; an unread one must not shout in the console
      Object.assign(api, {
        ready: rej,
        setFocus: none,
        getFocus: () => 0,
        highlight: none,
        clearHighlight: none,
        pulse: none,
        select: none,
        onSelect: none,
        onHover: none,
        filterArea: none,
        step: none,
        project: () => null,
        resetView: none,
        setTheme: none,
        setReducedMotion: none,
        resize: none,
        destroy: none,
      });
      return api;
    }
    let renderer = renderer0;
    stats.renderer = renderer.name;

    // ---- the layout: quick now, refined by the worker, or the one kept from the last time ----
    const tq = performance.now();
    let posB = null;
    const cached = cacheKey ? cacheRead(cacheKey, g.fp, n) : null;
    if (cached) {
      posB = cached;
      extra.cached = true;
      extra.refined = true;
      stats.layoutMs = 0;
    } else {
      posB = quickLayout(n, g.area, g.areas.length, g.size, g.seed, g.links);
    }
    extra.quickMs = performance.now() - tq;
    const posA = new Float32Array(posB);
    const edgeA = new Float32Array(m * 6), edgeB = new Float32Array(m * 6);
    function fillEdges() {
      for (let e = 0; e < m; e++) {
        const a = g.links[e * 2] * 3, b = g.links[e * 2 + 1] * 3;
        for (let c = 0; c < 3; c++) {
          edgeA[e * 6 + c] = posA[a + c];
          edgeA[e * 6 + 3 + c] = posA[b + c];
          edgeB[e * 6 + c] = posB[a + c];
          edgeB[e * 6 + 3 + c] = posB[b + c];
        }
      }
    }
    fillEdges();
    const meta = new Float32Array(n * 2);
    for (let i = 0; i < n; i++) {
      const a = g.areas[g.area[i]];
      meta[i * 2] = Math.sqrt(g.deg[i] / g.maxDeg);
      meta[i * 2 + 1] = a.color;
    }
    // per point: emphasis, found, live, live kind; per link: level. `T` arrays are where they are going.
    const dyn = new Float32Array(n * 4), emphT = new Float32Array(n), foundT = new Float32Array(n);
    const edgeLvl = new Float32Array(m), edgeT = new Float32Array(m);
    const graph = {
      n: n,
      ne: m,
      posA: posA,
      posB: posB,
      meta: meta,
      dyn: dyn,
      edgeA: edgeA,
      edgeB: edgeB,
      edgeLvl: edgeLvl,
    };
    renderer.setGraph(graph);

    // ---- palette ----
    const tints = new Float32Array(30), fgC = new Float32Array(3), accC = new Float32Array(3);
    const readC = new Float32Array(3), writeC = new Float32Array(3);
    function applyTheme() {
      const th = THEME[theme];
      // calmer than the picked colours: a share of grey, a little darker on the dark ground (still told apart by the label)
      const calm = theme === "dark" ? 0.36 : 0.3, dim = theme === "dark" ? 0.9 : 1;
      PALETTE[theme].forEach((h, i) => {
        const c = rgb(h), l = 0.299 * c[0] + 0.587 * c[1] + 0.114 * c[2];
        tints.set(c.map((v) => (v + (l - v) * calm) * dim), i * 3);
      });
      fr.base = fr.base0 * (theme === "dark" ? 0.82 : 1);
      fgC.set(rgb(th.fg));
      accC.set(rgb(th.acc));
      readC.set(rgb(th.read));
      writeC.set(rgb(th.write));
      renderer.setPalette(tints, fgC, accC, readC, writeC);
      styleLabels();
    }

    // ---- the view ----
    const vp = new Float32Array(16), view = new Float32Array(16), proj = new Float32Array(16);
    const fr = {
      vp: vp,
      mix: 1,
      blur: 1,
      focusD: 2,
      focal: 1,
      base: 0.0075 * clamp(Math.pow(600 / Math.max(n, 1), 0.25), 0.35, 2.2),
      base0: 0.0075 * clamp(Math.pow(600 / Math.max(n, 1), 0.25), 0.35, 2.2),
      dpr: 1,
      pulse: 1,
      motion: 1,
      sat: 1,
    };
    let fitS = 1, fitX = 0, fitY = 0; // the picture's own fit on the free part of the screen (see refit)
    let fBlend = 0, foundIdx = []; // the camera leans slowly toward the group the search lit
    let cssW = 1, cssH = 1, dpr = 1;
    const VIEW_YAW = 0.6, VIEW_PITCH = 0.22, TAU = Math.PI * 2;
    let yaw = VIEW_YAW, pitch = VIEW_PITCH, zoom = 1, fit = 2.1, stretch = 1, stretchY = 1, driftT = 0, selBlend = 0;
    let focusP = 0, fFrom = 0, fTo = 0, fT0 = 0, fDur = 0, fAnim = false;
    let vAnim = false, vT0 = 0, vDur = 0, vYaw0 = 0, vPitch0 = 0, vZoom0 = 1;
    let mixV = 1, slideT0 = 0, slideDur = 1400;
    let hT0 = -1e9; // when the last highlight was asked: one ring from then
    let dynAnim = false, labelsDirty = true, camDirty = true;
    let sel = -1, hov = -1, filter = -1, foundCount = 0;
    let onSelectCb = null, onHoverCb = null;
    const liveList = [];
    const pr = new Float32Array(3); // projected point: x, y (css px, in the canvas), depth
    let camX = 0, camY = 0, camZ = 0, dist = 2;

    function resize() {
      if (destroyed) return;
      dpr = clamp(opts.dpr || globalThis.devicePixelRatio || 1, 1, 2);
      cssW = Math.max(1, canvas.clientWidth || canvas.width || 1);
      cssH = Math.max(1, canvas.clientHeight || canvas.height || 1);
      extra.dpr = dpr;
      renderer.resize(Math.round(cssW * dpr), Math.round(cssH * dpr));
      // the cloud fills the picture: its height fits the canvas, on a wide canvas it is stretched sideways (a wider cloud
      // than a sphere), on a tall one its width fits
      const asp = cssW / cssH, th = Math.tan(FOV / 2);
      stretch = asp > 1 ? Math.min(0.75 * asp, 1.8) : 1;
      // on a tall one (a phone) it is stretched upwards, so it fills the screen instead of a band across the middle
      stretchY = asp < 1 ? Math.min(0.8 / asp, 1.9) : 1;
      fit = 1 / Math.sin(Math.atan((asp >= 1 ? th : th * asp) * 0.95));
      fr.dpr = dpr;
      fr.focal = (cssH * dpr * 0.5) / Math.tan(FOV / 2);
      camDirty = true;
      labelsDirty = true;
      layoutOverlay();
      wake();
    }

    function updateCamera() {
      const p = focusP;
      // behind the chat on a tall screen the cloud is wider than the screen (the sheet covers its lower part), as in the prototype
      let dd = fit * zoom * (1 + 0.12 * (1 - p)) * (cssW < cssH ? 1 - 0.38 * (1 - p) : 1);
      const yw = yaw + (reduced ? 0 : driftT * (cssW < cssH ? 0.11 : 0.085)),
        pt = clamp(pitch + (reduced ? 0 : 0.05 * Math.sin(driftT * 0.37)), -1.35, 1.35);
      let tx = reduced ? 0 : 0.035 * Math.sin(driftT * 0.5), ty = reduced ? 0 : 0.028 * Math.cos(driftT * 0.43), tz = 0;
      if (sel >= 0 && selBlend > 0.001) {
        dispPos(sel);
        const k = 0.4 * selBlend;
        tx += (posAt[0] - tx) * k;
        ty += (posAt[1] - ty) * k;
        tz += (posAt[2] - tz) * k;
      }
      let ddd = dd;
      if (fBlend > 0.001 && foundIdx.length) {
        let cx = 0, cy = 0, cz = 0;
        for (const i of foundIdx) {
          dispPos(i);
          cx += posAt[0];
          cy += posAt[1];
          cz += posAt[2];
        }
        const k = foundIdx.length;
        cx /= k;
        cy /= k;
        cz /= k;
        let sp = 0;
        for (const i of foundIdx) {
          dispPos(i);
          sp += Math.hypot(posAt[0] - cx, posAt[1] - cy, posAt[2] - cz);
        }
        sp /= k;
        // a gentle lean: toward the group's middle, and a little closer when the group is tight
        const lean = 0.3 * fBlend * (1 - selBlend);
        tx += (cx - tx) * lean;
        ty += (cy - ty) * lean;
        tz += (cz - tz) * lean;
        ddd = dd * (1 - 0.16 * fBlend * clamp(1 - sp / 0.9, 0, 1));
      }
      dist = ddd;
      dd = ddd;
      const cp = Math.cos(pt);
      camX = tx + dd * cp * Math.sin(yw);
      camY = ty + dd * Math.sin(pt);
      camZ = tz + dd * cp * Math.cos(yw);
      perspective(proj, FOV, cssW / cssH, 0.05, 40);
      // the fit on the free part of the screen, as much as the Map is in focus
      const fk = clamp((focusP - 0.5) * 2, 0, 1), sE = 1 + (fitS - 1) * fk;
      proj[0] *= stretch * sE;
      proj[5] *= stretchY * sE;
      proj[8] = -fitX * fk;
      proj[9] = -fitY * fk;
      lookAt(view, camX, camY, camZ, tx, ty, tz);
      mul(vp, proj, view);
      fr.focusD = dd;
      fr.blur = 1 - p;
      fr.sat = 0.2 + 0.62 * p * p;
      camDirty = false;
    }

    // Keep every point inside the free part of the screen: the whole cloud, a margin of ~8%, clear of the top bar, the
    // bottom line and, with a page chosen, the card. The box of the projected points is measured and the picture's own
    // scale and shift are moved toward the fit a little at a time, so the drift does not pump the camera.
    function refit(dt) {
      let x0 = 1e9, y0 = 1e9, x1 = -1e9, y1 = -1e9, any = false;
      for (let i = 0; i < n; i++) {
        dispPos(i);
        if (!project(posAt[0], posAt[1], posAt[2])) continue;
        any = true;
        if (pr[0] < x0) x0 = pr[0];
        if (pr[0] > x1) x1 = pr[0];
        if (pr[1] < y0) y0 = pr[1];
        if (pr[1] > y1) y1 = pr[1];
      }
      if (!any) return;
      const wide = cssW >= 900, tall = cssW < cssH;
      const mx = Math.max(0.085 * cssW, 14), my = Math.max(0.085 * cssH, 14);
      const sb = sel >= 0 ? selBlend : 0;
      const L = mx, R = cssW - mx - (wide ? 400 * sb : 0);
      const T = Math.max(my, 68);
      const B = cssH - Math.max(my, tall ? 92 : 72) - (tall ? cssH * 0.46 * sb : 0);
      const bw = Math.max(x1 - x0, 1), bh = Math.max(y1 - y0, 1);
      const k = Math.min((R - L) / bw, (B - T) / bh);
      if (!(k > 0) || !isFinite(k)) return;
      // the box centre moves to the middle of the free part; screen px → clip units
      const cx = (x0 + x1) / 2, cy = (y0 + y1) / 2, fx = (L + R) / 2, fy = (T + B) / 2;
      const kk = clamp(k, 0.5, 2);
      const fkk = clamp((focusP - 0.5) * 2, 0.5, 1);
      const r = reduced ? 1 : 1 - Math.exp(-dt * 3.2);
      const sE = 1 + (fitS - 1) * fkk;
      const sNew = sE * (1 + (kk - 1) * r);
      const dx = ((fx - cx) / cssW) * 2 * r, dy = -((fy - cy) / cssH) * 2 * r;
      const kS = sNew / sE;
      // ndc' = kS * ndc + shift; the stored offset follows the same law
      const nx = kS * (fitX * fkk) + dx - (kS - 1) * ((cx / cssW) * 2 - 1);
      const ny = kS * (fitY * fkk) + dy - (kS - 1) * (1 - (cy / cssH) * 2);
      if (Math.abs(sNew - sE) > 1e-4 || Math.abs(nx - fitX * fkk) > 1e-4 || Math.abs(ny - fitY * fkk) > 1e-4) {
        fitS = 1 + (sNew - 1) / fkk;
        fitX = nx / fkk;
        fitY = ny / fkk;
        camDirty = true;
        labelsDirty = true;
      }
    }

    // the displayed position of a point (the shader mixes the two layouts the same way)
    const posAt = new Float32Array(3);
    let mixE = 1;
    function dispPos(i) {
      for (let c = 0; c < 3; c++) posAt[c] = posA[i * 3 + c] + (posB[i * 3 + c] - posA[i * 3 + c]) * mixE;
      return posAt;
    }
    // x, y in css px of the canvas and the depth of a world point, into `pr`; false when it is behind the camera
    function project(x, y, z) {
      const cw = vp[3] * x + vp[7] * y + vp[11] * z + vp[15];
      if (cw < 0.08) return false;
      pr[0] = ((vp[0] * x + vp[4] * y + vp[8] * z + vp[12]) / cw * 0.5 + 0.5) * cssW;
      pr[1] = (0.5 - (vp[1] * x + vp[5] * y + vp[9] * z + vp[13]) / cw * 0.5) * cssH;
      pr[2] = cw;
      return true;
    }
    // the radius in css px the shader will give a point at depth w (kept in step with gl.js)
    function radiusPx(i, w) {
      const b = fr.base * (0.55 + meta[i * 2] * 1.2) * (fr.focal / dpr) / w * Math.pow(dist / w, 0.8);
      return Math.max(6.5 * (1 - Math.exp(-b / 6.5)), 1.1); // the same soft ceiling as the shader's
    }
    function pick(px, py) {
      let best = -1, bd = 1e9;
      for (let i = 0; i < n; i++) {
        if (filter >= 0 && g.area[i] !== filter) continue;
        dispPos(i);
        if (!project(posAt[0], posAt[1], posAt[2])) continue;
        const r = radiusPx(i, pr[2]), reach = Math.max(r + 5, 10);
        const dx = pr[0] - px, dy = pr[1] - py, d = Math.sqrt(dx * dx + dy * dy);
        if (d > reach) continue;
        const score = d - r * 0.5 - (1 / pr[2]); // nearer the camera wins a tie
        if (score < bd) {
          bd = score;
          best = i;
        }
      }
      return best;
    }

    // ---- what is lit ----
    function computeTargets() {
      emphT.fill(0);
      const anyAnchor = sel >= 0 || hov >= 0, anyFound = foundCount > 0;
      if (filter >= 0) { for (let i = 0; i < n; i++) if (g.area[i] !== filter) emphT[i] = -1; }
      if (anyFound) { for (let i = 0; i < n; i++) if (foundT[i] === 0 && emphT[i] === 0) emphT[i] = -0.3; }
      if (anyAnchor) {
        for (let i = 0; i < n; i++) if (emphT[i] === 0) emphT[i] = -0.45;
        for (const a of [hov, sel]) {
          if (a < 0) continue;
          for (let q = g.adjOff[a]; q < g.adjOff[a + 1]; q++) {
            const j = g.adj[q];
            if (filter < 0 || g.area[j] === filter) emphT[j] = Math.max(emphT[j], 0.6);
          }
        }
        if (hov >= 0) emphT[hov] = Math.max(emphT[hov], 1);
        if (sel >= 0) emphT[sel] = 2;
      }
      for (let e = 0; e < m; e++) {
        const a = g.links[e * 2], b = g.links[e * 2 + 1];
        let l = 0;
        if (a === sel || b === sel) l = 1;
        else if (a === hov || b === hov) l = 0.75;
        else if (foundT[a] > 0 && foundT[b] > 0) l = 0.9;
        else if (emphT[a] < 0 || emphT[b] < 0) l = -1;
        else if (anyAnchor || anyFound) l = -0.6;
        edgeT[e] = l;
      }
      dynAnim = true;
      wake();
    }

    // moves the shown values a step toward the targets; true while anything still moves
    function easeDyn(dt) {
      const k = reduced ? 1 : 1 - Math.exp(-dt * 11);
      let moving = false;
      for (let i = 0; i < n; i++) {
        const o = i * 4;
        const de = emphT[i] - dyn[o], df = foundT[i] - dyn[o + 1];
        if (de !== 0) {
          dyn[o] = Math.abs(de) < 0.004 ? emphT[i] : dyn[o] + de * k;
          moving = moving || dyn[o] !== emphT[i];
        }
        if (df !== 0) {
          dyn[o + 1] = Math.abs(df) < 0.004 ? foundT[i] : dyn[o + 1] + df * k;
          moving = moving || dyn[o + 1] !== foundT[i];
        }
      }
      for (let e = 0; e < m; e++) {
        const d = edgeT[e] - edgeLvl[e];
        if (d !== 0) {
          edgeLvl[e] = Math.abs(d) < 0.004 ? edgeT[e] : edgeLvl[e] + d * k;
          moving = moving || edgeLvl[e] !== edgeT[e];
        }
      }
      renderer.uploadDyn(dyn);
      renderer.uploadEdges(edgeLvl);
      return moving;
    }
    function decayLive(dt) {
      const life = reduced ? 12 : 2.6;
      for (let q = liveList.length - 1; q >= 0; q--) {
        const i = liveList[q], o = i * 4 + 2;
        dyn[o] = Math.max(0, dyn[o] - dt / life);
        if (dyn[o] === 0) {
          liveList[q] = liveList[liveList.length - 1];
          liveList.pop();
        }
      }
      renderer.uploadDyn(dyn);
    }

    // ---- area names, in HTML over the picture ----
    const overlay = document.createElement("div");
    overlay.setAttribute("aria-hidden", "true");
    const ostyle = overlay.style;
    ostyle.position = "absolute";
    ostyle.pointerEvents = "none";
    ostyle.overflow = "hidden";
    ostyle.contain = "layout paint";
    if (canvas.parentNode) canvas.parentNode.insertBefore(overlay, canvas.nextSibling);
    const labels = [];
    const labelAreas = g.areas.slice(0, 14);
    const areaC = new Float32Array(g.areas.length * 8); // per area: centre and radius, in the first and in the refined layout
    function areaStats() {
      const A = g.areas.length, sums = new Float64Array(A * 6), cnt = new Float64Array(A);
      for (let i = 0; i < n; i++) {
        const a = g.area[i];
        cnt[a]++;
        for (let c = 0; c < 3; c++) {
          sums[a * 6 + c] += posA[i * 3 + c];
          sums[a * 6 + 3 + c] += posB[i * 3 + c];
        }
      }
      const rA = new Float64Array(A), rB = new Float64Array(A);
      for (let a = 0; a < A; a++) {
        for (let c = 0; c < 6; c++) sums[a * 6 + c] /= cnt[a] || 1;
      }
      for (let i = 0; i < n; i++) {
        const a = g.area[i];
        rA[a] += Math.hypot(
          posA[i * 3] - sums[a * 6],
          posA[i * 3 + 1] - sums[a * 6 + 1],
          posA[i * 3 + 2] - sums[a * 6 + 2],
        );
        rB[a] += Math.hypot(
          posB[i * 3] - sums[a * 6 + 3],
          posB[i * 3 + 1] - sums[a * 6 + 4],
          posB[i * 3 + 2] - sums[a * 6 + 5],
        );
      }
      for (let a = 0; a < A; a++) {
        for (let c = 0; c < 6; c++) areaC[a * 8 + c] = sums[a * 6 + c];
        areaC[a * 8 + 6] = (rA[a] / (cnt[a] || 1)) * 1.4;
        areaC[a * 8 + 7] = (rB[a] / (cnt[a] || 1)) * 1.4;
      }
    }
    for (const a of labelAreas) {
      const el = document.createElement("div"),
        dot = document.createElement("span"),
        txt = document.createElement("span");
      dot.textContent = "●";
      txt.textContent = a.name;
      el.append(dot, txt);
      const s = el.style;
      s.position = "absolute";
      s.left = "0";
      s.top = "0";
      s.display = "flex";
      s.alignItems = "center";
      s.gap = "5px";
      s.whiteSpace = "nowrap";
      s.padding = "2px 4px";
      s.fontWeight = "600";
      s.lineHeight = "1.3";
      s.letterSpacing = "0.01em";
      s.transition = reduced ? "opacity 120ms linear, visibility 120ms" : "opacity 220ms ease, visibility 220ms";
      s.willChange = "transform, opacity";
      dot.style.fontSize = "0.8em";
      overlay.appendChild(el);
      labels.push({
        el: el,
        dot: dot,
        area: g.areas.indexOf(a),
        w: 0,
        h: 0,
        x: -1e9,
        y: -1e9,
        shown: true,
        key: a.key,
      });
    }
    function styleLabels() {
      const th = THEME[theme], small = cssW < 520;
      for (const L of labels) {
        const s = L.el.style;
        s.fontSize = small ? "12px" : "12.5px"; // never under 12 px: the area name is text
        s.color = th.text;
        // a plain name with a halo of the ground colour, not a pill with a border
        // a soft pill of the ground colour, no edge: the name does not mix with the points behind it
        s.background = th.pill;
        s.border = "0";
        s.borderRadius = "10px";
        s.padding = "2px 8px";
        s.textShadow = "none";
        s.boxShadow = theme === "dark" ? "none" : "0 0 0 1px rgba(0,0,0,0.07), 0 1px 5px rgba(0,0,0,0.09)";
        s.backdropFilter = "blur(6px)";
        s.webkitBackdropFilter = "blur(6px)";
        L.dot.style.display = "none";
        L.w = 0; // measured again at the next frame
      }
      labelsDirty = true;
    }
    function layoutOverlay() {
      ostyle.left = canvas.offsetLeft + "px";
      ostyle.top = canvas.offsetTop + "px";
      ostyle.width = cssW + "px";
      ostyle.height = cssH + "px";
      for (const L of labels) L.w = 0;
    }
    const rects = [];
    for (let i = 0; i < labels.length; i++) rects.push([0, 0, 0, 0]);
    function updateLabels() {
      labelsDirty = false;
      if (labels.length === 0) return;
      let sx = -1e9, sy = -1e9;
      if (sel >= 0) {
        dispPos(sel);
        if (project(posAt[0], posAt[1], posAt[2])) {
          sx = pr[0];
          sy = pr[1];
        }
      }
      let placed = 0;
      const op = clamp((focusP - 0.5) * 2, 0, 1) * (0.88 + 0.12 * focusP); // only when the Map is in focus
      for (const L of labels) {
        if (L.w === 0) {
          L.w = L.el.offsetWidth;
          L.h = L.el.offsetHeight;
        }
        const a = L.area, o = a * 8;
        const cx = areaC[o] + (areaC[o + 3] - areaC[o]) * mixE,
          cy = areaC[o + 1] + (areaC[o + 4] - areaC[o + 1]) * mixE;
        const cz = areaC[o + 2] + (areaC[o + 5] - areaC[o + 2]) * mixE,
          rad = areaC[o + 6] + (areaC[o + 7] - areaC[o + 6]) * mixE;
        let show = project(cx, cy, cz);
        let x = 0, y = 0;
        if (show) {
          const rpx = rad * (fr.focal / dpr) / pr[2];
          x = clamp(pr[0], L.w / 2 + 6, cssW - L.w / 2 - 6);
          y = pr[1] - rpx * 0.75 - L.h / 2 - 6;
          y = clamp(y, L.h / 2 + 6, cssH - L.h / 2 - (cssW < 640 ? 76 : 56));
          // never over the selected point: one try above it, then the name steps aside
          if (Math.abs(sx - x) < L.w / 2 + 14 && Math.abs(sy - y) < L.h / 2 + 14) {
            y = sy - L.h / 2 - 22;
            if (y < L.h / 2 + 6 || (Math.abs(sx - x) < L.w / 2 + 14 && Math.abs(sy - y) < L.h / 2 + 14)) show = false;
          }
          // names do not sit on each other: the larger area keeps its place
          if (show) {
            for (let q = 0; q < placed; q++) {
              const r = rects[q];
              if (
                x - L.w / 2 < r[2] + 4 && x + L.w / 2 > r[0] - 4 && y - L.h / 2 < r[3] + 3 && y + L.h / 2 > r[1] - 3
              ) {
                show = false;
                break;
              }
            }
          }
        }
        if (show) {
          const r = rects[placed++];
          r[0] = x - L.w / 2;
          r[1] = y - L.h / 2;
          r[2] = x + L.w / 2;
          r[3] = y + L.h / 2;
          if (Math.abs(L.x - x) > 0.3 || Math.abs(L.y - y) > 0.3) {
            L.el.style.transform = "translate3d(" + (x - L.w / 2).toFixed(1) + "px," + (y - L.h / 2).toFixed(1) +
              "px,0)";
            L.x = x;
            L.y = y;
          }
        }
        const faded = filter >= 0 && filter !== a;
        const o2 = show ? (faded ? 0.38 : op) : 0;
        if (L.shown !== show || L.op !== o2) {
          L.el.style.opacity = String(o2);
          L.el.style.visibility = o2 > 0 ? "visible" : "hidden"; // out of focus the names are not there at all
          L.shown = show;
          L.op = o2;
        }
      }
    }

    // ---- time ----
    let raf = 0, last = 0, frames = 0;
    const ring = new Float32Array(60);
    let ringN = 0, ringI = 0;
    function wake() {
      if (!raf && !destroyed) raf = requestAnimationFrame(frame);
    }
    function render(now) {
      const dt = last ? Math.min(0.1, (now - last) / 1000) : 0.016;
      last = now;
      if (fAnim) {
        const u = fDur > 0 ? (now - fT0) / fDur : 1;
        if (u >= 1) {
          focusP = fTo;
          fAnim = false;
        } else focusP = fFrom + (fTo - fFrom) * smooth(Math.max(u, 0));
        camDirty = true;
        labelsDirty = true;
      }
      if (vAnim) {
        // the way back to the first view, turning the short way round, on the same curve as the focus move
        const u = vDur > 0 ? (now - vT0) / vDur : 1;
        const e = u >= 1 ? 1 : smooth(Math.max(u, 0));
        const dy = ((((VIEW_YAW - vYaw0) % TAU) + TAU + Math.PI) % TAU) - Math.PI;
        yaw = vYaw0 + dy * e;
        pitch = vPitch0 + (VIEW_PITCH - vPitch0) * e;
        zoom = vZoom0 + (1 - vZoom0) * e;
        if (u >= 1) vAnim = false;
        camDirty = true;
        labelsDirty = true;
      }
      if (mixV < 1) {
        mixV = reduced ? 1 : Math.min(1, (now - slideT0) / slideDur);
        mixE = smooth(mixV);
        if (mixV >= 1) mixE = 1;
        fr.mix = mixE;
        camDirty = true;
        labelsDirty = true;
      }
      if (dynAnim) dynAnim = easeDyn(dt);
      if (liveList.length) decayLive(dt);
      let drifting = false;
      if (!reduced && n > 0) {
        drifting = true;
        driftT += dt * (dragging ? 0 : 1.0) * (1 - 0.7 * focusP);
        camDirty = true;
        labelsDirty = true;
      }
      if (sel >= 0 || selBlend > 0) {
        const to = sel >= 0 && focusP > 0.5 ? 1 : 0;
        const k = reduced ? 1 : 1 - Math.exp(-dt * 4);
        const nb = selBlend + (to - selBlend) * k;
        selBlend = Math.abs(to - nb) < 0.003 ? to : nb;
        camDirty = true;
        labelsDirty = true;
      }
      {
        const to = foundIdx.length ? 1 : 0;
        if (fBlend !== to) {
          const nb = fBlend + (to - fBlend) * (reduced ? 1 : 1 - Math.exp(-dt * 0.9));
          fBlend = Math.abs(to - nb) < 0.004 ? to : nb;
          camDirty = true;
          labelsDirty = true;
        }
      }
      if (hoverDirty && focusP <= 0.6) hoverDirty = false;
      if (hoverDirty && !dragging) {
        hoverDirty = false;
        const h = pick(hoverX, hoverY);
        if (h !== hov) {
          hov = h;
          canvas.style.cursor = h >= 0 ? "pointer" : "";
          computeTargets();
          if (onHoverCb) emitHover(h);
        }
      }
      if (camDirty) updateCamera();
      if (focusP > 0.5 && n > 0) refit(dt);
      fr.pulse = reduced ? 1 : clamp((now - hT0) / 1500, 0, 1);
      fr.motion = reduced ? 0 : 1;
      renderer.draw(fr);
      if (labelsDirty) updateLabels();
      frames++;
      stats.draws = 2;
      if (stats.firstFrameMs === null) stats.firstFrameMs = now - t0;
      return drifting;
    }
    function frame(now) {
      raf = 0;
      if (destroyed || lost) return;
      const prev = last;
      const c0 = performance.now();
      const drifting = render(now);
      const c = performance.now() - c0; // the main thread's share of the frame (the GPU's is not visible from here)
      extra.cpuMs = extra.cpuMs === 0 ? c : extra.cpuMs * 0.95 + c * 0.05;
      if (c > extra.cpuMaxMs) extra.cpuMaxMs = c;
      if (prev) {
        ring[ringI] = now - prev;
        ringI = (ringI + 1) % 60;
        if (ringN < 60) ringN++;
      }
      let fpsSum = 0;
      for (let i = 0; i < ringN; i++) fpsSum += ring[i];
      stats.fps = ringN > 4 && fpsSum > 0 ? Math.round((1000 * ringN) / fpsSum * 10) / 10 : stats.fps;
      const hot = fAnim || vAnim || mixV < 1 || dynAnim || liveList.length > 0 || drifting ||
        selBlend !== (sel >= 0 && focusP > 0.5 ? 1 : 0) || fBlend !== (foundIdx.length ? 1 : 0) ||
        (foundCount > 0 && !reduced && now - hT0 < 1600) || hoverDirty;
      if (hot) raf = requestAnimationFrame(frame);
      else {
        last = 0; // the next wake starts a fresh step
        ringN = 0;
        ringI = 0;
      }
    }

    // ---- select, hover ----
    function infoFor(i) {
      dispPos(i);
      const ok = project(posAt[0], posAt[1], posAt[2]);
      const nb = [];
      for (let q = g.adjOff[i]; q < g.adjOff[i + 1]; q++) nb.push(g.adj[q]);
      nb.sort((a, b) => g.deg[b] - g.deg[a] || a - b);
      return {
        x: ok ? pr[0] : -1,
        y: ok ? pr[1] : -1,
        path: g.path[i],
        title: g.title[i],
        area: g.areas[g.area[i]].name,
        areaKey: g.areas[g.area[i]].key,
        updated: g.upd[i],
        degree: g.deg[i],
        neighbours: nb.slice(0, 12).map((j) => ({ path: g.path[j], title: g.title[j], area: g.areas[g.area[j]].name })),
      };
    }
    function emitHover(i) {
      if (!onHoverCb) return;
      try {
        if (i < 0) onHoverCb(null, null);
        else {
          const f = infoFor(i);
          onHoverCb(g.path[i], { x: f.x, y: f.y, title: f.title, area: f.area });
        }
      } catch (_e) {
        // a page's callback that throws must not stop the picture
      }
    }
    function selectIdx(i, quiet) {
      if (i === sel) return;
      sel = i;
      computeTargets();
      camDirty = true;
      if (!quiet && onSelectCb) {
        try {
          if (i < 0) onSelectCb(null, null);
          else onSelectCb(g.path[i], infoFor(i));
        } catch (_e) {
          // as above
        }
      }
      wake();
    }
    const indexOf = new Map();
    for (let i = 0; i < n; i++) if (!indexOf.has(g.path[i])) indexOf.set(g.path[i], i);

    // ---- the walk from point to point (keyboard) ----
    let anchor = -1, anchorPos = -1;
    const trail = [];
    function visible(i) {
      return filter < 0 || g.area[i] === filter;
    }
    function neighboursOf(i) {
      const out = [];
      for (let q = g.adjOff[i]; q < g.adjOff[i + 1]; q++) if (visible(g.adj[q])) out.push(g.adj[q]);
      out.sort((a, b) => g.deg[b] - g.deg[a] || a - b);
      return out;
    }
    function bestVisible(from, dir) { // the next point in a fixed order (degree, then index) among the visible ones
      const ord = [];
      for (let i = 0; i < n; i++) if (visible(i)) ord.push(i);
      if (ord.length === 0) return -1;
      ord.sort((a, b) => g.deg[b] - g.deg[a] || a - b);
      const at = ord.indexOf(from);
      if (at < 0) return ord[0];
      return ord[(at + dir + ord.length) % ord.length];
    }
    function step(kind) {
      if (n === 0) return;
      if (sel < 0) {
        const b = bestVisible(-1, 1);
        anchor = -1;
        trail.length = 0;
        if (b >= 0) selectIdx(b, false);
        return;
      }
      if (kind === "neighbour") {
        const nb = neighboursOf(sel);
        if (nb.length === 0) {
          selectIdx(bestVisible(sel, 1), false);
          return;
        }
        let pick2 = nb.find((j) => !trail.includes(j));
        if (pick2 === undefined) pick2 = nb[0];
        trail.push(sel);
        if (trail.length > 6) trail.shift();
        anchor = -1;
        selectIdx(pick2, false);
        return;
      }
      const dir = kind === "prev" ? -1 : 1;
      if (anchor < 0 || (sel !== anchor && !neighboursOf(anchor).includes(sel))) {
        anchor = sel;
        anchorPos = -1;
      }
      const nb = neighboursOf(anchor);
      if (nb.length === 0) {
        anchor = -1;
        selectIdx(bestVisible(sel, dir), false);
        return;
      }
      anchorPos = anchorPos < 0 ? (dir > 0 ? 0 : nb.length - 1) : (anchorPos + dir + nb.length) % nb.length;
      const keep = anchor;
      selectIdx(nb[anchorPos], false);
      anchor = keep;
    }

    // ---- the pointer: drag turns, wheel and pinch zoom, a tap selects ----
    let dragging = false, hoverDirty = false, hoverX = 0, hoverY = 0;
    const ptrs = [];
    let moved = 0, pinchD = 0, lost = false;
    const interactive = () => focusP > 0.6 && !lost;
    function local(e) {
      const r = canvas.getBoundingClientRect();
      return [e.clientX - r.left, e.clientY - r.top];
    }
    function onDown(e) {
      if (!interactive() || ptrs.length >= 2) return;
      const [x, y] = local(e);
      ptrs.push({ id: e.pointerId, x: x, y: y });
      try {
        canvas.setPointerCapture(e.pointerId);
      } catch (_e) {
        // the pointer is gone already
      }
      if (ptrs.length === 1) {
        moved = 0;
      } else pinchD = Math.hypot(ptrs[0].x - ptrs[1].x, ptrs[0].y - ptrs[1].y);
      dragging = true;
    }
    function onMove(e) {
      if (!interactive()) return;
      const [x, y] = local(e);
      const p = ptrs.find((q) => q.id === e.pointerId);
      if (!p) {
        hoverX = x;
        hoverY = y;
        hoverDirty = true;
        wake();
        return;
      }
      const dx = x - p.x, dy = y - p.y;
      p.x = x;
      p.y = y;
      if (ptrs.length === 2) {
        const d = Math.hypot(ptrs[0].x - ptrs[1].x, ptrs[0].y - ptrs[1].y);
        vAnim = false;
        if (pinchD > 0 && d > 0) zoom = clamp(zoom * (pinchD / d), 0.3, 2.4);
        pinchD = d;
        moved = 99;
      } else {
        moved += Math.abs(dx) + Math.abs(dy);
        vAnim = false;
        yaw -= dx * 0.0065;
        pitch = clamp(pitch + dy * 0.0065, -1.35, 1.35);
      }
      camDirty = true;
      labelsDirty = true;
      wake();
    }
    function onUp(e) {
      const at = ptrs.findIndex((q) => q.id === e.pointerId);
      if (at < 0) return;
      const wasTap = ptrs.length === 1 && moved < 6;
      ptrs.splice(at, 1);
      if (ptrs.length === 0) dragging = false;
      if (wasTap && e.type === "pointerup") {
        const [x, y] = local(e);
        selectIdx(pick(x, y), false);
      }
      wake();
    }
    function onLeave() {
      if (hov >= 0 && !dragging) {
        hov = -1;
        computeTargets();
        emitHover(-1);
      }
      hoverDirty = false;
      canvas.style.cursor = "";
    }
    function onWheel(e) {
      if (!interactive()) return;
      e.preventDefault();
      vAnim = false;
      zoom = clamp(zoom * Math.exp(e.deltaY * (e.deltaMode === 1 ? 0.04 : 0.0012)), 0.3, 2.4);
      camDirty = true;
      labelsDirty = true;
      wake();
    }
    canvas.addEventListener("pointerdown", onDown);
    canvas.addEventListener("pointermove", onMove);
    canvas.addEventListener("pointerup", onUp);
    canvas.addEventListener("pointercancel", onUp);
    canvas.addEventListener("pointerleave", onLeave);
    canvas.addEventListener("wheel", onWheel, { passive: false });
    let lostTimer = 0;
    function onLost(e) {
      e.preventDefault(); // so that the browser may give the context back
      lost = true;
      // a context that does not come back leaves an empty canvas: after a while the page is told and shows its list
      clearTimeout(lostTimer);
      lostTimer = setTimeout(() => {
        if (lost && !destroyed && typeof opts.onFail === "function") opts.onFail();
      }, 5000);
    }
    function onRestored() {
      clearTimeout(lostTimer);
      const r = globalThis.KedalioGL.create(canvas);
      if (!r) return;
      renderer = r;
      stats.renderer = r.name;
      renderer.setGraph(graph);
      applyTheme();
      resize();
      dynAnim = true;
      lost = false;
      wake();
    }
    canvas.addEventListener("webglcontextlost", onLost);
    canvas.addEventListener("webglcontextrestored", onRestored);
    const ro = typeof ResizeObserver === "function" ? new ResizeObserver(() => resize()) : null;
    if (ro) ro.observe(canvas);

    // ---- the worker ----
    let worker = null, jobId = 0;
    function startWorker() {
      if (extra.refined || n < 2 || typeof Worker !== "function" || !SRC) return;
      try {
        const u = new URL(SRC, location.href);
        if (u.origin !== location.origin) return; // a worker of the page's own origin only
        u.pathname = u.pathname.replace(/map3d\.js$/, "map3d-worker.js");
        worker = new Worker(u.href);
      } catch (_e) {
        worker = null;
        return;
      }
      const id = ++jobId;
      worker.onmessage = function (e) {
        try {
          const d = e.data;
          if (!d || d.id !== id || !(d.pos instanceof Float32Array) || d.pos.length !== n * 3) return;
          for (let i = 0; i < d.pos.length; i++) if (!Number.isFinite(d.pos[i])) return;
          normalise(d.pos, n, fillFor(n));
          applyRefined(d.pos, typeof d.ms === "number" ? d.ms : 0);
        } catch (_e) {
          // a bad answer leaves the quick layout, which is a good one
        } finally {
          if (worker) {
            worker.terminate();
            worker = null;
          }
        }
      };
      worker.onerror = function () {
        if (worker) {
          worker.terminate();
          worker = null;
        }
      };
      worker.postMessage({ id: id, n: n, links: g.links.slice(), area: g.area.slice(), pos: new Float32Array(posB) });
    }
    function applyRefined(pos, ms) {
      posA.set(posB); // what is on screen now (the slide of an earlier refine is not running: there is only one)
      posB.set(pos);
      extra.refined = true;
      stats.layoutMs = ms;
      fillEdges();
      renderer.uploadPositions(posA, posB, edgeA, edgeB);
      areaStats();
      if (cacheKey) cacheWrite(cacheKey, g.fp, n, posB);
      mixV = 0;
      mixE = 0;
      fr.mix = 0;
      slideT0 = performance.now();
      slideDur = Math.round(900 + Math.min(900, n * 0.15));
      camDirty = true;
      labelsDirty = true;
      wake();
    }

    // ---- the API ----
    areaStats();
    let resolveReady = null;
    const isReady = new Promise((resolve) => {
      resolveReady = resolve;
    });
    function setFocus(p, o) {
      if (destroyed) return;
      p = clamp(Number(p) || 0, 0, 1);
      const animate = !o || o.animate !== false;
      const now = performance.now();
      if (!animate || p === focusP) {
        focusP = p;
        fTo = p;
        fAnim = false;
      } else {
        fFrom = focusP; // from where it is: an interrupted move turns round from here
        fTo = p;
        fT0 = now;
        fDur = o && Number.isFinite(o.duration) ? Math.max(0, o.duration) : reduced ? 160 : p > fFrom ? 950 : 750;
        fAnim = true;
      }
      camDirty = true;
      labelsDirty = true;
      if (focusP <= 0.6 && (hov >= 0 || dragging)) {
        hov = -1;
        computeTargets();
      }
      wake();
    }
    Object.assign(api, {
      ready: isReady,
      setFocus: setFocus,
      getFocus: () => focusP,
      highlight: function (paths) {
        if (destroyed) return;
        foundT.fill(0);
        foundCount = 0;
        foundIdx = [];
        for (const p of Array.isArray(paths) ? paths : []) {
          const i = indexOf.get(p);
          if (i !== undefined && foundT[i] === 0) {
            foundT[i] = 1;
            foundCount++;
            foundIdx.push(i);
          }
        }
        hT0 = performance.now();
        computeTargets();
      },
      clearHighlight: function () {
        if (destroyed) return;
        foundT.fill(0);
        foundCount = 0;
        foundIdx = [];
        computeTargets();
      },
      pulse: function (paths, kind) {
        if (destroyed) return;
        for (const p of Array.isArray(paths) ? paths : []) {
          const i = indexOf.get(p);
          if (i === undefined) continue;
          if (dyn[i * 4 + 2] === 0) liveList.push(i);
          dyn[i * 4 + 2] = 1;
          dyn[i * 4 + 3] = kind === "write" ? 1 : 0;
        }
        renderer.uploadDyn(dyn);
        wake();
      },
      select: function (path) {
        if (destroyed) return;
        const i = path === null || path === undefined ? -1 : indexOf.get(path);
        anchor = -1;
        trail.length = 0;
        selectIdx(i === undefined ? -1 : i, false);
      },
      onSelect: (cb) => {
        onSelectCb = typeof cb === "function" ? cb : null;
      },
      onHover: (cb) => {
        onHoverCb = typeof cb === "function" ? cb : null;
      },
      filterArea: function (key) {
        if (destroyed) return;
        let f = -1;
        if (key !== null && key !== undefined) f = g.areas.findIndex((a) => a.key === key);
        if (f === filter) return;
        filter = f;
        if (sel >= 0 && f >= 0 && g.area[sel] !== f) selectIdx(-1, false);
        computeTargets();
        labelsDirty = true;
      },
      step: function (kind) {
        if (!destroyed && !lost) step(kind === "prev" || kind === "neighbour" ? kind : "next");
      },
      // where a page is on the canvas now (css px), for a preview that follows it; null when it is not in view
      project: function (path) {
        const i = indexOf.get(path);
        if (destroyed || i === undefined) return null;
        dispPos(i);
        if (!project(posAt[0], posAt[1], posAt[2])) return null;
        return { x: pr[0], y: pr[1], visible: pr[0] >= 0 && pr[1] >= 0 && pr[0] <= cssW && pr[1] <= cssH };
      },
      resetView: function (o) {
        if (destroyed) return;
        if (o && o.animate) {
          vYaw0 = yaw;
          vPitch0 = pitch;
          vZoom0 = zoom;
          vT0 = performance.now();
          vDur = Number.isFinite(o.duration) ? Math.max(0, o.duration) : 700;
          vAnim = true;
        } else {
          yaw = VIEW_YAW;
          pitch = VIEW_PITCH;
          zoom = 1;
          vAnim = false;
        }
        camDirty = true;
        wake();
      },
      setTheme: function (t) {
        if (destroyed) return;
        theme = t === "dark" ? "dark" : "light";
        applyTheme();
        wake();
      },
      setReducedMotion: function (b) {
        reduced = !!b;
        for (const L of labels) {
          L.el.style.transition = reduced
            ? "opacity 120ms linear, visibility 120ms"
            : "opacity 220ms ease, visibility 220ms";
        }
        if (reduced) {
          mixV = 1;
          mixE = 1;
          fr.mix = 1;
        }
        camDirty = true;
        labelsDirty = true;
        wake();
      },
      resize: resize,
      stats: function () {
        const o = Object.assign({}, stats, extra); // a copy: the caller keeps what it read
        extra.cpuMaxMs = 0;
        // the diameters on screen (css px) of the points inside the picture: the 2nd and the 98th percentile, and the
        // extremes; the page checks that depth shows in them
        const d = [], box = [1e9, 1e9, -1e9, -1e9];
        for (let i = 0; i < n; i++) {
          dispPos(i);
          if (!project(posAt[0], posAt[1], posAt[2])) continue;
          box[0] = Math.min(box[0], pr[0]);
          box[1] = Math.min(box[1], pr[1]);
          box[2] = Math.max(box[2], pr[0]);
          box[3] = Math.max(box[3], pr[1]);
          if (pr[0] < 0 || pr[1] < 0 || pr[0] > cssW || pr[1] > cssH) continue;
          d.push(2 * radiusPx(i, pr[2]));
        }
        d.sort((a, b) => a - b);
        const at = (f) => (d.length ? d[Math.min(d.length - 1, Math.floor(f * d.length))] : 0);
        o.dots = {
          box: box,
          canvas: [cssW, cssH],
          n: d.length,
          min: at(0),
          p2: at(0.02),
          p98: at(0.98),
          max: d.length ? d[d.length - 1] : 0,
        };
        return o;
      },
      destroy: function () {
        if (destroyed) return;
        destroyed = true;
        clearTimeout(lostTimer);
        if (raf) cancelAnimationFrame(raf);
        raf = 0;
        if (worker) worker.terminate();
        worker = null;
        if (ro) ro.disconnect();
        canvas.removeEventListener("pointerdown", onDown);
        canvas.removeEventListener("pointermove", onMove);
        canvas.removeEventListener("pointerup", onUp);
        canvas.removeEventListener("pointercancel", onUp);
        canvas.removeEventListener("pointerleave", onLeave);
        canvas.removeEventListener("wheel", onWheel);
        canvas.removeEventListener("webglcontextlost", onLost);
        canvas.removeEventListener("webglcontextrestored", onRestored);
        overlay.remove();
        canvas.style.touchAction = "";
        canvas.style.cursor = "";
        onSelectCb = null;
        onHoverCb = null;
        renderer.destroy();
      },
    });

    applyTheme();
    resize();
    // the first frame, now: nothing waits for the worker
    render(performance.now());
    if (labelsDirty) updateLabels();
    resolveReady(undefined);
    startWorker();
    wake();
    return api;
  }

  globalThis.KedalioMap = { create: create, version: 1 };
})();
