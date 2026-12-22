"use strict";
// ConfigDirector web GUI: the backups page (API: /api/backups/*).
// Devices whose configurations are backed up; for each one its versions, any two or more of which can be compared.

VIEWS.backups = (() => {
  let main, body, seq = 0, dev = null, devInfo = null, versions = [], picked = new Set(), bare = false, cmp = null, opts = { noise: true, ctx: 3, split: false }, filterText = "";
  const readOnly = () => !!(state.session && state.session.read_only);
  const when = (u) => (u ? new Date(u * 1000).toLocaleString() : "never");
  const ago = (u) => { if (!u) return "never"; const s = Math.max(0, Math.floor(Date.now() / 1000 - u)); return s < 90 ? s + " s ago" : s < 5400 ? Math.round(s / 60) + " min ago" : s < 172800 ? Math.round(s / 3600) + " h ago" : Math.round(s / 86400) + " d ago"; };
  const size = (n) => (n >= 1048576 ? (n / 1048576).toFixed(1) + " MB" : n >= 1024 ? (n / 1024).toFixed(1) + " kB" : n + " B");
  const note = (msg, bad) => h("p", { class: bad ? "notice bad" : "muted", role: bad ? "alert" : null }, msg);

  // ── the passphrase prompt: shown when the backups are sealed with a passphrase this node has not been given ──
  let locked = false;
  function showUnlock() {
    if (locked) return;   // already shown: a poll must not wipe what is being typed
    locked = true;
    const pw = h("input", { type: "password", autocomplete: "current-password", "aria-label": "Passphrase" }), err = h("div", { class: "notice bad hidden", role: "alert" });
    const go = async () => {
      try { await api("POST", "/api/backups/key", { action: "unlock", passphrase: pw.value }); locked = false; loadList(); } catch (e) { err.textContent = e.message; err.classList.remove("hidden"); }
    };
    fill(body, h("p", {}, "The device logins are sealed with a passphrase. This node has not been given it yet: enter it once and it is kept on this node."),
      h("div", { class: "toolbar" }, pw, readOnly() ? null : h("button", { class: "btn primary", type: "button", onclick: go }, "Unlock")),
      readOnly() ? note("A read-only account cannot unlock a node.") : null, err);
    pw.addEventListener("keydown", (e) => { if (e.key === "Enter") go(); });
  }

  // ── the list of devices ─────────────────────────────────────────────────────
  async function loadList() {
    const my = ++seq;
    let d;
    try { d = (await api("GET", "/api/backups/overview")).data; } catch (e) {
      if (my === seq && !dev) { if (e.status === 423) showUnlock(); else { locked = false; fill(body, note(e.message, true)); } }
      return;
    }
    locked = false;
    if (my !== seq || dev) return;
    // the device a link asked for is opened once; a name that is not backed up leaves the list
    const linked = state.backupDevice && (d.devices || []).find((x) => x.name === state.backupDevice);
    state.backupDevice = "";
    if (linked) { bare = true; return openDevice(linked); }   // from a link (InsightDirector's Configs tab): nothing is picked or compared
    drawList(d);
  }
  function drawList(d) {
    const t = filterText.toLowerCase();
    const rows = (d.devices || []).filter((x) => !t || (x.name + " " + x.platform + " " + x.address).toLowerCase().includes(t));
    const out = [];
    if (d.indir_error) out.push(note("indir: " + d.indir_error, true));
    if (!(d.devices || []).length) out.push(h("div", { class: "empty" }, "No devices yet."));
    else out.push(h("div", { class: "scroll" }, h("table", { class: "fstat" },
      h("thead", {}, h("tr", {}, ["Device", "Platform", "Address", "Versions", "Last change", "Last backup"].map((x, i) => h("th", { class: i === 3 ? "num" : "" }, x)))),
      h("tbody", {}, rows.map((x) => h("tr", readOnly() || x.source === "removed" ? {} : { tabindex: "0", oncontextmenu: rowMenu([["Backup", () => runNow([x.name])]]) },
        h("td", {}, h("a", { href: "#backups", onclick: (e) => { e.preventDefault(); openDevice(x); } }, x.name)),
        h("td", {}, x.platform || "–"), h("td", { class: "mono" }, x.address || "–"),
        h("td", { class: "num" }, String(x.versions)),
        h("td", { title: when(x.last_change) }, x.last_change ? ago(x.last_change) : "–"),
        h("td", {}, x.status && x.status.at ? [h("span", { class: "pill tiny " + (x.status.ok ? "ok" : "bad"), title: x.status.err || "" }, x.status.ok ? "ok" : "failed"), " " + ago(x.status.at), x.status.arc_err ? [" ", h("span", { class: "pill tiny bad", title: x.status.arc_err }, "archive failed")] : null]
          : x.source === "removed" ? h("span", { class: "muted" }, "no longer selected") : h("span", { class: "muted" }, "waiting"))))))));
    fill(body, out);
  }
  async function runNow(names, btn) {
    if (btn) btn.disabled = true;
    try {
      const res = (await api("POST", "/api/backups/run", { devices: names })).data || [];
      const bad = res.filter((r) => !r.ok);
      if (bad.length) alertText(bad.map((r) => r.device + ": " + r.err).join("\n"));
    } catch (e) { alertText(e.message); }
    if (btn) btn.disabled = false;
    if (dev) openDevice(devInfo); else loadList();
  }
  function alertText(msg) {
    const dlg = h("dialog", { class: "cv-dialog", "aria-label": "Backup" });
    dlg.append(h("h2", {}, "Backup"), h("p", { class: "wraptext" }, msg), h("div", { class: "toolbar" }, h("button", { class: "btn", type: "button", onclick: () => dlg.close() }, "Close")));
    dlg.addEventListener("close", () => dlg.remove());
    document.body.append(dlg); dlg.showModal();
  }

  // ── one device: its versions ────────────────────────────────────────────────
  let shown = "";   // what the open device's page was drawn from: the poll redraws it only when this changes
  const sig = (d) => JSON.stringify([d.versions.map((v) => v.id), (d.archives || []).map((a) => a.id), d.status, d.archiving]);
  async function pollDevice() {
    const my = seq;
    let d;
    try { d = (await api("GET", "/api/backups/versions?device=" + encodeURIComponent(dev))).data; } catch (_) { return; }
    if (my === seq && dev && sig(d) !== shown) openDevice(devInfo);
  }
  async function openDevice(info) {
    dev = info.name; devInfo = info; cmp = null;
    const my = ++seq;
    let d;
    try { d = (await api("GET", "/api/backups/versions?device=" + encodeURIComponent(dev))).data; } catch (e) { if (e.status === 423) { dev = null; showUnlock(); } else fill(body, note(e.message, true)); return; }
    if (my !== seq) return;
    shown = sig(d); archiving = !!d.archiving;
    versions = d.versions.slice().reverse();   // newest first
    archives = (d.archives || []).slice().reverse();
    if (!bare && (!picked.size || ![...picked].every((id) => versions.some((v) => v.id === id)))) picked = new Set(versions.slice(0, 2).map((v) => v.id));
    drawDevice(d.status);
    if (picked.size >= 2) compare();
  }
  let archives = [], archiving = false;
  const download = (path, name) => { const a = h("a", { href: route(path), download: name }); document.body.append(a); a.click(); a.remove(); };
  function back() { bare = false; dev = null; devInfo = null; cmp = null; picked = new Set(); loadList(); }
  function drawDevice(status) {
    const rows = versions.map((v, i) => h("tr", { tabindex: "0", oncontextmenu: rowMenu([["View", () => view(v)],
      ["Download", () => download("/api/backups/version?device=" + encodeURIComponent(dev) + "&id=" + v.id, dev + "-" + v.id + ".txt")]]) },
      h("td", {}, h("input", { type: "checkbox", "aria-label": "Compare " + v.id, checked: picked.has(v.id), onchange: (e) => { if (e.target.checked) picked.add(v.id); else picked.delete(v.id); cmpBtn.disabled = picked.size < 2 || picked.size > 12; } })),
      h("td", {}, when(v.at), i === 0 ? h("span", { class: "pill tiny info" }, "current") : null),
      h("td", { class: "mono" }, v.hash), h("td", { class: "num" }, size(v.bytes))));
    const cmpBtn = h("button", { class: "btn primary small", type: "button", disabled: picked.size < 2 || picked.size > 12, onclick: compare }, "Compare selected");
    cmpOut = h("div", { class: "cmpout" });
    fill(body,
      h("div", { class: "toolbar" }, h("button", { class: "btn small", type: "button", onclick: back }, "← Devices"), h("strong", {}, dev),
        h("span", { class: "muted" }, devInfo.platform + " · " + (devInfo.address || "")), h("span", { class: "grow" }),
        readOnly() ? null : h("button", { class: "btn small", type: "button", onclick: (e) => runNow([dev], e.currentTarget) }, "Back up now")),
      status && status.at && !status.ok ? note("Last backup failed " + ago(status.at) + ": " + status.err, true) : null,
      status && status.arc_err ? note("The last database archive failed " + ago(status.arc_at) + ": " + status.arc_err, true) : null,
      versions.length ? h("div", { class: "scroll" }, h("table", { class: "fstat" },
        h("thead", {}, h("tr", {}, [h("th", {}), h("th", {}, "First seen"), h("th", {}, "Hash"), h("th", { class: "num" }, "Stored size")])), h("tbody", {}, rows))) : note("No version stored yet."),
      versions.length > 1 ? h("div", { class: "toolbar" }, cmpBtn, h("span", { class: "muted" }, "Pick two to twelve; they are compared in order, oldest to newest."),
        h("span", { class: "grow" }),
        h("label", { class: "check" }, h("input", { type: "checkbox", checked: opts.noise, onchange: (e) => { opts.noise = e.target.checked; if (cmp) compare(); } }), " Hide time stamps and counters"),
        h("select", { "aria-label": "Lines of context", onchange: (e) => { opts.ctx = Number(e.target.value); if (cmp) compare(); } },
          [3, 10, 25, 100000].map((n) => h("option", { value: n, selected: n === opts.ctx }, n === 100000 ? "whole file" : n + " lines of context"))),
        h("select", { "aria-label": "Layout", onchange: (e) => { opts.split = e.target.value === "split"; if (cmp) drawCmp(); } },
          h("option", { value: "unified", selected: !opts.split }, "Unified"), h("option", { value: "split", selected: opts.split }, "Side by side"))) : null,
      cmpOut,
      archiveBox());
  }
  // Infoblox and Technitium: the platform's own backup file, which it can restore from (the versions above are a readable record only)
  function archiveBox() {
    if (!devInfo || !["infoblox", "technitium"].includes((devInfo.platform || "").toLowerCase())) return null;
    const out = h("span", { class: "muted" }, archiving ? "Taking the archive…" : "");
    const go = h("button", { class: "btn small", type: "button", disabled: archiving, onclick: async () => {
      go.disabled = true;
      try { await api("POST", "/api/backups/archive", { device: dev }); out.textContent = "Taking the archive…"; }
      catch (e) { out.textContent = e.message; go.disabled = false; }
    } }, "Archive the database now");
    return h("div", { class: "arch" },
      h("h3", {}, "Database archives"),
      h("p", { class: "hint" }, "The versions above are a readable record. An archive is the platform's own backup, the one to restore from; it is taken by Backup and on the schedule in Settings ▸ Backups ▸ Devices."),
      archives.length ? h("div", { class: "scroll" }, h("table", { class: "fstat" },
        h("thead", {}, h("tr", {}, [h("th", {}, "Taken"), h("th", { class: "num" }, "Stored size")])),
        h("tbody", {}, archives.map((a) => h("tr", { tabindex: "0", oncontextmenu: rowMenu([["Download", () => download("/api/backups/archive?device=" + encodeURIComponent(dev) + "&id=" + a.id, dev + "-" + a.id + (a.ext || ".tar.gz"))]]) },
          h("td", {}, when(a.at)), h("td", { class: "num" }, size(a.bytes))))))) : note("No archive yet."),
      readOnly() ? null : h("div", { class: "toolbar" }, go, out));
  }
  let cmpOut;
  async function view(v) {
    const dlg = h("dialog", { class: "cv-dialog wide", "aria-label": "Configuration" });
    const pre = h("pre", { class: "mono wrapall" }, "Loading…");
    dlg.append(h("button", { class: "dlg-x", type: "button", "aria-label": "Close", onclick: () => dlg.close() }, "×"), h("h2", {}, dev + " · " + when(v.at)), pre);
    dlg.addEventListener("close", () => dlg.remove());
    document.body.append(dlg); dlg.showModal();
    try {
      const res = await fetch(route("/api/backups/version?view=1&device=" + encodeURIComponent(dev) + "&id=" + v.id), { credentials: "same-origin" });
      if (!res.ok) throw new Error((await res.json()).error || res.statusText);
      const t = await res.text();
      pre.textContent = t.length > 2000000 ? t.slice(0, 2000000) + "\n… (cut: download the file for the rest)" : t;
    } catch (e) { pre.textContent = e.message; }
  }

  // ── comparing ──────────────────────────────────────────────────────────────
  async function compare() {
    const ids = versions.filter((v) => picked.has(v.id)).map((v) => v.id).reverse();   // oldest first
    if (ids.length < 2) return;
    fill(cmpOut, note("Comparing…"));
    try { cmp = (await api("POST", "/api/backups/changes", { device: dev, ids, noise: opts.noise, context: opts.ctx })).data; } catch (e) { cmp = null; fill(cmpOut, note(e.message, true)); return; }
    drawCmp();
  }
  const verOf = (id) => versions.find((v) => v.id === id);
  function drawCmp() {
    if (!cmp) return;
    const out = [];
    for (const s of cmp) {
      const a = verOf(s.from), b = verOf(s.to), d = s.diff;
      out.push(h("h3", {}, (a ? when(a.at) : s.from) + "  →  " + (b ? when(b.at) : s.to), " ",
        d.same ? h("span", { class: "pill tiny" }, "no change") : [h("span", { class: "pill tiny ok" }, "+" + d.added), h("span", { class: "pill tiny bad" }, "−" + d.removed)],
        d.coarse ? h("span", { class: "pill tiny warn", title: "Too different for a line by line diff" }, "rewritten") : null));
      if (!d.same) out.push(h("div", { class: "scroll" }, opts.split ? splitTable(d) : unifiedTable(d)));
    }
    fill(cmpOut, out);
  }
  const hunkGap = (cols) => h("tr", { class: "dl skip" }, h("td", { colspan: cols }, "⋯"));
  function unifiedTable(d) {
    const rows = [];
    d.hunks.forEach((hk, i) => {
      if (i) rows.push(hunkGap(4));
      for (const l of hk.lines) rows.push(h("tr", { class: "dl " + (l.t === "+" ? "add" : l.t === "-" ? "del" : "") },
        h("td", { class: "ln" }, l.a || ""), h("td", { class: "ln" }, l.b || ""), h("td", { class: "op" }, l.t === " " ? "" : l.t), h("td", {}, l.s)));
    });
    return h("table", { class: "diff" }, h("tbody", {}, rows));
  }
  // side by side: a run of removals sits beside the run of additions that follows it
  function splitTable(d) {
    const rows = [];
    d.hunks.forEach((hk, i) => {
      if (i) rows.push(hunkGap(4));
      const ls = hk.lines;
      for (let j = 0; j < ls.length;) {
        if (ls[j].t === " ") { rows.push(h("tr", { class: "dl" }, h("td", { class: "ln" }, ls[j].a), h("td", {}, ls[j].s), h("td", { class: "ln" }, ls[j].b), h("td", {}, ls[j].s))); j++; continue; }
        const del = [], add = [];
        while (j < ls.length && ls[j].t === "-") del.push(ls[j++]);
        while (j < ls.length && ls[j].t === "+") add.push(ls[j++]);
        for (let k = 0; k < Math.max(del.length, add.length); k++) {
          const x = del[k], y = add[k];
          rows.push(h("tr", { class: "dl" }, h("td", { class: "ln" + (x ? " del" : "") }, x ? x.a : ""), h("td", { class: x ? "del" : "" }, x ? x.s : ""), h("td", { class: "ln" + (y ? " add" : "") }, y ? y.b : ""), h("td", { class: y ? "add" : "" }, y ? y.s : "")));
        }
      }
    });
    return h("table", { class: "diff split" }, h("tbody", {}, rows));
  }

  // ── the configurations picked in the file browser (Backups ▸ select two or more ▸ Diff), of one device or of several ──
  async function diffDialog(items) {
    const o = { noise: true, ctx: 3, split: false };
    let steps = null;
    const label = (p) => p.device + " · " + (/^\d{10}-/.test(p.id) ? when(Number(p.id.slice(0, 10))) : p.id.slice(0, 10) + " " + p.id.slice(11, 13) + ":" + p.id.slice(13, 15) + ":" + p.id.slice(15, 17));
    const out = h("div", { class: "cmpout" });
    const dlg = h("dialog", { class: "cv-dialog wide", "aria-label": "Differences" });
    const draw = () => {
      if (!steps) return;
      fill(out, steps.map((s) => h("div", {},
        h("h3", {}, label(s.from) + "  →  " + label(s.to), " ",
          s.diff.same ? h("span", { class: "pill tiny" }, "no change") : [h("span", { class: "pill tiny ok" }, "+" + s.diff.added), h("span", { class: "pill tiny bad" }, "−" + s.diff.removed)],
          s.diff.coarse ? h("span", { class: "pill tiny warn", title: "Too different for a line by line diff" }, "rewritten") : null),
        s.diff.same ? null : h("div", { class: "scroll" }, o.split ? splitTable(s.diff) : unifiedTable(s.diff)))));
    };
    const load = async () => {
      fill(out, note("Comparing…"));
      try { steps = (await api("POST", "/api/backups/diffs", { items, noise: o.noise, context: o.ctx })).data; } catch (e) { steps = null; fill(out, note(e.message, true)); return; }
      draw();
    };
    dlg.append(h("button", { class: "dlg-x", type: "button", "aria-label": "Close", onclick: () => dlg.close() }, "×"), h("h2", {}, "Differences"),
      h("div", { class: "toolbar" },
        h("label", { class: "check" }, h("input", { type: "checkbox", checked: o.noise, onchange: (e) => { o.noise = e.target.checked; load(); } }), " Hide time stamps and counters"),
        h("select", { "aria-label": "Lines of context", onchange: (e) => { o.ctx = Number(e.target.value); load(); } },
          [3, 10, 25, 100000].map((n) => h("option", { value: n, selected: n === o.ctx }, n === 100000 ? "whole file" : n + " lines of context"))),
        h("select", { "aria-label": "Layout", onchange: (e) => { o.split = e.target.value === "split"; draw(); } },
          h("option", { value: "unified" }, "Unified"), h("option", { value: "split" }, "Side by side"))),
      out);
    dlg.addEventListener("close", () => dlg.remove());
    document.body.append(dlg); dlg.showModal();
    load();
  }

  return {
    diffDialog,
    mount(el) {
      main = el; dev = null; picked = new Set(); cmp = null;
      body = h("div", { class: "body" }, note("Loading…"));
      const filter = h("input", { type: "search", class: "fm-filter", placeholder: "Filter…", "aria-label": "Filter devices", spellcheck: "false", autocomplete: "off", value: filterText,
        oninput: () => { filterText = filter.value; if (!dev) loadList(); } });
      main.append(h("div", { class: "card" }, h("header", { class: "bar fm-head" }, h("h2", {}, "Backups"), filter,
        readOnly() ? h("span") : h("div", { class: "fm-actions" },
          h("button", { class: "btn small", type: "button", onclick: (e) => runNow([], e.currentTarget) }, "Back up all now"))), body));
      loadList();
    },
    async poll() { if (!locked && !document.querySelector("dialog[open]")) await (dev ? pollDevice() : loadList()); },
    poll_ms: 15000,
  };
})();
