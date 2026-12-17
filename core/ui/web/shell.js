// The shell of the app: the command palette on every screen, and on the first screen the question field with the Map
// behind it. The page's own files only, no inline code; every word comes from the page (#shell-words) and every text from
// the server is put in with textContent, never as markup. The Map itself is globalThis.KedalioMap (map3d.js): if it is not
// there, or cannot start (no WebGL2), the pages stay available as the list the page already carries.
(() => {
  "use strict";
  const body = document.body;
  const base = body.dataset.base || "";
  const $ = (s) => document.querySelector(s);
  const el = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  };
  const W = {};
  for (const e of document.querySelectorAll("#shell-words [data-k]")) W[e.dataset.k] = e.textContent;
  const t = (k, ...a) => {
    let s = W[k] != null ? W[k] : k;
    for (const x of a) s = s.replace(/%[sd]/, () => x); // a function: a «$&» in x is text, not a pattern
    return s;
  };
  const platform = (navigator.userAgentData && navigator.userAgentData.platform) || navigator.platform || "";
  const isMac = /mac|iphone|ipad/i.test(platform);
  const mqReduce = matchMedia("(prefers-reduced-motion: reduce)");
  const mqDark = matchMedia("(prefers-color-scheme: dark)");
  // every call has an end: a server that does not answer is a failure after `ms`, not a wait without end
  // `cancel` is an optional signal of the caller's: a newer question ends the older one
  const getJSON = (path, ms = 15000, cancel) => {
    const sigs = [];
    if (typeof AbortSignal.timeout === "function") sigs.push(AbortSignal.timeout(ms));
    if (cancel) sigs.push(cancel);
    const signal = sigs.length > 1 && typeof AbortSignal.any === "function"
      ? AbortSignal.any(sigs)
      : sigs[sigs.length - 1];
    return fetch(base + path, {
      credentials: "same-origin",
      headers: { Accept: "application/json" },
      signal,
    }).then((r) => r.json());
  };

  const chat = $("#main");
  const q = $("#q");
  const canvas = $("#map");
  const isShell = body.classList.contains("shell");
  let m = null; // the engine, when there is one
  let mode = body.dataset.mode === "map" ? "map" : "chat";
  let hits = new Map(); // path → what the last question found there
  const live = $("#live");

  // ---------- what the shell can do, for the palette ----------
  const shell = {
    ask() {
      if (m) setMode("chat");
      if (q) q.focus({ preventScroll: true });
    },
    map() {
      if (m) setMode("map");
      else location.href = base + "/map";
    },
    list() {
      if ($("#maplist")) openList();
      else location.href = base + "/#maplist";
    },
  };

  // ---------- mode: the question in front, or the Map ----------
  function setMode(next) {
    if (!m || mode === next) return;
    mode = next;
    const map = mode === "map";
    body.classList.toggle("map", map);
    chat.inert = map;
    for (const b of document.querySelectorAll("#btn-list")) b.tabIndex = map ? 0 : -1;
    canvas.tabIndex = map ? 0 : -1; // a tab stop only while the Map is the screen: the arrows work from it
    const mapnote = $("#mapnote");
    if (mapnote) mapnote.hidden = !map || !mapnote.textContent;
    m.setFocus(map ? 1 : 0, { animate: true, duration: mqReduce.matches ? 160 : 700 });
    if (map) {
      const a = document.activeElement;
      if (a && a !== body) a.blur();
      canvas.focus({ preventScroll: true });
    } else {
      m.select(null);
      m.resetView({ animate: true, duration: mqReduce.matches ? 160 : 700 }); // the chat's blurred Map is the first view, not a zoom left over
    }
  }
  function goChat(ch) {
    setMode("chat");
    if (!q) return;
    q.focus({ preventScroll: true });
    if (ch) {
      q.value += ch;
      q.dispatchEvent(new Event("input"));
    }
  }

  // ---------- the answer: the pages found, with their passage ----------
  const answer = $("#answer");
  let asking = 0;
  let askText = ""; // the question in flight, so that a held Enter does not send it again
  let askCtl = null;
  function snippet(into, spans) {
    for (const s of spans || []) {
      if (s.m) into.append(el("mark", "", s.t));
      else into.append(s.t);
    }
    return into;
  }
  async function ask(text) {
    text = text.trim();
    if (!text || !answer) return;
    if (askCtl && text === askText) return; // the same question is already on its way (a held Enter repeats)
    if (askCtl) askCtl.abort();
    const ctl = (askCtl = new AbortController());
    askText = text;
    const n = ++asking;
    try {
      await runAsk(text, ctl, n);
    } finally {
      // the controller stays until the model's text has ended, so a newer question or a cleared box can stop it
      if (askCtl === ctl) askCtl = null;
    }
  }
  async function runAsk(text, ctl, n) {
    answer.replaceChildren(el("p", "none", t("shell.searching")));
    let d;
    let stream = null; // the model's answer, when it is on: the rest of the lines after the pages
    try {
      if (body.dataset.ai) {
        const r = await postLines("/ai/answer", { q: text }, ctl.signal);
        d = await r.next();
        stream = r;
      } else {
        d = await getJSON("/ask?q=" + encodeURIComponent(text), 15000, ctl.signal);
      }
    } catch {
      d = null;
    }
    if (n !== asking) return; // a newer question is on its way
    answer.replaceChildren();
    if (d && d.status === "ai-off") {
      // the model is not agreed for this memory any more: the plain chat answers
      stream = null;
      try {
        d = await getJSON("/ask?q=" + encodeURIComponent(text), 15000, ctl.signal);
      } catch {
        d = null;
      }
    }
    if (!d || d.status !== "ready") {
      answer.append(el("p", "none", d && d.message ? d.message : t("shell.found.fail")));
      return;
    }
    hits = new Map(d.hits.map((h) => [h.path, h]));
    const head = el("p", "ans-head");
    head.append(
      el(
        "b",
        "",
        d.count === 1
          ? t("shell.found.one", d.count)
          : d.count
          ? t("shell.found.other", d.count)
          : t("shell.found.none"),
      ),
    );
    answer.append(head);
    d.hits.slice(0, 8).forEach((h) => {
      const a = el("a", "res");
      a.href = h.href;
      a.append(
        h.title_marks && h.title_marks.length ? snippet(el("span", "t"), h.title_marks) : el("span", "t", h.title),
      );
      if (h.snippet && h.snippet.length) a.append(snippet(el("span", "p"), h.snippet));
      a.append(el("span", "m", h.when ? h.area + " · " + h.when : h.area));
      a.addEventListener("click", (e) => {
        if (!m || e.button || e.ctrlKey || e.metaKey || e.shiftKey) return;
        e.preventDefault();
        setMode("map");
        m.select(h.path);
      });
      answer.append(a);
    });
    if (m && d.hits.length > 8) answer.append(el("p", "none", t("shell.found.more", d.hits.length - 8)));
    if (m) m.highlight(d.hits.map((h) => h.path));
    answer.scrollTop = 0;
    if (stream && d.sent) await showModel(d, stream, n);
  }
  // ---------- the model's answer: written text, framed apart from the pages (ADR 0012) ----------
  // lines of JSON from a POST, read as they come (fetch, not EventSource: that one reconnects by itself)
  async function postLines(path, data, signal) {
    const resp = await fetch(base + path, {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", Accept: "application/x-ndjson" },
      body: JSON.stringify(data),
      signal,
    });
    const reader = resp.body.getReader();
    const dec = new TextDecoder();
    let buf = "";
    return {
      async next() {
        for (;;) {
          const i = buf.indexOf("\n");
          if (i >= 0) {
            const line = buf.slice(0, i);
            buf = buf.slice(i + 1);
            return JSON.parse(line);
          }
          const { done, value } = await reader.read();
          if (done) return null;
          buf += dec.decode(value, { stream: true });
        }
      },
    };
  }
  // the text is set as text; a [[link]] becomes a link only when it names a page that was sent, and only once the whole
  // answer is there (a link cut across two pieces is not one)
  function linked(into, text, sent) {
    const byPath = new Map(sent.pages.map((p) => [p.path, p]));
    let last = 0;
    for (const mt of text.matchAll(/\[\[([^\]|]*)(?:\|([^\]]*))?\]\]/g)) {
      into.append(text.slice(last, mt.index));
      last = mt.index + mt[0].length;
      const key = mt[1].trim();
      const pg = byPath.get(key) || byPath.get(key + ".md");
      if (pg) {
        // the label is the page's own title, never the model's words: a link must say where it goes
        const a = el("a", "ai-link", pg.title);
        a.href = pg.href;
        into.append(a);
      } else into.append(mt[0]);
    }
    into.append(text.slice(last));
    return into;
  }
  async function showModel(d, stream, n) {
    const box = el("section", "ai-answer");
    box.setAttribute("aria-label", t("ai.by", d.sent.model));
    const head = el("p", "ai-by", t("ai.by", d.sent.model));
    const out = el("p", "ai-text", t("ai.writing"));
    const list = el("ul", "ai-pages");
    d.sent.pages.forEach((p) => list.append(el("li", "", p.title + " · " + p.chars)));
    const det = el("details", "ai-sentlist");
    det.append(el("summary", "", t("ai.sentcount", d.sent.count, d.sent.chars)), list);
    box.append(head, out, det);
    const first = answer.querySelector(".ans-head");
    if (first) first.after(box);
    else answer.prepend(box);
    let text = "";
    let finished = false;
    try {
      for (;;) {
        const l = await stream.next();
        if (n !== asking) return;
        if (!l) break;
        if (l.t) {
          text += l.t;
          out.textContent = text;
        } else if (l.end) {
          finished = true;
          out.replaceChildren();
          linked(out, text, d.sent);
          if (l.cut) out.append(" ", el("span", "none", l.cut));
        } else if (l.error) {
          finished = true;
          out.replaceChildren();
          if (text) out.append(text + " ");
          out.append(el("span", "bad", l.message || ""));
        }
      }
    } catch {
      /* a closed or cancelled call: the end below says so */
    }
    if (n !== asking) return;
    if (!finished) {
      out.replaceChildren(text ? text + " " : "", el("span", "bad", t("ai.cut")));
    }
  }
  if ($("#ask")) {
    $("#ask").addEventListener("submit", (e) => {
      e.preventDefault();
      ask(q.value);
    });
    q.addEventListener("input", () => {
      if (q.value) return;
      asking++;
      if (askCtl) {
        askCtl.abort();
        askCtl = null;
      }
      hits = new Map();
      answer.replaceChildren();
      if (m) m.clearHighlight();
    });
  }

  // ---------- the preview of a selected page ----------
  const pv = $("#preview");
  function day(x) {
    if (!x) return "";
    const d = new Date(x);
    if (isNaN(d)) return String(x);
    return d.toLocaleDateString(document.documentElement.lang || undefined, {
      day: "numeric",
      month: "long",
      year: d.getFullYear() === new Date().getFullYear() ? undefined : "numeric",
    });
  }
  function showPreview(path, info) {
    info = info || {};
    const h = hits.get(path);
    pv.replaceChildren();
    const meta = [info.area, info.updated ? t("shell.pv.updated", day(info.updated)) : ""].filter(Boolean).join(" · ");
    pv.append(el("p", "meta", meta), el("h2", "", info.title || (h && h.title) || path));
    const sn = el("p", "snip");
    pv.append(sn);
    if (h && h.snippet && h.snippet.length) snippet(sn, h.snippet);
    else {
      // the start of the page, read once when the card opens: the engine has only titles
      const mine = path;
      getJSON("/map/preview?path=" + encodeURIComponent(path))
        .then((d) => {
          if (pv.dataset.path === mine && d && d.status === "ready" && d.excerpt) sn.textContent = d.excerpt;
          else if (pv.dataset.path === mine && d && d.status === "ready" && !sn.textContent) {
            sn.textContent = t("shell.pv.notext");
            sn.classList.add("none");
          } else if (!sn.textContent) sn.remove();
        })
        .catch(() => sn.remove());
    }
    const ns = info.neighbours || [];
    pv.append(el("h3", "", t("shell.pv.links") + " · " + ns.length));
    const ls = el("div", "links");
    if (!ns.length) ls.append(el("p", "none", t("shell.pv.none")));
    for (const x of ns.slice(0, 8)) {
      const b = el("button", "nb");
      b.append(el("span", "nb-t", x.title || x.path), el("small", "", x.area || ""));
      b.type = "button";
      b.addEventListener("click", () => m.select(x.path));
      ls.append(b);
    }
    pv.append(ls);
    const ac = el("div", "pv-actions");
    const open = el("a", "btn primary", t("shell.pv.open"));
    open.href = base + "/page?path=" + encodeURIComponent(path);
    const near = el("a", "btn", t("shell.pv.near"));
    near.href = base + "/neighbors?path=" + encodeURIComponent(path);
    const close = el("button", "btn", t("shell.pv.close"));
    close.type = "button";
    close.addEventListener("click", () => {
      m.select(null);
      canvas.focus({ preventScroll: true });
    });
    ac.append(open, near, close);
    pv.append(ac);
    pv.hidden = false;
    pv.dataset.path = path;
    requestAnimationFrame(() => pv.classList.add("show"));
  }
  function hidePreview() {
    if (!pv) return;
    pv.classList.remove("show");
    delete pv.dataset.path;
    pv.hidden = true;
  }

  // ---------- the list that stands for the Map ----------
  const list = $("#maplist");
  const filter = $("#ml-filter");
  let listFrom = null;
  function openList() {
    if (!list) return;
    listFrom = document.activeElement;
    body.classList.add("list-open");
    list.classList.add("open");
    chat.inert = true;
    (filter || list).focus({ preventScroll: true });
  }
  function closeList() {
    body.classList.remove("list-open");
    list.classList.remove("open");
    chat.inert = mode === "map";
    if (location.hash === "#maplist") history.replaceState(null, "", location.pathname + location.search);
    if (listFrom && listFrom.focus) listFrom.focus({ preventScroll: true });
    else if (q) q.focus({ preventScroll: true });
  }
  if (list) {
    const fold = (s) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
    if (filter) {
      filter.hidden = false;
      const none = el("p", "none", t("shell.list.none"));
      none.hidden = true;
      list.append(none);
      filter.addEventListener("input", () => {
        const f = fold(filter.value.trim());
        let any = false;
        for (const d of list.querySelectorAll("details.area")) {
          let n = 0;
          for (const li of d.querySelectorAll("li")) {
            const ok = !f || fold(li.textContent).includes(f);
            li.hidden = !ok;
            if (ok) n++;
          }
          d.hidden = n === 0;
          if (f && n) d.open = true;
          if (n) any = true;
        }
        none.hidden = any;
      });
    }
    const close = $("#ml-close");
    if (close) {
      close.addEventListener("click", (e) => {
        e.preventDefault();
        closeList();
      });
    }
    const chip = $("#chip-list");
    if (chip) {
      chip.addEventListener("click", (e) => {
        if (body.classList.contains("nomap")) return; // the list is already there, on the page
        e.preventDefault();
        openList();
      });
    }
    if (location.hash === "#maplist" && !body.classList.contains("nomap")) openList();
  }
  const btnList = $("#btn-list");
  if (btnList) btnList.addEventListener("click", openList);
  const scrim = $("#scrim");
  if (scrim) scrim.addEventListener("click", () => setMode("map"));
  // the way back from the Map on a phone, where there is no Esc: to the question, or to the list
  const pillAsk = $("#pill-ask");
  if (pillAsk) pillAsk.addEventListener("click", () => goChat());
  const pillList = $("#pill-list");
  if (pillList) pillList.addEventListener("click", openList);

  // ---------- the Map ----------
  function fail(key) {
    m = null;
    pollOn = false;
    mode = "chat";
    body.classList.remove("map");
    body.classList.add("nomap");
    if (canvas) canvas.hidden = true;
    if (scrim) scrim.hidden = true;
    chat.inert = false;
    const hint = $("#hint");
    if (hint) hint.textContent = t("shell.ask.hint.nomap");
    let note = $("#map-note");
    if (!note) {
      note = el("p", "note");
      note.setAttribute("role", "status");
      note.id = "map-note";
      note.append(el("span", "", ""));
      const chips = $("#chips");
      if (chips) chips.before(note);
    }
    const span = note.querySelector("span");
    (span || note).textContent = t(key);
  }
  async function bootMap() {
    if (!canvas || body.dataset.map !== "ready") return;
    if (!globalThis.KedalioMap) return fail("shell.map.nowebgl");
    const slow = setTimeout(() => {
      const n = $("#mapnote");
      if (n && !m) {
        n.textContent = t("shell.loading");
        n.hidden = false;
      }
    }, 1200);
    let d;
    try {
      d = await getJSON("/map/data");
    } catch {
      clearTimeout(slow);
      return fail("shell.map.error");
    }
    clearTimeout(slow);
    if (!d || d.status !== "ready") return fail(d && d.status === "slow" ? "shell.map.slow" : "shell.map.error");
    let engine;
    try {
      engine = globalThis.KedalioMap.create(canvas, {
        data: { nodes: d.nodes, links: d.links },
        theme: mqDark.matches ? "dark" : "light",
        reducedMotion: mqReduce.matches,
        cacheKey: body.dataset.key || null,
        strings: { label: t("shell.canvas"), root: t("map.area.root") },
        onFail: () => {
          // the context was lost and did not come back: an empty canvas says nothing, the list does
          if (m) m.destroy();
          fail("shell.map.nowebgl");
        },
      });
      await engine.ready;
    } catch {
      try {
        if (engine) engine.destroy();
      } catch { // nothing to undo
      }
      return fail("shell.map.nowebgl");
    }
    m = engine;
    m.onSelect((path, info) => (path ? showPreview(path, info) : hidePreview()));
    m.setFocus(mode === "map" ? 1 : 0, { animate: false });
    body.classList.add("map-ready");
    chat.inert = mode === "map" || body.classList.contains("list-open");
    for (const b of document.querySelectorAll("#btn-list")) b.tabIndex = mode === "map" ? 0 : -1;
    canvas.tabIndex = mode === "map" ? 0 : -1;
    const mapnote = $("#mapnote");
    if (mapnote) {
      if (!mapnote.textContent) mapnote.textContent = "";
      else if (mode === "map") mapnote.hidden = false;
      else mapnote.hidden = true;
    }
    if (mode === "map") canvas.focus({ preventScroll: true });
    mqDark.addEventListener("change", () => m && m.setTheme(mqDark.matches ? "dark" : "light"));
    mqReduce.addEventListener("change", () => m && m.setReducedMotion(mqReduce.matches));
    if (typeof ResizeObserver === "function") new ResizeObserver(() => m && m.resize()).observe(canvas);
    else addEventListener("resize", () => m && m.resize());
    addEventListener("pagehide", () => m && m.destroy());
    poll();
  }

  // the keyboard on the Map: arrows between linked pages, Enter opens the page, Esc backs out
  if (canvas) {
    canvas.addEventListener("keydown", (e) => {
      if (!m || mode !== "map" || e.ctrlKey || e.metaKey || e.altKey) return;
      const sel = pv && pv.dataset.path;
      switch (e.key) {
        case "ArrowRight":
        case "ArrowDown":
          m.step(e.shiftKey ? "neighbour" : "next");
          break;
        case "ArrowLeft":
        case "ArrowUp":
          m.step(e.shiftKey ? "neighbour" : "prev");
          break;
        case "n":
          m.step("neighbour");
          break;
        case "Enter":
          if (!sel) return;
          location.href = base + "/page?path=" + encodeURIComponent(sel);
          break;
        default:
          return;
      }
      e.preventDefault();
    });
  }

  // typing goes to the question, Esc steps back: one Esc closes the preview and goes back to the question
  document.addEventListener("keydown", (e) => {
    if (e.defaultPrevented) return;
    const pal = $("#palette");
    if (pal && pal.open) return;
    if (body.classList.contains("list-open")) {
      if (e.key === "Escape") closeList();
      return;
    }
    if (!m || mode !== "map") return;
    if (e.key === "Escape") {
      // one Esc back to the question: it closes the preview too
      if (pv && !pv.hidden) m.select(null);
      goChat();
      e.preventDefault();
      return;
    }
    const tag = e.target && e.target.tagName;
    if (
      e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey &&
      !/^(INPUT|TEXTAREA|SELECT|BUTTON|A)$/.test(tag || "")
    ) {
      e.preventDefault();
      goChat(e.key === " " ? "" : e.key);
    }
  });

  // ---------- the pulse of what the assistants read and write, from the page's own server ----------
  // Slow down when nothing new comes (10 s, then 60 s after six answers with nothing), not when the owner is idle: an
  // assistant's work is news whoever is looking. Stop when the server says it will not do it (needs-full, too-old) and
  // after three failures in a row.
  let cursor = 0;
  let pollOn = true;
  const shown = new Set(); // what has pulsed, bounded: the oldest are forgotten
  const SHOWN_MAX = 200;
  async function poll() {
    if (!pollOn || !m) return;
    let wait = 10000;
    if (!document.hidden) {
      try {
        const d = await getJSON("/map/events" + (cursor ? "?since=" + cursor : ""), 10000);
        if (d && (d.status === "needs-full" || d.status === "too-old")) return (pollOn = false);
        if (d && d.status === "ready") {
          failures = 0;
          cursor = d.cursor || cursor;
          let news = 0;
          for (const ev of d.events || []) {
            const k = ev.kind + "|" + ev.path + "|" + ev.at;
            if (shown.has(k)) continue;
            shown.add(k);
            if (shown.size > SHOWN_MAX) shown.delete(shown.values().next().value);
            news++;
            if (m) m.pulse([ev.path], ev.kind === "write" ? "write" : "read");
            if (live && ev.text) live.textContent = t("shell.live", ev.text);
          }
          quiet = news ? 0 : quiet + 1;
        } else if (++failures >= 3) return (pollOn = false);
      } catch {
        if (++failures >= 3) return (pollOn = false);
        wait = 60000;
      }
    }
    if (quiet >= 6) wait = 60000;
    setTimeout(poll, wait);
  }
  let quiet = 0, failures = 0;

  // ---------- the command palette: where to go, and a page by its words ----------
  const pal = $("#palette");
  const pq = $("#pq");
  const plist = $("#plist");
  let items = [];
  let cur = 0;
  let searchN = 0;
  let searched = ""; // the words whose pages are in the list now
  // the numbers the first screen already reads (the chips under the question); none on the other screens
  function count(href) {
    const b = document.querySelector('#chips a[href$="' + href + '"] b');
    return b ? b.textContent.trim() : "";
  }
  function destinations() {
    const go = (href) => () => (location.href = base + href);
    const goto = t("shell.pal.go");
    const act = t("shell.pal.actions");
    const out = [];
    out.push([t("nav.due"), goto, go("/due"), count("/due")]);
    out.push([t("nav.unanswered"), goto, go("/unanswered"), count("/unanswered")]);
    out.push([t("nav.pages"), goto, go("/pages")]);
    out.push([t("nav.activity"), goto, go("/activity")]);
    out.push([t("nav.map"), goto, () => shell.map()]);
    out.push([t("shell.home"), act, isShell ? () => shell.ask() : go("/")]);
    out.push([t("shell.list"), act, () => shell.list()]);
    return out;
  }
  const fold = (s) => s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
  function render() {
    plist.replaceChildren();
    let group = "";
    items.forEach((it, i) => {
      const li = el("li", i === cur ? "on" : "");
      li.id = "pi-" + i;
      li.setAttribute("role", "option");
      li.setAttribute("aria-selected", i === cur ? "true" : "false");
      li.append(el("span", "", it.label), el("small", "", it.hint || ""));
      li.addEventListener("click", () => run(it));
      if (it.group && it.group !== group) {
        group = it.group;
        const gh = el("li", "grp", group);
        gh.setAttribute("role", "presentation");
        plist.append(gh);
      }
      plist.append(li);
    });
    if (!items.length) plist.append(el("li", "none", t("shell.pal.none")));
    pq.setAttribute("aria-activedescendant", items.length ? "pi-" + cur : "");
    pq.setAttribute("aria-expanded", items.length ? "true" : "false");
    const ps = $("#pal-status");
    if (ps) {
      ps.textContent = items.length
        ? t(items.length === 1 ? "shell.pal.count.one" : "shell.pal.count.other", items.length)
        : t("shell.pal.none");
    }
    const on = plist.querySelector(".on");
    if (on && on.scrollIntoView) on.scrollIntoView({ block: "nearest" });
  }
  function run(it) {
    if (!it.run) return;
    if (it.stay) return it.run(); // the search of the pages: the palette stays open to show them
    pal.close();
    it.run();
  }
  let found = [];
  // The destinations are filtered here, in the page: nothing goes to the server while the owner types. The pages are
  // searched when asked for, by Enter or by the entry «Search the pages» (every search is a line of the memory's log, and
  // one that finds nothing is an unanswered question).
  function refresh() {
    const text = pq.value.trim();
    const f = fold(text);
    const dest = destinations()
      .filter((d) => !f || fold(d[0]).includes(f))
      .map((d) => ({ label: d[0], group: d[1], run: d[2], hint: d[3] }));
    items = dest.concat(found);
    if ([...text].length >= 2 && text !== searched) {
      items.push({
        label: t("shell.pal.search", text),
        group: t("shell.pal.actions"),
        run: () => searchPages(),
        stay: true,
      });
    }
    cur = Math.min(cur, Math.max(0, items.length - 1));
    render();
  }
  async function searchPages() {
    const text = pq.value.trim();
    const n = ++searchN;
    if ([...text].length < 2) return;
    searched = text;
    found = [];
    items = [{ label: t("shell.pal.searching"), hint: "" }];
    cur = 0;
    render();
    let d;
    try {
      d = await getJSON("/ask?q=" + encodeURIComponent(text));
    } catch {
      return refresh();
    }
    if (n !== searchN || !d || d.status !== "ready") return refresh();
    found = d.hits.slice(0, 8).map((h) => ({
      label: h.title,
      group: t("shell.pal.pages"),
      hint: h.area,
      run: () => (location.href = h.href),
    }));
    cur = 0;
    refresh();
  }
  function openPalette() {
    if (!pal) return false;
    if (pal.open) return true;
    pq.value = "";
    found = [];
    searched = "";
    searchN++;
    cur = 0;
    refresh();
    pal.showModal();
    pq.focus();
    return true;
  }
  if (pal) {
    globalThis.kdPalette = openPalette;
    globalThis.kdAsk = () => {
      if (!isShell || !q) return false;
      shell.ask();
      q.select();
      return true;
    };
    pq.addEventListener("input", () => {
      cur = 0;
      searchN++; // an answer on its way is for words that are gone
      found = [];
      searched = "";
      refresh();
    });
    pq.addEventListener("keydown", (e) => {
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        if (items.length) cur = (cur + (e.key === "ArrowDown" ? 1 : items.length - 1)) % items.length;
        render();
      } else if (e.key === "Enter") {
        e.preventDefault();
        if (items[cur]) run(items[cur]);
      }
    });
    pal.addEventListener("click", (e) => {
      if (e.target === pal) pal.close(); // a press on the dim part around the sheet
    });
    pal.addEventListener("close", () => {
      if (isShell && mode === "map" && m) canvas.focus({ preventScroll: true });
    });
    const b = $("#btn-palette");
    if (b) b.addEventListener("click", openPalette);
  }
  const hint = $("#keyhint");
  if (hint) {
    hint.textContent = isMac ? "⌘ K" : "Ctrl K";
    const b = $("#btn-palette");
    if (b) b.setAttribute("aria-label", t("shell.cmd.label", isMac ? "⌘ K" : "Ctrl K"));
  }

  // the core was slow to give the Map: the question works meanwhile; when the graph is there (the server keeps it for a
  // short while) the screen is made anew, as soon as nothing typed or found would be lost
  async function waitForMap(tries) {
    let ready = false;
    try {
      const d = await getJSON("/map/data");
      ready = !!d && d.status === "ready";
    } catch { // the next try
    }
    if (ready) {
      if ((!q || !q.value) && !(answer && answer.firstChild)) return location.reload();
      // something typed or found would be lost: wait for it to be finished, but not for ever
      if (tries > 0) setTimeout(() => waitForMap(tries - 1), 5000);
      return;
    }
    if (tries > 0) setTimeout(() => waitForMap(tries - 1), 10000);
  }
  if (isShell && body.dataset.map === "slow") waitForMap(12);
  if (canvas) {
    if (mode === "map") body.classList.add("map");
    bootMap();
  }
  if (isShell && mode !== "map" && q && !location.hash) q.focus({ preventScroll: true });
})();
