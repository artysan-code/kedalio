// The order of the list of pages (the «Pages» screen only). The server sends the list most recent first, with what each page
// is ordered by in its data-* attributes; this script reorders the same elements in place, with no new request, and the
// elements slide to their new places (a FLIP: transform only, 240 ms; none at all when the system asks for less motion).
// The choice is kept in the browser's own storage (no cookie). Without the script the list stays in the server's order and
// the control stays hidden. Nothing here reads anything from outside the page.
const list = document.getElementById("rows");
const sorter = document.getElementById("sorter");

const KEY = "kedalio.pages.sort";
const MOVE = 240;

if (list && sorter) {
  const rows = [...list.querySelectorAll(".row")];
  const index = new Map(rows.map((r, i) => [r, i]));
  const reduce = matchMedia("(prefers-reduced-motion: reduce)");
  const radios = [...sorter.querySelectorAll('input[name="sort"]')];
  const say = document.createElement("p");
  say.className = "sr";
  say.setAttribute("role", "status");
  sorter.append(say);

  const num = (r, k) => Number(r.dataset[k]) || 0;
  const byUpdated = (
    a,
    b,
  ) => (a.dataset.updated < b.dataset.updated ? 1 : a.dataset.updated > b.dataset.updated ? -1 : 0);
  // every order is stable: what ties keeps the order the server gave
  const stable = (cmp) => (a, b) => cmp(a, b) || index.get(a) - index.get(b);
  const sorted = (rs, cmp) => [...rs].sort(stable(cmp));

  const orders = {
    recent: () => [{ rows: sorted(rows, byUpdated) }],
    degree: () => [{ rows: sorted(rows, (a, b) => num(b, "degree") - num(a, "degree") || byUpdated(a, b)) }],
    area: () => {
      const by = new Map();
      for (const r of rows) {
        const k = r.dataset.area;
        if (!by.has(k)) by.set(k, []);
        by.get(k).push(r);
      }
      const keys = [...by.keys()].sort((a, b) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b)));
      return keys.map((k) => ({ title: k || list.dataset.none, rows: sorted(by.get(k), byUpdated) }));
    },
    due: () => {
      const part = (kind) =>
        sorted(rows.filter((r) => r.dataset.due === kind), (a, b) => num(a, "rank") - num(b, "rank"));
      const rest = sorted(rows.filter((r) => !r.dataset.due), byUpdated);
      return [
        { title: list.dataset.expired, rows: part("expired") },
        { title: list.dataset.long, rows: part("check") },
        { title: list.dataset.rest, rows: rest },
      ].filter((g) => g.rows.length);
    },
  };

  const easing = "cubic-bezier(.2, .8, .3, 1)";
  const near = (r) => r.bottom > -200 && r.top < innerHeight + 200;

  const apply = (mode, animate) => {
    const before = new Map(rows.map((r) => [r, r.getBoundingClientRect()]));
    const nodes = [];
    const heads = [];
    for (const g of orders[mode]()) {
      if (g.title) {
        const li = document.createElement("li");
        li.className = "grp";
        const h = document.createElement("h2");
        h.textContent = g.title;
        li.append(h);
        nodes.push(li);
        heads.push(li);
      }
      nodes.push(...g.rows);
    }
    list.replaceChildren(...nodes);
    list.dataset.sort = mode;
    if (!animate || reduce.matches) return;
    for (const r of rows) {
      const a = before.get(r);
      const b = r.getBoundingClientRect();
      if (!(near(a) || near(b))) continue;
      const dx = a.left - b.left;
      const dy = a.top - b.top;
      if (dx || dy) {
        r.animate([{ transform: `translate(${dx}px, ${dy}px)` }, { transform: "none" }], { duration: MOVE, easing });
      }
    }
    for (const h of heads) h.animate([{ opacity: 0 }, { opacity: 1 }], { duration: MOVE, easing });
  };

  const choose = (mode, animate) => {
    const radio = radios.find((r) => r.value === mode && !r.disabled);
    if (!radio || !orders[mode]) return false;
    radio.checked = true;
    apply(mode, animate);
    say.textContent = radio.nextElementSibling.textContent;
    return true;
  };

  const store = {
    get() {
      try {
        return localStorage.getItem(KEY);
      } catch {
        return null;
      }
    },
    set(v) {
      try {
        localStorage.setItem(KEY, v);
      } catch {
        // storage may be off: the choice then lasts as long as the page
      }
    },
  };

  sorter.addEventListener("change", (e) => {
    if (e.target.name !== "sort") return;
    choose(e.target.value, true);
    store.set(e.target.value);
  });

  sorter.hidden = false;
  const saved = store.get();
  if (saved && saved !== "recent") {
    if (!choose(saved, false)) say.textContent = "";
  }
  say.textContent = "";
}
