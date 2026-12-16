// The only script of the page: the live activity list. It reads /activity.json of the page's own address and writes
// text only (textContent), never markup. Without it the screen is a plain list that a reload refreshes.
const body = document.body;
const rows = document.getElementById("activity-rows");
const note = document.getElementById("live-status");
const fields = ["at", "by", "tool", "op", "paths", "outcome", "ms"];

function cell(tr, text) {
  const td = document.createElement("td");
  td.textContent = text;
  tr.appendChild(td);
}

function draw(list) {
  const frag = document.createDocumentFragment();
  for (const a of list) {
    const tr = document.createElement("tr");
    for (const f of fields) {
      const v = a[f];
      cell(tr, Array.isArray(v) ? v.join(", ") : v == null ? "" : String(v));
    }
    frag.appendChild(tr);
  }
  rows.replaceChildren(frag);
}

let wait = 3000;

async function tick() {
  if (!document.hidden) {
    try {
      const r = await fetch(body.dataset.base + "/activity.json", { credentials: "same-origin", cache: "no-store" });
      const j = await r.json();
      body.dataset.state = j.status;
      if (j.status === "ready" || j.status === "empty") {
        draw(j.activity || []);
        wait = 3000;
      } else {
        wait = 10000;
      }
      note.textContent = j.status === "ready" ? "live" : j.message || j.status;
    } catch {
      body.dataset.state = "error";
      note.textContent = "the page's server does not answer";
      wait = 10000;
    }
  }
  setTimeout(tick, wait);
}

if (rows && note && body.dataset.base) setTimeout(tick, wait);
