"use strict";

// Strict CSP, zero inline handlers, bearer token stays in closure memory only.
(() => {
  const $ = (id) => document.getElementById(id);
  const el = (tag, text, className) => {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = String(text);
    if (className) node.className = className;
    return node;
  };
  const badge = (text, kind = "") => el("span", text, "tag " + kind);
  const arr = (v) => (Array.isArray(v) ? v : []);
  const fmtCount = (v) => (Number.isFinite(v) ? v.toLocaleString("en-US") : "—");
  const fmtTime = (v) => {
    if (!v || typeof v !== "string" || v.startsWith("0001-")) return "—";
    const d = new Date(v);
    return Number.isNaN(d.getTime()) ? "—" : d.toLocaleTimeString([], { hour: "2-digit", minute: "2-digit", second: "2-digit" });
  };
  const fmtMs = (v) => (Number.isFinite(v) && v > 0 ? (v < 1000 ? Math.round(v) + " ms" : (v / 1000).toFixed(2) + " s") : "—");
  const fmtNano = (v) => fmtMs(v / 1e6);
  const fmtPct = (v) => (Number.isFinite(v) && v >= 0 && v <= 1 ? (100 * v).toFixed(1) + "%" : "—");

  const navState = () => ({
    page: "providers",
    get providers() { return this.page === "providers"; },
    get models() { return this.page === "models"; },
    get connect() { return this.page === "connect"; },
    get activity() { return this.page === "activity"; },
    get providersClass() { return this.providers ? "active" : ""; },
    get modelsClass() { return this.models ? "active" : ""; },
    get connectClass() { return this.connect ? "active" : ""; },
    get activityClass() { return this.activity ? "active" : ""; },
    get providersCurrent() { return this.providers ? "page" : "false"; },
    get modelsCurrent() { return this.models ? "page" : "false"; },
    get connectCurrent() { return this.connect ? "page" : "false"; },
    get activityCurrent() { return this.activity ? "page" : "false"; },
    goProviders() { this.page = "providers"; },
    goModels() { this.page = "models"; },
    goConnect() { this.page = "connect"; },
    goActivity() { this.page = "activity"; },
  });
  document.addEventListener("alpine:init", () => window.Alpine.data("navigation", navState));

  let token = "";
  let generation = 0;
  let state = null;
  let providersList = [];
  let activeCategory = "all";
  let modelPage = 0;
  let playController = null;
  let refreshTimer;
  const PAGE_SIZE = 40;
  const requests = new Set();

  function tell(msg, bad = false) {
    const node = $("notice");
    node.textContent = msg || "";
    node.classList.toggle("bad", bad);
    node.hidden = !msg;
  }

  function setConnected(on) {
    $("auth").hidden = on;
    $("workspace").hidden = !on;
    $("disconnect").hidden = !on;
    const chip = $("connection");
    chip.replaceChildren(el("i"), document.createTextNode(on ? "Connected" : "Locked"));
    chip.firstChild.setAttribute("aria-hidden", "true");
    chip.classList.toggle("connected", on);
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
        try { const errJson = await res.json(); detail = errJson?.error?.message || ""; } catch (_) {}
        const err = new Error(detail || "HTTP " + res.status);
        err.status = res.status;
        throw err;
      }
      return res.status === 204 ? {} : await res.json();
    } finally {
      requests.delete(controller);
    }
  }

  const routingPolicy = () => {
    const p = state?.routing_policy || {};
    return {
      mode: p.mode || "best",
      disabled: new Set(arr(p.disabled_models)),
      pinned: arr(p.pinned_models),
    };
  };

  function qualityOf(offering) {
    const r = state?.quality_ranks?.[offering.canonical_id];
    if (r && r.tier) return r;
    return { tier: "fast", score: 50 };
  }

  function availableModelIDs() {
    const list = arr(state?.available_models).map((m) => (typeof m === "string" ? m : m?.id)).filter(Boolean);
    return [...new Set(list)];
  }

  async function refreshAll(silent = false) {
    const myGen = generation;
    try {
      const [st, prov] = await Promise.all([api("/admin/state"), api("/admin/providers")]);
      if (myGen !== generation) return;
      state = st;
      providersList = arr(prov?.providers);
      renderSummary();
      renderProviders();
      renderRoutingModes();
      renderModels();
      renderConnect();
      renderActivity();
      const pe = st?.stats?.persist_error;
      const pw = $("persistence-warning");
      pw.hidden = !pe;
      pw.textContent = pe ? "Persistence warning: " + pe : "";
    } catch (err) {
      if (myGen !== generation || err.name === "AbortError") return;
      if (err.status === 401) {
        lock("Session expired or invalid token.");
        return;
      }
      if (!silent) tell("Refresh failed: " + err.message, true);
    }
  }

  function renderSummary() {
    const activeProvs = providersList.filter((p) => p.enabled && p.authorized).length;
    const freeOffers = arr(state?.snapshot?.offerings).filter((o) => o.tier === "verified_free").length;
    $("summary-pill").textContent = activeProvs + " active · " + freeOffers + " free models";
  }

  function renderProviders() {
    const grid = $("provider-grid");
    const q = ($("prov-search").value || "").trim().toLowerCase();
    const filtered = providersList.filter((p) => {
      if (activeCategory === "active" && !p.enabled) return false;
      if (activeCategory !== "all" && activeCategory !== "active" && p.category !== activeCategory) return false;
      if (q && !(p.name.toLowerCase().includes(q) || p.id.toLowerCase().includes(q) || (p.free_note || "").toLowerCase().includes(q))) return false;
      return true;
    });

    // Sort active providers first, then major -> aggregator -> keyless -> community
    const catRank = { major: 0, aggregator: 1, keyless: 2, community: 3 };
    filtered.sort((a, b) => {
      if (a.enabled !== b.enabled) return a.enabled ? -1 : 1;
      if ((a.verified_free > 0) !== (b.verified_free > 0)) return a.verified_free > 0 ? -1 : 1;
      const ra = catRank[a.category] ?? 9;
      const rb = catRank[b.category] ?? 9;
      if (ra !== rb) return ra - rb;
      return a.name.localeCompare(b.name);
    });

    if (!filtered.length) {
      grid.replaceChildren(el("div", "No providers match this filter.", "panel empty"));
      return;
    }

    const frag = document.createDocumentFragment();
    for (const p of filtered) {
      const card = el("article", undefined, "prov-card" + (p.enabled && p.authorized ? " is-on" : ""));

      const head = el("div", undefined, "prov-head");
      const titleBox = el("div", undefined, "prov-title");
      const nameRow = el("div", undefined, "prov-name");
      nameRow.append(el("span", p.name));
      if (p.key_url) {
        const link = el("a", "Get free key ↗", "prov-link");
        link.href = p.key_url;
        link.target = "_blank";
        link.rel = "noopener noreferrer";
        nameRow.append(link);
      }
      titleBox.append(nameRow, el("div", p.free_note || p.discovery, "prov-note"));

      const toggle = el("button", p.enabled ? "ON" : "OFF", "toggle-btn" + (p.enabled ? " on" : ""));
      toggle.type = "button";
      toggle.addEventListener("click", () => updateProvider(p.id, { enabled: !p.enabled, sync: !p.enabled }));
      head.append(titleBox, toggle);

      const badges = el("div", undefined, "prov-badges");
      if (p.enabled && p.authorized && p.verified_free > 0) {
        badges.append(badge(p.verified_free + " free models", "good"));
      } else if (p.enabled && p.authorized) {
        badges.append(badge(p.error && p.error !== "disabled" ? "Sync issue" : "Ready · syncing", p.error && p.error !== "disabled" ? "warn" : "strong"));
      } else if (p.enabled && !p.authorized) {
        badges.append(badge("Key needed", "warn"));
      } else {
        badges.append(badge("Disabled"));
      }
      if (p.keyless) badges.append(badge("No key"));
      else if (p.key_source === "env") badges.append(badge("Key: ENV", "strong"));
      else if (p.key_source === "ui") badges.append(badge("Key: Saved", "good"));

      card.append(head, badges);

      if (p.error && p.error !== "disabled" && p.enabled) {
        card.append(el("div", p.error, "prov-err"));
      }

      if (p.requires_base_url) {
        const row = el("div", undefined, "prov-actions");
        const urlIn = el("input");
        urlIn.type = "url";
        urlIn.placeholder = "https://api.cloudflare.com/.../ai/v1";
        urlIn.value = p.base_url || "";
        const saveBtn = el("button", "Save URL", "button subtle small-btn");
        saveBtn.type = "button";
        saveBtn.addEventListener("click", () => updateProvider(p.id, { base_url: urlIn.value.trim(), sync: false }));
        row.append(urlIn, saveBtn);
        card.append(row);
      }

      if (!p.keyless) {
        const row = el("div", undefined, "prov-actions");
        const keyIn = el("input");
        keyIn.type = "password";
        keyIn.placeholder = p.has_key ? "Replace API key…" : "Paste free API key…";
        keyIn.autocomplete = "off";
        const saveBtn = el("button", "Save & Sync", "button primary small-btn");
        saveBtn.type = "button";
        saveBtn.addEventListener("click", async () => {
          const val = keyIn.value.trim();
          if (!val) {
            tell("Paste an API key first.", true);
            return;
          }
          keyIn.value = "";
          await updateProvider(p.id, { api_key: val, enabled: true, sync: true });
        });
        row.append(keyIn, saveBtn);
        if (p.key_source === "ui") {
          const clr = el("button", "Clear", "button danger small-btn");
          clr.type = "button";
          clr.addEventListener("click", () => updateProvider(p.id, { clear_key: true }));
          row.append(clr);
        }
        card.append(row);
      } else if (p.enabled) {
        const row = el("div", undefined, "prov-actions");
        const syncBtn = el("button", "Refresh models", "button subtle small-btn");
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
    tell("Updating " + id + "…");
    try {
      const res = await api("/admin/providers", {
        method: "POST",
        body: JSON.stringify({ id, ...payload }),
      });
      await refreshAll(true);
      if (res.sync_error) tell(id + " saved, but sync returned: " + res.sync_error, true);
      else tell(id + " updated successfully.");
    } catch (err) {
      tell("Failed to update " + id + ": " + err.message, true);
    }
  }

  function renderRoutingModes() {
    const pol = routingPolicy();
    for (const btn of $("routing-modes").querySelectorAll(".mode-btn")) {
      btn.classList.toggle("active", btn.dataset.mode === pol.mode);
    }
  }

  async function saveRouting(next) {
    try {
      await api("/admin/routing", { method: "POST", body: JSON.stringify(next) });
      await refreshAll(true);
      tell("Routing policy saved.");
    } catch (err) {
      tell("Failed to save routing: " + err.message, true);
    }
  }

  function renderModels() {
    const offers = arr(state?.snapshot?.offerings);
    const pol = routingPolicy();
    const provFilter = $("model-provider");
    const provIDs = [...new Set(offers.map((o) => o.provider_id))].sort();
    const prevProv = provFilter.value;
    provFilter.replaceChildren(el("option", "All providers"));
    provFilter.options[0].value = "";
    for (const id of provIDs) {
      const opt = el("option", id);
      opt.value = id;
      provFilter.append(opt);
    }
    if (provIDs.includes(prevProv)) provFilter.value = prevProv;

    const q = ($("model-search").value || "").trim().toLowerCase();
    const tierF = $("model-tier").value;
    const provF = provFilter.value;
    const showExcluded = $("show-excluded").checked;

    const rows = offers.filter((o) => {
      if (!showExcluded && o.tier !== "verified_free") return false;
      if (provF && o.provider_id !== provF) return false;
      const qr = qualityOf(o);
      if (tierF && qr.tier !== tierF) return false;
      if (q && !(o.canonical_id.toLowerCase().includes(q) || o.model_id.toLowerCase().includes(q) || o.provider_id.toLowerCase().includes(q))) return false;
      return true;
    });

    rows.sort((a, b) => {
      const ap = pol.pinned.indexOf(a.canonical_id);
      const bp = pol.pinned.indexOf(b.canonical_id);
      if ((ap >= 0) !== (bp >= 0)) return ap >= 0 ? -1 : 1;
      if (ap >= 0 && bp >= 0) return ap - bp;
      const qa = qualityOf(a).score;
      const qb = qualityOf(b).score;
      if (qa !== qb) return qb - qa;
      return a.model_id.localeCompare(b.model_id);
    });

    const pages = Math.max(1, Math.ceil(rows.length / PAGE_SIZE));
    modelPage = Math.max(0, Math.min(modelPage, pages - 1));
    const slice = rows.slice(modelPage * PAGE_SIZE, (modelPage + 1) * PAGE_SIZE);

    $("model-count").textContent = rows.length + " model" + (rows.length === 1 ? "" : "s") + (pol.pinned.length ? " · " + pol.pinned.length + " pinned" : "");
    $("page-label").textContent = "Page " + (modelPage + 1) + " / " + pages;
    $("prev").disabled = modelPage === 0;
    $("next").disabled = modelPage >= pages - 1;

    const tbody = $("models-body");
    if (!slice.length) {
      const tr = el("tr");
      const td = el("td", "No free models yet. Enable a provider and add a free API key in the Providers tab.", "empty");
      td.colSpan = 5;
      tr.append(td);
      tbody.replaceChildren(tr);
      return;
    }

    const frag = document.createDocumentFragment();
    for (const o of slice) {
      const tr = el("tr");
      const tdModel = el("td");
      tdModel.append(el("span", o.model_id, "model-id"));
      if (o.canonical_id !== o.provider_id + ":" + o.model_id) {
        tdModel.append(el("span", o.canonical_id, "model-sub"));
      }
      tr.append(tdModel);

      const tdProv = el("td");
      tdProv.append(badge(o.provider_id, o.tier === "verified_free" ? "good" : "warn"));
      tr.append(tdProv);

      const qr = qualityOf(o);
      const tdTier = el("td");
      if (o.tier === "verified_free") {
        tdTier.append(badge(qr.tier, qr.tier === "flagship" ? "flagship" : qr.tier === "strong" ? "strong" : ""));
      } else {
        tdTier.append(badge(o.tier || "excluded", "bad"));
      }
      tr.append(tdTier);

      const tdCaps = el("td");
      const c = o.capabilities || {};
      if (c.context > 0) tdCaps.append(badge(Math.round(c.context / 1024) + "K"));
      if (c.tools) tdCaps.append(badge("Tools", "strong"));
      if (c.vision) tdCaps.append(badge("Vision", "strong"));
      if (c.reasoning) tdCaps.append(badge("Reasoning", "flagship"));
      if (!tdCaps.childNodes.length) tdCaps.textContent = "—";
      tr.append(tdCaps);

      const tdAct = el("td");
      if (o.tier === "verified_free") {
        const wrap = el("div", undefined, "row-actions");
        const isPinned = pol.pinned.includes(o.canonical_id);
        const isDisabled = pol.disabled.has(o.canonical_id);

        const pinBtn = el("button", isPinned ? "Pinned ★" : "Pin", "button small-btn " + (isPinned ? "primary" : "subtle"));
        pinBtn.type = "button";
        pinBtn.addEventListener("click", () => {
          const nextPinned = isPinned ? pol.pinned.filter((x) => x !== o.canonical_id) : [o.canonical_id, ...pol.pinned];
          saveRouting({ mode: pol.mode, disabled_models: [...pol.disabled], pinned_models: nextPinned });
        });

        const enBtn = el("button", isDisabled ? "Excluded" : "In auto", "button small-btn " + (isDisabled ? "danger" : "subtle"));
        enBtn.type = "button";
        enBtn.addEventListener("click", () => {
          const nextDis = new Set(pol.disabled);
          if (isDisabled) nextDis.delete(o.canonical_id);
          else nextDis.add(o.canonical_id);
          saveRouting({ mode: pol.mode, disabled_models: [...nextDis], pinned_models: pol.pinned });
        });
        wrap.append(pinBtn, enBtn);
        tdAct.append(wrap);
      } else {
        tdAct.append(el("small", o.reason || "Not verified free"));
      }
      tr.append(tdAct);
      frag.append(tr);
    }
    tbody.replaceChildren(frag);
  }

  function renderConnect() {
    const ids = availableModelIDs();
    const fillSelect = (sel, fallbackVal) => {
      const prev = sel.value || fallbackVal;
      sel.replaceChildren();
      const base = ["auto", "auto:best", "auto:fast"];
      const all = [...new Set([...base, ...ids])];
      for (const id of all) {
        const opt = el("option", id === "auto" ? "auto (follows your strategy)" : id === "auto:best" ? "auto:best (strongest free model)" : id === "auto:fast" ? "auto:fast (fastest free model)" : id);
        opt.value = id;
        sel.append(opt);
      }
      sel.value = all.includes(prev) ? prev : "auto";
    };
    fillSelect($("client-model"), "auto");
    fillSelect($("play-model"), "auto");
    updateSnippets();
  }

  function updateSnippets() {
    const model = $("client-model").value || "auto";
    const base = window.location.origin + "/v1";
    $("codex-config").textContent = [
      `model = ${JSON.stringify(model)}`,
      `model_provider = "olr"`,
      ``,
      `[model_providers.olr]`,
      `name = "Open LLM Router"`,
      `base_url = ${JSON.stringify(base)}`,
      `env_key = "OLR_TOKEN"`,
      `wire_api = "responses"`,
    ].join("\n");

    $("opencode-config").textContent = JSON.stringify({
      $schema: "https://opencode.ai/config.json",
      model: "olr/" + model,
      provider: {
        olr: {
          npm: "@ai-sdk/openai-compatible",
          name: "Open LLM Router",
          options: { baseURL: base, apiKey: "{env:OLR_TOKEN}" },
          models: { [model]: { name: model } },
        },
      },
    }, null, 2);

    $("curl-config").textContent = `curl -sS ${base}/chat/completions \\\n  -H "Authorization: Bearer $OLR_TOKEN" \\\n  -H "Content-Type: application/json" \\\n  -d '${JSON.stringify({ model, messages: [{ role: "user", content: "Hello!" }] })}'`;
  }

  function renderActivity() {
    const active = providersList.filter((p) => p.enabled);
    const freeOffers = arr(state?.snapshot?.offerings).filter((o) => o.tier === "verified_free");
    const uniqueIDs = new Set(freeOffers.map((o) => o.canonical_id));
    const hist = arr(state?.history);
    const eligibleHist = hist.filter((h) => h.success || (h.failure !== "request" && h.failure !== "canceled"));
    const succRate = eligibleHist.length ? eligibleHist.filter((h) => h.success).length / eligibleHist.length : NaN;

    $("metric-providers").textContent = fmtCount(active.length);
    $("metric-providers-sub").textContent = active.filter((p) => p.authorized).length + " authorized";
    $("metric-offers").textContent = fmtCount(freeOffers.length);
    $("metric-models").textContent = fmtCount(uniqueIDs.size);
    $("metric-success").textContent = fmtPct(succRate);

    const pBody = $("active-providers-body");
    if (!active.length) {
      const tr = el("tr"), td = el("td", "No active providers yet.", "empty");
      td.colSpan = 5;
      tr.append(td);
      pBody.replaceChildren(tr);
    } else {
      const frag = document.createDocumentFragment();
      for (const p of active) {
        const tr = el("tr");
        tr.append(el("td", p.name));
        const stTd = el("td");
        stTd.append(badge(p.verified_free > 0 ? "Healthy" : p.authorized ? "No free models" : "Key needed", p.verified_free > 0 ? "good" : "warn"));
        tr.append(stTd);
        tr.append(el("td", fmtCount(p.verified_free), "num"));
        tr.append(el("td", fmtTime(p.last_success), "num"));
        tr.append(el("td", p.error || "—"));
        frag.append(tr);
      }
      pBody.replaceChildren(frag);
    }

    const hBody = $("history-body");
    if (!hist.length) {
      const tr = el("tr"), td = el("td", "No requests routed yet.", "empty");
      td.colSpan = 6;
      tr.append(td);
      hBody.replaceChildren(tr);
    } else {
      const frag = document.createDocumentFragment();
      for (const h of hist.slice(0, 60)) {
        const tr = el("tr");
        tr.append(el("td", fmtTime(h.at), "num"));
        tr.append(el("td", (h.offering?.provider_id || "—") + " / " + (h.offering?.model_id || "—")));
        const outTd = el("td");
        outTd.append(badge(h.success ? "OK " + (h.status || 200) : (h.failure || "error") + (h.status ? " " + h.status : ""), h.success ? "good" : "bad"));
        tr.append(outTd);
        tr.append(el("td", fmtNano(h.duration_ns), "num"));
        tr.append(el("td", fmtNano(h.ttfb_ns), "num"));
        tr.append(el("td", h.selection_reason || "—"));
        frag.append(tr);
      }
      hBody.replaceChildren(frag);
    }

    const qBody = $("quotas-body");
    const quotas = arr(state?.stats?.quotas);
    if (!quotas.length) {
      const tr = el("tr"), td = el("td", "No local quota observations yet.", "empty");
      td.colSpan = 4;
      tr.append(td);
      qBody.replaceChildren(tr);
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
    clearInterval(refreshTimer);
    for (const c of requests) c.abort();
    requests.clear();
    $("token").value = "";
    $("auth-error").textContent = message;
    tell("");
    setConnected(false);
  }

  // Event wiring
  $("auth-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    const val = $("token").value.trim();
    if (!val) return;
    $("connect").disabled = true;
    $("auth-error").textContent = "";
    token = val;
    try {
      await api("/admin/state");
      setConnected(true);
      $("token").value = "";
      await refreshAll(false);
      clearInterval(refreshTimer);
      refreshTimer = setInterval(() => refreshAll(true), 20000);
    } catch (err) {
      token = "";
      $("auth-error").textContent = err.status === 401 ? "Invalid access token." : err.message;
    } finally {
      $("connect").disabled = false;
    }
  });

  $("disconnect").addEventListener("click", () => lock());
  $("refresh").addEventListener("click", () => refreshAll(false));
  $("sync").addEventListener("click", async () => {
    $("sync").disabled = true;
    tell("Syncing active free providers…");
    try {
      await api("/admin/sync", { method: "POST" });
      await refreshAll(true);
      tell("Catalog sync completed.");
    } catch (err) {
      tell("Sync finished with notice: " + err.message, err.status !== 200);
      await refreshAll(true);
    } finally {
      $("sync").disabled = false;
    }
  });

  $("prov-search").addEventListener("input", renderProviders);
  $("prov-chips").addEventListener("click", (e) => {
    const btn = e.target.closest(".chip");
    if (!btn) return;
    activeCategory = btn.dataset.cat || "all";
    for (const c of $("prov-chips").querySelectorAll(".chip")) c.classList.toggle("active", c === btn);
    renderProviders();
  });

  $("routing-modes").addEventListener("click", (e) => {
    const btn = e.target.closest(".mode-btn");
    if (!btn) return;
    const pol = routingPolicy();
    saveRouting({ mode: btn.dataset.mode, disabled_models: [...pol.disabled], pinned_models: pol.pinned });
  });

  for (const id of ["model-search", "model-tier", "model-provider", "show-excluded"]) {
    $(id).addEventListener(id === "model-search" ? "input" : "change", () => {
      modelPage = 0;
      renderModels();
    });
  }
  $("prev").addEventListener("click", () => { modelPage--; renderModels(); });
  $("next").addEventListener("click", () => { modelPage++; renderModels(); });

  $("client-model").addEventListener("change", updateSnippets);
  for (const [btnId, preId] of [["copy-codex", "codex-config"], ["copy-opencode", "opencode-config"], ["copy-curl", "curl-config"]]) {
    $(btnId).addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText($(preId).textContent);
        tell("Copied snippet to clipboard.");
      } catch (_) {
        tell("Clipboard unavailable — select and copy manually.", true);
      }
    });
  }

  $("play-form").addEventListener("submit", async (e) => {
    e.preventDefault();
    if (playController) playController.abort();
    playController = new AbortController();
    $("send").disabled = true;
    $("abort").hidden = false;
    $("play-meta").textContent = "Running…";
    $("play-output").textContent = "Waiting for response…";
    const t0 = performance.now();
    try {
      const model = $("play-model").value || "auto";
      const data = await api("/v1/chat/completions", {
        method: "POST",
        body: JSON.stringify({
          model,
          messages: [{ role: "user", content: $("play-prompt").value }],
          max_tokens: Number($("play-limit").value) || 128,
        }),
      }, playController);
      const dt = Math.round(performance.now() - t0);
      const text = data?.choices?.[0]?.message?.content ?? JSON.stringify(data, null, 2);
      $("play-meta").textContent = (data?.model || model) + " · " + dt + " ms";
      $("play-output").textContent = text;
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
      const a = el("a");
      a.href = url;
      a.download = "olr-stats.json";
      a.click();
      URL.revokeObjectURL(url);
    } catch (err) {
      tell("Export failed: " + err.message, true);
    }
  });
})();
