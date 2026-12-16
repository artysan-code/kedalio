// The map of the whole memory (core/ui/map.go): one point per page, drawn on a canvas. It reads one JSON answer of the
// page's own server (/map/data), has the layout made once by a worker (map-worker.js), and draws only what is in view.
// Every text from the memory goes to the canvas with fillText or into the page with textContent, never as markup;
// every address starts with the page's secret path (data-base on <body>). No library, no request to another address.
(function () {
  "use strict";
  const root = document.getElementById("map");
  if (!root) return;

  const base = document.body.dataset.base || "";
  const lang = document.documentElement.lang || "en";
  const $ = function (id) {
    return document.getElementById(id);
  };
  const canvas = $("map-canvas"),
    stage = $("map-stage"),
    bar = $("map-bar"),
    qIn = $("map-q"),
    foundEl = $("map-found");
  const areasBox = $("map-areas"),
    keysEl = $("map-keys"),
    overlay = $("map-overlay"),
    overlayText = $("map-overlay-text");
  const retry = $("map-retry"), preview = $("map-preview"), pTitle = $("map-ptitle"), pMeta = $("map-pmeta");
  const pLinks = $("map-plinks"), pOpen = $("map-popen"), pClose = $("map-pclose"), live = $("map-live");
  const ctx = canvas.getContext("2d", { alpha: true });
  if (!ctx) return;

  const words = {};
  root.querySelectorAll("#map-words [data-k]").forEach(function (el) {
    words[el.dataset.k] = el.textContent;
  });
  function t(key) {
    let s = words[key] || key, i = 1;
    for (; i < arguments.length; i++) s = s.replace(/%[sd]/, () => String(arguments[i])); // a function: `$&` in a value is not read as a pattern
    return s;
  }

  const motionQuery = matchMedia("(prefers-reduced-motion: reduce)");
  const darkQuery = matchMedia("(prefers-color-scheme: dark)");
  let reduce = motionQuery.matches;
  motionQuery.addEventListener("change", function () {
    reduce = motionQuery.matches;
  });

  // ---- colours: the page's own variables, with the look of the proposal as the fallback ----
  const C = {
    dark: false,
    ground: "#fbfbfd",
    text: "#1d1d1f",
    muted: "#63636b",
    line: "#d5d5dc",
    accent: "#1b3cc4",
    tints: [],
  };
  const HUES = [212, 168, 32, 276, 346, 96, 192, 52, 254, 14, 128, 304, 232, 72];
  function lumOf(c) {
    const m = /^#([0-9a-f]{6})$/i.exec(c.trim());
    if (m) {
      const n = parseInt(m[1], 16);
      return (0.2126 * (n >> 16) + 0.7152 * ((n >> 8) & 255) + 0.0722 * (n & 255)) / 255;
    }
    return darkQuery.matches ? 0 : 1;
  }
  function readColors() {
    const cs = getComputedStyle(root);
    const get = function (name, dark, light) {
      const v = cs.getPropertyValue(name).trim();
      return v || (darkQuery.matches ? dark : light);
    };
    C.ground = get("--ground", "#0d0d0f", "#fbfbfd");
    C.dark = lumOf(C.ground) < 0.5;
    C.text = get("--text", "#f3f3f5", "#1d1d1f");
    C.muted = get("--muted", "#9d9da6", "#63636b");
    C.line = get("--line", "#35353c", "#d5d5dc");
    C.accent = get("--accent", "#afbeff", "#1b3cc4");
    // a tint barely there: the area is felt before it is read
    C.tints = HUES.map(function (h) {
      return "hsl(" + h + "," + (C.dark ? 26 : 22) + "%," + (C.dark ? 68 : 52) + "%)";
    });
    C.tints.push(C.dark ? "hsl(230,6%,62%)" : "hsl(230,6%,52%)"); // the top level and the areas past the palette
    C.font = '500 12px Inter, "Inter Variable", system-ui, -apple-system, "Segoe UI", sans-serif';
  }
  readColors();
  darkQuery.addEventListener("change", function () {
    readColors();
    request();
  });
  new MutationObserver(function () {
    readColors();
    request();
  }).observe(document.documentElement, { attributes: true, attributeFilter: ["data-theme", "class"] });

  // ---- state ----
  let G = null; // the graph, in typed arrays
  let worker = null, booted = 0;
  const cam = { x: 0, y: 0, k: 1 }, tgt = { x: 0, y: 0, k: 1 };
  let kFit = 1, kMin = 0.5, kMax = 50, vw = 0, vh = 0, dpr = 1;
  let hover = -1, sel = -1, areaSel = -1, levelsVersion = 0;
  let match = null, matchN = 0, serverHits = null;
  let lvl = null, focusKey = "", mixNow = 0, mixTgt = 0; // lvl: 0 dim, 1 normal, 2 lit
  const pulses = new Map(), recent = new Map();
  const vel = { x: 0, y: 0 };
  let sx = null, sy = null;
  let running = false, last = 0;

  function show(el, on) {
    el.hidden = !on;
  }
  function say(text) {
    live.textContent = "";
    live.textContent = text;
  }

  // ---- loading ----
  function boot() {
    const id = ++booted;
    overlay.classList.remove("is-failed");
    overlayText.textContent = t("map.loading");
    show(retry, false);
    show(overlay, true);
    const folder = root.dataset.folder ? "?folder=" + encodeURIComponent(root.dataset.folder) : "";
    fetch(base + "/map/data" + folder, { credentials: "same-origin", cache: "no-store" })
      .then(function (r) {
        return r.json();
      })
      .then(function (j) {
        if (id !== booted) return;
        if (j.status !== "ready") {
          fail(j.message);
          return;
        }
        build(j);
      })
      .catch(function () {
        if (id === booted) fail("");
      });
  }
  function fail(message) {
    overlay.classList.add("is-failed");
    overlayText.textContent = message || t("map.fail");
    retry.textContent = t("map.retry");
    show(retry, true);
    show(overlay, true);
  }
  retry.addEventListener("click", boot);

  function hashStr(s, h) {
    h = h === undefined ? 2166136261 : h;
    for (let i = 0; i < s.length; i++) {
      h ^= s.charCodeAt(i);
      h = Math.imul(h, 16777619) >>> 0;
    }
    return h >>> 0;
  }

  function build(j) {
    const rows = j.nodes, n = rows.length;
    const g = {
      n: n,
      path: new Array(n),
      title: new Array(n),
      upd: new Array(n),
      deg: new Int32Array(n),
      area: new Int32Array(n),
      hay: new Array(n),
    };
    const keyOf = [], byKey = new Map();
    for (let i = 0; i < n; i++) {
      const r = rows[i];
      g.path[i] = r[0];
      g.title[i] = r[1] || prettyPath(r[0]);
      g.upd[i] = r[2];
      g.deg[i] = r[3] | 0;
      const s = r[0].indexOf("/"), key = s > 0 ? r[0].slice(0, s) : "";
      let a = byKey.get(key);
      if (a === undefined) {
        a = keyOf.length;
        byKey.set(key, a);
        keyOf.push({ key: key, n: 0 });
      }
      keyOf[a].n++;
      g.area[i] = a;
      g.hay[i] = norm(g.title[i] + " " + r[0]);
    }
    // the areas in order of size: the biggest has the first tint
    const rank = keyOf.map(function (_a, i) {
      return i;
    }).sort(function (a, b) {
      return keyOf[b].n - keyOf[a].n || (keyOf[a].key < keyOf[b].key ? -1 : 1);
    });
    const newIdx = new Int32Array(keyOf.length);
    g.areas = rank.map(function (old, r) {
      newIdx[old] = r;
      const k = keyOf[old];
      return {
        key: k.key,
        n: k.n,
        label: k.key ? prettyPath(k.key + ".md") : t("map.area.root"),
        tint: k.key ? Math.min(r, HUES.length - 1) : HUES.length,
      };
    });
    for (let i = 0; i < n; i++) g.area[i] = newIdx[g.area[i]];
    const m = j.links.length;
    g.links = new Int32Array(2 * m);
    for (let i = 0; i < m; i++) {
      g.links[2 * i] = j.links[i][0];
      g.links[2 * i + 1] = j.links[i][1];
    }
    g.more = j.more;
    g.total = j.total;
    // neighbours both ways, in one array (CSR)
    const cnt = new Int32Array(n + 1);
    for (let i = 0; i < 2 * m; i++) cnt[g.links[i] + 1]++;
    for (let i = 0; i < n; i++) cnt[i + 1] += cnt[i];
    g.adjStart = cnt;
    g.adj = new Int32Array(2 * m);
    const fill = cnt.slice(0, n);
    for (let i = 0; i < m; i++) {
      const a = g.links[2 * i], b = g.links[2 * i + 1];
      g.adj[fill[a]++] = b;
      g.adj[fill[b]++] = a;
    }
    // degree as the page counts it (the core's number is the same, unless the answer was cut)
    for (let i = 0; i < n; i++) g.deg[i] = Math.max(g.deg[i], g.adjStart[i + 1] - g.adjStart[i]);
    g.sq = Float32Array.from(g.deg, Math.sqrt);
    g.order = Int32Array.from({ length: n }, function (_, i) {
      return i;
    }).sort(function (a, b) {
      return g.deg[b] - g.deg[a] || a - b;
    });
    g.index = new Map();
    for (let i = 0; i < n; i++) g.index.set(g.path[i], i);
    G = g;
    layoutFor(g);
  }

  function prettyPath(p) {
    const s = p.slice(p.lastIndexOf("/") + 1).replace(/\.md$/, "").replace(/[-_]/g, " ");
    return s.charAt(0).toUpperCase() + s.slice(1);
  }
  function norm(s) {
    return s.normalize("NFD").replace(/[̀-ͯ]/g, "").toLowerCase();
  }

  // ---- the layout: from the cache of this browser, else from the worker, once ----
  function fingerprint(g) {
    let h = 2166136261;
    for (let i = 0; i < g.n; i++) h = hashStr(g.path[i], h);
    for (let i = 0; i < g.links.length; i++) {
      h ^= g.links[i];
      h = Math.imul(h, 16777619) >>> 0;
    }
    return "kedalio.map.v1." + g.n + "." + (g.links.length >> 1) + "." + (h >>> 0).toString(16);
  }
  function packPos(pos) {
    let s = 0;
    for (let i = 0; i < pos.length; i++) s = Math.max(s, Math.abs(pos[i]));
    s = s || 1;
    const q = new Int16Array(pos.length);
    for (let i = 0; i < pos.length; i++) q[i] = Math.round(pos[i] / s * 32767);
    const b = new Uint8Array(q.buffer);
    let str = "";
    for (let i = 0; i < b.length; i += 8192) str += String.fromCharCode.apply(null, b.subarray(i, i + 8192));
    return s + ";" + btoa(str);
  }
  function unpackPos(v, len) {
    const at = v.indexOf(";");
    if (at < 0) return null;
    const s = parseFloat(v.slice(0, at)), str = atob(v.slice(at + 1)), b = new Uint8Array(str.length);
    for (let i = 0; i < str.length; i++) b[i] = str.charCodeAt(i);
    if (b.length !== len * 2 * 2) return null;
    const q = new Int16Array(b.buffer), pos = new Float32Array(len * 2);
    for (let i = 0; i < pos.length; i++) pos[i] = q[i] / 32767 * s;
    return pos;
  }
  function remember(key, pos) {
    try {
      const idx = JSON.parse(sessionStorage.getItem("kedalio.map.keys") || "[]").filter(function (k) {
        return k !== key;
      });
      idx.push(key);
      while (idx.length > 3) sessionStorage.removeItem(idx.shift());
      sessionStorage.setItem(key, packPos(pos));
      sessionStorage.setItem("kedalio.map.keys", JSON.stringify(idx));
    } catch { /* a full or closed store: the layout is made again next time */ }
  }

  function layoutFor(g) {
    const key = fingerprint(g);
    try {
      const v = sessionStorage.getItem(key), pos = v && unpackPos(v, g.n);
      if (pos) {
        ready(g, pos);
        return;
      }
    } catch { /* no store */ }
    const seed = new Uint32Array(g.n);
    for (let i = 0; i < g.n; i++) seed[i] = hashStr(g.path[i]);
    const size = Int32Array.from(g.areas, function (a) {
      return a.n;
    });
    const job = { n: g.n, links: g.links.slice(), area: g.area.slice(), size: size, seed: seed };
    const slow = setTimeout(function () {
      overlayText.textContent = t("map.slow");
    }, 2500);
    const done = function (pos, cache) {
      clearTimeout(slow);
      if (cache) remember(key, pos);
      ready(g, pos);
    };
    try {
      if (worker) worker.terminate();
      worker = new Worker(base + "/static/map-worker.js");
      worker.onmessage = function (e) {
        if (e.data.pos) {
          const w = worker;
          worker = null;
          w.terminate();
          done(e.data.pos, true);
        }
      };
      worker.onerror = function () {
        worker = null;
        overlayText.textContent = t("map.nowork");
        done(fallbackLayout(g), false);
      };
      worker.postMessage(job, [job.links.buffer, job.area.buffer, job.seed.buffer]);
    } catch {
      overlayText.textContent = t("map.nowork");
      done(fallbackLayout(g), false);
    }
  }
  // fallbackLayout is the map without the worker: the areas on a spiral, the points of each in a disc, no forces.
  function fallbackLayout(g) {
    const pos = new Float32Array(2 * g.n), cum = [];
    let before = 0;
    g.areas.forEach(function (a, r) {
      const R = 2.1 * Math.sqrt(before + a.n * 0.5 + 1);
      cum.push([R * Math.cos(r * 2.39996), R * Math.sin(r * 2.39996), 0.9 * Math.sqrt(a.n)]);
      before += a.n;
    });
    for (let i = 0; i < g.n; i++) {
      const c = cum[g.area[i]],
        h = hashStr(g.path[i]),
        a = (h & 0xffff) / 65536 * 6.2832,
        q = Math.sqrt((h >>> 16) / 65536) * c[2];
      pos[2 * i] = c[0] + q * Math.cos(a);
      pos[2 * i + 1] = c[1] + q * Math.sin(a);
    }
    return pos;
  }

  function ready(g, pos) {
    g.x = new Float32Array(g.n);
    g.y = new Float32Array(g.n);
    for (let i = 0; i < g.n; i++) {
      g.x[i] = pos[2 * i];
      g.y[i] = pos[2 * i + 1];
    }
    sx = new Float32Array(g.n);
    sy = new Float32Array(g.n);
    lvl = new Uint8Array(g.n).fill(1);
    buildHash(g);
    buildAreaBounds(g);
    buildChrome(g);
    resize(true);
    show(overlay, false);
    show(bar, true);
    show(areasBox, true);
    show(keysEl, true);
    stage.classList.add("map-ready");
    root.querySelectorAll(".map-all").forEach(function (b) {
      if (
        areaIndexOf(b.dataset.area) >= 0 &&
        g.areas[areaIndexOf(b.dataset.area)].n > b.parentNode.querySelectorAll("li").length
      ) show(b, true);
    });
    startEvents();
  }
  function areaIndexOf(key) {
    for (let i = 0; i < G.areas.length; i++) if (G.areas[i].key === key) return i;
    return -1;
  }

  // ---- the spatial hash: a pointer finds its point without looking at all of them ----
  let hs = null;
  function buildHash(g) {
    let x0 = Infinity, x1 = -Infinity, y0 = Infinity, y1 = -Infinity;
    for (let i = 0; i < g.n; i++) {
      x0 = Math.min(x0, g.x[i]);
      x1 = Math.max(x1, g.x[i]);
      y0 = Math.min(y0, g.y[i]);
      y1 = Math.max(y1, g.y[i]);
    }
    const cell = Math.max(1.2, Math.max(x1 - x0, y1 - y0) / 400);
    const w = Math.floor((x1 - x0) / cell) + 1, h = Math.floor((y1 - y0) / cell) + 1;
    const start = new Int32Array(w * h + 1), cellOf = new Int32Array(g.n);
    for (let i = 0; i < g.n; i++) {
      const c = Math.floor((g.y[i] - y0) / cell) * w + Math.floor((g.x[i] - x0) / cell);
      cellOf[i] = c;
      start[c + 1]++;
    }
    for (let i = 0; i < w * h; i++) start[i + 1] += start[i];
    const fill = start.slice(0, w * h), items = new Int32Array(g.n);
    for (let i = 0; i < g.n; i++) items[fill[cellOf[i]]++] = i;
    hs = { x0: x0, y0: y0, cell: cell, w: w, h: h, start: start, items: items };
  }
  function nodeAt(px, py) { // the point under a pointer (CSS pixels, canvas-relative), or -1
    if (!hs || !G) return -1;
    updateZ();
    const wx = (px - vw / 2) / cam.k + cam.x, wy = (py - vh / 2) / cam.k + cam.y;
    const reach = 18 / cam.k, nr = Math.min(Math.ceil(reach / hs.cell), 6);
    const cx = Math.floor((wx - hs.x0) / hs.cell), cy = Math.floor((wy - hs.y0) / hs.cell);
    let best = -1, bestD = 1e9;
    for (let yy = Math.max(0, cy - nr); yy <= Math.min(hs.h - 1, cy + nr); yy++) {
      for (let xx = Math.max(0, cx - nr); xx <= Math.min(hs.w - 1, cx + nr); xx++) {
        const c = yy * hs.w + xx;
        for (let q = hs.start[c]; q < hs.start[c + 1]; q++) {
          const i = hs.items[q];
          if (lvl[i] === 0 && mixTgt > 0.5) continue; // a dimmed point is not under the pointer
          const dx = (G.x[i] - wx) * cam.k, dy = (G.y[i] - wy) * cam.k, d = Math.sqrt(dx * dx + dy * dy) - radius(i);
          if (d < bestD && d <= 7) {
            bestD = d;
            best = i;
          }
        }
      }
    }
    return best;
  }

  let abox = [];
  function buildAreaBounds(g) {
    abox = g.areas.map(function () {
      return [Infinity, Infinity, -Infinity, -Infinity];
    });
    for (let i = 0; i < g.n; i++) {
      const b = abox[g.area[i]];
      b[0] = Math.min(b[0], g.x[i]);
      b[1] = Math.min(b[1], g.y[i]);
      b[2] = Math.max(b[2], g.x[i]);
      b[3] = Math.max(b[3], g.y[i]);
    }
  }

  // ---- the camera ----
  function bounds(list) { // a box around some points, ignoring the far few
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (let q = 0; q < list.length; q++) {
      const i = list[q];
      x0 = Math.min(x0, G.x[i]);
      x1 = Math.max(x1, G.x[i]);
      y0 = Math.min(y0, G.y[i]);
      y1 = Math.max(y1, G.y[i]);
    }
    return [x0, y0, x1, y1];
  }
  // the bar on top and the areas at the bottom float over the map: the first view keeps clear of them
  const INSET_T = 64, INSET_B = 56;
  function fitBox(b, pad, animate, maxK) {
    const bw = Math.max(b[2] - b[0], 2), bh = Math.max(b[3] - b[1], 2);
    const uh = vh - INSET_T - INSET_B;
    let k = Math.min(vw / (bw * pad), uh / (bh * pad));
    k = Math.min(Math.max(k, kMin), maxK || kMax);
    flyTo((b[0] + b[2]) / 2, (b[1] + b[3]) / 2 + (INSET_B - INSET_T) / 2 / k, k, animate);
  }
  function flyTo(x, y, k, animate) {
    tgt.x = x;
    tgt.y = y;
    tgt.k = Math.min(Math.max(k, kMin), kMax);
    if (!animate || reduce) {
      cam.x = tgt.x;
      cam.y = tgt.y;
      cam.k = tgt.k;
    }
    request();
  }
  function fitAll(animate) {
    // the box of the points nearer than the 99th percentile of the distance: a lone far point does not shrink the map
    const d = Float32Array.from({ length: G.n }, function (_, i) {
      return Math.hypot(G.x[i], G.y[i]);
    }).sort();
    const cut = d[Math.min(G.n - 1, Math.floor(G.n * 0.99))] + 1e-6;
    const keep = [];
    for (let i = 0; i < G.n; i++) if (Math.hypot(G.x[i], G.y[i]) <= cut) keep.push(i);
    const b = bounds(keep);
    const bw = Math.max(b[2] - b[0], 2), bh = Math.max(b[3] - b[1], 2);
    kFit = Math.min(vw / (bw * 1.12), vh / (bh * 1.12));
    kMin = kFit * 0.45;
    kMax = kFit * 70;
    flyTo((b[0] + b[2]) / 2, (b[1] + b[3]) / 2, kFit, animate);
  }
  function zoomAbout(factor, px, py) { // the point under (px, py) stays where it is
    lastMotion = performance.now();
    const k = Math.min(Math.max(tgt.k * factor, kMin), kMax);
    const wx = (px - vw / 2) / tgt.k + tgt.x, wy = (py - vh / 2) / tgt.k + tgt.y;
    tgt.k = k;
    tgt.x = wx - (px - vw / 2) / k;
    tgt.y = wy - (py - vh / 2) / k;
    if (reduce) {
      cam.x = tgt.x;
      cam.y = tgt.y;
      cam.k = tgt.k;
    }
    request();
  }

  function resize(first) {
    const r = stage.getBoundingClientRect();
    const w = Math.max(1, Math.round(r.width)), h = Math.max(1, Math.round(r.height));
    const d = Math.min(globalThis.devicePixelRatio || 1, 2);
    if (!first && w === vw && h === vh && d === dpr) return;
    vw = w;
    vh = h;
    dpr = d;
    canvas.width = Math.round(w * d);
    canvas.height = Math.round(h * d);
    if (G && G.x) {
      if (first) fitAll(false);
      else request();
    }
  }
  new ResizeObserver(function () {
    if (G && G.x) resize(false);
  }).observe(stage);

  // ---- what is lit: the pointer, the selection, the search, the area ----
  function neighbours(i) {
    return G.adj.subarray(G.adjStart[i], G.adjStart[i + 1]);
  }
  function setLevels() {
    const focus = hover >= 0 ? hover : sel;
    const key = focus + "|" + areaSel + "|" + matchN + "|" + (match ? 1 : 0) + "|" + (hover >= 0 ? 1 : 0);
    if (key === focusKey && !setLevels.force) return;
    focusKey = key;
    levelsVersion++;
    setLevels.force = false;
    const n = G.n;
    if (focus >= 0) {
      lvl.fill(0);
      lvl[focus] = 2;
      const nb = neighbours(focus);
      for (let q = 0; q < nb.length; q++) lvl[nb[q]] = 2;
      mixTgt = 1;
    } else if (match) {
      for (let i = 0; i < n; i++) lvl[i] = match[i] ? 2 : 0;
      mixTgt = 1;
    } else lvl.fill(1), mixTgt = 0;
    if (areaSel >= 0) {
      for (let i = 0; i < n; i++) if (G.area[i] !== areaSel) lvl[i] = 0;
      mixTgt = 1;
    }
    if (reduce) mixNow = mixTgt;
  }

  // ---- drawing ----
  function radius(i) {
    return (1.5 + 1.15 * G.sq[i]) * zNow;
  }
  // zNow is the size of every point at this zoom: they grow slowly as you come closer, not as fast as the distances
  let zNow = 1;
  function updateZ() {
    const z = Math.min(Math.max(Math.pow(cam.k / kFit, 0.42), 0.8), 3.4);
    zNow = z * Math.min(Math.max(1.55 - G.n / 5500, 0.78), 1.25);
  }
  function request() {
    if (!running) {
      running = true;
      last = 0;
      requestAnimationFrame(tick);
    }
  }
  function tick(ts) {
    const dt = last ? Math.min(ts - last, 64) : 16;
    last = ts;
    let busy = false;
    if (G && G.x) {
      // the camera eases to where it was sent
      if (
        !reduce &&
        (Math.abs(tgt.k - cam.k) > cam.k * 1e-3 || Math.abs(tgt.x - cam.x) * cam.k > 0.15 ||
          Math.abs(tgt.y - cam.y) * cam.k > 0.15)
      ) {
        const a = 1 - Math.exp(-dt / 85);
        lastMotion = performance.now();
        cam.k *= Math.pow(tgt.k / cam.k, a);
        cam.x += (tgt.x - cam.x) * a;
        cam.y += (tgt.y - cam.y) * a;
        busy = true;
      } else {
        cam.x = tgt.x;
        cam.y = tgt.y;
        cam.k = tgt.k;
      }
      if (!dragging && !reduce && (Math.abs(vel.x) > 0.02 || Math.abs(vel.y) > 0.02)) { // inertia after a drag
        lastMotion = performance.now();
        tgt.x -= vel.x * dt / cam.k;
        tgt.y -= vel.y * dt / cam.k;
        cam.x = tgt.x;
        cam.y = tgt.y;
        const f = Math.exp(-dt / 260);
        vel.x *= f;
        vel.y *= f;
        busy = true;
      }
      setLevels();
      if (mixNow !== mixTgt) {
        const step = dt / 180;
        mixNow = mixNow < mixTgt ? Math.min(mixTgt, mixNow + step) : Math.max(mixTgt, mixNow - step);
        busy = busy || mixNow !== mixTgt;
      }
      if (draw(ts)) busy = true;
      if (performance.now() - lastMotion < 130) busy = true; // one more frame once it has settled, to draw it crisp
    }
    if (busy) requestAnimationFrame(tick);
    else running = false;
  }

  function rgba(color, a) { // a CSS colour with an alpha, for hex and hsl() values
    if (color.charAt(0) === "#") {
      const n = parseInt(color.slice(1), 16);
      return "rgba(" + (n >> 16) + "," + ((n >> 8) & 255) + "," + (n & 255) + "," + a + ")";
    }
    if (color.indexOf("hsl(") === 0) return "hsla(" + color.slice(4, -1) + "," + a + ")";
    if (color.indexOf("rgb(") === 0) return "rgba(" + color.slice(4, -1) + "," + a + ")";
    return color;
  }

  // The scene (links and points) is drawn into a canvas a little larger than the view. While the camera moves, that
  // picture is only moved and scaled: the cost of a frame does not depend on how many pages there are. When the camera
  // rests, the scene is drawn again, crisp, at the new place.
  const MARGIN = 0.3;
  let scene = null, sctx = null, SW = 0, SH = 0, ssx = null, ssy = null, sceneOK = false, sceneKey = "";
  const sceneCam = { x: 0, y: 0, k: 1 };
  let lastMotion = 0;
  function renderScene(focus, mix) {
    const w = Math.round(vw * (1 + 2 * MARGIN)), h = Math.round(vh * (1 + 2 * MARGIN));
    if (!scene) {
      scene = document.createElement("canvas");
      sctx = scene.getContext("2d", { alpha: true });
    }
    if (SW !== w || SH !== h || scene.width !== Math.round(w * dpr)) {
      SW = w;
      SH = h;
      scene.width = Math.round(w * dpr);
      scene.height = Math.round(h * dpr);
    }
    if (!ssx || ssx.length !== G.n) {
      ssx = new Float32Array(G.n);
      ssy = new Float32Array(G.n);
    }
    sceneCam.x = cam.x;
    sceneCam.y = cam.y;
    sceneCam.k = cam.k;
    const g = G, n = G.n, k = cam.k, M = 30;
    sctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    sctx.clearRect(0, 0, SW, SH);
    const ox = SW / 2 - cam.x * k, oy = SH / 2 - cam.y * k;
    for (let i = 0; i < n; i++) {
      ssx[i] = g.x[i] * k + ox;
      ssy[i] = g.y[i] * k + oy;
    }
    const mlinks = g.links.length >> 1;
    const base = Math.min(0.5, 0.2 + 120 / (mlinks + 200)); // many links: each is lighter
    const dimA = 0.92 - mix * 0.8; // dim points go from normal to almost gone as something is lit
    sctx.lineCap = "round";

    // links, in three weights: dim, normal, lit
    const L = g.links;
    const pass = function (cls, color, width) {
      sctx.beginPath();
      let any = false;
      for (let q = 0; q < mlinks; q++) {
        const a = L[2 * q], b = L[2 * q + 1];
        const xa = ssx[a], ya = ssy[a], xb = ssx[b], yb = ssy[b];
        if (
          (xa < -M && xb < -M) || (xa > SW + M && xb > SW + M) || (ya < -M && yb < -M) || (ya > SH + M && yb > SH + M)
        ) continue;
        const la = lvl[a], lb = lvl[b];
        let c;
        if (focus >= 0) c = (a === focus || b === focus) ? 2 : 0;
        else c = la === 0 || lb === 0 ? 0 : (match && la === 2 && lb === 2 ? 2 : 1);
        if (c !== cls) continue;
        sctx.moveTo(xa, ya);
        sctx.lineTo(xb, yb);
        any = true;
      }
      if (any) {
        sctx.strokeStyle = color;
        sctx.lineWidth = width;
        sctx.stroke();
      }
    };
    const lineW = Math.min(Math.max(0.55 * Math.pow(cam.k / kFit, 0.25), 0.5), 1.1);
    pass(0, rgba(C.muted, Math.max(0.035, base * (1 - mix * 0.85))), lineW);
    if (mix < 1 || (focus < 0 && !match)) pass(1, rgba(C.muted, base), lineW);
    pass(2, rgba(C.accent, focus >= 0 ? 0.8 : 0.5), focus >= 0 ? 1.3 : 0.9);

    // points: one fill per area and weight
    for (let pass2 = 0; pass2 < 2; pass2++) {
      for (let a = 0; a < g.areas.length; a++) {
        const list = areaList(a);
        sctx.beginPath();
        let any = false;
        for (let q = 0; q < list.length; q++) {
          const i = list[q];
          if ((lvl[i] === 0) !== (pass2 === 0)) continue;
          const x = ssx[i], y = ssy[i];
          if (x < -M || x > SW + M || y < -M || y > SH + M) continue;
          const r = radius(i);
          sctx.moveTo(x + r, y);
          sctx.arc(x, y, r, 0, 6.2832);
          any = true;
        }
        if (any) {
          sctx.fillStyle = rgba(C.tints[g.areas[a].tint], pass2 === 0 ? dimA : 0.9);
          sctx.fill();
        }
      }
    }

    sceneOK = true;
  }

  function draw(ts) {
    updateZ();
    const k = cam.k, hw = vw / 2, hh = vh / 2, n = G.n, g = G;
    const ox = hw - cam.x * k, oy = hh - cam.y * k, M = 30;
    for (let i = 0; i < n; i++) {
      sx[i] = g.x[i] * k + ox;
      sy[i] = g.y[i] * k + oy;
    }
    const focus = hover >= 0 ? hover : sel;
    const mix = mixNow;
    const moving = performance.now() - lastMotion < 130;
    const key = focusKey + "|" + mix.toFixed(3) + "|" + C.ground + C.accent + "|" + vw + "x" + vh + "|" + dpr + "|" +
      levelsVersion;
    const same = sceneCam.k === cam.k && sceneCam.x === cam.x && sceneCam.y === cam.y;
    if (!sceneOK || key !== sceneKey || (!moving && !same)) {
      renderScene(focus, mix);
      sceneKey = key;
    }
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
    ctx.clearRect(0, 0, vw, vh);
    const s = cam.k / sceneCam.k;
    ctx.drawImage(
      scene,
      vw / 2 - (SW / 2) * s + (sceneCam.x - cam.x) * cam.k,
      vh / 2 - (SH / 2) * s + (sceneCam.y - cam.y) * cam.k,
      SW * s,
      SH * s,
    );
    ctx.lineCap = "round";

    // matches and the pointed point: a ring in the one accent colour
    ctx.lineWidth = 1.4;
    ctx.strokeStyle = C.accent;
    if (match && matchN <= 400) {
      ctx.beginPath();
      let c = 0;
      for (let i = 0; i < n && c < 400; i++) {
        if (match[i] && lvl[i] === 2) {
          const x = sx[i], y = sy[i];
          if (x < -M || x > vw + M || y < -M || y > vh + M) continue;
          const r = radius(i) + 2.5;
          ctx.moveTo(x + r, y);
          ctx.arc(x, y, r, 0, 6.2832);
          c++;
        }
      }
      ctx.globalAlpha = 0.85;
      ctx.stroke();
      ctx.globalAlpha = 1;
    }
    for (const id of [hover, sel]) {
      if (id < 0) continue;
      const x = sx[id], y = sy[id], r = radius(id);
      ctx.beginPath();
      ctx.arc(x, y, r + 7, 0, 6.2832);
      ctx.fillStyle = rgba(C.accent, 0.12);
      ctx.fill();
      ctx.beginPath();
      ctx.arc(x, y, r, 0, 6.2832);
      ctx.fillStyle = C.accent;
      ctx.fill();
      ctx.beginPath();
      ctx.arc(x, y, r + 3, 0, 6.2832);
      ctx.lineWidth = 1.4;
      ctx.stroke();
    }

    const animating = drawPulses(ts);
    drawAreaNames(focus);
    drawLabels(focus);
    return animating;
  }

  const areaLists = [];
  function areaList(a) {
    if (areaLists.length !== G.areas.length || areaLists.G !== G) {
      areaLists.length = 0;
      areaLists.G = G;
      const cnt = G.areas.map(function () {
        return [];
      });
      for (let i = 0; i < G.n; i++) cnt[G.area[i]].push(i);
      cnt.forEach(function (l) {
        areaLists.push(Int32Array.from(l));
      });
    }
    return areaLists[a];
  }

  // a point pulses when an assistant reads (one ring) or writes (two rings and a fill) its page
  const PULSE = 1900;
  function drawPulses(ts) {
    let busy = false;
    pulses.forEach(function (p, i) {
      const age = ts - p.t0;
      if (age > PULSE) {
        pulses.delete(i);
        return;
      }
      busy = true;
      const x = sx[i], y = sy[i], u = age / PULSE, e = 1 - Math.pow(1 - u, 3), r0 = radius(i);
      ctx.lineWidth = 1.6;
      ctx.beginPath();
      ctx.arc(x, y, r0 + 4 + e * 26, 0, 6.2832);
      ctx.strokeStyle = rgba(C.accent, 0.8 * (1 - u));
      ctx.stroke();
      if (p.kind === "write") {
        ctx.beginPath();
        ctx.arc(x, y, r0 + 2 + e * 14, 0, 6.2832);
        ctx.strokeStyle = rgba(C.accent, 0.6 * (1 - u));
        ctx.stroke();
        ctx.beginPath();
        ctx.arc(x, y, r0 + 3, 0, 6.2832);
        ctx.fillStyle = rgba(C.accent, 0.3 * (1 - u));
        ctx.fill();
      }
      ctx.beginPath();
      ctx.arc(x, y, r0, 0, 6.2832);
      ctx.fillStyle = rgba(C.accent, 0.9 * (1 - u * 0.5));
      ctx.fill();
    });
    // reduced motion: no movement, only a still ring on what was touched, for a while
    recent.forEach(function (until, i) {
      if (Date.now() > until) {
        recent.delete(i);
        return;
      }
      ctx.beginPath();
      ctx.arc(sx[i], sy[i], radius(i) + 3.5, 0, 6.2832);
      ctx.lineWidth = 1.4;
      ctx.strokeStyle = rgba(C.accent, 0.8);
      ctx.stroke();
    });
    return busy;
  }

  // while the whole map is in view each area is named, softly, where most of its points are
  function drawAreaNames(focus) {
    const z = cam.k / kFit, a = Math.min(1, Math.max(0, (2.6 - z) / 0.9)) * (focus >= 0 ? 0.25 : 0.8);
    if (a <= 0.02) return;
    if (!areaCentre || areaCentre.G !== G) {
      areaCentre = G.areas.map(function () {
        return [0, 0, 0];
      });
      areaCentre.G = G;
      for (let q = 0; q < G.n; q++) { // the better linked half decides where the name goes
        const i = G.order[q], c = areaCentre[G.area[i]], w = 1 + G.deg[i];
        c[0] += G.x[i] * w;
        c[1] += G.y[i] * w;
        c[2] += w;
      }
    }
    ctx.font = '500 10.5px Inter, "Inter Variable", system-ui, sans-serif';
    ctx.textAlign = "center";
    ctx.textBaseline = "middle";
    ctx.lineJoin = "round";
    ctx.lineWidth = 4;
    for (let ai = 0; ai < G.areas.length; ai++) {
      const c = areaCentre[ai];
      if (!c[2] || G.areas[ai].n < 3) continue;
      if (areaSel >= 0 && areaSel !== ai) continue;
      const x = (c[0] / c[2]) * cam.k + vw / 2 - cam.x * cam.k, y = (c[1] / c[2]) * cam.k + vh / 2 - cam.y * cam.k;
      if (x < 0 || x > vw || y < 0 || y > vh) continue;
      const s = G.areas[ai].label.toUpperCase().split("").join("\u200a");
      ctx.strokeStyle = rgba(C.ground, a * 0.6);
      ctx.strokeText(s, x, y);
      ctx.fillStyle = rgba(C.muted, Math.min(1, a * 1.25));
      ctx.fillText(s, x, y);
    }
    ctx.textAlign = "start";
  }
  let areaCentre = null;

  // names appear as you come closer: the best linked first, none on top of another
  function drawLabels(focus) {
    const z = cam.k / kFit, g = G, M = 4;
    const allowed = Math.min(110, Math.round(9 * Math.pow(z / 1.3, 1.5)));
    const placed = [];
    ctx.font = C.font;
    ctx.textBaseline = "middle";
    ctx.lineJoin = "round";
    ctx.lineWidth = 3.5;
    const put = function (i, strong) {
      const x = sx[i], y = sy[i];
      if (x < -60 || x > vw + 60 || y < -20 || y > vh + 20) return false;
      let s = g.title[i];
      if (s.length > 30) s = s.slice(0, 29) + "…";
      const r = radius(i), w = ctx.measureText(s).width, lx = x + r + 6, ly = y;
      if (lx + w > vw - 4 && x - r - 6 - w > 4) { /* the right side is the edge: write on the left */ }
      const left = lx + w > vw - 4 && x - r - 6 - w > 4, px = left ? x - r - 6 - w : lx;
      const box = [px - M, ly - 9, px + w + M, ly + 9];
      if (!strong) {
        for (let q = 0; q < placed.length; q++) {
          const p = placed[q];
          if (box[0] < p[2] && box[2] > p[0] && box[1] < p[3] && box[3] > p[1]) return false;
        }
      }
      placed.push(box);
      ctx.strokeStyle = rgba(C.ground, 0.85);
      ctx.strokeText(s, px, ly);
      ctx.fillStyle = strong ? C.text : rgba(C.text, 0.82);
      ctx.fillText(s, px, ly);
      return true;
    };
    const fade = Math.min(1, Math.max(0, (z - 1.3) / 0.6));
    const strongs = [];
    if (sel >= 0) strongs.push(sel);
    if (hover >= 0 && hover !== sel) strongs.push(hover);
    if (focus >= 0) {
      const nb = neighbours(focus);
      for (let q = 0; q < nb.length && q < 14; q++) if (nb[q] !== sel && nb[q] !== hover) strongs.push(nb[q]);
    } else if (match && matchN <= 24) { for (let i = 0; i < g.n; i++) if (match[i] && lvl[i] === 2) strongs.push(i); }
    ctx.globalAlpha = 1;
    for (let q = 0; q < strongs.length; q++) put(strongs[q], q === 0 || strongs[q] === hover || strongs[q] === sel);
    if (focus >= 0) return;
    ctx.globalAlpha = fade;
    let shown = 0;
    for (let q = 0; q < g.n && shown < allowed; q++) {
      const i = g.order[q];
      if (lvl[i] === 0 || strongs.indexOf(i) >= 0) continue;
      if (put(i, false)) shown++;
      else if (q > allowed * 6) break;
    }
    ctx.globalAlpha = 1;
  }

  // ---- the pointer ----
  let dragging = false, moved = false;
  const pointers = new Map();
  let start = null, pinch = null, hoverAt = null, hoverQueued = false;
  function local(e) {
    const r = canvas.getBoundingClientRect();
    return [e.clientX - r.left, e.clientY - r.top];
  }

  canvas.addEventListener("pointerdown", function (e) {
    if (!G || !G.x) return;
    canvas.setPointerCapture(e.pointerId);
    const p = local(e);
    pointers.set(e.pointerId, p);
    vel.x = vel.y = 0;
    if (pointers.size === 1) {
      start = { x: p[0], y: p[1], cx: tgt.x, cy: tgt.y, t: performance.now() };
      dragging = true;
      moved = false;
    } else if (pointers.size === 2) {
      const a = Array.from(pointers.values());
      pinch = { d: Math.hypot(a[0][0] - a[1][0], a[0][1] - a[1][1]) || 1, k: tgt.k };
      moved = true;
    }
  });
  canvas.addEventListener("pointermove", function (e) {
    if (!G || !G.x) return;
    const p = local(e);
    if (pointers.has(e.pointerId)) pointers.set(e.pointerId, p);
    if (pointers.size >= 2 && pinch) {
      const a = Array.from(pointers.values()), d = Math.hypot(a[0][0] - a[1][0], a[0][1] - a[1][1]) || 1;
      zoomAbout(pinch.k * d / pinch.d / tgt.k, (a[0][0] + a[1][0]) / 2, (a[0][1] + a[1][1]) / 2);
      lastMotion = performance.now();
      pinch.d = d;
      pinch.k = tgt.k;
      cam.k = tgt.k;
      cam.x = tgt.x;
      cam.y = tgt.y;
      return;
    }
    if (dragging && start && pointers.size === 1) {
      const dx = p[0] - start.x, dy = p[1] - start.y;
      if (!moved && Math.hypot(dx, dy) > 4) {
        moved = true;
        canvas.classList.add("is-drag");
        setHover(-1);
      }
      if (moved) {
        const nx = start.cx - dx / cam.k, ny = start.cy - dy / cam.k, now = performance.now();
        vel.x = (tgt.x - nx) * cam.k / Math.max(now - (start.t2 || start.t), 8) * 0.9 + vel.x * 0.1;
        vel.y = (tgt.y - ny) * cam.k / Math.max(now - (start.t2 || start.t), 8) * 0.9 + vel.y * 0.1;
        start.t2 = now;
        lastMotion = performance.now();
        tgt.x = cam.x = nx;
        tgt.y = cam.y = ny;
        request();
      }
      return;
    }
    if (e.pointerType === "mouse" || e.pointerType === "pen") {
      hoverAt = p;
      if (!hoverQueued) {
        hoverQueued = true;
        requestAnimationFrame(doHover);
      }
    }
  });
  function doHover() {
    hoverQueued = false;
    if (!hoverAt || dragging) return;
    setHover(nodeAt(hoverAt[0], hoverAt[1]));
  }
  function setHover(i) {
    if (i === hover) return;
    hover = i;
    canvas.classList.toggle("is-hot", i >= 0);
    request();
  }
  function endPointer(e) {
    const p = local(e), was = pointers.size;
    pointers.delete(e.pointerId);
    if (was >= 2) {
      pinch = null;
      if (pointers.size === 1) {
        const a = Array.from(pointers.values())[0];
        start = { x: a[0], y: a[1], cx: tgt.x, cy: tgt.y, t: performance.now() };
      }
      return;
    }
    dragging = false;
    canvas.classList.remove("is-drag");
    if (e.type === "pointerup" && !moved) { // a click
      const i = nodeAt(p[0], p[1]);
      if (i >= 0) select(i, false, true);
      else {
        closePreview();
        select(-1, false, false);
      }
    }
    if (moved && start && performance.now() - (start.t2 || 0) > 90) vel.x = vel.y = 0;
    start = null;
    request();
  }
  canvas.addEventListener("pointerup", endPointer);
  canvas.addEventListener("pointercancel", endPointer);
  canvas.addEventListener("pointerleave", function (e) {
    if (e.pointerType === "mouse") {
      hoverAt = null;
      setHover(-1);
    }
  });
  canvas.addEventListener("wheel", function (e) {
    if (!G || !G.x) return;
    e.preventDefault();
    const p = local(e), dy = e.deltaY * (e.deltaMode === 1 ? 16 : e.deltaMode === 2 ? 400 : 1);
    zoomAbout(Math.exp(-dy * (e.ctrlKey ? 0.01 : 0.0018)), p[0], p[1]);
  }, { passive: false });

  // ---- the keyboard ----
  function viewCentre() {
    return nodeNearest(vw / 2, vh / 2);
  }
  function nodeNearest(px, py) {
    let best = -1, bd = 1e18;
    for (let q = 0; q < Math.min(G.n, 800); q++) { // the best linked are the ones worth landing on
      const i = G.order[q];
      if (lvl[i] === 0) continue;
      const x = G.x[i] * cam.k + vw / 2 - cam.x * cam.k, y = G.y[i] * cam.k + vh / 2 - cam.y * cam.k;
      if (x < 0 || x > vw || y < 0 || y > vh) continue;
      const d = (x - px) * (x - px) + (y - py) * (y - py) - G.deg[i] * 40;
      if (d < bd) {
        bd = d;
        best = i;
      }
    }
    return best;
  }
  function step(dx, dy) { // the linked point that lies most in the direction of the arrow
    if (sel < 0) {
      const i = viewCentre();
      if (i >= 0) select(i, true, false);
      return;
    }
    const nb = neighbours(sel);
    let best = -1, bs = -2;
    for (let q = 0; q < nb.length; q++) {
      const i = nb[q], vx = G.x[i] - G.x[sel], vy = G.y[i] - G.y[sel], l = Math.hypot(vx, vy) || 1;
      const s = (vx * dx + vy * dy) / l - 0.002 * l; // aligned first, near before far
      if (s > bs) {
        bs = s;
        best = i;
      }
    }
    if (best >= 0 && bs > -0.2) select(best, true, false);
  }
  canvas.addEventListener("keydown", function (e) {
    if (!G || !G.x || e.altKey || e.metaKey || e.ctrlKey) return;
    const cx = vw / 2, cy = vh / 2;
    switch (e.key) {
      case "ArrowLeft":
      case "ArrowRight":
      case "ArrowUp":
      case "ArrowDown": {
        const dx = e.key === "ArrowLeft" ? -1 : e.key === "ArrowRight" ? 1 : 0,
          dy = e.key === "ArrowUp" ? -1 : e.key === "ArrowDown" ? 1 : 0;
        if (e.shiftKey) flyTo(tgt.x + dx * 80 / tgt.k, tgt.y + dy * 80 / tgt.k, tgt.k, true);
        else step(dx, dy);
        break;
      }
      case "Enter":
      case " ":
        if (sel >= 0) openPreview(sel, true);
        else {
          const i = viewCentre();
          if (i >= 0) select(i, true, false);
        }
        break;
      case "Escape":
        if (!preview.hidden) closePreview(true);
        else if (sel >= 0) select(-1, false, false);
        else return;
        break;
      case "+":
      case "=":
        zoomAbout(1.5, cx, cy);
        break;
      case "-":
      case "_":
        zoomAbout(1 / 1.5, cx, cy);
        break;
      case "0":
      case "Home":
        fitAll(true);
        break;
      default:
        return;
    }
    e.preventDefault();
  });
  document.addEventListener("keydown", function (e) { // "/" asks for the search from anywhere on this screen
    if (e.key !== "/" || e.ctrlKey || e.metaKey || e.altKey || !G || !G.x) return;
    const tag = (e.target && e.target.tagName) || "";
    if (tag === "INPUT" || tag === "TEXTAREA" || (e.target && e.target.isContentEditable)) return;
    e.preventDefault();
    e.stopImmediatePropagation();
    qIn.focus();
    qIn.select();
  }, true);

  // ---- selection and the preview ----
  function select(i, keyboard, openIt) {
    sel = i;
    setLevels.force = true;
    if (i >= 0) {
      if (keyboard) {
        ensureVisible(i);
        say(t("map.selected", G.title[i]));
      }
      if (openIt) openPreview(i, false);
      else if (!preview.hidden) fillPreview(i);
    } else if (!preview.hidden) closePreview();
    request();
  }
  function ensureVisible(i) {
    const x = (G.x[i] - tgt.x) * tgt.k, y = (G.y[i] - tgt.y) * tgt.k;
    if (Math.abs(x) > vw * 0.38 || Math.abs(y) > vh * 0.38) flyTo(G.x[i], G.y[i], tgt.k, true);
  }
  function dayText(iso) {
    const d = new Date(iso + "T12:00:00");
    if (isNaN(d.getTime())) return iso;
    const opts = { day: "numeric", month: "long" };
    if (d.getFullYear() !== new Date().getFullYear()) opts.year = "numeric";
    try {
      return new Intl.DateTimeFormat(lang, opts).format(d);
    } catch {
      return iso;
    }
  }
  function fillPreview(i) {
    pTitle.textContent = G.title[i];
    pMeta.textContent = t("map.preview.area", G.areas[G.area[i]].label) + " · " +
      t("map.preview.day", dayText(G.upd[i]));
    pOpen.href = base + "/page?path=" + encodeURIComponent(G.path[i]);
    pLinks.textContent = "";
    const nb = Array.from(neighbours(i)).sort(function (a, b) {
      return G.deg[b] - G.deg[a] || a - b;
    });
    if (nb.length === 0) {
      const li = document.createElement("li");
      li.className = "map-pnone";
      li.textContent = t("map.preview.none");
      pLinks.appendChild(li);
    }
    nb.slice(0, 8).forEach(function (j) {
      const li = document.createElement("li"), b = document.createElement("button");
      b.type = "button";
      b.textContent = G.title[j];
      b.addEventListener("click", function () {
        select(j, false, false);
        flyTo(G.x[j], G.y[j], Math.max(tgt.k, kFit * 3), true);
        fillPreview(j);
      });
      li.appendChild(b);
      pLinks.appendChild(li);
    });
    if (nb.length > 8) {
      const li = document.createElement("li");
      li.className = "map-pnone";
      li.textContent = t("map.preview.more", nb.length - 8);
      pLinks.appendChild(li);
    }
  }
  function openPreview(i, focusIt) {
    if (sel !== i) {
      sel = i;
      setLevels.force = true;
    }
    fillPreview(i);
    show(preview, true);
    preview.classList.add("is-open");
    if (focusIt) pOpen.focus();
    request();
  }
  function closePreview(refocus) {
    show(preview, false);
    preview.classList.remove("is-open");
    if (refocus) canvas.focus();
  }
  pClose.addEventListener("click", function () {
    closePreview(true);
  });
  preview.addEventListener("keydown", function (e) {
    if (e.key === "Escape") {
      e.preventDefault();
      closePreview(true);
    }
  });

  // ---- chrome: zoom buttons, the areas, the search ----
  let chromeDone = false;
  function buildChrome(g) {
    canvas.setAttribute("aria-label", t("map.canvas"));
    areasBox.textContent = "";
    g.areas.slice(0, 14).forEach(function (a, ai) {
      const b = document.createElement("button"),
        dot = document.createElement("span"),
        name = document.createElement("span"),
        n = document.createElement("span");
      b.type = "button";
      b.className = "map-chip";
      b.setAttribute("aria-pressed", "false");
      dot.className = "map-dot";
      dot.style.background = C.tints[a.tint];
      dot.setAttribute("aria-hidden", "true");
      name.textContent = a.label;
      n.className = "map-n";
      n.textContent = String(a.n);
      b.append(dot, name, n);
      b.addEventListener("click", function () {
        const on = areaSel !== ai;
        areaSel = on ? ai : -1;
        areasBox.querySelectorAll(".map-chip").forEach(function (x, q) {
          x.setAttribute("aria-pressed", String(on && q === ai));
        });
        setLevels.force = true;
        if (on) {
          fitBox(abox[ai], 1.5, true, kFit * 12);
          say(t("map.area.on", a.label));
        } else say(t("map.area.all"));
        request();
      });
      areasBox.appendChild(b);
    });
    if (chromeDone) return;
    chromeDone = true;
    $("map-zin").addEventListener("click", function () {
      zoomAbout(1.6, vw / 2, vh / 2);
    });
    $("map-zout").addEventListener("click", function () {
      zoomAbout(1 / 1.6, vw / 2, vh / 2);
    });
    $("map-zfit").addEventListener("click", function () {
      fitAll(true);
    });
    root.querySelectorAll(".map-all").forEach(function (b) {
      b.addEventListener("click", function () {
        const ai = areaIndexOf(b.dataset.area);
        if (ai < 0) return;
        const ul = b.parentNode.querySelector("ul");
        ul.textContent = "";
        const ids = Array.from(areaList(ai)).sort(function (x, y) {
          return G.title[x] < G.title[y] ? -1 : G.title[x] > G.title[y] ? 1 : 0;
        });
        ids.forEach(function (i) {
          const li = document.createElement("li"), a = document.createElement("a");
          a.href = base + "/page?path=" + encodeURIComponent(G.path[i]);
          a.textContent = G.title[i];
          li.appendChild(a);
          ul.appendChild(li);
        });
        show(b, false);
      });
    });
    qIn.addEventListener("input", function () {
      const q = qIn.value.trim();
      if (q && sel >= 0) select(-1, false, false); // a search lights its own points, not the old selection's
      serverHits = null;
      searchLocal(q);
      // the server is asked only on Enter: a search of the text is a recall, and every one is kept in the core's log
    });
    qIn.addEventListener("keydown", function (e) {
      if (e.key === "Escape") {
        e.preventDefault();
        if (qIn.value) {
          qIn.value = "";
          searchLocal("");
        } else canvas.focus();
      } else if (e.key === "Enter") {
        e.preventDefault();
        const q = qIn.value.trim();
        if (q.length >= 2) searchServer(q);
        if (matchN > 0) {
          const ids = [];
          for (let i = 0; i < G.n; i++) if (match[i]) ids.push(i);
          if (matchN === 1) select(ids[0], true, false);
          fitBox(bounds(ids), 1.6, true, kFit * 14);
          canvas.focus();
        }
      }
    });
    qIn.addEventListener("search", function () {
      if (!qIn.value) searchLocal("");
    });
  }
  function searchLocal(q) {
    if (!G) return;
    if (!q) {
      match = null;
      matchN = 0;
      foundEl.textContent = "";
      setLevels.force = true;
      request();
      return;
    }
    const parts = norm(q).split(/\s+/).filter(Boolean);
    match = new Uint8Array(G.n);
    matchN = 0;
    for (let i = 0; i < G.n; i++) {
      let ok = true;
      for (let p = 0; p < parts.length; p++) {
        if (G.hay[i].indexOf(parts[p]) < 0) {
          ok = false;
          break;
        }
      }
      if (ok) {
        match[i] = 1;
        matchN++;
      }
    }
    if (serverHits) addHits(serverHits);
    reportFound();
    setLevels.force = true;
    request();
  }
  function addHits(paths) {
    for (const p of paths) {
      const i = G.index.get(p);
      if (i !== undefined && !match[i]) {
        match[i] = 1;
        matchN++;
      }
    }
  }
  function reportFound() {
    foundEl.textContent = matchN === 0
      ? t("map.search.none")
      : t(matchN === 1 ? "map.search.one" : "map.search.other", matchN);
  }
  function searchServer(q) {
    fetch(base + "/map/data?q=" + encodeURIComponent(q), { credentials: "same-origin", cache: "no-store" })
      .then(function (r) {
        return r.json();
      })
      .then(function (j) {
        if (qIn.value.trim() !== q || !match || j.status !== "ready" || !Array.isArray(j.hits)) return;
        serverHits = j.hits;
        addHits(serverHits);
        reportFound();
        setLevels.force = true;
        request();
      }).catch(function () {/* the words in the titles are already shown */});
  }

  // ---- the live pulse: the pages the assistants touch, asked every 10 s while the tab is seen (60 s when quiet) ----
  let cursor = 0, polls = 0, quiet = 0, timer = 0, polling = false, seen = new Set(), toastTimer = 0, toast = null;
  function startEvents() {
    if (!polling) {
      polling = true;
      poll();
    }
  }
  function poll() {
    clearTimeout(timer);
    if (document.hidden) return;
    fetch(base + "/map/events" + (cursor ? "?since=" + cursor : ""), { credentials: "same-origin", cache: "no-store" })
      .then(function (r) {
        return r.json();
      })
      .then(function (j) {
        if (j.status === "needs-full" || j.status === "too-old") {
          polling = false;
          return;
        } // not for this client: no more asking
        if (j.status !== "ready" && j.status !== "empty") {
          timer = setTimeout(poll, 30000);
          return;
        }
        cursor = j.cursor || cursor;
        let any = false;
        (j.events || []).forEach(function (ev) {
          const key = ev.at + "|" + ev.path + "|" + ev.kind;
          if (seen.has(key)) return;
          seen.add(key);
          const i = G && G.index.get(ev.path);
          if (i === undefined || i === null) return;
          any = true;
          touched(i, ev);
        });
        if (seen.size > 400) seen = new Set(Array.from(seen).slice(-100));
        polls++;
        // every poll is a line in the core's log: the same pace as the activity screen
        quiet = any ? 0 : quiet + 1;
        timer = setTimeout(poll, quiet > 6 ? 60000 : 10000);
      })
      .catch(function () {
        timer = setTimeout(poll, 30000);
      });
  }
  document.addEventListener("visibilitychange", function () {
    if (!document.hidden && polling) {
      quiet = 0;
      poll();
    }
  });
  function touched(i, ev) {
    if (reduce) recent.set(i, Date.now() + 12000);
    else pulses.set(i, { t0: performance.now(), kind: ev.kind });
    if (ev.text) {
      say(ev.text);
      showToast(ev.text);
    }
    request();
  }
  function showToast(text) {
    if (!toast) {
      toast = document.createElement("p");
      toast.className = "map-toast";
      toast.setAttribute("aria-hidden", "true");
      stage.appendChild(toast);
    }
    toast.textContent = text;
    toast.classList.add("is-on");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(function () {
      toast.classList.remove("is-on");
    }, 4200);
  }

  boot();
})();
