"use strict";

// Strict CSP, zero inline handlers/styles, token persisted only in tab sessionStorage when opted in.
(() => {
  const $ = (id) => document.getElementById(id);
  const el = (tag, text, className) => {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = String(text);
    if (className) node.className = className;
    return node;
  };
  const badge = (text, kind = "") => el("span", text, "badge" + (kind ? " badge-" + kind : ""));
  const arr = (v) => (Array.isArray(v) ? v : []);
  const fmtCount = (v) => (Number.isFinite(v) ? v.toLocaleString("en-US") : "0");
  const fmtTime = (v) => {
    if (!v || typeof v !== "string" || v.startsWith("0001-")) return "—";
    const d = new Date(v);
    return Number.isNaN(d.getTime()) ? "—" : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  };
  const fmtMs = (v) => (Number.isFinite(v) && v > 0 ? (v < 1000 ? Math.round(v) + " ms" : (v / 1000).toFixed(2) + " s") : "—");
  const fmtNano = (v) => fmtMs(v / 1e6);
  const fmtPct = (v) => (Number.isFinite(v) && v >= 0 && v <= 1 ? (100 * v).toFixed(1) + "%" : "—");

  const savedTab = () => {
    try {
      const t = window.sessionStorage.getItem("olr_tab");
      if (["models", "modes", "providers", "connect", "activity"].includes(t)) return t;
    } catch (_) {}
    return "models";
  };
  const persistTab = (t) => {
    try { window.sessionStorage.setItem("olr_tab", t); } catch (_) {}
  };

  let navController = null;
  const navState = () => ({
    page: savedTab(),
    get models() { return this.page === "models"; },
    get modes() { return this.page === "modes"; },
    get providers() { return this.page === "providers"; },
    get connect() { return this.page === "connect"; },
    get activity() { return this.page === "activity"; },
    get modelsClass() { return this.models ? "active" : ""; },
    get modesClass() { return this.modes ? "active" : ""; },
    get providersClass() { return this.providers ? "active" : ""; },
    get connectClass() { return this.connect ? "active" : ""; },
    get activityClass() { return this.activity ? "active" : ""; },
    get modelsCurrent() { return this.models ? "page" : "false"; },
    get modesCurrent() { return this.modes ? "page" : "false"; },
    get providersCurrent() { return this.providers ? "page" : "false"; },
    get connectCurrent() { return this.connect ? "page" : "false"; },
    get activityCurrent() { return this.activity ? "page" : "false"; },
    goModels() { this.page = "models"; persistTab("models"); },
    goModes() { this.page = "modes"; persistTab("modes"); },
    goProviders() { this.page = "providers"; persistTab("providers"); },
    goConnect() { this.page = "connect"; persistTab("connect"); },
    goActivity() { this.page = "activity"; persistTab("activity"); },
    init() { navController = this; },
  });
  document.addEventListener("alpine:init", () => window.Alpine.data("navigation", navState));

  let token = "";
  let generation = 0;
  let state = null;
  let providersList = [];
  let autoModesList = [];
  let activeCategory = "all";
  let activeClient = "codex";
  let modelPage = 0;
  let expandedModels = new Set();
  let editorProviders = new Set();
  let editorModels = [];
  let playController = null;
  let refreshTimer;
  let toastTimer;
  const requests = new Set();

  function tell(msg, bad = false) {
    const toast = $("toast");
    clearTimeout(toastTimer);
    if (!msg) { toast.hidden = true; toast.textContent = ""; return; }
    toast.textContent = msg;
    toast.classList.toggle("bad", bad);
    toast.hidden = false;
    toastTimer = setTimeout(() => { toast.hidden = true; }, bad ? 6500 : 3500);
  }

  function setConnected(on) {
    $("auth").hidden = on;
    $("workspace").hidden = !on;
  }

  async function api(path, options = {}, controller = new AbortController()) {
    if (!token || !path.startsWith("/") || path.startsWith("//")) throw new Error("Not connected");
    requests.add(controller);
    try {
      const headers = { Authorization: "Bearer " + token, Accept: "application/json" };
      if (options.body) headers["Content-Type"] = "application/json";
      const res = await fetch(path, { ...options, headers, signal: controller.signal, credentials: "omit", cache: "no-store" });
      if (!res.ok) {
        let detail = "";
        try { const j = await res.json(); detail = j?.error?.message || ""; } catch (_) {}
        const err = new Error(detail || "HTTP " + res.status);
        err.status = res.status;
        throw err;
      }
      return res.status === 204 ? {} : await res.json();
    } finally {
      requests.delete(controller);
    }
  }

  const groupedModels = () => arr(state?.grouped_models);
  const routingPolicy = () => {
    const p = state?.routing_policy || {};
    return { mode: p.mode || "best", disabled: new Set(arr(p.disabled_models)), pinned: arr(p.pinned_models) };
  };

  function jumpToPlayground(modelId) {
    if (navController) navController.goConnect();
    const sel = $("play-model");
    if ([...sel.options].some((o) => o.value === modelId)) sel.value = modelId;
    $("play-prompt").focus();
  }

  async function refreshAll(silent = false) {
    const myGen = generation;
    try {
      const [st, prov] = await Promise.all([api("/admin/state"), api("/admin/providers")]);
      if (myGen !== generation) return;
      state = st;
      providersList = arr(prov?.providers);
      autoModesList = arr(st?.auto_modes);
      renderCounts();
      renderModels();
      renderAutoModes();
      renderProviders();
      renderConnect();
      renderActivity();
      const pe = st?.stats?.persist_error;
      const pw = $("persistence-warning");
      pw.hidden = !pe;
      pw.textContent = pe ? "Persistence error: " + pe : "";
    } catch (err) {
      if (myGen !== generation || err.name === "AbortError") return;
      if (err.status === 401) { lock("Session expired or invalid token."); return; }
      if (!silent) tell("Refresh failed: " + err.message, true);
    }
  }

  function renderCounts() {
    const gm = groupedModels();
    const activeProvs = providersList.filter((p) => p.enabled && p.authorized).length;
    const multiCount = gm.filter((m) => m.provider_count >= 2).length;
    const offersCount = gm.reduce((acc, m) => acc + arr(m.offerings).length, 0);
    $("nav-models-count").textContent = String(gm.length);
    $("nav-modes-count").textContent = String(autoModesList.length);
    $("nav-providers-count").textContent = String(activeProvs);
    $("m-unique").textContent = fmtCount(gm.length);
    $("m-multi").textContent = fmtCount(multiCount);
    $("m-offers").textContent = fmtCount(offersCount);
  }

  // ── Models ────────────────────────────────────────────────────────────────
  function renderModels() {
    const gm = groupedModels();
    const pol = routingPolicy();
    const prefs = state?.preferences || {};

    const provFilter = $("model-provider");
    const allProvs = [...new Set(gm.flatMap((m) => arr(m.providers)))].sort();
    const prevProv = provFilter.value;
    provFilter.replaceChildren(el("option", "All providers"));
    provFilter.options[0].value = "";
    for (const pid of allProvs) {
      const opt = el("option", pid);
      opt.value = pid;
      provFilter.append(opt);
    }
    if (allProvs.includes(prevProv)) provFilter.value = prevProv;

    const q = ($("model-search").value || "").trim().toLowerCase();
    const tierF = $("model-tier").value;
    const tagF = $("model-tag").value;
    const provF = provFilter.value;
    const multiOnly = $("multi-only").checked;
    const showExcluded = $("show-excluded").checked;
    const pageSize = Number($("page-size").value) || 100;
    const tbody = $("models-body");

    if (showExcluded) {
      const excl = arr(state?.snapshot?.offerings).filter((o) => {
        if (o.tier === "verified_free") return false;
        if (provF && o.provider_id !== provF) return false;
        if (q && !(o.model_id.toLowerCase().includes(q) || o.provider_id.toLowerCase().includes(q) || (o.reason || "").toLowerCase().includes(q))) return false;
        return true;
      });
      $("model-count").textContent = excl.length + " excluded offerings";
      $("page-label").textContent = "Page 1 / 1";
      $("prev").disabled = true;
      $("next").disabled = true;
      if (!excl.length) {
        const tr = el("tr"), td = el("td", "No excluded offerings match.", "empty-cell");
        td.colSpan = 4; tr.append(td); tbody.replaceChildren(tr); return;
      }
      const frag = document.createDocumentFragment();
      for (const o of excl.slice(0, pageSize)) {
        const tr = el("tr");
        tr.append(el("td", o.model_id, "drawer-id"));
        const tdT = el("td"); tdT.append(badge(o.tier || "excluded", "red")); tr.append(tdT);
        const tdP = el("td"); tdP.append(badge(o.provider_id)); tr.append(tdP);
        tr.append(el("td", o.reason || "Excluded", "muted"));
        frag.append(tr);
      }
      tbody.replaceChildren(frag);
      return;
    }

    const rows = gm.filter((m) => {
      if (multiOnly && m.provider_count < 2) return false;
      if (tierF && m.tier !== tierF) return false;
      if (tagF && !arr(m.tags).includes(tagF)) return false;
      if (provF && !arr(m.providers).includes(provF)) return false;
      if (q) {
        const hay = [m.canonical_id, ...arr(m.providers), ...arr(m.offerings).map((o) => o.model_id)].join(" ").toLowerCase();
        if (!hay.includes(q)) return false;
      }
      return true;
    });

    rows.sort((a, b) => {
      const ap = pol.pinned.indexOf(a.canonical_id), bp = pol.pinned.indexOf(b.canonical_id);
      if ((ap >= 0) !== (bp >= 0)) return ap >= 0 ? -1 : 1;
      if (ap >= 0 && bp >= 0) return ap - bp;
      if (a.provider_count !== b.provider_count) return b.provider_count - a.provider_count;
      if (a.score !== b.score) return b.score - a.score;
      return a.canonical_id.localeCompare(b.canonical_id);
    });

    const pages = Math.max(1, Math.ceil(rows.length / pageSize));
    modelPage = Math.max(0, Math.min(modelPage, pages - 1));
    const slice = rows.slice(modelPage * pageSize, (modelPage + 1) * pageSize);

    $("model-count").textContent = rows.length + " model" + (rows.length === 1 ? "" : "s") + (pol.pinned.length ? " · " + pol.pinned.length + " pinned" : "");
    $("page-label").textContent = "Page " + (modelPage + 1) + " / " + pages;
    $("prev").disabled = modelPage === 0;
    $("next").disabled = modelPage >= pages - 1;

    if (!slice.length) {
      const tr = el("tr"), td = el("td", "No models yet. Enable a provider and add a free API key in Providers.", "empty-cell");
      td.colSpan = 4; tr.append(td); tbody.replaceChildren(tr); return;
    }

    const frag = document.createDocumentFragment();
    for (const m of slice) {
      const id = m.canonical_id;
      const tr = el("tr");

      const tdModel = el("td");
      const idBtn = el("button", id, "model-id-btn");
      idBtn.type = "button";
      idBtn.title = "Click to copy model ID";
      idBtn.addEventListener("click", async () => {
        try { await navigator.clipboard.writeText(id); tell("Copied " + id); } catch (_) { tell("Copy unavailable", true); }
      });
      tdModel.append(idBtn);
      const capsRow = el("div", undefined, "caps-row");
      if (m.max_context > 0) capsRow.append(badge(Math.round(m.max_context / 1024) + "K"));
      for (const t of arr(m.tags)) {
        capsRow.append(badge(t, t === "reasoning" ? "violet" : t === "coding" ? "blue" : ""));
      }
      if (capsRow.childNodes.length) tdModel.append(capsRow);
      tr.append(tdModel);

      const tdTier = el("td");
      tdTier.append(badge(m.tier || "fast", m.tier === "flagship" ? "violet" : m.tier === "strong" ? "blue" : ""));
      tr.append(tdTier);

      const tdProvs = el("td");
      const stack = el("div", undefined, "prov-stack");
      const isExp = expandedModels.has(id);
      if (m.provider_count >= 2) stack.append(badge(m.provider_count + " providers " + (isExp ? "▾" : "▸"), "accent"));
      for (const pid of arr(m.providers)) {
        const isPref = prefs[id]?.provider_id === pid;
        stack.append(badge(isPref ? "★ " + pid : pid, isPref ? "accent" : ""));
      }
      stack.title = "Click to inspect upstream IDs and set preferred provider";
      stack.addEventListener("click", () => {
        if (expandedModels.has(id)) expandedModels.delete(id);
        else expandedModels.add(id);
        renderModels();
      });
      tdProvs.append(stack);
      tr.append(tdProvs);

      const tdAct = el("td", undefined, "col-actions");
      const wrap = el("div", undefined, "row-actions");
      const isPinned = pol.pinned.includes(id);
      const isDisabled = pol.disabled.has(id);
      const pinBtn = el("button", isPinned ? "Pinned" : "Pin", "btn btn-sm " + (isPinned ? "btn-primary" : "btn-ghost"));
      pinBtn.type = "button";
      pinBtn.addEventListener("click", () => {
        const nextPinned = isPinned ? pol.pinned.filter((x) => x !== id) : [id, ...pol.pinned];
        saveRouting({ mode: pol.mode, disabled_models: [...pol.disabled], pinned_models: nextPinned });
      });
      const autoBtn = el("button", isDisabled ? "Off" : "Auto", "btn btn-sm " + (isDisabled ? "btn-danger" : "btn-ghost"));
      autoBtn.type = "button";
      autoBtn.addEventListener("click", () => {
        const nextDis = new Set(pol.disabled);
        if (isDisabled) nextDis.delete(id); else nextDis.add(id);
        saveRouting({ mode: pol.mode, disabled_models: [...nextDis], pinned_models: pol.pinned });
      });
      const testBtn = el("button", "Test", "btn btn-sm btn-secondary");
      testBtn.type = "button";
      testBtn.addEventListener("click", () => jumpToPlayground(id));
      wrap.append(pinBtn, autoBtn, testBtn);
      tdAct.append(wrap);
      tr.append(tdAct);
      frag.append(tr);

      if (isExp) {
        const dtr = el("tr", undefined, "drawer-row");
        const dtd = el("td");
        dtd.colSpan = 4;
        const list = el("div", undefined, "drawer-list");
        for (const off of arr(m.offerings)) {
          const item = el("div", undefined, "drawer-item");
          const meta = el("div", undefined, "drawer-meta");
          meta.append(badge(off.provider_id, "accent"), el("span", off.model_id, "drawer-id"));
          const c = off.capabilities || {};
          if (c.context > 0) meta.append(badge(Math.round(c.context / 1024) + "K"));
          if (c.tools) meta.append(badge("Tools", "blue"));
          if (c.vision) meta.append(badge("Vision", "blue"));
          const isPref = prefs[id]?.provider_id === off.provider_id && prefs[id]?.model_id === off.model_id;
          const prefBtn = el("button", isPref ? "Preferred (clear)" : "Prefer", "btn btn-sm " + (isPref ? "btn-primary" : "btn-secondary"));
          prefBtn.type = "button";
          prefBtn.addEventListener("click", () => setPreference(id, isPref ? "" : off.provider_id, isPref ? "" : off.model_id));
          item.append(meta, prefBtn);
          list.append(item);
        }
        dtd.append(list);
        dtr.append(dtd);
        frag.append(dtr);
      }
    }
    tbody.replaceChildren(frag);
  }

  async function saveRouting(next) {
    try {
      await api("/admin/routing", { method: "POST", body: JSON.stringify(next) });
      await refreshAll(true);
      tell("Routing updated.");
    } catch (err) {
      tell("Failed to update routing: " + err.message, true);
    }
  }

  async function setPreference(canonicalId, providerId, modelId) {
    try {
      await api("/admin/preference", { method: "POST", body: JSON.stringify({ model: canonicalId, provider_id: providerId, model_id: modelId }) });
      await refreshAll(true);
      tell(providerId ? "Preferred " + providerId + " for " + canonicalId : "Cleared preference.");
    } catch (err) {
      tell("Failed to set preference: " + err.message, true);
    }
  }

  // ── Auto Modes ────────────────────────────────────────────────────────────
  function renderAutoModes() {
    const builtinGrid = $("builtin-modes-grid");
    const customGrid = $("custom-modes-grid");
    const builtins = autoModesList.filter((m) => m.builtin);
    const customs = autoModesList.filter((m) => !m.builtin);

    const buildCard = (m) => {
      const card = el("article", undefined, "mode-card" + (m.builtin ? "" : " custom"));
      const head = el("div", undefined, "mode-head");
      const titleBox = el("div");
      titleBox.append(el("h4", m.name), el("div", m.model_id, "mode-slug"));
      head.append(titleBox, badge(m.strategy, m.strategy === "speed" ? "blue" : m.strategy === "manual" ? "amber" : "violet"));
      card.append(head);
      if (m.description) card.append(el("p", m.description, "mode-desc"));

      const meta = el("div", undefined, "mode-meta");
      meta.append(badge(m.matched_models_count + " models", m.matched_models_count > 0 ? "accent" : "amber"));
      meta.append(badge(m.matched_providers_count + " providers"));
      if (m.require_tools) meta.append(badge("Tools"));
      if (m.require_vision) meta.append(badge("Vision"));
      if (m.require_reasoning) meta.append(badge("Reasoning"));
      if (m.min_context > 0) meta.append(badge(Math.round(m.min_context / 1024) + "K+"));
      card.append(meta);

      const prev = arr(m.preview_models);
      if (prev.length) {
        const pv = el("div", undefined, "mode-preview");
        for (const pm of prev) pv.append(badge(pm.id + (pm.providers > 1 ? " (" + pm.providers + ")" : "")));
        card.append(pv);
      }

      const foot = el("div", undefined, "mode-foot");
      const copyBtn = el("button", "Copy ID", "btn btn-sm btn-ghost");
      copyBtn.type = "button";
      copyBtn.addEventListener("click", async () => {
        try { await navigator.clipboard.writeText(m.model_id); tell("Copied " + m.model_id); } catch (_) { tell("Copy unavailable", true); }
      });
      const testBtn = el("button", "Test", "btn btn-sm btn-primary");
      testBtn.type = "button";
      testBtn.addEventListener("click", () => jumpToPlayground(m.model_id));
      foot.append(copyBtn, testBtn);

      if (m.builtin) {
        const cloneBtn = el("button", "Clone", "btn btn-sm btn-secondary");
        cloneBtn.type = "button";
        cloneBtn.addEventListener("click", () => openModeEditor({ ...m, id: (m.id || "default") + "-custom", name: m.name + " (Custom)" }, false));
        foot.append(cloneBtn);
      } else {
        const editBtn = el("button", "Edit", "btn btn-sm btn-secondary");
        editBtn.type = "button";
        editBtn.addEventListener("click", () => openModeEditor(m, true));
        const delBtn = el("button", "Delete", "btn btn-sm btn-danger");
        delBtn.type = "button";
        delBtn.addEventListener("click", () => deleteCustomMode(m.id));
        foot.append(editBtn, delBtn);
      }
      card.append(foot);
      return card;
    };

    builtinGrid.replaceChildren(...builtins.map(buildCard));
    if (!customs.length) customGrid.replaceChildren(el("div", "No custom modes yet. Click New Auto Mode or clone any built-in mode.", "surface empty-state"));
    else customGrid.replaceChildren(...customs.map(buildCard));
  }

  function openModeEditor(mode = null, isEdit = false) {
    $("mode-editor").hidden = false;
    $("mode-editor-title").textContent = isEdit ? "Edit auto:" + mode.id : "Create Auto Mode";
    $("me-id").value = mode?.id || "";
    $("me-id").disabled = isEdit;
    $("me-name").value = mode?.name || "";
    $("me-desc").value = mode?.description || "";
    $("me-strategy").value = mode?.strategy || "quality";
    $("me-minctx").value = String(mode?.min_context || 0);
    $("me-include").value = arr(mode?.include_terms).join(", ");
    $("me-exclude").value = arr(mode?.exclude_terms).join(", ");
    $("me-tools").checked = !!mode?.require_tools;
    $("me-vision").checked = !!mode?.require_vision;
    $("me-reason").checked = !!mode?.require_reasoning;
    editorProviders = new Set(arr(mode?.providers));
    editorModels = [...arr(mode?.models)];
    renderEditorPickers();
    $("mode-editor").scrollIntoView({ behavior: "smooth", block: "start" });
  }

  function renderEditorPickers() {
    const pWrap = $("me-providers");
    const activeProvs = providersList.filter((p) => p.enabled).map((p) => p.id);
    const allChoices = [...new Set([...activeProvs, ...editorProviders])].sort();
    pWrap.replaceChildren();
    if (!allChoices.length) pWrap.append(el("span", "Enable providers first to filter by provider.", "muted"));
    else {
      for (const pid of allChoices) {
        const btn = el("button", pid, "pill-toggle" + (editorProviders.has(pid) ? " on" : ""));
        btn.type = "button";
        btn.addEventListener("click", () => {
          if (editorProviders.has(pid)) editorProviders.delete(pid); else editorProviders.add(pid);
          renderEditorPickers();
        });
        pWrap.append(btn);
      }
    }
    const sel = $("me-model-pick");
    sel.replaceChildren(el("option", "Select model…"));
    sel.options[0].value = "";
    for (const gm of groupedModels()) {
      const opt = el("option", gm.canonical_id + " (" + gm.provider_count + " prov)");
      opt.value = gm.canonical_id;
      sel.append(opt);
    }
    const mList = $("me-models-list");
    mList.replaceChildren();
    for (const mid of editorModels) {
      const chip = el("button", mid + " ×", "chip-btn");
      chip.type = "button";
      chip.addEventListener("click", () => {
        editorModels = editorModels.filter((x) => x !== mid);
        renderEditorPickers();
      });
      mList.append(chip);
    }
  }

  async function deleteCustomMode(id) {
    try {
      await api("/admin/auto-modes/" + encodeURIComponent(id), { method: "DELETE" });
      await refreshAll(true);
      tell("Deleted auto:" + id);
    } catch (err) {
      tell("Delete failed: " + err.message, true);
    }
  }

  // ── Providers ─────────────────────────────────────────────────────────────
  function renderProviders() {
    const grid = $("provider-grid");
    const q = ($("prov-search").value || "").trim().toLowerCase();
    const filtered = providersList.filter((p) => {
      if (activeCategory === "active" && !p.enabled) return false;
      if (activeCategory !== "all" && activeCategory !== "active" && p.category !== activeCategory) return false;
      if (q && !(p.name.toLowerCase().includes(q) || p.id.toLowerCase().includes(q) || (p.free_note || "").toLowerCase().includes(q))) return false;
      return true;
    });
    const catRank = { major: 0, aggregator: 1, keyless: 2, community: 3 };
    filtered.sort((a, b) => {
      if (a.enabled !== b.enabled) return a.enabled ? -1 : 1;
      if ((a.verified_free > 0) !== (b.verified_free > 0)) return a.verified_free > 0 ? -1 : 1;
      const ra = catRank[a.category] ?? 9, rb = catRank[b.category] ?? 9;
      if (ra !== rb) return ra - rb;
      return a.name.localeCompare(b.name);
    });

    if (!filtered.length) {
      grid.replaceChildren(el("div", "No providers match this filter.", "surface empty-state"));
      return;
    }

    const frag = document.createDocumentFragment();
    for (const p of filtered) {
      const card = el("article", undefined, "prov-card" + (p.enabled && p.authorized ? " is-on" : ""));
      const head = el("div", undefined, "prov-head");
      const left = el("div");
      const nameRow = el("div", undefined, "prov-name-row");
      nameRow.append(el("span", p.name, "prov-name"));
      if (p.key_url) {
        const link = el("a", "Get key ↗", "prov-key-link");
        link.href = p.key_url;
        link.target = "_blank";
        link.rel = "noopener noreferrer";
        nameRow.append(link);
      }
      left.append(nameRow, el("div", p.free_note || p.discovery, "prov-note"));

      const sw = el("button", undefined, "switch" + (p.enabled ? " on" : ""));
      sw.type = "button";
      sw.setAttribute("role", "switch");
      sw.setAttribute("aria-checked", String(!!p.enabled));
      sw.setAttribute("aria-label", "Toggle " + p.name);
      sw.addEventListener("click", () => updateProvider(p.id, { enabled: !p.enabled, sync: !p.enabled }));
      head.append(left, sw);

      const status = el("div", undefined, "prov-status-row");
      if (p.enabled && p.authorized && p.verified_free > 0) status.append(badge(p.verified_free + " models", "accent"));
      else if (p.enabled && p.authorized && p.error && p.error !== "disabled") status.append(badge("Error", "red"));
      else if (p.enabled && p.authorized) status.append(badge("Ready", "blue"));
      else if (p.enabled && !p.authorized) status.append(badge("Key required", "amber"));
      else status.append(badge("Off"));

      if (p.keyless) status.append(badge("No key"));
      else if (p.key_source === "env") status.append(badge("ENV", "blue"));
      else if (p.key_source === "ui") status.append(badge("Saved", "accent"));

      card.append(head, status);
      if (p.error && p.error !== "disabled" && p.enabled) {
        const hint = p.error.includes("401") ? " Verify or regenerate your API key." : "";
        card.append(el("div", p.error + hint, "prov-err"));
      }

      if (p.requires_base_url) {
        const row = el("div", undefined, "prov-form-row");
        const urlIn = el("input");
        urlIn.type = "url";
        urlIn.placeholder = "https://api.cloudflare.com/.../ai/v1";
        urlIn.value = p.base_url || "";
        const saveBtn = el("button", "Save URL", "btn btn-secondary btn-sm");
        saveBtn.type = "button";
        saveBtn.addEventListener("click", () => updateProvider(p.id, { base_url: urlIn.value.trim(), sync: false }));
        row.append(urlIn, saveBtn);
        card.append(row);
      }

      if (!p.keyless) {
        const row = el("div", undefined, "prov-form-row");
        const keyIn = el("input");
        keyIn.type = "password";
        keyIn.placeholder = p.has_key ? "Update API key…" : "Paste API key…";
        keyIn.autocomplete = "off";
        const saveBtn = el("button", "Save", "btn btn-primary btn-sm");
        saveBtn.type = "button";
        saveBtn.addEventListener("click", async () => {
          const val = keyIn.value.trim();
          if (!val) { tell("Paste an API key first.", true); return; }
          saveBtn.disabled = true;
          saveBtn.textContent = "Syncing…";
          keyIn.value = "";
          try { await updateProvider(p.id, { api_key: val, enabled: true, sync: true }); }
          finally { saveBtn.disabled = false; saveBtn.textContent = "Save"; }
        });
        row.append(keyIn, saveBtn);
        if (p.key_source === "ui") {
          const clr = el("button", "Clear", "btn btn-ghost btn-sm");
          clr.type = "button";
          clr.addEventListener("click", () => updateProvider(p.id, { clear_key: true }));
          row.append(clr);
        }
        card.append(row);
      } else if (p.enabled) {
        const row = el("div", undefined, "prov-form-row");
        const syncBtn = el("button", "Refresh models", "btn btn-secondary btn-sm");
        syncBtn.type = "button";
        syncBtn.addEventListener("click", () => updateProvider(p.id, { enabled: true, sync: true }));
        row.append(syncBtn);
        card.append(row);
      }
      frag.append(card);
    }
    grid.replaceChildren(frag);
  }

  async function updateProvider(id, payload) {
    try {
      const res = await api("/admin/providers", { method: "POST", body: JSON.stringify({ id, ...payload }) });
      await refreshAll(true);
      if (res.sync_error) tell(id + ": " + res.sync_error, true);
      else tell("Updated " + id + ".");
    } catch (err) {
      tell("Failed to update " + id + ": " + err.message, true);
    }
  }

  // ── Connect & Test ────────────────────────────────────────────────────────
  function renderConnect() {
    const modeIDs = autoModesList.map((m) => m.model_id);
    const gmIDs = groupedModels().map((m) => m.canonical_id);
    $("catalog-badge").textContent = gmIDs.length + " models · " + modeIDs.length + " modes";

    const fillSelect = (sel) => {
      const prev = sel.value || "auto";
      sel.replaceChildren();
      const gAuto = el("optgroup");
      gAuto.label = "Auto Modes";
      for (const m of autoModesList) {
        const opt = el("option", m.model_id + " — " + m.name);
        opt.value = m.model_id;
        gAuto.append(opt);
      }
      sel.append(gAuto);
      if (gmIDs.length) {
        const gMod = el("optgroup");
        gMod.label = "Models";
        for (const id of gmIDs) {
          const opt = el("option", id);
          opt.value = id;
          gMod.append(opt);
        }
        sel.append(gMod);
      }
      sel.value = [...modeIDs, ...gmIDs].includes(prev) ? prev : "auto";
    };
    fillSelect($("client-model"));
    fillSelect($("play-model"));
    updateSnippet();
  }

  function updateSnippet() {
    const model = $("client-model").value || "auto";
    const base = window.location.origin + "/v1";
    const pre = $("snippet-output");
    const hint = $("snippet-hint");
    $("download-codex").hidden = activeClient !== "codex";

    if (activeClient === "codex") {
      pre.textContent = [
        `# Isolated Codex Desktop (leaves ~/.codex untouched):  olr codex -desktop`,
        `# Isolated Codex CLI (leaves ~/.codex untouched):      olr codex`,
        `# Permanent ~/.codex setup:                            olr codex -setup`,
        ``,
        `model = ${JSON.stringify(model)}`,
        `model_provider = "olr"`,
        `model_catalog_json = "~/.codex-olr/olr-models.json"`,
        `web_search = "disabled"`,
        ``,
        `[model_providers.olr]`,
        `name = "Open LLM Router"`,
        `base_url = ${JSON.stringify(base)}`,
        `wire_api = "responses"`,
        `experimental_bearer_token = "<your-OLR_TOKEN>"`,
        `requires_openai_auth = false`,
      ].join("\n");
      hint.textContent = "Run `olr codex -desktop` or `olr codex` to launch in an isolated ~/.codex-olr profile so your default ~/.codex stays untouched.";
    } else if (activeClient === "opencode") {
      const openCodeModels = {};
      for (const m of autoModesList) openCodeModels[m.model_id] = { name: m.name };
      for (const gm of groupedModels()) openCodeModels[gm.canonical_id] = { name: gm.canonical_id };
      pre.textContent = JSON.stringify({
        $schema: "https://opencode.ai/config.json",
        model: "olr/" + model,
        provider: {
          olr: {
            npm: "@ai-sdk/openai-compatible",
            name: "Open LLM Router",
            options: { baseURL: base, apiKey: "{env:OLR_TOKEN}" },
            models: openCodeModels,
          },
        },
      }, null, 2);
      hint.textContent = "Run `olr opencode` to launch in an isolated ~/.opencode-olr profile, or `olr opencode -setup` to write ./opencode.json.";
    } else if (activeClient === "aider") {
      pre.textContent = [
        `# One-command launch (does not modify ~/.aider.conf.yml):`,
        `olr aider -model ${model}`,
        ``,
        `# Or run Aider directly:`,
        `aider --openai-api-base ${base} --openai-api-key "$OLR_TOKEN" --model openai/${model}`,
      ].join("\n");
      hint.textContent = "Aider connects directly through Open LLM Router with zero config files modified.";
    } else if (activeClient === "ide") {
      pre.textContent = [
        `# Cursor, Cline, Roo Code, Continue, LibreChat, Open WebUI, etc.`,
        `Base URL: ${base}`,
        `API Key:  <your-OLR_TOKEN>`,
        `Model:    ${model}`,
        ``,
        `# Available endpoints:`,
        `GET  ${base}/models`,
        `POST ${base}/chat/completions`,
        `POST ${base}/responses`,
        `GET  ${base}/codex/models`,
      ].join("\n");
      hint.textContent = "Works with any OpenAI-compatible IDE extension, chat UI, or SDK.";
    } else {
      pre.textContent = `curl -sS ${base}/chat/completions \\\n  -H "Authorization: Bearer $OLR_TOKEN" \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify({ model, messages: [{ role: "user", content: "Hello!" }] })}'`;
      hint.textContent = "Set OLR_TOKEN in your environment and run from any terminal.";
    }
  }

  // ── Activity ──────────────────────────────────────────────────────────────
  function renderActivity() {
    const active = providersList.filter((p) => p.enabled);
    const gm = groupedModels();
    const offersCount = gm.reduce((acc, m) => acc + arr(m.offerings).length, 0);
    const hist = arr(state?.history);
    const eligible = hist.filter((h) => h.success || (h.failure !== "request" && h.failure !== "canceled"));
    const succRate = eligible.length ? eligible.filter((h) => h.success).length / eligible.length : NaN;

    $("metric-providers").textContent = fmtCount(active.length);
    $("metric-providers-sub").textContent = active.filter((p) => p.authorized).length + " authorized";
    $("metric-offers").textContent = fmtCount(offersCount);
    $("metric-models").textContent = fmtCount(gm.length);
    $("metric-success").textContent = fmtPct(succRate);

    const pBody = $("active-providers-body");
    if (!active.length) {
      const tr = el("tr"), td = el("td", "No active providers yet.", "empty-cell");
      td.colSpan = 5; tr.append(td); pBody.replaceChildren(tr);
    } else {
      const frag = document.createDocumentFragment();
      for (const p of active) {
        const tr = el("tr");
        tr.append(el("td", p.name));
        const stTd = el("td");
        stTd.append(badge(p.verified_free > 0 ? "Healthy" : p.authorized ? "Empty" : "Key required", p.verified_free > 0 ? "accent" : "amber"));
        tr.append(stTd);
        tr.append(el("td", fmtCount(p.verified_free), "num"));
        tr.append(el("td", fmtTime(p.last_success), "num"));
        tr.append(el("td", p.error || "—", "muted"));
        frag.append(tr);
      }
      pBody.replaceChildren(frag);
    }

    const hBody = $("history-body");
    if (!hist.length) {
      const tr = el("tr"), td = el("td", "No requests routed yet.", "empty-cell");
      td.colSpan = 6; tr.append(td); hBody.replaceChildren(tr);
    } else {
      const frag = document.createDocumentFragment();
      for (const h of hist.slice(0, 60)) {
        const tr = el("tr");
        tr.append(el("td", fmtTime(h.at), "num"));
        tr.append(el("td", (h.offering?.provider_id || "—") + " / " + (h.offering?.model_id || "—"), "drawer-id"));
        const outTd = el("td");
        outTd.append(badge(h.success ? "OK " + (h.status || 200) : (h.failure || "error") + (h.status ? " " + h.status : ""), h.success ? "accent" : "red"));
        tr.append(outTd);
        tr.append(el("td", fmtNano(h.duration_ns), "num"));
        tr.append(el("td", fmtNano(h.ttfb_ns), "num"));
        tr.append(el("td", h.selection_reason || "—", "muted"));
        frag.append(tr);
      }
      hBody.replaceChildren(frag);
    }

    const qBody = $("quotas-body");
    const quotas = arr(state?.stats?.quotas);
    if (!quotas.length) {
      const tr = el("tr"), td = el("td", "No quota observations yet.", "empty-cell");
      td.colSpan = 4; tr.append(td); qBody.replaceChildren(tr);
    } else {
      const frag = document.createDocumentFragment();
      for (const q of quotas) {
        const tr = el("tr");
        tr.append(el("td", q.group));
        tr.append(el("td", q.minute_used + (q.requests_per_minute ? " / " + q.requests_per_minute : ""), "num"));
        tr.append(el("td", q.daily_used + (q.requests_per_day ? " / " + q.requests_per_day : ""), "num"));
        tr.append(el("td", q.cooldown_until ? fmtTime(q.cooldown_until) : "—", "num"));
        frag.append(tr);
      }
      qBody.replaceChildren(frag);
    }
    $("stats-json").textContent = JSON.stringify(state?.stats || {}, null, 2);
  }

  function lock(message = "") {
    generation++;
    token = "";
    state = null;
    providersList = [];
    autoModesList = [];
    try { window.sessionStorage.removeItem("olr_token"); } catch (_) {}
    clearInterval(refreshTimer);
    for (const c of requests) c.abort();
    requests.clear();
    $("token").value = "";
    $("auth-error").textContent = message;
    tell("");
    setConnected(false);
  }

  async function tryConnect(val, persist) {
    $("connect").disabled = true;
    $("auth-error").textContent = "";
    token = val;
    try {
      await api("/admin/state");
      if (persist) { try { window.sessionStorage.setItem("olr_token", val); } catch (_) {} }
      setConnected(true);
      $("token").value = "";
      await refreshAll(false);
      clearInterval(refreshTimer);
      refreshTimer = setInterval(() => refreshAll(true), 20000);
    } catch (err) {
      token = "";
      try { window.sessionStorage.removeItem("olr_token"); } catch (_) {}
      $("auth-error").textContent = err.status === 401 ? "Invalid access token." : err.message;
    } finally {
      $("connect").disabled = false;
    }
  }

  // Events
  $("toast").addEventListener("click", () => tell(""));
  $("auth-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const val = $("token").value.trim();
    if (val) await tryConnect(val, $("remember-tab").checked);
  });
  try {
    const stored = window.sessionStorage.getItem("olr_token");
    if (stored) tryConnect(stored, true);
  } catch (_) {}

  $("disconnect").addEventListener("click", () => lock());
  $("refresh").addEventListener("click", () => refreshAll(false));
  $("sync").addEventListener("click", async () => {
    $("sync").disabled = true;
    tell("Syncing active providers…");
    try {
      await api("/admin/sync", { method: "POST" });
      await refreshAll(true);
      tell("Catalog sync complete.");
    } catch (err) {
      tell("Sync finished with warnings: " + err.message, true);
      await refreshAll(true);
    } finally {
      $("sync").disabled = false;
    }
  });

  for (const id of ["model-search", "model-tier", "model-tag", "model-provider", "page-size", "multi-only", "show-excluded"]) {
    $(id).addEventListener(id === "model-search" ? "input" : "change", () => { modelPage = 0; renderModels(); });
  }
  $("prev").addEventListener("click", () => { modelPage--; renderModels(); });
  $("next").addEventListener("click", () => { modelPage++; renderModels(); });

  $("new-mode-btn").addEventListener("click", () => openModeEditor(null, false));
  $("mode-cancel-btn").addEventListener("click", () => { $("mode-editor").hidden = true; });
  $("me-model-add").addEventListener("click", () => {
    const val = $("me-model-pick").value;
    if (val && !editorModels.includes(val)) { editorModels.push(val); renderEditorPickers(); }
  });
  $("mode-editor").addEventListener("submit", async (e) => {
    e.preventDefault();
    const parseCSV = (s) => s.split(",").map((x) => x.trim()).filter(Boolean);
    const payload = {
      id: $("me-id").value.trim().toLowerCase(),
      name: $("me-name").value.trim(),
      description: $("me-desc").value.trim(),
      strategy: $("me-strategy").value,
      min_context: Number($("me-minctx").value) || 0,
      include_terms: parseCSV($("me-include").value),
      exclude_terms: parseCSV($("me-exclude").value),
      require_tools: $("me-tools").checked,
      require_vision: $("me-vision").checked,
      require_reasoning: $("me-reason").checked,
      providers: [...editorProviders],
      models: [...editorModels],
    };
    try {
      const res = await api("/admin/auto-modes", { method: "POST", body: JSON.stringify(payload) });
      $("mode-editor").hidden = true;
      await refreshAll(true);
      tell("Saved " + (res.model_id || payload.id));
    } catch (err) {
      tell("Save failed: " + err.message, true);
    }
  });

  $("prov-search").addEventListener("input", renderProviders);
  $("prov-chips").addEventListener("click", (e) => {
    const btn = e.target.closest(".seg-tab");
    if (!btn) return;
    activeCategory = btn.dataset.cat || "all";
    for (const c of $("prov-chips").querySelectorAll(".seg-tab")) c.classList.toggle("active", c === btn);
    renderProviders();
  });

  $("client-tabs").addEventListener("click", (e) => {
    const btn = e.target.closest(".seg-tab");
    if (!btn) return;
    activeClient = btn.dataset.client || "codex";
    for (const c of $("client-tabs").querySelectorAll(".seg-tab")) c.classList.toggle("active", c === btn);
    updateSnippet();
  });
  $("client-model").addEventListener("change", updateSnippet);
  $("copy-snippet").addEventListener("click", async () => {
    const btn = $("copy-snippet");
    try {
      await navigator.clipboard.writeText($("snippet-output").textContent);
      tell("Copied configuration.");
      btn.textContent = "Copied";
      setTimeout(() => { btn.textContent = "Copy"; }, 1500);
    } catch (_) {
      tell("Clipboard unavailable — copy manually.", true);
    }
  });
  $("download-codex").addEventListener("click", async () => {
    try {
      const data = await api("/admin/codex-catalog?download=1");
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = el("a"); a.href = url; a.download = "olr-models.json"; a.click(); URL.revokeObjectURL(url);
      tell("Downloaded olr-models.json (" + arr(data?.models).length + " entries).");
    } catch (err) {
      tell("Download failed: " + err.message, true);
    }
  });

  $("play-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (playController) playController.abort();
    playController = new AbortController();
    $("send").disabled = true;
    $("abort").hidden = false;
    $("play-meta").textContent = "Routing…";
    $("play-output").textContent = "Waiting for response…";
    const t0 = performance.now();
    try {
      const model = $("play-model").value || "auto";
      const data = await api("/v1/chat/completions", {
        method: "POST",
        body: JSON.stringify({ model, messages: [{ role: "user", content: $("play-prompt").value }], max_tokens: Number($("play-limit").value) || 128 }),
      }, playController);
      const dt = Math.round(performance.now() - t0);
      $("play-meta").textContent = (data?.model || model) + " · " + dt + " ms";
      $("play-output").textContent = data?.choices?.[0]?.message?.content ?? JSON.stringify(data, null, 2);
      refreshAll(true);
    } catch (err) {
      $("play-meta").textContent = "Error";
      $("play-output").textContent = err.name === "AbortError" ? "Canceled." : err.message;
    } finally {
      $("send").disabled = false;
      $("abort").hidden = true;
      playController = null;
    }
  });
  $("abort").addEventListener("click", () => { if (playController) playController.abort(); });

  $("export").addEventListener("click", async () => {
    try {
      const data = await api("/admin/export");
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = el("a"); a.href = url; a.download = "olr-stats.json"; a.click(); URL.revokeObjectURL(url);
    } catch (err) {
      tell("Export failed: " + err.message, true);
    }
  });
})();
