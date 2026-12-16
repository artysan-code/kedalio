// The layout of the map, computed once off the page's thread (core/ui/map.go, map.js). It is deterministic: no random
// number, the seed of every point is a hash of its path, so the same memory gives the same map on every opening and
// nothing moves chaotically when the page opens. It only reads the numbers it is sent and answers with positions.
"use strict";

// in:  { n, links: Int32Array (pairs of indexes), area: Int32Array (area of each node), size: Int32Array (nodes of each area),
//        seed: Uint32Array (hash of each path) }
// out: { pos: Float32Array (x, y per node), progress messages { progress: 0..1 } }
self.onmessage = function (e) {
  const d = e.data;
  const pos = layout(d.n, d.links, d.area, d.size, d.seed, function (p) {
    self.postMessage({ progress: p });
  });
  self.postMessage({ pos: pos }, [pos.buffer]);
};

function unit(h, salt) { // a number in [0, 1) from a hash, stable
  h = Math.imul(h ^ salt, 0x9e3779b1) >>> 0;
  h ^= h >>> 15;
  h = Math.imul(h, 0x85ebca6b) >>> 0;
  h ^= h >>> 13;
  h = Math.imul(h, 0xc2b2ae35) >>> 0;
  h ^= h >>> 16;
  return (h >>> 0) / 4294967296;
}

function layout(n, links, area, size, seed, progress) {
  const pos = new Float32Array(2 * n);
  if (n === 0) return pos;
  const A = size.length;
  const m = links.length >> 1;

  // 1. each area gets a place, the larger first, on a spiral whose radius grows with the pages before it: areas are
  //    near when they are small and keep their distance when they are big.
  const order = Array.from({ length: A }, function (_, i) {
    return i;
  }).sort(function (a, b) {
    return size[b] - size[a] || a - b;
  });
  const ax = new Float64Array(A), ay = new Float64Array(A), ar = new Float64Array(A);
  let before = 0;
  const GOLD = 2.399963229728653;
  for (let r = 0; r < A; r++) {
    const a = order[r];
    const R = 3.3 * Math.sqrt(before + size[a] * 0.5 + 1);
    ax[a] = R * Math.cos(r * GOLD);
    ay[a] = R * Math.sin(r * GOLD);
    ar[a] = 1.0 * Math.sqrt(size[a]);
    before += size[a];
  }

  // 2. every point starts inside its area, where its hash says
  const x = new Float64Array(n), y = new Float64Array(n);
  for (let i = 0; i < n; i++) {
    const a = area[i];
    const t = unit(seed[i], 1) * 6.283185307179586, q = Math.sqrt(unit(seed[i], 2)) * ar[a];
    x[i] = ax[a] + q * Math.cos(t);
    y[i] = ay[a] + q * Math.sin(t);
  }

  // 3. forces: points push apart (Barnes-Hut), links pull together, an area pulls its points to its place
  const iters = n < 1200 ? 320 : n < 3500 ? 240 : 180;
  const fx = new Float64Array(n), fy = new Float64Array(n);
  const vx = new Float64Array(n), vy = new Float64Array(n);
  const deg = new Int32Array(n);
  for (let k = 0; k < m; k++) {
    deg[links[2 * k]]++;
    deg[links[2 * k + 1]]++;
  }
  const tree = new Tree(n);
  const REPEL = 1.3, LINK = 0.045, REST = 1.0, HOME = 0.03, GRAV = 0.0004;
  for (let it = 0; it < iters; it++) {
    const heat = 1 - it / iters;
    fx.fill(0);
    fy.fill(0);
    tree.build(x, y, n);
    for (let i = 0; i < n; i++) tree.repel(i, x, y, fx, fy, REPEL);
    for (let k = 0; k < m; k++) {
      const a = links[2 * k], b = links[2 * k + 1];
      const dx = x[b] - x[a], dy = y[b] - y[a];
      const dist = Math.sqrt(dx * dx + dy * dy) + 1e-6;
      const f = LINK * (dist - REST) / dist;
      // a point with many links is moved less by each of them
      const wa = 1 / Math.sqrt(deg[a]), wb = 1 / Math.sqrt(deg[b]);
      fx[a] += dx * f * wa;
      fy[a] += dy * f * wa;
      fx[b] -= dx * f * wb;
      fy[b] -= dy * f * wb;
    }
    const home = HOME * (0.5 + heat);
    for (let i = 0; i < n; i++) {
      const a = area[i];
      fx[i] += (ax[a] - x[i]) * home - x[i] * GRAV;
      fy[i] += (ay[a] - y[i]) * home - y[i] * GRAV;
    }
    const cap = 0.04 + 1.2 * heat * heat; // the biggest step a point may take: it cools
    for (let i = 0; i < n; i++) {
      vx[i] = (vx[i] + fx[i]) * 0.6;
      vy[i] = (vy[i] + fy[i]) * 0.6;
      const s = Math.sqrt(vx[i] * vx[i] + vy[i] * vy[i]);
      if (s > cap) {
        vx[i] *= cap / s;
        vy[i] *= cap / s;
      }
      x[i] += vx[i];
      y[i] += vy[i];
    }
    if ((it & 15) === 15) progress((it + 1) / iters);
  }

  // 4. centred on the middle of the points, so the first view is balanced
  let cx = 0, cy = 0;
  for (let i = 0; i < n; i++) {
    cx += x[i];
    cy += y[i];
  }
  cx /= n;
  cy /= n;
  for (let i = 0; i < n; i++) {
    pos[2 * i] = x[i] - cx;
    pos[2 * i + 1] = y[i] - cy;
  }
  return pos;
}

// Tree is a quadtree over the points, rebuilt each round: far groups of points push as one (Barnes-Hut), so a round is
// about n log n and not n squared. Arrays, not objects: no garbage in the loop.
function Tree(n) {
  const cap = 4 * n + 16;
  this.cx = new Float64Array(cap);
  this.cy = new Float64Array(cap);
  this.mass = new Float64Array(cap);
  this.mx = new Float64Array(cap);
  this.my = new Float64Array(cap);
  this.half = new Float64Array(cap);
  this.child = new Int32Array(cap * 4);
  this.body = new Int32Array(cap);
  this.count = 0;
  this.stack = new Int32Array(256);
}
Tree.prototype.node = function (cx, cy, half) {
  const k = this.count++;
  this.cx[k] = cx;
  this.cy[k] = cy;
  this.half[k] = half;
  this.mass[k] = 0;
  this.mx[k] = 0;
  this.my[k] = 0;
  this.body[k] = -1;
  const c = this.child;
  c[4 * k] =
    c[4 * k + 1] =
    c[4 * k + 2] =
    c[4 * k + 3] =
      -1;
  return k;
};
Tree.prototype.build = function (x, y, n) {
  this.count = 0;
  let x0 = Infinity, x1 = -Infinity, y0 = Infinity, y1 = -Infinity;
  for (let i = 0; i < n; i++) {
    if (x[i] < x0) x0 = x[i];
    if (x[i] > x1) x1 = x[i];
    if (y[i] < y0) y0 = y[i];
    if (y[i] > y1) y1 = y[i];
  }
  const half = Math.max(x1 - x0, y1 - y0) / 2 + 1e-3;
  this.node((x0 + x1) / 2, (y0 + y1) / 2, half);
  for (let i = 0; i < n; i++) this.insert(i, x, y);
};
Tree.prototype.insert = function (i, x, y) {
  let k = 0, depth = 0;
  for (;;) {
    this.mass[k] += 1;
    this.mx[k] += x[i];
    this.my[k] += y[i];
    const isLeaf = this.child[4 * k] < 0 && this.child[4 * k + 1] < 0 && this.child[4 * k + 2] < 0 &&
      this.child[4 * k + 3] < 0;
    if (isLeaf && this.body[k] < 0 && this.mass[k] === 1) {
      this.body[k] = i;
      return;
    }
    if (isLeaf && this.body[k] >= 0) {
      const j = this.body[k];
      this.body[k] = -1;
      if (depth > 40 || (x[j] === x[i] && y[j] === y[i])) {
        this.body[k] = j;
        this.mass[k] -= 0;
        return;
      } // identical points stay together
      this.place(k, j, x, y, true);
    }
    const q = (x[i] > this.cx[k] ? 1 : 0) + (y[i] > this.cy[k] ? 2 : 0);
    let c = this.child[4 * k + q];
    if (c < 0) {
      const h = this.half[k] / 2;
      c = this.node(this.cx[k] + (q & 1 ? h : -h), this.cy[k] + (q & 2 ? h : -h), h);
      this.child[4 * k + q] = c;
    }
    k = c;
    depth++;
  }
};
// place puts the point j, that was alone in the cell k, into the right child of k.
Tree.prototype.place = function (k, j, x, y) {
  const q = (x[j] > this.cx[k] ? 1 : 0) + (y[j] > this.cy[k] ? 2 : 0);
  const h = this.half[k] / 2;
  const c = this.node(this.cx[k] + (q & 1 ? h : -h), this.cy[k] + (q & 2 ? h : -h), h);
  this.child[4 * k + q] = c;
  this.mass[c] = 1;
  this.mx[c] = x[j];
  this.my[c] = y[j];
  this.body[c] = j;
};
Tree.prototype.repel = function (i, x, y, fx, fy, strength) {
  const px = x[i], py = y[i], theta2 = 0.81;
  let sp = 0;
  const st = this.stack;
  st[sp++] = 0;
  while (sp > 0) {
    const k = st[--sp];
    const m = this.mass[k];
    if (m === 0) continue;
    const mx = this.mx[k] / m, my = this.my[k] / m;
    let dx = px - mx, dy = py - my;
    let d2 = dx * dx + dy * dy;
    const leaf = this.body[k] >= 0;
    if (leaf && this.body[k] === i) continue;
    const s = this.half[k] * 2;
    if (leaf || s * s < theta2 * d2) {
      if (d2 < 1e-4) { // on top of each other: the hash of the index decides the way, so it stays stable
        const t = (i * 2.399963) % 6.2831853;
        dx = Math.cos(t) * 0.01;
        dy = Math.sin(t) * 0.01;
        d2 = 1e-4;
      }
      const f = strength * m / (d2 + 0.15);
      const dist = Math.sqrt(d2);
      fx[i] += dx / dist * f;
      fy[i] += dy / dist * f;
    } else {
      const c = this.child, b = 4 * k;
      for (let q = 0; q < 4; q++) if (c[b + q] >= 0) st[sp++] = c[b + q];
    }
  }
};
