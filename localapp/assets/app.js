import { renderLiveView } from "./live_hub.js";
import { renderMemoryView } from "./memory_view.js";
import { clearVaultReveal, fetchUnifiedVaultData, getVaultTotalCount, openNewVaultSecretModal } from "./vault_view.js";
import { renderLawView, RULE_TEMPLATES, renderTemplateSelectOptions } from "./law_view.js";
import { renderProofsView, renderOverflowView } from "./proofs_market.js";
import { renderMarketView, handleMarketLiveEvent, openPublishFragmentModal, openPostBountyModal } from "./market_view.js";
import { syncConnectionsState, runLiveConnectionProbe } from "./connections.js";

function resolveBootConfig() {
  const injected = window.__NEKTAR_BOOT__ || {};
  let session = injected.session || "";
  let initialTab = injected.initialSheet || "";
  if (window.location.hash && window.location.hash.length > 1) {
    const params = new URLSearchParams(window.location.hash.slice(1));
    if (params.get("s")) session = params.get("s");
    if (params.get("tab")) initialTab = params.get("tab");
    try {
      window.history.replaceState(null, "", window.location.pathname + window.location.search);
    } catch {}
  }
  return { session, initialTab };
}

const boot = resolveBootConfig();

export const state = {
  host: {},
  judge: { online: false },
  memory: { online: false },
  wallet: { summary: {}, payments: [], selling: [], mounts: [], hasPaidMounts: false },
  walletStatus: {},
  networkProfile: {},
  spaces: [],
  hygiene: {},
  defenseDigest: {},
  activeLaw: { activeLaw: [], authority: [] },
  customRules: [],
  ruleOverview: [],
  doorsHall: { doors: {} },
  todos: [],
  clients: [],
  connections: [],
  connectionProbesById: {},
  connectionsTesting: false,
  connectionsTestingClient: "",
  connectionsLastTestedMs: 0,
  hubsSummary: { connectedCount: 0, totalCount: 0, hubs: [] },
  initialProbeDone: false,
  grants: {},
  escalations: [],
  ruleDrafts: [],
  undoQueue: [],
  accessLog: [],
  activeSpace: "personal",
  spaceUserSelected: false,
  activeTab: "live",
  liveSpaceFilter: "",
  memoryZone: "",
  memorySpaceFilter: "",
  overflowView: "",
  overflowSubtab: "",
  memoryOpts: {},
  lawOpts: {},
  proofsOpts: {},
  marketOpts: {},
  market: null,
  marketPolicy: null,
  lastPulseAgent: "",
  lastPulseAt: 0,
  lastPulseByAgent: {},
  lastPulseZoneAt: {},
  lastPulseLawAt: 0,
  lastPulseLawKind: "",
  liveEvents: [],
  sliceVersions: {
    host: 0,
    judge: 0,
    wallet: 0,
    rules: 0,
    escalations: 0,
    hubs: 0,
    connections: 0,
    market: 0,
    marketPolicy: 0,
    memory: 0,
    spaces: 0,
    hygiene: 0,
    vault: 0,
    todos: 0,
    dock: 0,
    grace: 0,
    access: 0,
  },
};

export function esc(val) {
  return String(val ?? "")
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

export function formatSats(n) {
  return `${Number(n || 0).toLocaleString("en-US")} sats`;
}

export function formatAge(unixSecOrMs) {
  if (!unixSecOrMs) return "";
  const ms = unixSecOrMs > 1e11 ? unixSecOrMs : unixSecOrMs * 1000;
  const diff = Math.max(0, Math.floor((Date.now() - ms) / 1000));
  if (diff < 60) return `${diff}s`;
  if (diff < 3600) return `${Math.floor(diff / 60)}m`;
  if (diff < 86400) return `${Math.floor(diff / 3600)}h`;
  return `${Math.floor(diff / 86400)}d`;
}

export function isSyntheticTestSpace(raw) {
  const low = String(raw || "").trim().toLowerCase();
  if (!low) return false;
  return (
    low.startsWith("live-verify-") ||
    low.startsWith("proof-") ||
    low.startsWith("__") ||
    low.startsWith("smoke-test-") ||
    low.startsWith("e2e-test-") ||
    low.startsWith("test-space-") ||
    low.endsWith("-mcp-smoke") ||
    low.includes("-mcp-smoke-")
  );
}

export function groupSpaces(spaces, cwdSpace) {
  const pinned = [], projects = [], archive = [];
  const cwdLow = String(cwdSpace || "").toLowerCase();
  for (const sp of spaces || []) {
    const low = String(sp.repo || sp.name || "").toLowerCase();
    if (!low || low.startsWith("__") || isSyntheticTestSpace(low)) continue;
    const st = String(sp.state || "active").toLowerCase();
    const isArch = st === "paused" || st === "archived";
    if ((cwdLow && low === cwdLow) || low === "personal") pinned.push(sp);
    else if (isArch) archive.push(sp);
    else projects.push(sp);
  }
  pinned.sort((a, b) => (String(a.repo || a.name).toLowerCase() === cwdLow ? -1 : 1));
  return { pinned, projects, archive };
}

function inlineFormat(s) {
  return esc(s)
    .replace(/\[🔒 SEALED LOCKED VAULT SPAN\]/g, `<span class="lock-chip">🔒 Sealed in Vault</span>`)
    .replace(/\[SEALED IN LOCKED VAULT\]/g, `<span class="lock-chip">🔒 Sealed in Vault</span>`)
    .replace(/\{\{NEKTAR_LOCK:[^}]+\}\}/g, `<span class="lock-chip">🔒 Sealed Vault Span</span>`)
    .replace(/\{\{([A-Z0-9_]{3,})\}\}/g, `<span class="door-chip">🔑 {{$1}}</span>`)
    .replace(/`([^`]+)`/g, "<code>$1</code>")
    .replace(/\*\*([^*]+)\*\*/g, "<strong>$1</strong>");
}

export function renderMarkdownSafe(raw) {
  const lines = String(raw || "").replace(/\r\n/g, "\n").split("\n");
  const out = [];
  let inCode = false, codeBuf = [];
  for (const line of lines) {
    if (line.trim().startsWith("```")) {
      if (inCode) { out.push(`<pre>${esc(codeBuf.join("\n"))}</pre>`); codeBuf = []; inCode = false; }
      else inCode = true;
      continue;
    }
    if (inCode) { codeBuf.push(line); continue; }
    const t = line.trim();
    if (!t) continue;
    if (t.startsWith("### ")) out.push(`<h3>${inlineFormat(t.slice(4))}</h3>`);
    else if (t.startsWith("## ")) out.push(`<h2>${inlineFormat(t.slice(3))}</h2>`);
    else if (t.startsWith("# ")) out.push(`<h1>${inlineFormat(t.slice(2))}</h1>`);
    else if (t.startsWith("- [x] ") || t.startsWith("- [X] ")) out.push(`<p>☑ <s>${inlineFormat(t.slice(6))}</s></p>`);
    else if (t.startsWith("- [ ] ")) out.push(`<p>☐ ${inlineFormat(t.slice(6))}</p>`);
    else if (t.startsWith("- ") || t.startsWith("* ")) out.push(`<p>• ${inlineFormat(t.slice(2))}</p>`);
    else if (t.startsWith("> [!LOCK]")) out.push(`<p><span class="lock-chip">🔒 [!LOCK] Vault Span</span> ${inlineFormat(t.slice(9))}</p>`);
    else if (t.startsWith("> ")) out.push(`<p class="section-sub">│ ${inlineFormat(t.slice(2))}</p>`);
    else if (t.startsWith("::")) out.push(`<p><code class="mono">${esc(t)}</code></p>`);
    else out.push(`<p>${inlineFormat(line)}</p>`);
  }
  if (inCode && codeBuf.length) out.push(`<pre>${esc(codeBuf.join("\n"))}</pre>`);
  return `<div class="md-body">${out.join("\n")}</div>`;
}

const heldETagCache = new Map();
const MAX_HELD_ETAG_ENTRIES = 128;
const READ_ONLY_MEMORY_RPC_OPS = new Set([
  "vault.list",
  "vault.history",
  "memory.feed",
  "memory.history",
  "memory.explore",
  "memory.recall",
  "memory.search",
  "spaces.list",
]);

function isReadOnlyPostRequest(path, rawBodyStr) {
  if (/^\/api\/judge\/v1\/(rules\/(analyze|sets\/analyze|simulate|explain)|ilang\/typeahead|market\/policy\/evaluate)\b/.test(path)) {
    return true;
  }
  if (/^\/api\/memory\/v1\/(recall|spaces\/[^/]+\/view-as)\b/.test(path)) {
    return true;
  }
  if (path === "/api/memory/v1/rpc" && rawBodyStr) {
    try {
      const parsed = JSON.parse(rawBodyStr);
      return READ_ONLY_MEMORY_RPC_OPS.has(String(parsed?.op || "").toLowerCase().trim());
    } catch {
      return false;
    }
  }
  return false;
}

function invalidateETagCacheForPrefix(path) {
  const m = String(path || "").match(/^\/api\/(judge|memory|host)\//);
  const prefix = m ? `/api/${m[1]}/` : "";
  if (!prefix) {
    heldETagCache.clear();
    return;
  }
  for (const key of heldETagCache.keys()) {
    if (key.startsWith(prefix)) heldETagCache.delete(key);
  }
}

export async function apiFetch(path, opts = {}) {
  const method = String(opts.method || "GET").toUpperCase();
  const isGet = method === "GET";
  const headers = Object.assign({}, opts.headers || {}, { "X-Nektar-App-Session": boot.session || "" });
  if (opts.body && typeof opts.body !== "string") {
    headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(opts.body);
  }
  const cached = isGet ? heldETagCache.get(path) : null;
  if (cached && cached.etag && !headers["If-None-Match"]) {
    headers["If-None-Match"] = cached.etag;
  }
  const resp = await fetch(path, Object.assign({}, opts, { headers }));
  if (resp.status === 304 && cached) {
    try { return cached.rawText ? JSON.parse(cached.rawText) : {}; } catch { return { raw: cached.rawText }; }
  }
  const text = await resp.text();
  let data = {};
  try { data = text ? JSON.parse(text) : {}; } catch { data = { raw: text }; }
  if (!resp.ok) {
    const err = new Error(data.error || data.reason || `HTTP ${resp.status}`);
    err.status = resp.status;
    err.data = data;
    throw err;
  }
  if (isGet) {
    const etag = resp.headers.get("ETag") || "";
    if (etag) {
      if (!heldETagCache.has(path) && heldETagCache.size >= MAX_HELD_ETAG_ENTRIES) {
        const oldestKey = heldETagCache.keys().next().value;
        if (oldestKey !== undefined) heldETagCache.delete(oldestKey);
      }
      heldETagCache.set(path, { etag, rawText: text });
    }
  } else if (!isReadOnlyPostRequest(path, typeof opts.body === "string" ? opts.body : "")) {
    invalidateETagCacheForPrefix(path);
  }
  return data;
}

let toastTimer = null;
export function showToast(msg, isErr = false) {
  const el = document.getElementById("toast");
  if (!el) return;
  el.textContent = String(msg || "");
  el.className = isErr ? "toast err" : "toast";
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => el.classList.add("hidden"), 3400);
}

export function openModal(title, html, onMount) {
  document.getElementById("modal-title").textContent = title;
  const body = document.getElementById("modal-body");
  body.innerHTML = html;
  document.getElementById("modal-backdrop").classList.remove("hidden");
  if (onMount) onMount(body);
}

export function closeModal() {
  document.getElementById("modal-backdrop").classList.add("hidden");
  document.getElementById("modal-body").innerHTML = "";
}

async function safeGet(path, fallback = {}) {
  try { return await apiFetch(path); } catch { return fallback; }
}

const ALL_REFRESH_SLICES = [
  "host",
  "judge",
  "wallet",
  "rules",
  "escalations",
  "hubs",
  "connections",
  "market",
  "marketPolicy",
  "memory",
  "spaces",
  "hygiene",
  "vault",
  "todos",
  "dock",
  "grace",
  "access",
];

let activeRefreshPromise = null;
const pendingRefreshSlices = new Set();
const dirtySlicesWhileHidden = new Set();
let lastBannerHTML = "";
let lastSpaceSelectHTML = "";

function bumpSliceVersions(slices) {
  if (!state.sliceVersions) return;
  for (const s of slices) {
    state.sliceVersions[s] = Number(state.sliceVersions[s] || 0) + 1;
  }
}

function finalizeActiveSpaceSelection() {
  const firstReal = state.spaces.find((s) => {
    const name = String(s.repo || s.name || "");
    return name && !isSyntheticTestSpace(name);
  });
  const fallbackRealSpace = firstReal ? (firstReal.repo || firstReal.name) : "personal";
  if (!state.spaceUserSelected) {
    const cwdSp = !isSyntheticTestSpace(state.host.cwdSpace) ? (state.host.cwdSpace || "personal") : "personal";
    const match = state.spaces.find((s) => {
      const name = String(s.repo || s.name || "");
      return !isSyntheticTestSpace(name) && name.toLowerCase() === cwdSp.toLowerCase();
    });
    state.activeSpace = match ? (match.repo || match.name) : (firstReal ? fallbackRealSpace : cwdSp);
  } else if (isSyntheticTestSpace(state.activeSpace)) {
    state.activeSpace = fallbackRealSpace;
    if (isSyntheticTestSpace(state.liveSpaceFilter)) state.liveSpaceFilter = "";
    if (isSyntheticTestSpace(state.memorySpaceFilter)) state.memorySpaceFilter = "";
  }
}

async function fetchSlicesBatch(sliceSet) {
  const sp = state.activeSpace || "personal";
  const encSp = encodeURIComponent(sp);
  const want = (k) => sliceSet.has(k);
  const tasks = [];
  const run = (key, promise, apply) => {
    if (!want(key)) return;
    tasks.push(promise.then((res) => apply(res)));
  };

  let fetchedClients = null;
  let fetchedConns = null;

  run("host", safeGet("/api/host/state", {}), (host) => {
    state.host = host || {};
  });
  run("judge", safeGet("/api/judge/v1/status", { offline: true }), (jSt) => {
    state.judge = Object.assign({ online: !jSt.offline && Boolean(jSt.network || jSt.ok || jSt.identityPub) }, jSt);
  });
  run("judge", safeGet("/api/judge/v1/network/profile", {}), (netProf) => {
    state.networkProfile = netProf || {};
  });
  run("wallet", safeGet("/api/judge/v1/wallet", {}), (wStat) => {
    state.walletStatus = wStat || {};
  });
  run("wallet", safeGet("/api/judge/v1/wallet/payments?limit=30", {}), (wPay) => {
    state.wallet = {
      summary: wPay.summary || {},
      payments: wPay.payments || [],
      selling: wPay.selling || [],
      mounts: wPay.mounts || [],
      hasPaidMounts: Boolean(wPay.hasPaidMounts),
      lowAlertSats: Number(wPay.lowAlertSats || 0),
    };
  });
  run("escalations", safeGet("/api/judge/v1/escalations", {}), (escRes) => {
    state.escalations = (escRes.escalations || []).filter((e) => !e.status || e.status === "pending");
  });
  run("rules", safeGet("/api/judge/v1/rules/drafts?status=pending", { drafts: [] }), (draftRes) => {
    state.ruleDrafts = (draftRes.drafts || []).filter((d) => !d.status || d.status === "pending");
  });
  run("rules", safeGet(`/api/judge/v1/rules/overview?space=${encSp}`, null), (overviewRes) => {
    state.ruleOverview = (overviewRes && Array.isArray(overviewRes.items)) ? overviewRes.items : null;
    state.ruleSets = (overviewRes && Array.isArray(overviewRes.ruleSets)) ? overviewRes.ruleSets : [];
  });
  run("rules", safeGet(`/api/judge/v1/ilang/custom-rules?shard=${encSp}`, { rules: [] }), (customLawRes) => {
    state.customRules = ((customLawRes && customLawRes.rules) || []).filter((r) => !r.revoked);
  });
  run("rules", safeGet(`/api/memory/v1/spaces/${encSp}/active-law`, {}), (lawRes) => {
    state.activeLaw = lawRes || { activeLaw: [], authority: [] };
  });
  run("spaces", safeGet("/api/memory/v1/health", { offline: true }), (mHealth) => {
    state.memory = Object.assign({ online: !mHealth.offline && Boolean(mHealth.ok) }, mHealth);
  });
  run("spaces", safeGet("/api/memory/v1/spaces", {}), (spRes) => {
    state.spaces = mergeStoredCustomSpaces(spRes.spaces || []);
  });
  run("hygiene", safeGet("/api/memory/v1/hygiene/summary", {}), (hygRes) => {
    state.hygiene = hygRes.summary || hygRes || {};
  });
  run("hygiene", safeGet(`/api/memory/v1/hygiene/defense-digest?space=${encSp}`, {}), (defRes) => {
    state.defenseDigest = defRes || {};
  });
  run("memory", safeGet(`/api/memory/v1/spaces/${encSp}/ruled-out/candidates?limit=4`, {}), (roCandRes) => {
    state.ruledOutCandidates = roCandRes.candidates || [];
  });
  run("vault", safeGet(`/api/memory/v1/doors/${encSp}`, {}), (doorsRes) => {
    state.doorsHall = (doorsRes && doorsRes.hall) || { doors: {} };
  });
  run("vault", fetchUnifiedVaultData("").catch(() => null), () => {});
  run("todos", safeGet("/api/memory/v1/todos", {}), (tdRes) => {
    state.todos = tdRes.todos || [];
  });
  run("dock", safeGet("/api/memory/v1/dock/clients", {}), (clRes) => {
    state.clients = clRes.clients || [];
    fetchedClients = state.clients;
  });
  run("dock", safeGet("/api/memory/v1/dock/grants", {}), (grRes) => {
    state.grants = grRes.grants || {};
  });
  run("connections", safeGet("/api/judge/v1/connections", null), (connRes) => {
    fetchedConns = connRes;
  });
  run("hubs", safeGet("/api/judge/v1/hubs", { hubs: [], connectedCount: 0, totalCount: 0 }), (hubsRes) => {
    const rawHubs = Array.isArray(hubsRes && hubsRes.hubs) ? hubsRes.hubs : [];
    const connHubs = Number.isFinite(Number(hubsRes && hubsRes.connectedCount))
      ? Number(hubsRes.connectedCount)
      : rawHubs.filter((h) => h && (h.connected || h.joined)).length;
    state.hubsSummary = {
      connectedCount: connHubs,
      totalCount: Number((hubsRes && hubsRes.totalCount) || rawHubs.length || 0),
      hubs: rawHubs,
    };
  });
  run("grace", safeGet("/api/memory/v1/grace", {}), (graceRes) => {
    state.undoQueue = graceRes.items || graceRes.pending || [];
  });
  run("access", safeGet("/api/memory/v1/access-log?limit=200", {}), (accRes) => {
    state.accessLog = accRes.entries || accRes.records || [];
  });
  if (want("market") && (state.activeTab === "market" || !state.market)) {
    tasks.push(safeGet("/api/judge/v1/market/overview", null).then((mktRes) => {
      if (mktRes && mktRes.ok) {
        state.market = mktRes;
        if (mktRes.policy) state.marketPolicy = mktRes.policy;
      }
    }));
  }
  if (want("marketPolicy") && (state.overflowView === "policy" || state.activeTab === "market" || !state.marketPolicy)) {
    tasks.push(safeGet("/api/judge/v1/market/policy", null).then((polRes) => {
      if (polRes && polRes.envelope) state.marketPolicy = polRes.envelope;
    }));
  }

  await Promise.all(tasks);
  if (fetchedConns !== null || fetchedClients !== null) {
    syncConnectionsState(fetchedConns, fetchedClients || state.clients);
  }
  if (want("spaces") || want("host")) {
    finalizeActiveSpaceSelection();
  }
  bumpSliceVersions(sliceSet);
  if (!document.hidden) {
    renderShellChrome();
    renderCurrentView(false);
  }
  if (!state.initialProbeDone && state.judge.online && state.memory.online) {
    state.initialProbeDone = true;
    void runLiveConnectionProbe({
      silent: true,
      onUpdate: () => { if (!document.hidden) renderCurrentView(false); },
    });
  }
}

export async function refreshSlices(slices = ALL_REFRESH_SLICES) {
  for (const s of slices || ALL_REFRESH_SLICES) pendingRefreshSlices.add(s);
  if (activeRefreshPromise) return activeRefreshPromise;
  activeRefreshPromise = (async () => {
    try {
      while (pendingRefreshSlices.size > 0) {
        const batch = new Set(pendingRefreshSlices);
        pendingRefreshSlices.clear();
        await fetchSlicesBatch(batch);
      }
    } finally {
      activeRefreshPromise = null;
    }
  })();
  return activeRefreshPromise;
}

export async function refreshAll() {
  return refreshSlices(ALL_REFRESH_SLICES);
}

function renderShellChrome() {
  const online = state.judge.online && state.memory.online;
  const partial = state.judge.online || state.memory.online;
  const dot = document.getElementById("status-dot");
  dot.className = "dot " + (state.host.booting ? "dot-boot" : online ? "dot-ok" : partial ? "dot-warn" : "dot-bad");
  document.getElementById("power-label").textContent = partial ? "Stop Nektar" : "Start Nektar";

  const h = state.hygiene || {};
  const memFrags = Number(h.publicNotes || 0) + Number(h.workingMemoryNotes || 0) + Number(getVaultTotalCount() || 0);
  const bBadge = document.getElementById("badge-memory");
  if (bBadge) {
    if (memFrags > 0) {
      bBadge.textContent = String(memFrags);
      bBadge.title = `${memFrags} memories and Vault secrets across projects`;
      bBadge.classList.remove("hidden");
    } else bBadge.classList.add("hidden");
  }

  const overviewOn = Array.isArray(state.ruleOverview) ? state.ruleOverview.filter((it) => it.enabled).length : null;
  const lawCnt = (overviewOn !== null ? overviewOn : ((state.activeLaw && state.activeLaw.activeLaw) || []).length + (state.customRules || []).length) + (state.ruleDrafts || []).length;
  const lBadge = document.getElementById("badge-law");
  if (lawCnt > 0) { lBadge.textContent = String(lawCnt); lBadge.classList.remove("hidden"); }
  else lBadge.classList.add("hidden");

  const mktBadge = document.getElementById("badge-market");
  if (mktBadge) {
    const mktCount = Number(state.market?.metrics?.activeListings || 0) + Number(state.market?.metrics?.matchedBounties || 0);
    if (mktCount > 0) {
      mktBadge.textContent = String(mktCount);
      mktBadge.classList.remove("hidden");
    } else {
      mktBadge.classList.add("hidden");
    }
  }

  const wBal = Number(state.walletStatus?.balanceSats ?? state.judge.balanceSats ?? 0);
  const wKill = Boolean(state.walletStatus?.killSwitch ?? state.judge.killSwitch);
  const wDot = document.getElementById("wallet-alert-dot");
  if (wDot) wDot.classList.toggle("hidden", !wKill);
  const wPill = document.getElementById("wallet-menu-pill");
  if (wPill) {
    if (wKill) {
      wPill.textContent = "paused";
      wPill.className = "pill mono pill-bad";
    } else if (wBal > 0) {
      wPill.textContent = wBal >= 1_000_000 ? `${(wBal / 1_000_000).toFixed(2)}M` : wBal >= 10_000 ? `${Math.round(wBal / 1000)}k` : `${wBal}`;
      wPill.className = "pill mono";
    } else {
      wPill.textContent = "";
      wPill.className = "pill mono hidden";
    }
  }

  const banner = document.getElementById("engine-banner");
  if (online) {
    banner.classList.add("hidden");
    lastBannerHTML = "";
  } else {
    banner.classList.remove("hidden");
    const rawBootErr = String(state.host.bootError || "").trim();
    const cleanBootErr = rawBootErr.includes("another daemon")
      ? "Reconnecting to running Nektar background service…"
      : rawBootErr;
    const nextBannerHTML = state.host.booting
      ? `<span>Starting Nektar background service…</span>`
      : `<span>${esc(cleanBootErr || "Nektar background service is paused")}</span><button id="banner-start-btn" class="primary-btn sm" type="button">Start Nektar</button>`;
    if (nextBannerHTML !== lastBannerHTML) {
      lastBannerHTML = nextBannerHTML;
      banner.innerHTML = nextBannerHTML;
      const sb = banner.querySelector("#banner-start-btn");
      if (sb) sb.onclick = startEngines;
    }
  }

  syncShellSpaceControls();
}

export function syncShellSpaceControls() {
  const sel = document.getElementById("space-select");
  const pillWrap = sel ? sel.closest(".space-pill-wrap") : null;
  if (pillWrap) {
    pillWrap.classList.toggle("hidden", Boolean(state.overflowView));
  }
  const isLiveTab = !state.overflowView && state.activeTab === "live";
  const isMemoryTab = !state.overflowView && state.activeTab === "memory";
  const supportsAllProjects = isLiveTab || isMemoryTab;
  if (sel) {
    const { pinned, projects, archive } = groupSpaces(state.spaces, state.host.cwdSpace);
    const cleanActive = !isSyntheticTestSpace(state.activeSpace) ? (state.activeSpace || "personal") : "personal";
    const selectedSpace = isLiveTab
      ? (state.liveSpaceFilter || "")
      : isMemoryTab
        ? (state.memorySpaceFilter || "")
        : cleanActive;
    const optHTML = [];
    if (supportsAllProjects) {
      optHTML.push(`<option value=""${selectedSpace === "" ? " selected" : ""}>All projects</option>`);
    }
    const seenNames = new Set();
    const pushOpt = (sp) => {
      const name = String(sp.repo || sp.name || "");
      if (!name || seenNames.has(name)) return;
      seenNames.add(name);
      const star = name === state.host.cwdSpace && !isSyntheticTestSpace(name) ? " ★" : "";
      optHTML.push(`<option value="${esc(name)}"${name === selectedSpace ? " selected" : ""}>${esc(name)}${star}</option>`);
    };
    if (pinned.length) pinned.forEach(pushOpt);
    else if (!supportsAllProjects && state.activeSpace) {
      pushOpt({ name: state.activeSpace });
    }
    if (projects.length) { optHTML.push(`<optgroup label="Projects">`); projects.forEach(pushOpt); optHTML.push(`</optgroup>`); }
    if (archive.length) { optHTML.push(`<optgroup label="Archive">`); archive.forEach(pushOpt); optHTML.push(`</optgroup>`); }
    if (selectedSpace && !seenNames.has(selectedSpace)) {
      optHTML.push(`<option value="${esc(selectedSpace)}" selected>${esc(selectedSpace)}</option>`);
    }
    optHTML.push(`<optgroup label="Create"><option value="__new_project__">+ New project…</option></optgroup>`);
    const nextSelectHTML = optHTML.join("");
    if (nextSelectHTML !== lastSpaceSelectHTML) {
      lastSpaceSelectHTML = nextSelectHTML;
      sel.innerHTML = nextSelectHTML;
    }
  }

  const ctaBtn = document.getElementById("new-fragment-btn");
  const ctaLbl = document.getElementById("new-fragment-label");
  if (ctaLbl) ctaLbl.textContent = "+ Fragment";
  else if (ctaBtn) ctaBtn.textContent = "+ Fragment";
}

function renderCurrentView(forceInteractiveReset = false) {
  const activeTag = document.activeElement ? document.activeElement.tagName : "";
  if (!forceInteractiveReset && (activeTag === "INPUT" || activeTag === "TEXTAREA" || activeTag === "SELECT")) {
    return;
  }
  const views = ["live", "memory", "law", "proofs", "market", "overflow"];
  for (const v of views) {
    const sec = document.getElementById(`view-${v}`);
    if (sec) sec.classList.toggle("hidden", (state.overflowView ? "overflow" : state.activeTab) !== v);
  }
  document.querySelectorAll(".pill-tab").forEach((b) => {
    b.classList.toggle("on", !state.overflowView && b.dataset.tab === state.activeTab);
  });
  syncShellSpaceControls();

  if (state.overflowView) {
    renderOverflowView({ background: !forceInteractiveReset });
    return;
  }
  switch (state.activeTab) {
    case "memory": {
      const hasExplicitOpts = state.memoryOpts && Object.keys(state.memoryOpts).length > 0;
      const mOpts = hasExplicitOpts ? state.memoryOpts : (forceInteractiveReset ? {} : { background: true });
      state.memoryOpts = {};
      renderMemoryView(mOpts);
      break;
    }
    case "law": {
      const hasExplicitLawOpts = state.lawOpts && Object.keys(state.lawOpts).length > 0;
      const lOpts = hasExplicitLawOpts ? state.lawOpts : (forceInteractiveReset ? {} : { background: true });
      state.lawOpts = {};
      renderLawView(lOpts);
      break;
    }
    case "proofs": {
      const hasExplicitProofOpts = state.proofsOpts && Object.keys(state.proofsOpts).length > 0;
      const pOpts = hasExplicitProofOpts ? state.proofsOpts : (forceInteractiveReset ? {} : { background: true });
      state.proofsOpts = {};
      renderProofsView(pOpts);
      break;
    }
    case "market": {
      const hasExplicitMarketOpts = state.marketOpts && Object.keys(state.marketOpts).length > 0;
      const mkOpts = hasExplicitMarketOpts ? state.marketOpts : (forceInteractiveReset ? {} : { background: true });
      state.marketOpts = {};
      renderMarketView(mkOpts);
      break;
    }
    default:
      renderLiveView({ background: !forceInteractiveReset });
  }
}

export function switchTab(tab, opts = {}) {
  const rawTab = String(tab || "").toLowerCase();
  const wantVault =
    rawTab === "vault" ||
    rawTab === "secrets" ||
    opts.subtab === "vault" ||
    String(opts.zone || "").toLowerCase().includes("vault");

  const map = {
    now: "live",
    live: "live",
    memory: "memory",
    brain: "memory",
    vault: "memory",
    secrets: "memory",
    rules: "law",
    law: "law",
    receipts: "proofs",
    proofs: "proofs",
    market: "market",
    sell: "market",
  };
  if (rawTab === "wallet") {
    clearVaultReveal();
    openOverflowView("wallet", opts);
    return;
  }
  if (rawTab === "hubs" || rawTab === "hub" || rawTab === "sync") {
    clearVaultReveal();
    openOverflowView("agents", Object.assign({}, opts, { subtab: "hubs" }));
    return;
  }
  if (rawTab === "agents" || rawTab === "settings" || rawTab === "policy") {
    clearVaultReveal();
    openOverflowView(rawTab, opts);
    return;
  }

  state.overflowView = "";
  state.activeTab = map[rawTab] || "live";

  if (state.activeTab === "memory") {
    if (wantVault) {
      state.memoryZone = "Vault";
      state.memoryOpts = Object.assign({}, opts, { zone: "Vault" });
    } else {
      if (opts.subtab === "notes") {
        state.memoryZone = "";
        state.memoryOpts = Object.assign({}, opts, { zone: opts.zone || "" });
      } else {
        if (opts.zone !== undefined) state.memoryZone = opts.zone || "";
        state.memoryOpts = opts;
      }
    }
  } else {
    clearVaultReveal();
    if (state.activeTab === "law") state.lawOpts = opts;
    if (state.activeTab === "proofs") state.proofsOpts = opts;
    if (state.activeTab === "market") state.marketOpts = opts;
  }
  renderCurrentView(true);
}

export function openOverflowView(kind, opts = {}) {
  state.overflowView = kind;
  state.overflowSubtab = opts.subtab || "";
  renderCurrentView(true);
}

export async function startEngines() {
  try {
    showToast("Starting Memory & Rules…");
    await apiFetch("/api/host/start-engines", { method: "POST", body: {} });
    await refreshAll();
  } catch (e) { showToast(e.message, true); }
}

const CUSTOM_SPACES_STORAGE_KEY = "nektar.customSpaces.v1";

function loadStoredCustomSpaces() {
  try {
    const raw = JSON.parse(localStorage.getItem(CUSTOM_SPACES_STORAGE_KEY) || "[]");
    return Array.isArray(raw) ? raw.filter((s) => typeof s === "string" && s.trim()) : [];
  } catch {
    return [];
  }
}

function saveStoredCustomSpace(spaceName) {
  const clean = String(spaceName || "").trim();
  if (!clean) return;
  const cur = new Set(loadStoredCustomSpaces());
  cur.add(clean);
  try {
    localStorage.setItem(CUSTOM_SPACES_STORAGE_KEY, JSON.stringify(Array.from(cur)));
  } catch {}
}

function mergeStoredCustomSpaces(apiSpaces) {
  const list = Array.isArray(apiSpaces) ? [...apiSpaces] : [];
  const seen = new Set(list.map((s) => String(s?.repo || s?.name || "").toLowerCase()).filter(Boolean));
  if (!seen.has("personal")) {
    list.unshift({ repo: "personal", name: "personal", state: "active", noteCount: 0 });
    seen.add("personal");
  }
  for (const sp of loadStoredCustomSpaces()) {
    const low = sp.toLowerCase();
    if (!seen.has(low) && !isSyntheticTestSpace(low) && low !== "brain") {
      seen.add(low);
      list.push({ repo: sp, name: sp, state: "active", noteCount: 0 });
    }
  }
  return list;
}

export function collectSelectableProjects(preferred = "") {
  const out = new Set(["personal"]);
  if (preferred && !isSyntheticTestSpace(preferred) && preferred.toLowerCase() !== "brain") {
    out.add(preferred);
  }
  for (const s of state.spaces || []) {
    const n = String(s.repo || s.name || "").trim();
    if (n && !isSyntheticTestSpace(n) && n.toLowerCase() !== "brain") out.add(n);
  }
  return Array.from(out).sort((a, b) => (a === "personal" ? -1 : b === "personal" ? 1 : a.localeCompare(b)));
}

export function formatProjectSlugInput(raw, prefixProject = true) {
  const clean = String(raw || "")
    .trim()
    .replace(/\\/g, "/")
    .replace(/\s+/g, "-")
    .replace(/[^a-zA-Z0-9._/-]/g, "")
    .replace(/\/+/g, "/")
    .replace(/^\/+|\/+$/g, "");
  if (!clean) return "";
  if (clean.toLowerCase() === "personal" || clean.includes("/")) return clean;
  return prefixProject ? `project/${clean}` : clean;
}

export function openNewProjectModal({ onCreated = null } = {}) {
  openModal(
    "Create a New Project",
    `<form id="proj-create-form" class="form-stack">
      <div class="section-sub">Each project is an isolated workspace with its own <strong>Context</strong> (private AI memory), <strong>Public</strong> (shareable notes), and <strong>Vault</strong> (encrypted secrets &amp; folders).</div>
      <div>
        <label class="field-label" for="pc-name">Project name</label>
        <input id="pc-name" class="text-input mono" type="text" required autocomplete="off" spellcheck="false" placeholder="e.g. billing-api, website, or client-acme">
        <div class="section-sub" id="pc-preview" style="margin-top:5px">Workspace ID: <code>project/...</code></div>
      </div>
      <label style="display:flex;align-items:center;gap:8px;font-size:13px;color:var(--ink2);cursor:pointer">
        <input id="pc-prefix" type="checkbox" checked>
        <span>Group under <code>project/</code> (uncheck for a top-level space like <code>work</code>)</span>
      </label>
      <div style="display:flex;justify-content:flex-end;gap:8px;padding-top:4px">
        <button type="button" class="ghost-btn sm" id="pc-cancel">Cancel</button>
        <button type="submit" class="primary-btn sm">Create project</button>
      </div>
    </form>`,
    (mroot) => {
      const inp = mroot.querySelector("#pc-name");
      const chk = mroot.querySelector("#pc-prefix");
      const prev = mroot.querySelector("#pc-preview");
      const updatePreview = () => {
        const slug = formatProjectSlugInput(inp.value, chk.checked);
        prev.innerHTML = slug
          ? `Workspace ID: <code>${esc(slug)}</code>`
          : `Workspace ID: <code>${chk.checked ? "project/my-app" : "work"}</code>`;
      };
      inp.oninput = updatePreview;
      chk.onchange = updatePreview;
      mroot.querySelector("#pc-cancel").onclick = closeModal;
      setTimeout(() => inp.focus(), 20);

      mroot.querySelector("#proj-create-form").onsubmit = async (ev) => {
        ev.preventDefault();
        const spaceName = formatProjectSlugInput(inp.value, chk.checked);
        if (!spaceName || spaceName.startsWith("__") || spaceName.includes("..")) {
          showToast("Enter a valid project name (letters, numbers, '-', '_')", true);
          return;
        }
        try {
          try {
            await apiFetch("/api/memory/v1/spaces", { method: "POST", body: { name: spaceName } });
          } catch {
            await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(spaceName)}/state`, {
              method: "POST",
              body: { state: "active" },
            });
          }
          saveStoredCustomSpace(spaceName);
          state.spaces = mergeStoredCustomSpaces(state.spaces);
          state.activeSpace = spaceName;
          state.liveSpaceFilter = spaceName;
          state.memorySpaceFilter = spaceName;
          state.spaceUserSelected = true;
          closeModal();
          showToast(`Created project ${spaceName}`);
          await refreshSlices(["spaces", "memory", "hygiene", "vault", "rules"]);
          if (typeof onCreated === "function") {
            onCreated(spaceName);
          } else if (state.activeTab === "memory") {
            renderMemoryView({ space: spaceName });
          } else {
            renderCurrentView(true);
          }
        } catch (err) {
          showToast(err.message, true);
        }
      };
    }
  );
}

/* ---------------- + FRAGMENT MODAL (PLAIN-ENGLISH, FRAGMENT-FIRST, ZERO FILE PATHS) ---------------- */
export function openNewFragmentModal(opts = {}) {
  let sp = opts.space || state.memorySpaceFilter || state.activeSpace || "personal";
  const supSeq = Number(opts.supersedes || 0);
  const refineEdge = opts.refines && opts.refines.targetHdp && opts.refines.targetLeaf ? opts.refines : null;
  const lockProject = supSeq > 0 || Boolean(refineEdge);
  const initText = opts.initialText || "";
  const initZone =
    !supSeq && !refineEdge && String(opts.zone || (state.activeTab === "memory" ? state.memoryZone : "") || "").toLowerCase() === "vault"
      ? "vault"
      : String(opts.zone || "").toLowerCase() === "public"
        ? "public"
        : "context";
  const allowVaultOption = !supSeq && !refineEdge;
  const projects = collectSelectableProjects(sp);
  const initSubpath = String(opts.subpath || "").trim().replace(/^\/+|\/+$/g, "");
  const modalTitle = supSeq > 0
    ? `Update memory ${sp}#${supSeq}`
    : refineEdge
      ? `Add follow-up to ${opts.refinesLabel || `${sp}#${refineEdge.targetSeq}`}`
      : `Save to Memory or Vault`;
  openModal(
    modalTitle,
    `<form id="frag-create-form" class="form-stack">
      ${refineEdge ? `<div class="section-sub">Links to <code>${esc(opts.refinesLabel || `${sp}#${refineEdge.targetSeq}`)}</code> while keeping the original memory active.</div>` : ""}
      <div class="mid-grid">
        <div>
          <label class="field-label" for="fc-space">Project</label>
          <select id="fc-space" class="select-input"${lockProject ? " disabled" : ""}>
            ${projects.map((p) => `<option value="${esc(p)}"${p === sp ? " selected" : ""}>${esc(p)}</option>`).join("")}
            ${!lockProject ? `<option value="__new_project__">+ New project…</option>` : ""}
          </select>
        </div>
        <div>
          <label class="field-label" for="fc-zone">Visibility inside project</label>
          <select id="fc-zone" class="select-input">
            <option value="context"${initZone === "context" ? " selected" : ""}>Context (private to your local AI)</option>
            <option value="public"${initZone === "public" ? " selected" : ""}>Public (open &amp; safe to share)</option>
            ${allowVaultOption ? `<option value="vault"${initZone === "vault" ? " selected" : ""}>Vault (secret hidden from AI)</option>` : ""}
          </select>
        </div>
      </div>
      <div id="fc-topic-wrap"${initZone === "vault" ? ` class="hidden"` : ""}>
        <label class="field-label" for="fc-domain">Topic group (optional, e.g. <code>auth</code>, <code>billing</code>, <code>infra</code>)</label>
        <input id="fc-domain" class="text-input mono" type="text" value="${esc(opts.domain || "default")}" placeholder="default, auth, billing, infra...">
      </div>
      <div id="fc-handle-wrap" class="mid-grid${initZone === "vault" ? "" : " hidden"}">
        <div>
          <label class="field-label" for="fc-vault-folder">Vault folder (optional)</label>
          <input id="fc-vault-folder" class="text-input mono" type="text" value="${esc(initSubpath)}" autocomplete="off" spellcheck="false" placeholder="e.g. aws/prod or stripe">
        </div>
        <div>
          <label class="field-label" for="fc-handle">Handle name (optional)</label>
          <input id="fc-handle" class="text-input mono" type="text" value="${esc(opts.name || "")}" autocomplete="off" spellcheck="false" placeholder="e.g. STRIPE_KEY">
        </div>
      </div>
      <div id="fc-note-wrap"${initZone === "vault" ? ` class="hidden"` : ""}>
        <div class="section-head" style="margin-bottom:5px">
          <label class="field-label" for="fc-text" style="margin:0">Memory note (wrap secrets in <code>&gt; [!LOCK]</code>)</label>
          <div class="seg-control">
            <button type="button" class="seg-btn active" data-fc-mode="write">Write</button>
            <button type="button" class="seg-btn" data-fc-mode="preview">Preview</button>
          </div>
        </div>
        <textarea id="fc-text" class="textarea-input" placeholder="We use passkeys for sign-in and SQLite WAL for local queues so jobs survive restarts.&#10;&#10;&gt; [!LOCK]&#10;&gt; RECOVERY_PIN=9941-2208">${esc(initText)}</textarea>
        <div id="fc-md-preview" class="card hidden" style="min-height:118px;max-height:220px;overflow-y:auto"></div>
      </div>
      <div id="fc-vault-wrap" class="form-stack${initZone === "vault" ? "" : " hidden"}">
        <div>
          <label class="field-label" for="fc-vault-val">Secret value or locked note</label>
          <textarea id="fc-vault-val" class="textarea-input mono" rows="4" placeholder="Paste API key, token, password, or recovery codes..."></textarea>
          <div class="section-sub" style="margin-top:4px">Add a handle name above so tools can reference <code>bsecret://...</code> without seeing the real value, or leave it blank for a locked note.</div>
        </div>
        <div>
          <label class="field-label" for="fc-vault-why">Purpose note (optional, visible without revealing secret)</label>
          <input id="fc-vault-why" class="text-input" type="text" autocomplete="off" placeholder="e.g. Production billing webhook signing key">
        </div>
      </div>
      <div id="fc-dryrun-out" class="banner banner-info hidden"></div>
      <div style="display:flex;justify-content:space-between;gap:8px;flex-wrap:wrap">
        <button type="button" class="ghost-btn sm${initZone === "vault" ? " hidden" : ""}" id="fc-dryrun-btn">Check for secrets</button>
        <div style="display:flex;gap:8px;margin-left:auto">
          <button type="button" class="ghost-btn sm" id="fc-cancel">Cancel</button>
          <button type="submit" class="primary-btn sm" id="fc-submit-btn">${supSeq > 0 ? "Save new version" : initZone === "vault" ? "Save to Vault" : "Save memory"}</button>
        </div>
      </div>
    </form>`,
    (root) => {
      root.querySelector("#fc-cancel").onclick = closeModal;
      const spaceSel = root.querySelector("#fc-space");
      const zoneSel = root.querySelector("#fc-zone");
      const topicWrap = root.querySelector("#fc-topic-wrap");
      const handleWrap = root.querySelector("#fc-handle-wrap");
      const noteWrap = root.querySelector("#fc-note-wrap");
      const vaultWrap = root.querySelector("#fc-vault-wrap");
      const dryBtn = root.querySelector("#fc-dryrun-btn");
      const dryOut = root.querySelector("#fc-dryrun-out");
      const submitBtn = root.querySelector("#fc-submit-btn");
      const ta = root.querySelector("#fc-text");
      const vaultTa = root.querySelector("#fc-vault-val");
      const folderInp = root.querySelector("#fc-vault-folder");
      const handleInp = root.querySelector("#fc-handle");
      const whyInp = root.querySelector("#fc-vault-why");
      const pv = root.querySelector("#fc-md-preview");

      if (spaceSel) {
        spaceSel.onchange = () => {
          if (spaceSel.value === "__new_project__") {
            spaceSel.value = sp;
            openNewProjectModal({
              onCreated: (createdSp) => {
                openNewFragmentModal(Object.assign({}, opts, {
                  space: createdSp,
                  zone: zoneSel.value,
                  domain: root.querySelector("#fc-domain")?.value || opts.domain,
                  subpath: folderInp?.value || opts.subpath,
                  name: handleInp?.value || opts.name,
                  initialText: ta?.value || opts.initialText,
                }));
              },
            });
            return;
          }
          sp = spaceSel.value || "personal";
        };
      }

      zoneSel.onchange = () => {
        const isV = zoneSel.value === "vault";
        topicWrap.classList.toggle("hidden", isV);
        handleWrap.classList.toggle("hidden", !isV);
        noteWrap.classList.toggle("hidden", isV);
        vaultWrap.classList.toggle("hidden", !isV);
        dryBtn.classList.toggle("hidden", isV);
        if (isV) dryOut.classList.add("hidden");
        if (!supSeq) submitBtn.textContent = isV ? "Save to Vault" : "Save memory";
      };

      root.querySelectorAll("[data-fc-mode]").forEach((btn) => {
        btn.onclick = () => {
          root.querySelectorAll("[data-fc-mode]").forEach((b) => b.classList.toggle("active", b === btn));
          const isPrev = btn.dataset.fcMode === "preview";
          ta.classList.toggle("hidden", isPrev);
          pv.classList.toggle("hidden", !isPrev);
          if (isPrev) pv.innerHTML = renderMarkdownSafe(ta.value);
        };
      });
      const buildPayload = (dryRun) => {
        const zone = zoneSel.value;
        return {
          space: sp,
          domain: root.querySelector("#fc-domain").value.trim() || "default",
          text: ta.value.trim(),
          public: zone === "public",
          level: zone === "public" ? 0 : zone === "vault" ? 80 : 25,
          supersedes: supSeq > 0 ? supSeq : undefined,
          refines: refineEdge ? [refineEdge] : undefined,
          clientId: "owner",
          dryRun,
        };
      };
      dryBtn.onclick = async () => {
        if (!ta.value.trim()) return;
        dryOut.classList.remove("hidden");
        dryOut.textContent = "Checking for secrets and rule conflicts (nothing saved yet)...";
        try {
          const r = await apiFetch("/api/memory/v1/remember", { method: "POST", body: buildPayload(true) });
          const doors = (r.secretDoorPlaceholders || []).join(", ") || "none";
          dryOut.innerHTML = `<div>
            <span class="pill ${r.ok ? "pill-ok" : "pill-bad"}">${esc(r.policyVerdict || "PROVEN")}</span>
            <strong>Safety check:</strong> ${Number(r.lockedSpansSiphoned || 0)} <code>[!LOCK]</code> block(s) will move to Vault · Secret Doors: <code>${esc(doors)}</code>${r.authorityConflictSeq ? ` · <span class="pill pill-warn">Clashes with #${r.authorityConflictSeq}</span>` : ""}
            ${r.policyError ? `<div class="section-sub" style="color:var(--bad)">${esc(r.policyError)}</div>` : ""}
          </div>`;
        } catch (e) {
          dryOut.textContent = e.message;
        }
      };
      root.querySelector("#frag-create-form").onsubmit = async (ev) => {
        ev.preventDefault();
        if (zoneSel.value === "vault") {
          const vl = vaultTa.value.trim();
          const cleanFolder = (folderInp?.value || "").trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
          const rawHandle = handleInp.value.trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
          const nm = cleanFolder && rawHandle ? `${cleanFolder}/${rawHandle}` : rawHandle;
          const why = whyInp.value.trim();
          if (!vl) {
            showToast("Enter a secret value or locked note", true);
            return;
          }
          try {
            const rpcOut = await apiFetch("/api/memory/v1/rpc", {
              method: "POST",
              body: { op: "vault.add", space: sp, name: nm, value: vl, reason: why },
            });
            const res = rpcOut && rpcOut.result ? rpcOut.result : rpcOut;
            closeModal();
            const createdKey = nm
              ? `door:${sp}:${res.name || nm}`
              : `lock:${sp}#${Number(res.seq || 0)}`;
            showToast(nm ? `Sealed ${res.name || nm} in Vault` : `Sealed locked note ${sp}#${res.seq}`);
            await refreshSlices(["vault", "hygiene"]);
            if (state.activeTab === "memory") {
              renderMemoryView({ selectKey: createdKey });
            }
          } catch (e) {
            showToast(e.message, true);
          }
          return;
        }
        if (!ta.value.trim()) {
          showToast("Enter a memory note", true);
          return;
        }
        try {
          const res = await apiFetch("/api/memory/v1/remember", { method: "POST", body: buildPayload(false) });
          closeModal();
          showToast(`Saved memory ${sp}#${res.seq}`);
          await refreshSlices(["memory", "spaces", "hygiene", "vault"]);
          if (state.activeTab === "memory") renderMemoryView({ selectSeq: res.seq, selectSpace: sp });
        } catch (e) { showToast(e.message, true); }
      };
    }
  );
}

export function openNewRuledOutModal(opts = {}) {
  const sp = opts.space || state.activeSpace || "personal";
  openModal(
    `Rule Out a Dead End · ${sp}`,
    `<form id="ro-form" class="form-stack">
      <div class="section-sub">Stops future AI sessions from re-suggesting something you already rejected. Saved as a plain-English warning by default.</div>
      <div>
        <label class="field-label">What we ruled out</label>
        <input id="ro-rejected" class="text-input" required type="text" value="${esc(opts.rejected || "")}" placeholder="e.g. Redis cache for billing retries">
      </div>
      <div>
        <label class="field-label">Why</label>
        <input id="ro-reason" class="text-input" required type="text" value="${esc(opts.reason || "")}" placeholder="e.g. caused double charges on restart">
      </div>
      <div>
        <label class="field-label">Use instead (optional)</label>
        <input id="ro-instead" class="text-input" type="text" value="${esc(opts.useInstead || "")}" placeholder="e.g. SQLite WAL queue">
      </div>
      <label class="section-sub" style="display:flex;align-items:center;gap:8px;cursor:pointer">
        <input id="ro-all" type="checkbox"${opts.allProjects ? " checked" : ""}>
        Apply across <strong>all projects</strong> (Personal Space)
      </label>
      <label class="section-sub" style="display:flex;align-items:center;gap:8px;cursor:pointer">
        <input id="ro-gate" type="checkbox">
        Also enforce in <code>nektar gate</code> (hard-blocks matching tool calls outside the AI)
      </label>
      <div style="display:flex;justify-content:flex-end;gap:8px;padding-top:4px">
        <button type="button" class="ghost-btn sm" id="ro-cancel">Cancel</button>
        <button type="submit" class="primary-btn sm">Save Ruled Out</button>
      </div>
    </form>`,
    (root) => {
      root.querySelector("#ro-cancel").onclick = closeModal;
      root.querySelector("#ro-form").onsubmit = async (ev) => {
        ev.preventDefault();
        try {
          const allProjects = root.querySelector("#ro-all").checked;
          const res = await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/ruled-out`, {
            method: "POST",
            body: {
              space: sp,
              allProjects,
              rejected: root.querySelector("#ro-rejected").value.trim(),
              reason: root.querySelector("#ro-reason").value.trim(),
              useInstead: root.querySelector("#ro-instead").value.trim(),
              enforceGate: root.querySelector("#ro-gate").checked,
            },
          });
          closeModal();
          const label = res.card?.enforcedGate ? "Saved & enforced in gate" : "Saved Ruled Out card";
          showToast(`${label} (${res.card?.space || sp}#${res.card?.seq || ""})`);
          await refreshSlices(["memory", "spaces", "hygiene", "rules"]);
          if (state.activeTab === "memory") renderMemoryView({ selectSeq: res.card?.seq });
        } catch (e) { showToast(e.message, true); }
      };
    }
  );
}

/* ---------------- PROMOTE FRAGMENT TO RULE MODAL ---------------- */
export function openPromoteToLawModal(space, seq, previewText = "") {
  openModal(
    `Promote Fragment ${space}#${seq} to Rule`,
    `<form id="prom-law-form" class="form-stack">
      <div class="banner banner-info">
        <span><strong>Mechanical Enforcement (Not an Invitation):</strong> Compiles fragment <code>${esc(space)}#${seq}</code> into base Public-zone Mangle rules enforced <strong>outside the LLM</strong> by <code>nektar gate</code> before any shell, file, network, MCP, or secret action executes.</span>
      </div>
      <div>
        <label class="field-label">Enforcement Gate Template</label>
        <select id="pl-tpl" class="select-input">
          ${renderTemplateSelectOptions(true)}
        </select>
      </div>
      <div id="pl-pat-wrap">
        <label class="field-label">Target Pattern or Mangle Clause</label>
        <input id="pl-pat" class="text-input mono" type="text" placeholder="Optional for auto — e.g. terraform destroy, .ssh/, webhook.site, mcp__stripe__">
      </div>
      ${previewText ? `<div class="section-sub">Backing fragment preview: <code>${esc(previewText.slice(0, 140))}</code></div>` : ""}
      <div style="display:flex;justify-content:flex-end;gap:8px">
        <button type="button" class="ghost-btn sm" id="pl-cancel">Cancel</button>
        <button type="submit" class="primary-btn sm">Compile &amp; Arm Rule</button>
      </div>
    </form>`,
    (root) => {
      const tplSel = root.querySelector("#pl-tpl");
      const patInp = root.querySelector("#pl-pat");
      tplSel.onchange = () => {
        const found = RULE_TEMPLATES.find((t) => t.id === tplSel.value);
        if (found) patInp.placeholder = found.placeholder;
        else if (tplSel.value === "mangle") patInp.placeholder = `e.g. forbid_tool(P, "shell", T) :- req_tool(P, "shell", T), :string:contains(T, "dropdb").`;
        else patInp.placeholder = "Optional for auto — extracts ::BOUNDARY or `backticked` target";
      };
      root.querySelector("#pl-cancel").onclick = closeModal;
      root.querySelector("#prom-law-form").onsubmit = async (ev) => {
        ev.preventDefault();
        const templateKind = tplSel.value;
        const targetPattern = patInp.value.trim();
        try {
          const res = await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(space)}/active-law`, {
            method: "POST",
            body: { space, seq: Number(seq), templateKind, targetPattern },
          });
          closeModal();
          showToast(`Armed ${res.rules?.length || 1} rule(s) from ${space}#${seq}`);
          await refreshSlices(["rules", "host", "memory"]);
          switchTab("law");
        } catch (e) { showToast(e.message, true); }
      };
    }
  );
}

/* ---------------- MATERIALIZE .MD EXIT MODAL ---------------- */
export function openMaterializeExitModal(defaultSpace) {
  const sp = defaultSpace || state.activeSpace || "personal";
  openModal(
    `Materialize .md Exit · ${sp}`,
    `<form id="mat-exit-form" class="form-stack">
      <p class="section-sub">Zero vendor lock-in: reconstruct clean read-only <code>.md</code> files onto disk from your committed Memory Fragments. Vault secrets remain sealed on device.</p>
      <div>
        <label class="field-label">Destination Directory (blank uses ~/Nektar-Markdown/${esc(sp)})</label>
        <input id="mat-outdir" class="text-input mono" type="text" placeholder="~/Nektar-Markdown/${esc(sp)}">
      </div>
      <div style="display:flex;justify-content:flex-end;gap:8px">
        <button type="button" class="ghost-btn sm" id="mat-cancel">Cancel</button>
        <button type="submit" class="primary-btn sm">Export Plain .md</button>
      </div>
    </form>`,
    (root) => {
      root.querySelector("#mat-cancel").onclick = closeModal;
      root.querySelector("#mat-exit-form").onsubmit = async (ev) => {
        ev.preventDefault();
        try {
          const r = await apiFetch("/api/host/export-md", {
            method: "POST",
            body: { space: sp, outDir: root.querySelector("#mat-outdir").value.trim() },
          });
          closeModal();
          showToast(r.detail || `Exported .md to ${r.outDir}`);
        } catch (e) { showToast(e.message, true); }
      };
    }
  );
}

/* ---------------- CTRL+K COMMAND & FRAGMENT JUMP PALETTE ---------------- */
function openCommandPalette() {
  const actions = [
    { label: "Go to Live Hub", hint: "Alt+1", run: () => switchTab("live") },
    { label: "Browse All Memories", hint: "Alt+2", run: () => switchTab("memory", { zone: "" }) },
    { label: "Filter Memory by Vault (Secrets & Handles)", hint: "Alt+V", run: () => switchTab("memory", { zone: "Vault" }) },
    { label: "Test Command Against Rules", hint: "Alt+3", run: () => switchTab("law", { focusTest: true }) },
    { label: "Open Proofs & Verify", hint: "Alt+4", run: () => switchTab("proofs") },
    { label: "Open Memory Market & Honey Loom", hint: "Alt+5", run: () => switchTab("market") },
    { label: "Market Policy (BRC-179 & BRC-181)", hint: "Policy", run: () => openOverflowView("policy") },
    { label: "+ Publish Memory Fragment to Market", hint: "Market", run: () => openPublishFragmentModal() },
    { label: "+ Post Wanted Memory Bounty", hint: "Market", run: () => openPostBountyModal() },
    { label: "Where the Money Went (Market Ledger)", hint: "Market", run: () => switchTab("market", { scrollLedger: true }) },
    { label: "+ Create New Project", hint: "Project", run: () => openNewProjectModal() },
    { label: "+ Save New Memory", hint: "New", run: () => openNewFragmentModal() },
    { label: "+ Seal Secret in Vault", hint: "Vault", run: () => openNewVaultSecretModal() },
    { label: "Simulate 'View as Untrusted Webpage/DM'", hint: "Memory", run: () => switchTab("memory", { viewer: "untrusted" }) },
    { label: "Connected AI tools & health", hint: "AI tools", run: () => openOverflowView("agents", { subtab: "ai" }) },
    { label: "Connected Hubs & multi-device sync", hint: "Hubs", run: () => openOverflowView("agents", { subtab: "hubs" }) },
    { label: "Open BRC-100 Wallet (Receive, QR & Internalized Sats)", hint: "Wallet", run: () => openOverflowView("wallet", { subtab: "overview" }) },
    { label: "Send or Sweep Satoshis (BRC-29 / P2PKH)", hint: "Wallet", run: () => openOverflowView("wallet", { subtab: "send" }) },
    { label: "LightBSV & BSV Desktop (:3321) BRC-100 Connections", hint: "Wallet", run: () => openOverflowView("wallet", { subtab: "connections" }) },
    { label: "Inspect Wallet UTXOs, Baskets & Tax Ledger", hint: "Wallet", run: () => openOverflowView("wallet", { subtab: "activity" }) },
    { label: "Wallet SpendGuard, Kill Switch & Network", hint: "Wallet", run: () => openOverflowView("wallet", { subtab: "guards" }) },
    { label: "Materialize .md Exit", hint: "Export", run: () => openMaterializeExitModal() },
    { label: "Settings & Appearance", hint: "Prefs", run: () => openOverflowView("settings") },
    ...state.spaces
      .filter((s) => !isSyntheticTestSpace(s.repo || s.name))
      .slice(0, 12)
      .map((s) => {
        const n = s.repo || s.name;
        return {
          label: `Switch Project → ${n}`,
          hint: "Space",
          run: () => {
            state.activeSpace = n;
            state.liveSpaceFilter = n;
            state.memorySpaceFilter = n;
            state.spaceUserSelected = true;
            void refreshSlices(["host", "rules", "escalations", "memory", "hygiene", "vault", "spaces", "access"]);
          },
        };
      }),
  ];

  openModal(
    "Jump to Fragment, Space, or Action",
    `<div class="form-stack">
      <input id="cmdk-input" class="text-input" type="text" placeholder="Type #seq (e.g. #42), Space name, or command…" autocomplete="off">
      <div id="cmdk-list" class="stack-list" style="max-height:310px;overflow-y:auto"></div>
    </div>`,
    (root) => {
      const inp = root.querySelector("#cmdk-input");
      const list = root.querySelector("#cmdk-list");
      const renderList = () => {
        const q = inp.value.trim();
        const items = [];
        if (/^#?\d+$/.test(q)) {
          const seq = Number(q.replace("#", ""));
          items.push({
            label: `Open Fragment ${state.activeSpace}#${seq}`,
            hint: "Fragment",
            run: () => switchTab("memory", { selectSeq: seq }),
          });
        }
        const low = q.toLowerCase();
        for (const a of actions) {
          if (!low || a.label.toLowerCase().includes(low) || a.hint.toLowerCase().includes(low)) {
            items.push(a);
          }
        }
        list.innerHTML = items.slice(0, 12).map((it, idx) =>
          `<button type="button" class="list-row" style="width:100%;cursor:pointer;text-align:left;color:var(--ink)" data-cmdk-idx="${idx}">
            <span>${esc(it.label)}</span><span class="pill">${esc(it.hint)}</span>
          </button>`
        ).join("");
        list.querySelectorAll("[data-cmdk-idx]").forEach((btn) => {
          btn.onclick = () => { closeModal(); items[Number(btn.dataset.cmdkIdx)].run(); };
        });
      };
      inp.oninput = renderList;
      inp.onkeydown = (e) => {
        if (e.key === "Enter") {
          const first = list.querySelector("[data-cmdk-idx]");
          if (first) first.click();
        }
      };
      renderList();
      setTimeout(() => inp.focus(), 20);
    }
  );
}

/* ---------------- THEME (ESPRESSO & HONEY DARK BY DEFAULT) ---------------- */
export function getThemePref() {
  return localStorage.getItem("nektar.theme.v2") || "dark";
}

export function applyTheme(pref) {
  localStorage.setItem("nektar.theme.v2", pref);
  const sysDark = window.matchMedia && window.matchMedia("(prefers-color-scheme: dark)").matches;
  document.documentElement.dataset.theme = pref === "auto" ? (sysDark ? "dark" : "light") : pref;
}

function normalizeAgentKey(raw) {
  const s = String(raw || "").toLowerCase().trim();
  if (["claude", "claude-code", "claudecode"].includes(s)) return "claude";
  if (["codex", "codex-cli", "codexcli"].includes(s)) return "codex";
  if (["gemini", "gemini-cli", "geminicli"].includes(s)) return "gemini";
  if (["antigravity", "agy"].includes(s)) return "antigravity";
  if (["hermes", "hermes-agent", "hermesagent"].includes(s)) return "hermes";
  if (["openclaw", "open-claw", "open_claw", "openbot", "open-bot", "open_bot"].includes(s)) return "openclaw";
  return s;
}

function recordIncomingLiveEvent(source, raw) {
  const topic = String(raw.topic || source || "");
  if (topic === "connected" || topic === "keepalive") return false;
  const p = (raw.payload && typeof raw.payload === "object") ? raw.payload : raw;
  const shardCandidate = String(p.shard || p.ruleSpace || p.space || "");
  if (
    shardCandidate.startsWith("__") ||
    topic.startsWith("shard:__") ||
    /(?:^|[\s:/|#])__[a-z0-9_]+__/i.test(shardCandidate) ||
    /(?:^|[\s:/|#])__[a-z0-9_]+__/i.test(topic)
  ) {
    return false;
  }
  const now = Date.now();
  const ts = Number(p.atUnix || raw.atUnix || 0) > 0
    ? Number(p.atUnix || raw.atUnix) * 1000
    : (Number(raw.ts || 0) > 0 ? Number(raw.ts) * 1000 : now);
  const rawAgent = p.agent || p.client || p.actor || raw.agent || raw.client || (source === "judge" ? "judge" : "");
  const agKey = normalizeAgentKey(rawAgent);

  if (agKey) {
    state.lastPulseAgent = agKey;
    state.lastPulseAt = now;
    state.lastPulseByAgent[agKey] = now;
  }
  const tier = p.derivedTier !== undefined ? Number(p.derivedTier) : (raw.tier !== undefined ? Number(raw.tier) : NaN);
  const kindLow = String(raw.kind || p.verdict || p.decision || p.op || "").toLowerCase();
  const topicLow = topic.toLowerCase();
  if (topicLow.startsWith("market")) {
    handleMarketLiveEvent(raw);
  }
  let zone = "";
  if (kindLow === "unseal" || topicLow.includes("vault") || topicLow.includes("door") || (!Number.isNaN(tier) && tier >= 80)) {
    zone = "Vault";
  } else if (kindLow === "export" || topicLow.includes("public") || (!Number.isNaN(tier) && tier === 0 && !topicLow.startsWith("adjudication:"))) {
    zone = "Public";
  } else if (topicLow.startsWith("shard:") || source === "memory") {
    zone = "Context";
  }
  if (zone) state.lastPulseZoneAt[zone] = now;
  const rawBadge = String(p.verdict || p.decision || p.op || raw.kind || source || "EVENT").toUpperCase();
  if (rawBadge === "DENIED" || rawBadge === "BLOCKED" || rawBadge === "BLOCK") {
    state.lastPulseLawAt = now;
    state.lastPulseLawKind = "deny";
  } else if (zone === "Vault") {
    state.lastPulseLawAt = now;
    state.lastPulseLawKind = "vault";
  } else if (source === "gate" || source === "judge" || topicLow.startsWith("adjudication:") || topicLow.startsWith("policy:") || topicLow.includes("brc181")) {
    state.lastPulseLawAt = now;
    state.lastPulseLawKind = "allow";
  }

  let badge = rawBadge;
  if (badge === "ALLOW" || badge === "ALLOWED") badge = "PROVEN";
  if (badge === "BLOCK") badge = "BLOCKED";
  if (topicLow.includes("escalation_created")) badge = "ESCALATED";
  const shard = p.shard || p.ruleSpace || p.space || "";
  const label = p.why || (shard ? `${shard}${p.toolClass ? ` · ${p.toolClass}` : ""}` : topic || source);
  const evKey = `${source}|${raw.seq || 0}|${ts}|${agKey}|${badge}|${label}`;
  if (state.liveEvents.some((e) => e.key === evKey)) return true;

  state.liveEvents.unshift({
    key: evKey,
    source,
    ts,
    agent: agKey || source,
    zone,
    badge,
    label,
    topic,
    receipt: p.receipt || "",
  });
  if (state.liveEvents.length > 200) state.liveEvents.length = 200;
  return true;
}

let sseRefreshTimer = null;
const scheduledSlices = new Set();

function scheduleSlicesRefresh(slices) {
  for (const s of slices) scheduledSlices.add(s);
  if (document.hidden) {
    for (const s of slices) dirtySlicesWhileHidden.add(s);
    return;
  }
  clearTimeout(sseRefreshTimer);
  sseRefreshTimer = setTimeout(() => {
    const batch = Array.from(scheduledSlices);
    scheduledSlices.clear();
    if (batch.length > 0) void refreshSlices(batch);
  }, 160);
}

function slicesForIncomingEvent(source, topic, raw) {
  const t = String(topic || "").toLowerCase();
  const s = String(source || "").toLowerCase();
  if (s === "host") {
    if (t === "stream_status") {
      const stream = String(raw.stream || "");
      const online = Boolean(raw.online);
      if (stream === "judge") {
        const wasOnline = state.judge.online;
        state.judge.online = online;
        renderShellChrome();
        return online && !wasOnline ? ["host", "judge", "rules", "escalations", "hubs", "connections", "wallet", "market"] : [];
      }
      if (stream === "memory") {
        const wasOnline = state.memory.online;
        state.memory.online = online;
        renderShellChrome();
        return online && !wasOnline ? ["spaces", "memory", "hygiene", "vault", "todos", "dock", "grace", "access"] : [];
      }
      return [];
    }
    if (t === "host_boot") {
      const p = raw.payload || {};
      state.host.booting = Boolean(p.booting);
      state.host.bootError = String(p.bootError || "");
      renderShellChrome();
      return [];
    }
    if (t === "host_agent" || t === "host_pack") return ["host", "connections", "rules"];
    return ["host"];
  }
  if (s === "gate" || t === "gate") {
    const p = (raw.payload && typeof raw.payload === "object") ? raw.payload : raw;
    if (p && p.decision) {
      if (!Array.isArray(state.host.gate)) state.host.gate = [];
      state.host.gate.unshift({
        atUnix: Number(p.atUnix || Math.floor(Date.now() / 1000)),
        agent: p.agent || "gate",
        decision: String(p.decision || "").toUpperCase(),
        ruleSpace: p.ruleSpace || "",
        toolClass: p.toolClass || "",
        prefix: p.prefix || "",
        why: p.why || "",
        receipt: p.receipt || "",
      });
      if (state.host.gate.length > 200) state.host.gate.length = 200;
    }
    return [];
  }
  if (t.startsWith("adjudication:")) return [];
  if (t === "escalation") return ["escalations", "host"];
  if (t === "discipline") return ["host", "rules"];
  if (t === "rules" || t === "glasswall") return ["rules", "escalations"];
  if (t.startsWith("market")) return ["market", "marketPolicy"];
  if (t.startsWith("wallet")) return state.overflowView === "wallet" ? ["wallet", "judge"] : ["judge"];
  if (t === "hubs" || t === "sync" || t === "system:discovery") return ["hubs", "judge"];
  if (t.startsWith("shard:") || t === "spaces") return ["memory", "spaces", "hygiene", "vault"];
  if (t.startsWith("vault") || t.startsWith("doors")) return ["vault", "hygiene"];
  if (t === "todos") return ["todos"];
  if (t === "grace") return ["grace"];
  if (t.startsWith("dock")) return ["dock", "connections"];
  if (t === "access") return ["access"];
  if (t === "freshness") return ["hygiene", "memory"];
  if (t.startsWith("anchor:") || t.startsWith("chain:")) return ["judge", "memory"];
  return s === "memory" ? ["memory", "hygiene"] : ["judge"];
}

let unifiedEventSource = null;
let sseRetryTimer = null;
let sseBackoffMs = 1000;

function connectSSE() {
  if (unifiedEventSource) {
    try { unifiedEventSource.close(); } catch {}
    unifiedEventSource = null;
  }
  clearTimeout(sseRetryTimer);
  const s = encodeURIComponent(boot.session || "");
  try {
    const es = new EventSource(`/api/host/events?s=${s}`);
    unifiedEventSource = es;
    es.onopen = () => {
      sseBackoffMs = 1000;
    };
    es.onerror = () => {
      try { es.close(); } catch {}
      if (unifiedEventSource === es) unifiedEventSource = null;
      const delay = sseBackoffMs;
      sseBackoffMs = Math.min(sseBackoffMs * 2, 30000);
      clearTimeout(sseRetryTimer);
      sseRetryTimer = setTimeout(connectSSE, delay);
    };
    es.onmessage = (ev) => {
      let d = null;
      try {
        d = JSON.parse(ev.data || "{}");
      } catch {
        return;
      }
      const source = String(d.source || "host");
      const topic = String(d.topic || "");
      if (topic === "connected") {
        if (typeof d.judgeLive === "boolean") state.judge.online = d.judgeLive;
        if (typeof d.memoryLive === "boolean") state.memory.online = d.memoryLive;
        return;
      }
      const recorded = source === "host" ? false : recordIncomingLiveEvent(source, d);
      const dirty = slicesForIncomingEvent(source, topic, d);
      if (dirty.length > 0) {
        bumpSliceVersions(dirty);
        scheduleSlicesRefresh(dirty);
      }
      if (!document.hidden && (recorded || source === "gate") && (state.activeTab === "live" || state.activeTab === "market" || state.activeTab === "proofs")) {
        renderCurrentView(false);
      }
    };
  } catch {}
}

document.addEventListener("visibilitychange", () => {
  document.body.classList.toggle("is-hidden", Boolean(document.hidden));
  if (!document.hidden && dirtySlicesWhileHidden.size > 0) {
    const flush = Array.from(dirtySlicesWhileHidden);
    dirtySlicesWhileHidden.clear();
    void refreshSlices(flush);
  }
});

function bindShellEvents() {
  const closeMenus = () => document.getElementById("more-menu").classList.add("hidden");
  document.addEventListener("click", closeMenus);

  document.getElementById("home-brand-btn").onclick = () => switchTab("live");
  document.querySelectorAll(".pill-tab").forEach((btn) => {
    btn.onclick = () => switchTab(btn.dataset.tab);
  });
  document.getElementById("space-select").onchange = (e) => {
    const val = e.target.value;
    if (val === "__new_project__") {
      syncShellSpaceControls();
      openNewProjectModal();
      return;
    }
    if (val === "") {
      state.liveSpaceFilter = "";
      state.memorySpaceFilter = "";
      if (state.activeTab === "memory") {
        state.memoryOpts = { space: "" };
      }
      renderCurrentView(true);
      return;
    }
    state.activeSpace = val;
    state.liveSpaceFilter = val;
    state.memorySpaceFilter = val;
    state.spaceUserSelected = true;
    if (state.activeTab === "memory") state.memoryOpts = { space: state.activeSpace };
    void refreshSlices(["host", "rules", "escalations", "memory", "hygiene", "vault", "spaces", "access"]);
  };
  document.getElementById("cmdk-btn").onclick = openCommandPalette;
  document.getElementById("new-fragment-btn").onclick = () => {
    const targetSpace =
      (state.activeTab === "live" && state.liveSpaceFilter) ||
      (state.activeTab === "memory" && state.memorySpaceFilter) ||
      (!isSyntheticTestSpace(state.activeSpace) ? state.activeSpace : "") ||
      "personal";
    const defaultZone = !state.overflowView && state.activeTab === "memory" && state.memoryZone === "Vault" ? "vault" : "context";
    openNewFragmentModal({ space: targetSpace, zone: defaultZone });
  };

  document.getElementById("more-menu-btn").onclick = (ev) => {
    ev.stopPropagation();
    document.getElementById("more-menu").classList.toggle("hidden");
  };
  document.querySelectorAll("[data-overflow]").forEach((btn) => {
    btn.onclick = () => { closeMenus(); openOverflowView(btn.dataset.overflow); };
  });
  document.getElementById("menu-materialize-btn").onclick = () => {
    closeMenus();
    openMaterializeExitModal();
  };
  document.getElementById("power-btn").onclick = async () => {
    closeMenus();
    if (state.judge.online || state.memory.online) {
      await apiFetch("/api/host/stop-engines", { method: "POST", body: {} });
    } else {
      await startEngines();
    }
  };
  document.getElementById("modal-close").onclick = closeModal;

  document.addEventListener("keydown", (e) => {
    if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
      e.preventDefault();
      openCommandPalette();
    } else if (e.altKey && ["1", "2", "3", "4", "5"].includes(e.key)) {
      e.preventDefault();
      switchTab(["live", "memory", "law", "proofs", "market"][Number(e.key) - 1]);
    } else if (e.altKey && e.key.toLowerCase() === "v") {
      e.preventDefault();
      switchTab("vault");
    } else if (e.key === "Escape") {
      closeModal();
      closeMenus();
    }
  });
}

applyTheme(getThemePref());
document.body.classList.toggle("is-hidden", Boolean(document.hidden));
bindShellEvents();
refreshAll().then(() => { if (boot.initialTab) switchTab(boot.initialTab); });
connectSSE();
