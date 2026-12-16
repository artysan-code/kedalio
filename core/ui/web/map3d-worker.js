// The 3D layout of the map, refined off the page's thread (map3d.js). It starts from the quick layout the page already
// shows (so a point only slides, it never jumps), and it is deterministic: no random number, the same input gives the
// same output. It only reads the numbers it is sent and answers with positions; it makes no request.
"use strict";

// in:  { id, n, links: Int32Array (pairs of node indexes), area: Int32Array (area of each node),
//        pos: Float32Array (x y z per node, the starting layout) }
// out: { id, pos: Float32Array (x y z per node), ms }
self.onmessage = function (e) {
  const d = e.data;
  if (!d || !(d.pos instanceof Float32Array) || !(d.links instanceof Int32Array) || !(d.area instanceof Int32Array)) {
    return;
  }
  const n = d.n | 0;
  if (n < 0 || d.pos.length !== n * 3 || d.area.length !== n || (d.links.length & 1) !== 0) return;
  const t0 = Date.now();
  let pos = d.pos;
  try {
    pos = refine(n, d.links, d.area, d.pos);
  } catch (_err) {
    pos = d.pos.slice(); // a failure leaves the quick layout: the page keeps what it shows
  }
  self.postMessage({ id: d.id, pos: pos, ms: Date.now() - t0 }, [pos.buffer]);
};

function refine(n, links, area, start) {
  const out = new Float32Array(n * 3);
  if (n < 2) {
    out.set(start);
    return out;
  }
  const m = links.length >> 1;
  const x = new Float64Array(n * 3);
  for (let i = 0; i < n * 3; i++) x[i] = start[i];

  // anchors: where each area starts, kept so the whole stays recognisable and the areas stay apart
  let A = 0;
  for (let i = 0; i < n; i++) if (area[i] + 1 > A) A = area[i] + 1;
  const ax = new Float64Array(A * 3), ac = new Float64Array(A);
  for (let i = 0; i < n; i++) {
    const a = area[i];
    ax[a * 3] += x[i * 3];
    ax[a * 3 + 1] += x[i * 3 + 1];
    ax[a * 3 + 2] += x[i * 3 + 2];
    ac[a]++;
  }
  for (let a = 0; a < A; a++) {
    if (ac[a] > 0) {
      ax[a * 3] /= ac[a];
      ax[a * 3 + 1] /= ac[a];
      ax[a * 3 + 2] /= ac[a];
    }
  }
  // the spacing of one point in the volume the cloud takes
  let rr = 0;
  for (let i = 0; i < n; i++) rr += x[i * 3] * x[i * 3] + x[i * 3 + 1] * x[i * 3 + 1] + x[i * 3 + 2] * x[i * 3 + 2];
  const R = Math.max(Math.sqrt(rr / n), 1e-3);
  const k = Math.cbrt((4.19 * R * R * R) / n);
  const cut = 2.2 * k, cut2 = cut * cut, k2 = k * k;

  const iters = n <= 200 ? 150 : n <= 2000 ? 110 : 70;
  const f = new Float64Array(n * 3);
  const cellOf = new Int32Array(n), order = new Int32Array(n);
  const MAXD = 48;
  const count = new Int32Array(MAXD * MAXD * MAXD + 1);
  for (let it = 0; it < iters; it++) {
    const temp = k * (0.5 - 0.45 * (it / iters));
    f.fill(0);
    // grid
    let x0 = 1e30, y0 = 1e30, z0 = 1e30, x1 = -1e30, y1 = -1e30, z1 = -1e30;
    for (let i = 0; i < n; i++) {
      const px = x[i * 3], py = x[i * 3 + 1], pz = x[i * 3 + 2];
      if (px < x0) x0 = px;
      if (px > x1) x1 = px;
      if (py < y0) y0 = py;
      if (py > y1) y1 = py;
      if (pz < z0) z0 = pz;
      if (pz > z1) z1 = pz;
    }
    const gx = Math.min(MAXD, Math.max(1, Math.floor((x1 - x0) / cut))),
      gy = Math.min(MAXD, Math.max(1, Math.floor((y1 - y0) / cut))),
      gz = Math.min(MAXD, Math.max(1, Math.floor((z1 - z0) / cut)));
    const sx = gx / (x1 - x0 + 1e-9), sy = gy / (y1 - y0 + 1e-9), sz = gz / (z1 - z0 + 1e-9);
    const cells = gx * gy * gz;
    count.fill(0, 0, cells + 1);
    for (let i = 0; i < n; i++) {
      const cx = Math.min(gx - 1, ((x[i * 3] - x0) * sx) | 0),
        cy = Math.min(gy - 1, ((x[i * 3 + 1] - y0) * sy) | 0),
        cz = Math.min(gz - 1, ((x[i * 3 + 2] - z0) * sz) | 0);
      const c = (cz * gy + cy) * gx + cx;
      cellOf[i] = c;
      count[c + 1]++;
    }
    for (let c = 0; c < cells; c++) count[c + 1] += count[c];
    // count[c] is now the start of cell c; fill with a moving cursor kept in a copy of the starts
    const cursor = count.slice(0, cells);
    for (let i = 0; i < n; i++) order[cursor[cellOf[i]]++] = i;
    // repulsion: only the neighbouring cells
    for (let i = 0; i < n; i++) {
      const c = cellOf[i], cx = c % gx, cy = ((c / gx) | 0) % gy, cz = (c / (gx * gy)) | 0;
      const px = x[i * 3], py = x[i * 3 + 1], pz = x[i * 3 + 2];
      let fx = 0, fy = 0, fz = 0;
      for (let dz = -1; dz <= 1; dz++) {
        const zz = cz + dz;
        if (zz < 0 || zz >= gz) continue;
        for (let dy = -1; dy <= 1; dy++) {
          const yy = cy + dy;
          if (yy < 0 || yy >= gy) continue;
          for (let dx = -1; dx <= 1; dx++) {
            const xx = cx + dx;
            if (xx < 0 || xx >= gx) continue;
            const cc = (zz * gy + yy) * gx + xx;
            for (let q = count[cc]; q < count[cc + 1]; q++) {
              const j = order[q];
              if (j === i) continue;
              let ex = px - x[j * 3], ey = py - x[j * 3 + 1], ez = pz - x[j * 3 + 2];
              let d2 = ex * ex + ey * ey + ez * ez;
              if (d2 >= cut2) continue;
              if (d2 < 1e-12) { // the same place: push apart along a direction fixed by the two indexes
                ex = ((i * 31 + j * 17) % 7) - 3;
                ey = ((i * 13 + j * 29) % 5) - 2;
                ez = ((i * 7 + j * 11) % 3) - 1 + 0.5;
                d2 = ex * ex + ey * ey + ez * ez;
              }
              const s = k2 / d2;
              fx += ex * s;
              fy += ey * s;
              fz += ez * s;
            }
          }
        }
      }
      f[i * 3] += fx;
      f[i * 3 + 1] += fy;
      f[i * 3 + 2] += fz;
    }
    // springs along links
    for (let e = 0; e < m; e++) {
      const i = links[e * 2], j = links[e * 2 + 1];
      if (i < 0 || j < 0 || i >= n || j >= n) continue;
      const ex = x[j * 3] - x[i * 3], ey = x[j * 3 + 1] - x[i * 3 + 1], ez = x[j * 3 + 2] - x[i * 3 + 2];
      const d = Math.sqrt(ex * ex + ey * ey + ez * ez);
      const s = (Math.min(d, 4 * k) * (area[i] === area[j] ? 0.22 : 0.07)) / k; // d²/k (Fruchterman), capped so a hub does not fling its neighbours
      f[i * 3] += ex * s;
      f[i * 3 + 1] += ey * s;
      f[i * 3 + 2] += ez * s;
      f[j * 3] -= ex * s;
      f[j * 3 + 1] -= ey * s;
      f[j * 3 + 2] -= ez * s;
    }
    // the pull to the area's place, and a weak one to the middle
    for (let i = 0; i < n; i++) {
      const a = area[i] * 3;
      f[i * 3] += (ax[a] - x[i * 3]) * 1.3 - x[i * 3] * 0.05 * k;
      f[i * 3 + 1] += (ax[a + 1] - x[i * 3 + 1]) * 1.3 - x[i * 3 + 1] * 0.05 * k;
      f[i * 3 + 2] += (ax[a + 2] - x[i * 3 + 2]) * 1.3 - x[i * 3 + 2] * 0.05 * k;
    }
    for (let i = 0; i < n; i++) {
      const fx = f[i * 3], fy = f[i * 3 + 1], fz = f[i * 3 + 2];
      const l = Math.sqrt(fx * fx + fy * fy + fz * fz);
      if (l < 1e-12) continue;
      const s = Math.min(l, temp) / l;
      x[i * 3] += fx * s;
      x[i * 3 + 1] += fy * s;
      x[i * 3 + 2] += fz * s;
    }
  }
  for (let i = 0; i < n * 3; i++) out[i] = Number.isFinite(x[i]) ? x[i] : start[i];
  return out;
}
