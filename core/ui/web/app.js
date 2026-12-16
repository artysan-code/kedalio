// The only script of the page: the live activity list. It reads /activity.json of the page's own address and writes
// text only (textContent), never markup. Without it the screen is a plain list that a reload refreshes.
const body = document.body;
const rows = document.getElementById("activity-rows");
const note = document.getElementById("live-status");
const fields = ["at", "by", "tool", "op", "paths", "outcome", "ms"];

function cell(tr, text, outcome) {
  const td = document.createElement("td");
  td.textContent = text;
  if (outcome) td.dataset.outcome = text;
  tr.appendChild(td);
}

function draw(list) {
  const frag = document.createDocumentFragment();
  for (const a of list) {
    const tr = document.createElement("tr");
    for (const f of fields) {
      const v = a[f];
      cell(tr, Array.isArray(v) ? v.join(", ") : v == null ? "" : String(v), f === "outcome");
    }
    frag.appendChild(tr);
  }
  rows.replaceChildren(frag);
}

let wait = 10000;
let quiet = 0;
let last = "";

async function tick() {
  if (!document.hidden) {
    try {
      const r = await fetch(body.dataset.base + "/activity.json", { credentials: "same-origin", cache: "no-store" });
      const j = await r.json();
      body.dataset.state = j.status;
      if (j.status === "ready" || j.status === "empty") {
        draw(j.activity || []);
        // every poll is a line in the core's log: slow down while nothing changes
        const now = JSON.stringify(j.activity || []);
        quiet = now === last ? quiet + 1 : 0;
        last = now;
        wait = quiet > 6 ? 60000 : 10000;
      } else {
        wait = 30000;
      }
      note.textContent = j.status === "ready" ? "Live" : j.message || j.status;
      note.toggleAttribute("data-live", j.status === "ready");
    } catch {
      body.dataset.state = "error";
      note.textContent = "The page's server does not answer";
      note.removeAttribute("data-live");
      wait = 30000;
    }
  }
  setTimeout(tick, wait);
}

if (rows && note && body.dataset.base) setTimeout(tick, 1000);
