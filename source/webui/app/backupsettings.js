"use strict";
// ConfigDirector web GUI: Configure ▸ Settings ▸ Backups (API: /api/backups/settings, /cred, /key).
// Three tabs: Encryption (the passphrase), Devices (what to keep and leave out, and the devices added by hand) and Logins (the schedule is the scheduler's task Back up the devices).  The devices come from indir (tag backup there; see Accept in internal/backup) and/or are added here by hand; the logins are the ones indir sends and the ones made here.

const BackupSettings = (() => {
  const ro = () => !!(state.session && state.session.read_only);

  function build() {
    const root = h("div", { class: "bset" });
    let d = null, ks = { mode: "cluster" }, tab = 0;
    const field = (label, el, hint) => h("label", { class: "f" }, label, el, hint ? h("span", { class: "hint" }, hint) : null);
    const msg = () => h("div", { class: "notice hidden", role: "status" });
    const say = (box, text, bad) => { box.textContent = text; box.className = "notice" + (bad ? " bad" : ""); };
    const card = (title, ...kids) => section(title, ...kids);

    // this node has not been given the passphrase: nothing here can be read until it is, so ask for it here
    function showUnlock() {
      const pw = h("input", { type: "password", autocomplete: "current-password", "aria-label": "Passphrase" }), err = msg();
      const go = async () => {
        try { await api("POST", "/api/backups/key", { action: "unlock", passphrase: pw.value }); } catch (e) { say(err, e.message, true); return; }
        d = null;
        await draw();
      };
      pw.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); go(); } });
      clear(root).append(h("p", {}, ro() ? "A read-only account cannot unlock a node." : "This node needs the backup passphrase, once."),   // not fill(): pw and err are read back
        h("div", { class: "toolbar" }, pw, ro() ? null : h("button", { class: "btn primary", type: "button", onclick: go }, "Unlock")), err);
    }

    async function load() {
      try { d = (await api("GET", "/api/backups/settings")).data; } catch (e) {
        if (e.status === 423) showUnlock(); else fill(root, h("p", { class: "notice bad", role: "alert" }, e.message));
        return false;
      }
      try { ks = (await api("GET", "/api/backups/key")).data; } catch (_) { /* the card then offers to set one */ }
      return true;
    }

    // nothing here has a Save button: a field is written when it is left (or Enter is pressed), and the page says so
    let excl;
    const saved = (box, text) => { say(box, text); clearTimeout(box._t); box._t = setTimeout(() => { box.className = "notice hidden"; }, 4000); };

    // the server keeps the passphrase (sealed with the cluster secret), so the box always shows it, behind the eye
    let known = "";
    function passCard() {
      const hasPw = ks.mode === "passphrase";
      known = hasPw ? ks.passphrase || "" : "";
      const mk = (label, ac, v) => h("input", { type: "password", autocomplete: ac, "aria-label": label, disabled: ro(), value: v || "" });
      const out = msg();
      let busy = false;
      let fields, apply;
      if (hasPw && known) {
        // set from this page: one box with what it is; edit it to change it
        const pw = mk("Passphrase", "off", known);
        apply = async () => {
          if (busy || !pw.value || pw.value === known) return;
          busy = true;
          try { await api("POST", "/api/backups/key", { action: "set", passphrase: pw.value, old: known }); known = ks.passphrase = pw.value; saved(out, "Passphrase changed."); }
          catch (e) { say(out, e.message, true); pw.value = known; }
          busy = false;
        };
        pw.addEventListener("change", apply);
        pw.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); apply(); } });
        fields = [field("Passphrase", pw)];
      } else {
        const oldPw = mk("Current passphrase", "off"), newPw = mk("New passphrase", "new-password"), newPw2 = mk("New passphrase again", "new-password");
        apply = async () => {
          if (busy || !newPw.value || !newPw2.value) return;
          if (newPw.value !== newPw2.value) { say(out, "The two passphrases differ.", true); return; }
          if (hasPw && !oldPw.value) { say(out, "Give the current passphrase too.", true); return; }
          busy = true;
          try {
            await api("POST", "/api/backups/key", { action: "set", passphrase: newPw.value, old: oldPw.value });
            await load(); await draw();
          } catch (e) { say(out, e.message, true); }
          busy = false;
        };
        for (const el of [oldPw, newPw, newPw2]) {
          el.addEventListener("change", apply);
          el.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); apply(); } });
        }
        fields = [hasPw ? field("Current passphrase", oldPw) : null, field(hasPw ? "New passphrase" : "Passphrase", newPw), field("Again", newPw2)];
      }
      const enc = !!ks.encrypt;
      let encBox = null;
      if (hasPw) {
        const encOut = msg();
        const cb = h("input", { type: "checkbox", checked: enc, disabled: ro(), "aria-label": "Encrypt the stored configurations" });
        cb.addEventListener("change", async () => {
          cb.disabled = true;
          say(encOut, cb.checked ? "Sealing the stored configurations…" : "Unsealing the stored configurations…");
          try {
            const r = (await api("POST", "/api/backups/encrypt", { on: cb.checked })).data;
            await load(); await draw();
            saved(encOut, (cb.checked ? "Sealed " : "Unsealed ") + r.converted + " stored configuration" + (r.converted === 1 ? "." : "s."));
          } catch (e) { cb.checked = !cb.checked; cb.disabled = ro(); say(encOut, e.message, true); }
        });
        encBox = h("div", {},
          h("label", { class: "f check" }, cb, " Encrypt the stored configurations"),
          h("p", { class: "hint" }, enc
            ? "On: the configurations are sealed on disk and in the synced folder with a key made from your passphrase. Open, Compare, downloads and the MCP tools show them as text to signed-in users. The passphrase is shown above and can be changed there; everything is sealed again with the new one. Each node keeps a key derived from it, so it can back up unattended; a new node of the cluster takes it by itself."
            : "Off: the configurations are stored as plain text, so they can be copied back to a device. Turn it on to seal them on disk and in the synced folder with a key made from your passphrase."),
          encOut);
      }
      return card("Encryption",
        h("p", { class: "hint" }, hasPw
          ? (enc ? "The device logins and the configurations are sealed with your passphrase. " : "The device logins are sealed with your passphrase. ")
            + "It is shown here, behind the eye (it is kept sealed with the cluster secret). To change it, type the new one in the box. The other nodes of the cluster take it by themselves."
          : "No passphrase is set: the device logins are sealed with a key from the cluster secret, and the configurations are stored as plain text. A passphrase that only you hold seals the logins with that instead, and lets you seal the configurations too: type it twice."),
        h("div", { class: "grid" }, ...fields),
        out,
        encBox);
    }

    function devicesCard() {
      const s = d.settings;
      excl = h("input", { type: "text", value: (s.exclude || []).join(", "), placeholder: "names, comma separated", disabled: ro() });
      const keep = h("input", { type: "number", min: "1", step: "1", value: s.keep ? String(s.keep) : "", placeholder: "all", disabled: ro() });
      const arc = h("select", { "aria-label": "Take the backup archive", disabled: ro() },
        [["1", "Every day"], ["3", "Every 3 days"], ["7", "Every week"], ["14", "Every 2 weeks"], ["30", "Every 30 days"], ["-1", "Never"]]
          .map(([v, l]) => h("option", { value: v, selected: v === String(s.archive_days || 7) }, l)));
      const arck = h("input", { type: "number", min: "1", step: "1", value: s.archive_keep ? String(s.archive_keep) : "", placeholder: "4", disabled: ro() });
      const norec = h("input", { type: "checkbox", checked: !!s.infoblox_no_records, disabled: ro(), "aria-label": "Leave the DNS records out of the Infoblox export" });
      const par = h("input", { type: "number", min: "1", max: "64", step: "1", value: s.parallel ? String(s.parallel) : "", placeholder: "8", disabled: ro() });
      const out = msg();
      const save = async () => {
        const k = keep.value.trim(), pv = par.value.trim(), ak = arck.value.trim();
        if (ak && !/^[1-9]\d{0,3}$/.test(ak)) { say(out, "Archives kept is a number, 1 or more; empty is 4.", true); return; }
        if (pv && !/^([1-9]|[1-5]\d|6[0-4])$/.test(pv)) { say(out, "Devices at once is a number from 1 to 64; empty is 8.", true); return; }
        if (k && !/^[1-9]\d{0,5}$/.test(k)) { say(out, "Keep is a number of backups, 1 or more; empty keeps all.", true); return; }
        const next = Object.assign({}, d.settings, { exclude: excl.value.split(",").map((x) => x.trim()).filter(Boolean), keep: k ? Number(k) : 0, parallel: pv ? Number(pv) : 0, archive_days: Number(arc.value) === 7 ? 0 : Number(arc.value), archive_keep: ak ? Number(ak) : 0, infoblox_no_records: norec.checked });
        try { await api("POST", "/api/backups/settings", next); d.settings = next; saved(out, "Saved."); } catch (e) { say(out, e.message, true); }
      };
      for (const el of [excl, keep, par, arc, arck, norec]) {
        el.addEventListener("change", save);
        el.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); save(); } });
      }
      return card("Devices",
        h("div", { class: "grid" }, field("Backups to keep", keep, "Newest of each. Empty: all."), field("Never back up", excl, "Names, comma separated.")),
        h("div", { class: "grid" }, field("Devices at once", par, "How many a node backs up at the same time. Empty: 8.")),
        h("h3", {}, "Infoblox and Technitium"),
        h("div", { class: "grid" }, field("Backup archive", arc, "The platform's own backup, to restore from."),
          field("Archives kept", arck, "Newest of each. Empty: 4.")),
        h("label", { class: "f check" }, norec, " Leave the DNS records out of the Infoblox export (the archive has them)"),
        out);
    }

    // the devices added by hand: they work with or without indir
    function manualCard() {
      const rows = (d.settings.manual || []).map((x) => Object.assign({}, x));
      const platforms = d.platforms || [];
      const out = msg();
      const body = h("tbody");
      const credNames = h("datalist", { id: "bk-cred-names" }, (d.credentials || []).map((c) => h("option", { value: c.name })));
      const save = async () => {
        const list = rows.filter((r) => r.name && r.address && r.platform);
        if (list.length !== rows.length) return;   // a row still being typed is written when it is complete
        const next = Object.assign({}, d.settings, { manual: list.map((r) => Object.assign({}, r, { name: r.name.trim(), address: r.address.trim() })) });
        try { await api("POST", "/api/backups/settings", next); d.settings = next; saved(out, "Saved."); } catch (e) { say(out, e.message, true); }
      };
      const text = (r, k, label, ph) => {
        const el = h("input", { type: "text", value: r[k] || "", placeholder: ph || "", "aria-label": label, disabled: ro(), list: k === "credential" ? "bk-cred-names" : null, autocomplete: "off" });
        el.addEventListener("change", () => { r[k] = el.value; save(); });
        return el;
      };
      const draw = () => {
        clear(body).append(...rows.map((r) => {
          const plat = h("select", { "aria-label": "Platform", disabled: ro() }, h("option", { value: "" }, "platform"), platforms.map((p) => h("option", { value: p, selected: p === r.platform }, p)));
          plat.addEventListener("change", () => { r.platform = plat.value; save(); });
          const port = h("input", { type: "number", class: "narrow", min: "1", max: "65535", step: "1", value: r.port ? String(r.port) : "", placeholder: "default", "aria-label": "Port", disabled: ro() });
          port.addEventListener("change", () => { r.port = port.value ? Number(port.value) : 0; save(); });
          const ins = h("input", { type: "checkbox", checked: !!r.insecure, "aria-label": "Do not check the host key or certificate", title: "Do not check the host key or certificate", disabled: ro() });
          ins.addEventListener("change", () => { r.insecure = ins.checked; save(); });
          return h("tr", { tabindex: "0", oncontextmenu: ro() ? null : rowMenu([["Delete", () => { rows.splice(rows.indexOf(r), 1); draw(); save(); }]]) }, h("td", {}, text(r, "name", "Name", "name")), h("td", {}, plat), h("td", {}, text(r, "address", "Address", "host or address")), h("td", {}, port),
            h("td", {}, text(r, "credential", "Login", "login name")), h("td", { class: "ctr" }, ins));
        }));
      };
      draw();
      const add = h("button", { class: "btn small", type: "button", disabled: ro(), onclick: () => { rows.push({ name: "", platform: platforms[0] || "", address: "", credential: "" }); draw(); } }, "Add a device");
      return card("Devices added here",
        rows.length || !ro() ? h("div", { class: "scroll" }, h("table", { class: "fstat bset-dev" },
          h("thead", {}, h("tr", {}, ["Name", "Platform", "Address", "Port", "Login", "No check"].map((x) => h("th", {}, x)))), body)) : null,
        credNames, h("div", { class: "toolbar" }, add, out),
        h("p", { class: "hint" }, "Right-click a device to delete it."));
    }

    // the logins: by name; a device names the login it uses.  A secret is never sent back, so an empty box keeps what is stored.
    function credsCard() {
      let creds = d.credentials || [];
      const out = msg();
      const nm = h("input", { type: "text", placeholder: "login name", "aria-label": "Login name", disabled: ro(), autocomplete: "off" });
      const user = h("input", { type: "text", placeholder: "user name", "aria-label": "User name", disabled: ro(), autocomplete: "off" });
      const pw = h("input", { type: "password", placeholder: "password", "aria-label": "Password", disabled: ro(), autocomplete: "new-password" });
      const en = h("input", { type: "password", placeholder: "enable password", "aria-label": "Enable password", disabled: ro(), autocomplete: "new-password" });
      const tok = h("textarea", { rows: 4, class: "pem", spellcheck: "false", placeholder: "SSH private key or API token", "aria-label": "Key or token", disabled: ro() });
      const list = h("tbody");
      const reload = async () => { await load(); creds = d.credentials || []; drawList(); };
      const post = async (body, okText) => {
        try { await api("POST", "/api/backups/cred", body); saved(out, okText); await reload(); } catch (e) { say(out, e.message, true); }
      };
      const edit = (c) => { nm.value = c.name; user.value = c.username || ""; pw.value = ""; en.value = ""; tok.value = ""; };
      const drawList = () => {
        const del = (c) => { if (!confirm("Delete the login " + c.name + "?\n\nDevices that name it can no longer be backed up until it is made again.")) return; if (nm.value === c.name) edit({ name: "" }); post({ name: c.name, delete: true }, "Deleted."); };
        clear(list).append(...creds.map((c) => h("tr", { tabindex: "0", oncontextmenu: ro() ? null : rowMenu([...(c.enable_password ? [["Remove enable password", () => post({ name: c.name, enable_password: "" }, "Removed.")]] : []), ["Delete", () => del(c)]]) },
          h("td", {}, h("a", { href: "#", onclick: (e) => { e.preventDefault(); edit(c); } }, c.name)),
          h("td", {}, c.username || "–"), h("td", {}, c.password ? "set" : "–"), h("td", {}, c.enable_password ? "set" : "–"), h("td", {}, c.token ? "set" : "–"))));
      };
      drawList();
      // written when a field is left: a new login once it has a name and something to log in with, an existing one on any change
      // one write after the other, each with what the boxes held when the field was left: a value typed while the last one is being
      // written is neither skipped nor cleared
      let queue = Promise.resolve();
      const save = () => {
        const name = nm.value.trim();
        if (!name) return;
        const known = creds.some((c) => c.name === name);
        if (!known && !user.value && !pw.value && !en.value && !tok.value.trim()) return;
        const body = { name, username: user.value };
        if (pw.value) body.password = pw.value;
        if (en.value) body.enable_password = en.value;
        if (tok.value.trim()) body.token = tok.value;
        queue = queue.then(async () => {
          await post(body, "Saved.");
          for (const [el, sent] of [[pw, body.password], [en, body.enable_password], [tok, body.token]]) if (sent !== undefined && el.value === sent) el.value = "";
        });
      };
      for (const el of [nm, user, pw, en, tok]) el.addEventListener("change", save);
      for (const el of [nm, user, pw, en]) el.addEventListener("keydown", (e) => { if (e.key === "Enter") { e.preventDefault(); save(); } });
      return card("Logins",
        creds.length ? h("div", { class: "scroll" }, h("table", { class: "fstat" }, h("thead", {}, h("tr", {}, ["Name", "User", "Password", "Enable", "Key or token"].map((x) => h("th", {}, x)))), list)) : null,
        h("div", { class: "loginform" },
          h("div", { class: "grid c3" }, field("Name", nm, "What a device names."), field("User", user), field("Password", pw, "Empty keeps the stored one.")),
          h("div", { class: "grid c3" }, field("Enable password", en, "IOS and EOS. Empty keeps it.")),
          field("Key or token", tok, "Empty keeps the stored one."),
          out),
        creds.length && !ro() ? h("p", { class: "hint" }, "Right-click a login to delete it.") : null);
    }

    async function draw() {
      if (!d && !(await load())) return;
      const TABS = [["Encryption", [passCard()]], ["Devices", [devicesCard(), manualCard()]], ["Logins", [credsCard()]]];
      const panes = TABS.map(([, kids]) => h("div", { role: "tabpanel" }, ...kids));
      const buttons = TABS.map(([name], i) => h("button", { type: "button", role: "tab", class: "dtab", onclick: () => show(i) }, name));
      const show = (i, focus) => {
        tab = i;
        panes.forEach((p, j) => { p.hidden = j !== i; });
        buttons.forEach((b, j) => { b.setAttribute("aria-selected", j === i ? "true" : "false"); b.tabIndex = j === i ? 0 : -1; b.classList.toggle("on", j === i); });
        if (focus) buttons[i].focus();
      };
      const strip = h("div", { class: "dtabs", role: "tablist", "aria-label": "Backups settings" }, buttons);
      strip.addEventListener("keydown", (e) => {
        const dx = e.key === "ArrowRight" ? 1 : e.key === "ArrowLeft" ? -1 : 0;
        if (!dx) return;
        e.preventDefault();
        show((tab + dx + TABS.length) % TABS.length, true);
      });
      show(tab);
      clear(root).append(strip, ...panes);   // not fill(): the fields above are read back by Save
    }
    root.append(h("p", { class: "muted" }, "Loading…"));
    load().then((ok) => { if (ok) draw(); });
    return root;
  }
  return { el: build };
})();
