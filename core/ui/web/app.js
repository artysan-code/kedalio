// The scripts of the page are its own files and nothing is run from anywhere else. This one is on every screen. It writes
// the hint of the search key (⌘K on a Mac, Ctrl K elsewhere: no request, only what the browser says of itself), opens the
// search from the keyboard, lets only one «who wrote what» sheet be open, and on the activity screen it keeps the live list.
// It asks the page's own server for the list as a fragment of HTML (drawn there, from escaped text), parses it as an inert
// document and puts its nodes in place: nothing from the fragment is ever run. A line that was not there before arrives
// with a short fade, and a line the owner opened stays open. Without the script every screen is the same, and a reload
// refreshes it.
const body = document.body;
const feed = document.getElementById("feed");
const note = document.getElementById("live-status");

// the hint of the search key
const platform = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
const isMac = /mac|iphone|ipad/i.test(platform);
const hint = document.getElementById("keyhint");
if (hint) hint.textContent = isMac ? "\u2318 K" : "Ctrl K";

function typing(el) {
  return el && (el.isContentEditable || /^(input|textarea|select)$/i.test(el.tagName));
}

// the search opens from the keyboard anywhere: the field if the screen has one, else the search screen
function openSearch() {
  const q = document.getElementById("q");
  if (q) {
    q.focus();
    q.select();
  } else {
    location.href = (body.dataset.base || "") + "/search";
  }
}

document.addEventListener("keydown", (e) => {
  if (e.defaultPrevented) return;
  if (e.key === "Escape") {
    const open = document.querySelector("details.who[open]");
    if (open) {
      open.removeAttribute("open");
      open.querySelector("summary").focus();
    }
    return;
  }
  const combo = (isMac ? e.metaKey : e.ctrlKey) && !e.altKey && !e.shiftKey && e.key.toLowerCase() === "k";
  const slash = e.key === "/" && !e.metaKey && !e.ctrlKey && !e.altKey && !typing(e.target);
  if (combo || slash) {
    e.preventDefault();
    // the command palette (shell.js) opens on the key; the slash goes to the question (on the Map it brings the question
    // back, shell.js), and a screen without them goes to the search
    const done = combo ? globalThis.kdPalette && globalThis.kdPalette() : globalThis.kdAsk && globalThis.kdAsk();
    if (!done) openSearch();
  }
});

// one sheet at a time, and a press elsewhere closes it
document.addEventListener(
  "toggle",
  (e) => {
    if (!e.target.matches || !e.target.matches("details.who") || !e.target.open) return;
    for (const d of document.querySelectorAll("details.who[open]")) if (d !== e.target) d.removeAttribute("open");
  },
  true,
);
document.addEventListener("click", (e) => {
  for (const d of document.querySelectorAll("details.who[open]")) if (!d.contains(e.target)) d.removeAttribute("open");
});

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
        const open = new Set(
          [...feed.querySelectorAll("li[data-key] details[open]")].map((d) => d.closest("li").dataset.key),
        );
        feed.replaceChildren(...frag.childNodes);
        for (const li of feed.querySelectorAll("li[data-key]")) {
          if (open.has(li.dataset.key)) li.querySelector("details").setAttribute("open", "");
        }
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
