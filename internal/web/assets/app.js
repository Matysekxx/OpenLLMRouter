"use strict";

// No client-side persistent storage. The bearer token is private to this
// closure and is supplied only to same-origin, authenticated API requests.
(() => {
  const $ = (id) => document.getElementById(id);
  const el = (tag, text, className) => {
    const node = document.createElement(tag);
    if (text !== undefined) node.textContent = String(text);
    if (className) node.className = className;
    return node;
  };
  const navState = () => ({
    page: "overview",
    get overview() { return this.page === "overview"; },
    get catalog() { return this.page === "catalog"; },
    get play() { return this.page === "play"; },
    get settings() { return this.page === "settings"; },
    get overviewClass() { return this.overview ? "active" : ""; },
    get catalogClass() { return this.catalog ? "active" : ""; },
    get playClass() { return this.play ? "active" : ""; },
    get settingsClass() { return this.settings ? "active" : ""; },
    get overviewCurrent() { return this.overview ? "page" : "false"; },
    get catalogCurrent() { return this.catalog ? "page" : "false"; },
    get playCurrent() { return this.play ? "page" : "false"; },
    get settingsCurrent() { return this.settings ? "page" : "false"; },
    goOverview() { this.page = "overview"; },
    goCatalog() { this.page = "catalog"; },
    goPlay() { this.page = "play"; },
    goSettings() { this.page = "settings"; },
  });
  document.addEventListener("alpine:init", () => window.Alpine.data("navigation", navState));

  let token = "";
  let generation = 0;
  let state = null;
  let refreshing = false;
  let playController = null;
  let page = 0;
  let refreshTimer;
  const requests = new Set();
  const PAGE_SIZE = 50;
  const array = (v) => Array.isArray(v) ? v : [];
  const s = (v, fallback = "—") => typeof v === "string" && v.length ? v : fallback;
  const count = (v) => Number.isFinite(v) ? v.toLocaleString("en-US") : "—";
  const time = (v) => {
    if (!v || typeof v !== "string" || v.startsWith("0001-")) return "—";
    const d = new Date(v);
    return Number.isNaN(d.getTime()) ? "—" : d.toLocaleString();
  };
  const milliseconds = (v) => Number.isFinite(v) && v > 0
    ? (v < 1000 ? Math.round(v) + " ms" : (v / 1000).toFixed(2) + " s") : "—";
  const nano = (v) => milliseconds(v / 1e6);
  const percentage = (v) => Number.isFinite(v) && v >= 0 && v <= 1 ? (100 * v).toFixed(1) + "%" : "—";
  const badge = (text, kind = "") => el("span", text, "tag " + kind);
  const models = () => [...new Set(array(state?.available_models).map(m => typeof m === "string" ? m : m?.id ?? m?.canonical_id).filter(m => typeof m === "string" && m.length))].sort();
  const snapshot = () => state?.snapshot || {};
  const stats = () => state?.stats || {};
  const history = () => array(state?.history);

  function tell(message, bad = false) {
    const node = $("notice");
    node.textContent = message;
    node.classList.toggle("bad", bad);
    node.hidden = !message;
  }
  function blankRow(body, columns, message) {
    const row = el("tr"), cell = el("td", message, "empty");
    cell.colSpan = columns;
    row.append(cell);
    body.replaceChildren(row);
  }
  function cell(row, value, className) {
    const node = el("td", undefined, className);
    if (value instanceof Node) node.append(value); else node.textContent = String(value ?? "—");
    row.append(node);
    return node;
  }
  function addDetail(node, value) {
    if (value && value !== "—") node.append(el("small", value));
  }
  function replaceOptions(select, values, placeholder) {
    const selected = select.value;
    select.replaceChildren(el("option", placeholder));
    select.options[0].value = "";
    for (const value of values) {
      const option = el("option", value);
      option.value = value;
      select.append(option);
    }
    if (values.includes(selected)) select.value = selected;
  }

  async function api(path, options = {}, controller = new AbortController()) {
    if (!token || !path.startsWith("/") || path.startsWith("//")) throw new Error("Not connected");
    requests.add(controller);
    try {
      const headers = { Authorization: "Bearer " + token, Accept: "application/json" };
      if (options.body) headers["Content-Type"] = "application/json";
      const r = await fetch(path, { ...options, headers, signal: controller.signal, credentials: "omit", redirect: "error", cache: "no-store" });
      if (!r.ok) {
        const error = new Error("Request rejected (HTTP " + r.status + ").");
        error.status = r.status;
        throw error;
      }
      if (r.status === 204) return {};
      return await r.json();
    } finally {
      requests.delete(controller);
    }
  }

  function setConnected(on) {
    $("auth").hidden = on;
    $("workspace").hidden = !on;
    $("disconnect").hidden = !on;
    const connection = $("connection");
    connection.replaceChildren(el("i"), document.createTextNode(on ? "Connected" : "Locked"));
    connection.firstChild.setAttribute("aria-hidden", "true");
    connection.classList.toggle("connected", on);
  }
  function lock(message = "") {
    generation++;
    clearInterval(refreshTimer);
    token = "";
    state = null;
    refreshing = false;
    for (const controller of requests) controller.abort();
    requests.clear();
    playController = null;
    // Remove potentially sensitive metadata, input, and outputs from the DOM.
    for (const id of ["providers-body", "catalog-body", "history-body", "stats-body", "quotas-body"]) $(id).replaceChildren();
    for (const id of ["catalog-count", "page-label", "codex-config", "opencode-config", "stats-json"]) $(id).textContent = "";
    for (const id of ["metric-models", "metric-offers", "metric-providers", "metric-success", "updated"]) $(id).textContent = "—";
    $("config-json").textContent = "Read-only; press Load configuration.";
    $("play-output").textContent = "No request sent.";
    $("play-prompt").value = "";
    $("search").value = "";
    $("tier").value = "";
    replaceOptions($("provider-filter"), [], "All providers");
    replaceOptions($("play-model"), [], "No model available");
    replaceOptions($("client-model"), [], "No model available");
    for (const id of ["connect", "refresh", "sync", "load-config", "export"]) $(id).disabled = false;
    $("abort").hidden = true; $("send").disabled = true;
    $("token").value = "";
    page = 0;
    tell("");
    $("persistence-warning").hidden = true; $("persistence-warning").textContent = "";
    setConnected(false);
    $("auth-error").textContent = message;
    $("token").focus();
  }
  function handleError(error, prefix, epoch = generation) {
    if (epoch !== generation || error.name === "AbortError") return;
    if (error.status === 401 || error.status === 403) lock("Access was denied. Connect again.");
    else tell(prefix + " " + error.message, true);
  }
  async function refresh(silent = false) {
    if (!token || refreshing) return;
    const epoch = generation;
    refreshing = true;
    $("refresh").disabled = true;
    try {
      const value = await api("/admin/state");
      if (epoch !== generation) return;
      state = value;
      render();
      if (!silent) tell("Dashboard refreshed.");
    } catch (error) {
      handleError(error, "Unable to refresh.", epoch);
    } finally {
      if (epoch === generation) {
        refreshing = false;
        $("refresh").disabled = false;
      }
    }
  }

  function render() {
    const offers = array(snapshot().offerings);
    const providers = array(snapshot().providers);
    const available = models();
    const attempts = history();
    $("metric-models").textContent = count(available.length);
    $("metric-offers").textContent = count(offers.filter(o => o.tier === "verified_free").length);
    $("metric-providers").textContent = count(providers.length);
    $("metric-providers-sub").textContent = providers.filter(p => p.last_success && !String(p.last_success).startsWith("0001-") && !p.error).length + " with successful latest sync";
    $("metric-success").textContent = attempts.length ? percentage(attempts.filter(a => a.success === true).length / attempts.length) : "—";
    $("updated").textContent = "Updated " + new Date().toLocaleTimeString();
    renderProviders(providers);
    renderHistory(attempts);
    renderStats();
    replaceOptions($("provider-filter"), [...new Set(offers.map(o => o.provider_id).filter(v => typeof v === "string"))].sort(), "All providers");
    replaceOptions($("play-model"), available, available.length ? "Select a model" : "No model available");
    replaceOptions($("client-model"), available, available.length ? "Select a model" : "No model available");
    $("play-model").disabled = available.length === 0;
    if (available.length && !$("play-model").value) $("play-model").selectedIndex = 1;
    if (available.length && !$("client-model").value) $("client-model").selectedIndex = 1;
    $("send").disabled = playController !== null || !$("play-model").value;
    renderCatalog();
    renderClient();
  }

  function renderProviders(providers) {
    const body = $("providers-body");
    if (!providers.length) return blankRow(body, 6, "No provider records. Configure providers and sync to get started.");
    const rows = providers.map(p => {
      const row = el("tr");
      cell(row, s(p.id), "group");
      const hasSuccess = time(p.last_success) !== "—";
      cell(row, badge(p.error ? "Sync error" : hasSuccess ? "Synced" : "Pending", p.error ? "bad" : hasSuccess ? "good" : "warn"));
      cell(row, count(p.count), "num");
      cell(row, count(p.verified_free), "num");
      cell(row, time(p.last_success));
      const info = cell(row, s(p.error, hasSuccess ? "Catalog available" : "Not synced yet"));
      addDetail(info, time(p.last_attempt) === "—" ? null : "Last attempt: " + time(p.last_attempt));
      return row;
    });
    body.replaceChildren(...rows);
  }

  function renderHistory(attempts) {
    const body = $("history-body");
    if (!attempts.length) return blankRow(body, 7, "No inference attempts recorded. Send a test request to start measurements.");
    const ordered = [...attempts].sort((a, b) => String(b.at).localeCompare(String(a.at))).slice(0, 60);
    body.replaceChildren(...ordered.map(a => {
      const row = el("tr");
      const when = cell(row, time(a.at));
      if (a.request_id) addDetail(when, s(a.request_id) + (a.attempt_number > 0 ? " · #" + a.attempt_number : ""));
      const o = a.offering || {};
      const endpoint = cell(row, s(o.provider_id) + " / " + s(o.model_id));
      addDetail(endpoint, o.canonical_id);
      const result = cell(row, badge(a.success ? "Success" : s(a.failure, "Failed"), a.success ? "good" : "bad"));
      if (a.status) addDetail(result, "HTTP " + a.status);
      if (a.selection_reason) addDetail(result, a.selection_reason);
      cell(row, nano(a.duration_ns), "num");
      cell(row, nano(a.ttfb_ns), "num");
      cell(row, nano(a.ttft_ns), "num");
      const rate = a.output_tokens > 0 && a.duration_ns > 0 ? (a.output_tokens * 1e9 / a.duration_ns).toFixed(1) : "—";
      cell(row, rate, "num");
      return row;
    }));
  }

  function renderStats() {
    const st = stats(), scope = $("stats-scope").value;
    const warning = $("persistence-warning");
    warning.hidden = !st.persist_error;
    warning.textContent = st.persist_error ? "Routing state persistence error: " + st.persist_error + ". Routing may fail closed until persistence recovers." : "";
    $("stats-json").textContent = JSON.stringify(st, null, 2);
    const data = array(st[scope]);
    const body = $("stats-body");
    if (!data.length) blankRow(body, 6, "No routing measurements available.");
    else body.replaceChildren(...data.slice(0, 500).map(rowData => {
      const row = el("tr"), score = rowData.score || {}, m = rowData.metrics || score.metrics || {};
      const label = scope === "offerings" ? s(rowData.provider_id) + " / " + s(rowData.model_id) : s(rowData.id);
      cell(row, label);
      cell(row, count(m.attempts), "num");
      cell(row, m.eligible_attempts > 0 ? percentage(m.success_rate) : "—", "num");
      cell(row, milliseconds(m.p50_ms), "num");
      cell(row, milliseconds(m.p95_ms), "num");
      const detail = cell(row, time(rowData.cooldown_until) !== "—" ? "Cooldown: " + time(rowData.cooldown_until) : score.cold_start ? "Cold start" : Number.isFinite(score.score) ? "Score: " + score.score.toFixed(2) : "Observed");
      if (m.ttfb_p50_ms > 0) addDetail(detail, "TTFB p50: " + milliseconds(m.ttfb_p50_ms));
      if (m.ttft_p50_ms > 0) addDetail(detail, "TTFT p50: " + milliseconds(m.ttft_p50_ms));
      if (m.tokens_per_second_samples > 0) addDetail(detail, "Output tok/s: " + Number(m.tokens_per_second).toFixed(1));
      return row;
    }));
    const quotaBody = $("quotas-body"), quotas = array(st.quotas);
    if (!quotas.length) blankRow(quotaBody, 4, "No configured quota groups.");
    else quotaBody.replaceChildren(...quotas.map(q => {
      const row = el("tr");
      cell(row, s(q.group));
      cell(row, count(q.minute_used) + " / " + (q.requests_per_minute > 0 ? count(q.requests_per_minute) : "not set"));
      cell(row, count(q.daily_used) + " / " + (q.requests_per_day > 0 ? count(q.requests_per_day) : "not set"));
      const details = cell(row, time(q.cooldown_until) !== "—" ? time(q.cooldown_until) : "—");
      if (Number.isFinite(q.estimated_seconds_to_daily_limit) && q.estimated_seconds_to_daily_limit >= 0)
        addDetail(details, "Est. daily limit in " + Math.round(q.estimated_seconds_to_daily_limit / 60) + " min");
      return row;
    }));
  }

  function renderCatalog() {
    const query = $("search").value.trim().toLowerCase();
    const tier = $("tier").value;
    const provider = $("provider-filter").value;
    const eligible = new Set(models());
    const all = array(snapshot().offerings);
    const matching = all.filter(o => {
      if (provider && o.provider_id !== provider) return false;
      if (tier === "eligible" && !eligible.has(o.canonical_id)) return false;
      if (tier && tier !== "eligible" && (o.tier || "unknown") !== tier) return false;
      return !query || [o.canonical_id, o.model_id, o.provider_id].some(v => String(v ?? "").toLowerCase().includes(query));
    }).sort((a, b) => String(a.canonical_id).localeCompare(String(b.canonical_id)) || String(a.provider_id).localeCompare(String(b.provider_id)) || String(a.model_id).localeCompare(String(b.model_id)));
    const totalPages = Math.max(1, Math.ceil(matching.length / PAGE_SIZE));
    page = Math.min(Math.max(0, page), totalPages - 1);
    $("catalog-count").textContent = count(matching.length) + " of " + count(all.length) + " offers · " + count(new Set(matching.map(o => o.canonical_id)).size) + " model groups";
    $("page-label").textContent = "Page " + (page + 1) + " of " + totalPages;
    $("prev").disabled = page === 0;
    $("next").disabled = page + 1 >= totalPages;
    const body = $("catalog-body");
    if (!matching.length) return blankRow(body, 5, "No offers match the filters.");
    const rows = [];
    let last = null;
    for (const o of matching.slice(page * PAGE_SIZE, (page + 1) * PAGE_SIZE)) {
      const canonical = s(o.canonical_id, s(o.model_id));
      if (last !== canonical) {
        const parent = el("tr", undefined, "group-row");
        const label = cell(parent, canonical, "group model-id");
        label.colSpan = 5;
        if (eligible.has(canonical)) {
          label.append(document.createTextNode(" "), badge("Available model", "good"));
          addPreference(label, canonical, all.filter(candidate => candidate.canonical_id === canonical && candidate.tier === "verified_free"));
        }
        rows.push(parent);
        last = canonical;
      }
      const row = el("tr");
      cell(row, s(o.model_id), "model-id");
      cell(row, s(o.provider_id));
      const kind = o.tier === "verified_free" ? "good" : o.tier === "paid" ? "bad" : "warn";
      cell(row, badge(s(o.tier, "unknown").replaceAll("_", " "), kind));
      const cap = o.capabilities || {};
      const capCell = cell(row, "");
      for (const [key,label] of [["tools","Tools"],["vision","Vision"],["reasoning","Reasoning"],["structured","JSON"],["responses","Responses"]])
        if (cap[key] === true) capCell.append(badge(label));
      if (cap.context > 0) capCell.append(badge(count(cap.context) + " ctx"));
      if (!capCell.hasChildNodes()) capCell.textContent = "Unknown";
      const reason = cell(row, s(o.reason, s(o.evidence)), "reason");
      if (o.evidence && o.evidence !== o.reason) addDetail(reason, o.evidence);
      if (time(o.verified_at) !== "—") addDetail(reason, "Verified: " + time(o.verified_at));
      if (time(o.free_until) !== "—") addDetail(reason, "Expires: " + time(o.free_until));
      rows.push(row);
    }
    body.replaceChildren(...rows);
  }

  // Preferences are hints only; the server decides whether the chosen
  // offering is eligible and will still enforce strict-free, health and quota.
  function addPreference(node, canonical, offerings) {
    const wrapper = el("label", undefined, "preference");
    wrapper.append(el("span", "Preferred endpoint"));
    const select = el("select");
    select.setAttribute("aria-label", "Preferred endpoint for " + canonical);
    const auto = el("option", "Automatic routing");
    auto.value = "";
    select.append(auto);
    const current = Object.hasOwn(state?.preferences || {}, canonical) ? state.preferences[canonical] : null;
    offerings.forEach((o, index) => {
      const opt = el("option", s(o.provider_id) + " / " + s(o.model_id));
      opt.value = String(index);
      if (current?.provider_id === o.provider_id && current?.model_id === o.model_id) opt.selected = true;
      select.append(opt);
    });
    select.disabled = !offerings.length;
    select.addEventListener("change", async () => {
      const epoch = generation;
      const o = select.value === "" ? null : offerings[Number(select.value)];
      select.disabled = true;
      try {
        const result = await api("/admin/preference", { method: "POST", body: JSON.stringify({
          model: canonical, provider_id: o?.provider_id || "", model_id: o?.model_id || ""
        }) });
        if (epoch !== generation) return;
        // Update the display immediately; a following refresh reconciles any
        // concurrent configuration changes.
        if (state && result?.preferences) state.preferences = result.preferences;
        tell(o ? "Preference saved. The router may still fail over for safety, health or quota." : "Automatic routing restored.");
        renderCatalog();
        await refresh(true);
      } catch (error) {
        handleError(error, "Unable to update preferred endpoint.", epoch);
        if (epoch === generation) renderCatalog();
      } finally {
        if (epoch === generation) select.disabled = false;
      }
    });
    wrapper.append(select);
    node.append(wrapper);
  }

  function renderClient() {
    const model = $("client-model").value || "<canonical-model-id>";
    const base = location.origin + "/v1";
    const codex = [
      "model = " + JSON.stringify(model), 'model_provider = "olr"', "",
      "[model_providers.olr]", 'name = "Open LLM Router"',
      "base_url = " + JSON.stringify(base), 'env_key = "OLR_TOKEN"',
      'wire_api = "responses"', "supports_websockets = false",
    ].join("\n");
    const openCode = {
      "$schema": "https://opencode.ai/config.json",
      model: "olr/" + model,
      providers: { olr: { name: "Open LLM Router", env: ["OLR_TOKEN"],
        package: "@opencode/ai/providers/openai-compatible", settings: { baseURL: base }, models: { [model]: { name: model } } } }
    };
    $("codex-config").textContent = codex;
    $("opencode-config").textContent = JSON.stringify(openCode, null, 2);
  }

  $("auth-form").addEventListener("submit", async event => {
    event.preventDefault();
    let candidate = $("token").value.trim();
    $("token").value = "";
    if (!candidate) return;
    const epoch = ++generation;
    token = candidate;
    candidate = "";
    $("connect").disabled = true;
    $("auth-error").textContent = "";
    try {
      const value = await api("/admin/state");
      if (epoch !== generation) return;
      state = value;
      setConnected(true);
      render();
      $("refresh").focus();
      clearInterval(refreshTimer);
      refreshTimer = setInterval(() => { if (!document.hidden) refresh(true); }, 30000);
    } catch (error) {
      if (epoch === generation) lock(error.status === 401 || error.status === 403 ? "Token rejected." : "Could not connect. " + error.message);
    } finally {
      if (epoch === generation) $("connect").disabled = false;
    }
  });
  $("disconnect").addEventListener("click", () => lock());
  $("refresh").addEventListener("click", () => refresh());
  $("sync").addEventListener("click", async () => {
    const epoch = generation;
    $("sync").disabled = true;
    tell("Synchronizing provider catalogs…");
    try {
      await api("/admin/sync", { method: "POST" });
      if (epoch !== generation) return;
      await refresh(true);
      if (epoch === generation) tell("Sync request completed. Check individual provider statuses for results.");
    } catch (error) { handleError(error, "Catalog sync failed.", epoch); }
    finally { if (epoch === generation) $("sync").disabled = false; }
  });
  for (const id of ["search", "tier", "provider-filter"]) $(id).addEventListener("input", () => { page = 0; renderCatalog(); });
  $("prev").addEventListener("click", () => { page--; renderCatalog(); });
  $("next").addEventListener("click", () => { page++; renderCatalog(); });
  $("stats-scope").addEventListener("change", renderStats);
  $("play-model").addEventListener("change", () => { $("send").disabled = !($("play-model").value) || playController !== null; });
  $("client-model").addEventListener("change", renderClient);
  $("load-config").addEventListener("click", async () => {
    const epoch = generation;
    $("load-config").disabled = true;
    try {
      const configuration = await api("/admin/config");
      if (epoch === generation) $("config-json").textContent = JSON.stringify(configuration, null, 2);
    } catch (error) { handleError(error, "Unable to load configuration.", epoch); }
    finally { if (epoch === generation) $("load-config").disabled = false; }
  });
  $("play-form").addEventListener("submit", async event => {
    event.preventDefault();
    if (playController || !token || !models().includes($("play-model").value)) return;
    const epoch = generation, requestController = new AbortController();
    playController = requestController;
    $("send").disabled = true;
    $("abort").hidden = false;
    $("play-output").textContent = "Waiting for response…";
    const payload = {
      model: $("play-model").value,
      messages: [{ role: "user", content: $("play-prompt").value }],
      stream: false,
      max_tokens: Number($("play-limit").value),
    };
    try {
      const result = await api("/v1/chat/completions", { method: "POST", body: JSON.stringify(payload) }, requestController);
      if (epoch === generation) $("play-output").textContent = JSON.stringify(result, null, 2);
      if (epoch === generation) await refresh(true);
    } catch (error) {
      if (epoch !== generation) return;
      if (error.name === "AbortError") $("play-output").textContent = "Cancelled by user.";
      else if (error.status === 401 || error.status === 403) lock("Access denied. Connect again.");
      else $("play-output").textContent = "Test request failed. " + error.message;
    } finally {
      if (epoch === generation) {
        playController = null;
        $("abort").hidden = true;
        $("send").disabled = !$("play-model").value;
      }
    }
  });
  $("abort").addEventListener("click", () => playController?.abort());
  $("export").addEventListener("click", async () => {
    const epoch = generation;
    $("export").disabled = true;
    try {
      const data = await api("/admin/export");
      if (epoch !== generation) return;
      const blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
      const url = URL.createObjectURL(blob);
      const a = el("a");
      a.href = url; a.download = "olr-statistics.json"; a.click();
      setTimeout(() => URL.revokeObjectURL(url), 1000);
    } catch (error) { handleError(error, "Unable to export statistics.", epoch); }
    finally { if (epoch === generation) $("export").disabled = false; }
  });
  for (const [button,source] of [["copy-codex","codex-config"],["copy-opencode","opencode-config"]]) {
    $(button).addEventListener("click", async () => {
      try { await navigator.clipboard.writeText($(source).textContent); tell("Configuration copied. No credentials were included."); }
      catch { tell("Clipboard unavailable. Select and copy the configuration text manually.", true); }
    });
  }
})();
