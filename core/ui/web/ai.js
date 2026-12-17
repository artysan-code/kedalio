// The settings of the answers from a model (ADR 0012). The page has every word; this only posts the form and says how it went.
(() => {
  "use strict";
  const $ = (s) => document.querySelector(s);
  const base = document.body.dataset.base || "";
  const words = {};
  document.querySelectorAll("#ai-words [data-k]").forEach((e) => (words[e.dataset.k] = e.textContent));
  const t = (k, ...a) => (words[k] || k).replace(/%[sd]/g, () => a.shift());
  const status = $("#ai-status");
  const say = (text, bad) => {
    status.textContent = text;
    status.className = bad ? "note bad" : "note";
  };
  const post = (body) =>
    fetch(base + "/ai/settings", {
      method: "POST",
      credentials: "same-origin",
      headers: { "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify(body),
    }).then((r) => r.json().catch(() => ({ ok: false })));
  const form = $("#ai-form");
  const provider = $("#ai-provider");
  if (!form || !provider) return;
  const sync = () => {
    $("#ai-base-row").hidden = provider.value !== "compatible";
  };
  provider.addEventListener("change", sync);
  sync();
  const values = (action) => ({
    action,
    provider: provider.value,
    base_url: $("#ai-base").value,
    local_net: $("#ai-localnet").checked,
    model: $("#ai-model").value,
    key: $("#ai-key").value,
  });
  const save = async () => {
    const d = await post(values("save"));
    $("#ai-key").value = "";
    return d;
  };
  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    const d = await save();
    if (!d.ok) return say(d.message || t("ai.err.failed"), true);
    say(t("ai.saved"));
    location.reload();
  });
  $("#ai-list").addEventListener("click", async () => {
    // the key goes first (an empty one keeps the saved key), then the models are asked with it
    const s = await save();
    if (!s.ok) return say(s.message || t("ai.err.keyneeded"), true);
    const d = await post({ action: "models" });
    if (!d.ok) return say(d.message || t("ai.err.failed"), true);
    const list = $("#ai-models");
    list.replaceChildren(
      ...d.models.map((m) => {
        const o = document.createElement("option");
        o.value = m;
        return o;
      }),
    );
    say(t("ai.models.n", d.models.length));
    $("#ai-model").focus();
  });
  const agree = $("#ai-agree");
  if (agree) {
    agree.addEventListener("click", async () => {
      const d = await post({ action: "agree" });
      if (!d.ok) return say(d.message || t("ai.err.failed"), true);
      location.reload();
    });
  }
  const remove = $("#ai-remove");
  if (remove) {
    remove.addEventListener("click", async () => {
      const d = await post({ action: "remove" });
      if (!d.ok) return say(d.message || t("ai.err.failed"), true);
      location.reload();
    });
  }
})();
