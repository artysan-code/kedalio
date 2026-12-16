// The only script of the page: the live activity. It asks the page's own server for the list as a fragment of HTML (drawn
// there, from escaped text), parses it as an inert document and puts its nodes in place: nothing from the fragment is
// ever run. A line that was not there before arrives with a short fade. Without the script the screen is the same list,
// and a reload refreshes it.
const body = document.body;
const feed = document.getElementById("feed");
const note = document.getElementById("live-status");

const seen = new Set();
let first = true;
let wait = 10000;
let quiet = 0;
let last = "";

function keys(root) {
  return [...root.querySelectorAll("[data-key]")].map((li) => li.dataset.key);
}

async function tick() {
  if (!document.hidden) {
    try {
      const r = await fetch(body.dataset.base + "/activity.fragment", {
        credentials: "same-origin",
        cache: "no-store",
      });
      const doc = new DOMParser().parseFromString(await r.text(), "text/html");
      const frag = doc.getElementById("fragment");
      const status = frag.dataset.status;
      body.dataset.state = status;
      if (status === "ready" || status === "empty") {
        const ks = keys(frag);
        for (const li of frag.querySelectorAll("[data-key]")) {
          if (!first && !seen.has(li.dataset.key)) li.classList.add("fresh");
        }
        for (const k of ks) seen.add(k);
        first = false;
        feed.replaceChildren(...frag.childNodes);
        // every poll is a line in the core's log: slow down while nothing changes
        const now = ks.join("|");
        quiet = now === last ? quiet + 1 : 0;
        last = now;
        wait = quiet > 6 ? 60000 : 10000;
        note.textContent = note.dataset.textLive;
        note.toggleAttribute("data-live", true);
      } else {
        note.textContent = frag.dataset.message || status;
        note.removeAttribute("data-live");
        wait = 30000;
      }
    } catch {
      body.dataset.state = "error";
      note.textContent = note.dataset.textOffline;
      note.removeAttribute("data-live");
      wait = 30000;
    }
  }
  setTimeout(tick, wait);
}

if (feed && note && body.dataset.base) {
  for (const k of keys(feed)) seen.add(k);
  first = false;
  setTimeout(tick, 1000);
}
