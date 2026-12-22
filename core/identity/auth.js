"use strict";
// The pages' one script: the WebAuthn calls and the JSON API of the sign-in, of the pair code of a new client and of the first passkey's setup.
(() => {
  const S = JSON.parse(document.getElementById("strings").textContent);
  const D = document.body.dataset;
  const $ = (id) => document.getElementById(id);
  const fail = (msg) => {
    $("error").textContent = msg;
  };
  const b64u = (buf) =>
    btoa(String.fromCharCode(...new Uint8Array(buf))).replace(/\+/g, "-").replace(/\//g, "_").replace(/=+$/, "");
  const unb64u = (s) =>
    Uint8Array.from(
      atob(s.replace(/-/g, "+").replace(/_/g, "/") + "===".slice((s.length + 3) % 4)),
      (c) => c.charCodeAt(0),
    );
  const post = async (path, body) => {
    const r = await fetch(path, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: JSON.stringify(body ?? {}),
    });
    const j = await r.json().catch(() => ({}));
    if (!r.ok) throw new Error(j.error ?? r.statusText);
    return j;
  };
  const done = (next) => {
    if (next) return location.assign(next);
    $("main").classList.add("hidden");
    $("done").classList.remove("hidden");
  };
  const guard = (fn) => async (e) => {
    e?.preventDefault();
    fail("");
    try {
      await fn(e);
    } catch (err) {
      fail(S.failed.replace("{why}", err.message));
    }
  };
  if (D.view === "sign-in") {
    $("passkey").onclick = guard(async () => {
      const o = await post("/api/auth/passkey/options");
      const cred = await navigator.credentials.get({
        publicKey: { ...o, challenge: unb64u(o.challenge), allowCredentials: [] },
      });
      await post("/api/auth/passkey", {
        assertion: {
          credential: b64u(cred.rawId),
          authenticatorData: b64u(cred.response.authenticatorData),
          clientDataJSON: b64u(cred.response.clientDataJSON),
          signature: b64u(cred.response.signature),
        },
      });
      done(D.next);
    });
  }
  if (D.view === "consent") {
    // the session is not enough to connect a client: the passkey signs this consent. Denying needs nothing.
    const form = $("consent");
    $("allow").onclick = guard(async () => {
      const v = (name) => (form.elements[name] ? form.elements[name].value : "");
      const { options, nonce } = await post("/api/auth/step-up/options", {
        action: "oauth-consent",
        client_id: v("client_id"),
        redirect_uri: v("redirect_uri"),
        code_challenge: v("code_challenge"),
        resource: v("resource"),
        state: v("state"),
      });
      const assertion = await confirmWith(options);
      const add = (name, value) => {
        const el = document.createElement("input");
        el.type = "hidden";
        el.name = name;
        el.value = value;
        form.append(el);
      };
      add("decision", "allow");
      add("step_up_nonce", nonce);
      add(
        "step_up_assertion",
        JSON.stringify(assertion),
      );
      form.submit();
    });
  }
  if (D.view === "access") {
    // revoking and lowering only narrow access: the session is enough, no passkey
    $("clients").onclick = guard(async (e) => {
      const el = e.target.closest("button");
      if (!el) return;
      if (el.classList.contains("revoke")) {
        if (!confirm(S.accessSure)) return;
        await post("/api/access/revoke", { client_id: el.dataset.id });
      } else if (el.classList.contains("lower")) {
        await post("/api/access/lower", { client_id: el.dataset.id, scope: el.dataset.scope });
      } else return;
      location.reload();
    });
  }
  // makePasskey makes one with the server's options, for an approval the server holds under waiter.
  const makePasskey = async (waiter, o) => {
    const cred = await navigator.credentials.create({
      publicKey: {
        ...o,
        challenge: unb64u(o.challenge),
        user: { ...o.user, id: unb64u(o.user.id) },
        excludeCredentials: o.excludeCredentials.map((c) => ({ ...c, id: unb64u(c.id) })),
      },
    });
    await post("/api/auth/approval/passkey", {
      waiter,
      label: navigator.platform || "passkey",
      registration: {
        id: b64u(cred.rawId),
        response: {
          attestationObject: b64u(cred.response.attestationObject),
          clientDataJSON: b64u(cred.response.clientDataJSON),
        },
      },
    });
    done("");
  };
  // confirm has a passkey sign the challenge of a step-up, and is what the server checks.
  const confirmWith = async (options) => {
    const cred = await navigator.credentials.get({
      publicKey: { ...options, challenge: unb64u(options.challenge), allowCredentials: [] },
    });
    return {
      credential: b64u(cred.rawId),
      authenticatorData: b64u(cred.response.authenticatorData),
      clientDataJSON: b64u(cred.response.clientDataJSON),
      signature: b64u(cred.response.signature),
    };
  };
  if (D.view === "setup-add") {
    $("add").onclick = guard(async () => {
      const { options, nonce } = await post("/api/auth/step-up/options", { action: "add-passkey" });
      const made = await post("/api/auth/passkey/add", { nonce, assertion: await confirmWith(options) });
      await makePasskey(made.waiter, made.options);
    });
  }
  // pair sends what `kedalio-core pair` printed. The server's words for a code it does not take are shown as they are.
  const pair = (fn) => {
    $("pair").onsubmit = async (e) => {
      e.preventDefault();
      fail("");
      $("create").disabled = true;
      try {
        await fn();
      } catch (err) {
        fail(err.message);
        // the wrong code goes as soon as the next one is typed
        $("code").select();
      }
      $("create").disabled = false;
    };
    if (navigator.clipboard) {
      const copy = $("copy");
      copy.classList.remove("hidden");
      copy.onclick = async () => {
        await navigator.clipboard.writeText($("cmd").textContent);
        copy.textContent = copy.dataset.done;
      };
    }
  };
  if (D.view === "pair") {
    const params = Object.fromEntries(new FormData($("params")));
    pair(async () => {
      const scope = document.querySelector('input[name="scope"]:checked').value;
      const r = await post("/api/auth/pair", { code: $("code").value, scope, params });
      if (!r.notice) return location.assign(r.redirect);
      // less than asked: said before going back to the app
      $("notice").textContent = r.notice;
      $("go").href = r.redirect;
      $("pair").classList.add("hidden");
      document.querySelector("a.ghost")?.classList.add("hidden");
      $("granted").classList.remove("hidden");
      // the way back is good for a minute only: it goes by itself for who reads and does not press
      setTimeout(() => location.assign(r.redirect), 8000);
    });
  }
  if (D.view === "setup") {
    // the code is spent once: a passkey dialog closed or failed is tried again with what the code gave
    let made;
    pair(async () => {
      made ??= await post("/api/auth/pair", { purpose: "passkey", code: $("code").value });
      $("code").disabled = true;
      await makePasskey(made.waiter, made.options);
    });
  }
})();
