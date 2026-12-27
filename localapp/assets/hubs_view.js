import {
  state,
  esc,
  formatAge,
  apiFetch,
  showToast,
  openModal,
  closeModal,
  refreshSlices,
  isSyntheticTestSpace,
} from "./app.js";

const hubsState = {
  expandedUrls: new Set(),
  testingAll: false,
  testingUrl: "",
  syncingUrl: "",
  joining: false,
  joinDraft: "",
  canaryByUrl: {},
  parityOk: true,
  parityNote: "",
  syncOpen: false,
  localHubOpen: false,
  latestPairToken: "",
  syncJoinDraft: "",
  syncBusy: false,
  localHubBusy: false,
  localPortDraft: "18421",
  localDomainDraft: "",
  modEntryDraft: "",
  modReasonDraft: "",
  modTombstone: false,
  modBlind: false,
};

function normHubURL(raw) {
  let s = String(raw || "").trim();
  if (!s) return "";
  if (!/^https?:\/\//i.test(s)) {
    const isLocal = /^(localhost|127\.0\.0\.1|\[::1\])(:\d+)?(\/|$)/i.test(s);
    s = `${isLocal ? "http" : "https"}://${s}`;
  }
  return s.replace(/\/+$/, "");
}

function cleanHubHostLabel(rawUrl) {
  const s = String(rawUrl || "").trim();
  try {
    const u = new URL(normHubURL(s));
    return u.host || s;
  } catch {
    return s.replace(/^https?:\/\//i, "").replace(/\/+$/, "");
  }
}

function friendlySyncTransport(mode) {
  const low = String(mode || "auto").toLowerCase();
  if (low === "p2p") return "Direct P2P only";
  if (low === "ring") return "Hub relay";
  if (low === "blogs") return "On-chain anchored log";
  return "Auto (Direct P2P + Hub fallback)";
}

async function copyTextSafe(txt) {
  if (!txt) return;
  try {
    await navigator.clipboard.writeText(txt);
    showToast("Copied to clipboard");
  } catch {
    showToast("Clipboard unavailable", true);
  }
}

function mergeHubEntries(dirHubs, telHubs) {
  const byUrl = new Map();
  const upsert = (raw) => {
    if (!raw || !raw.url) return;
    const key = normHubURL(raw.url).toLowerCase();
    if (!key) return;
    const cur = byUrl.get(key) || {
      url: normHubURL(raw.url),
      name: "",
      connected: false,
      reachable: false,
      latencyMs: 0,
      peersCount: 0,
      topics: [],
      gaspLagSec: 0,
      lastSyncAt: 0,
    };
    if (raw.name && !cur.name) cur.name = String(raw.name);
    if (raw.connected) cur.connected = true;
    if (raw.reachable || raw.status === "online" || raw.status === "connected") cur.reachable = true;
    if (Number(raw.latencyMs || 0) > 0) cur.latencyMs = Number(raw.latencyMs);
    if (Number(raw.peersCount || 0) > 0) cur.peersCount = Number(raw.peersCount);
    if (Array.isArray(raw.topics) && raw.topics.length > cur.topics.length) cur.topics = raw.topics;
    if (Number(raw.gaspLagSec || 0) > 0) cur.gaspLagSec = Number(raw.gaspLagSec);
    if (Number(raw.lastSyncAt || 0) > 0) cur.lastSyncAt = Number(raw.lastSyncAt);
    byUrl.set(key, cur);
  };

  for (const h of dirHubs || []) upsert(h);
  for (const h of telHubs || []) upsert(h);

  const list = Array.from(byUrl.values());
  list.sort((a, b) => {
    if (a.connected !== b.connected) return a.connected ? -1 : 1;
    if (a.reachable !== b.reachable) return a.reachable ? -1 : 1;
    return cleanHubHostLabel(a.url).localeCompare(cleanHubHostLabel(b.url));
  });
  return list;
}

export async function renderHubsInsideAgents(root, shell) {
  if (!root.querySelector('[data-hubs-root="1"]')) {
    root.innerHTML = `
      <div class="ag-page-stack" data-hubs-loading="1">
        ${shell.renderTopBarHTML()}
        <section class="card ag-main-card">
          <div class="ag-head">
            <div class="ag-head-copy">
              <h2 class="ag-title">Connected Hubs</h2>
              <p class="ag-subtitle">Loading Hub connections and multi-device sync...</p>
            </div>
          </div>
        </section>
      </div>`;
    shell.bindTopBarEvents(root);
  }
  const [hubsRes, telRes, syncRes, localHubRes, modRes] = await Promise.all([
    apiFetch("/api/judge/v1/hubs").catch(() => ({ hubs: [] })),
    apiFetch("/api/judge/v1/telemetry").catch(() => ({ hubs: [] })),
    apiFetch("/api/judge/v1/sync/status").catch(() => ({ paired: false, status: {} })),
    apiFetch("/api/host/local-hub", { method: "POST", body: { op: "status" } }).catch(() => ({ running: false, port: "18421" })),
    apiFetch("/api/host/hub-moderate", { method: "POST", body: { op: "list" } }).catch(() => ({ rules: [] })),
  ]);

  const hubs = mergeHubEntries(hubsRes?.hubs, telRes?.hubs);
  const connectedCount = hubs.filter((h) => h.connected).length;
  state.hubsSummary = { connectedCount, totalCount: hubs.length, hubs };

  const syncSt = (syncRes && syncRes.status) || {};
  const isPaired = Boolean(syncRes?.paired || syncSt.paired);
  const localHub = localHubRes || { running: false, port: "18421", url: "http://127.0.0.1:18421" };
  if (localHub.port && hubsState.localPortDraft === "18421") {
    hubsState.localPortDraft = String(localHub.port);
  }
  const modRules = Array.isArray(modRes?.rules) ? modRes.rules : [];
  const isOffline = Boolean(state.host.offline);
  const testingAny = hubsState.testingAll || Boolean(hubsState.testingUrl);

  const summaryParts = [];
  if (isOffline) {
    summaryParts.push("Paused while Offline Mode is on");
  } else if (connectedCount > 0) {
    summaryParts.push(`${connectedCount} connected`);
  } else if (hubs.length > 0) {
    summaryParts.push(`${hubs.length} available`);
  } else {
    summaryParts.push("No Hubs connected");
  }
  if (!hubsState.parityOk && hubsState.parityNote) {
    summaryParts.push("Topic count mismatch noticed");
  }

  const hubRowsHTML = hubs.length
    ? `<div class="ag-list" role="list">
        ${hubs
          .map((h) => {
            const key = h.url.toLowerCase();
            const canary = hubsState.canaryByUrl[key] || null;
            const isTestingThis = hubsState.testingAll || hubsState.testingUrl === h.url;
            const isSyncingThis = hubsState.syncingUrl === h.url;
            const canaryFailed = Boolean(canary && (!canary.readyOk || !canary.manifestOk || !canary.lookupOk));
            const isAttention = Boolean(h.connected && !isOffline && (!h.reachable || canaryFailed));
            const isOpen = isAttention || hubsState.expandedUrls.has(key);

            const dotCls = isOffline
              ? "is-off"
              : isAttention
                ? "is-repair"
                : h.connected
                  ? (canary && !canaryFailed ? "is-verified" : h.reachable ? "is-verified" : "is-configured")
                  : h.reachable
                    ? "is-configured"
                    : "is-off";

            const rtt = Number((canary && canary.latencyMs) || h.latencyMs || 0);
            let statusText = h.connected ? "Connected" : "Available";
            if (isTestingThis) {
              statusText = "Testing...";
            } else if (isSyncingThis) {
              statusText = "Syncing...";
            } else if (isOffline) {
              statusText = h.connected ? "Paused (Offline Mode)" : "Available";
            } else if (canary && !canaryFailed && h.connected) {
              statusText = rtt > 0 ? `Verified · ${rtt}ms` : "Verified";
            } else if (isAttention) {
              statusText = canary?.errors?.[0] || "Unreachable";
            } else if (h.connected && rtt > 0) {
              statusText = `Connected · ${rtt}ms`;
            } else if (!h.connected && h.reachable && rtt > 0) {
              statusText = `Available · ${rtt}ms`;
            }

            const checkLines = [];
            checkLines.push(
              `<div class="ag-check-line is-ok"><span class="ag-check-icon">•</span><span class="ag-check-name">Origin</span><span class="ag-check-copy mono">${esc(h.url)}</span></div>`
            );
            if (canary) {
              const readyOk = Boolean(canary.readyOk && canary.manifestOk);
              checkLines.push(
                `<div class="ag-check-line ${readyOk ? "is-ok" : "is-bad"}"><span class="ag-check-icon">${readyOk ? "✓" : "×"}</span><span class="ag-check-name">Health &amp; manifest</span><span class="ag-check-copy">${readyOk ? `Ready${canary.topicCount ? ` · ${canary.topicCount} topics` : ""}` : esc((canary.errors || []).join(", ") || "Check failed")}</span></div>`
              );
              checkLines.push(
                `<div class="ag-check-line ${canary.lookupOk ? "is-ok" : "is-bad"}"><span class="ag-check-icon">${canary.lookupOk ? "✓" : "×"}</span><span class="ag-check-name">Lookup check</span><span class="ag-check-copy">${canary.lookupOk ? `Responding (${Number(canary.latencyMs || 0)}ms · p95 ${Number(canary.lookupP95Ms || 0)}ms)` : "Lookup did not respond"}</span></div>`
              );
            } else {
              const topicCount = Array.isArray(h.topics) ? h.topics.length : 0;
              const reachCopy = [
                h.reachable ? "Reachable" : "Not probed yet",
                topicCount > 0 ? `${topicCount} topics` : "",
                h.peersCount > 0 ? `${h.peersCount} peers` : "",
              ]
                .filter(Boolean)
                .join(" · ");
              checkLines.push(
                `<div class="ag-check-line ${h.reachable ? "is-ok" : ""}"><span class="ag-check-icon">${h.reachable ? "✓" : "•"}</span><span class="ag-check-name">Status</span><span class="ag-check-copy">${esc(reachCopy)}</span></div>`
              );
            }
            if (h.lastSyncAt > 0 || h.gaspLagSec > 0) {
              const syncBits = [];
              if (h.lastSyncAt > 0) syncBits.push(`Synced ${formatAge(h.lastSyncAt)} ago`);
              if (h.gaspLagSec > 0) syncBits.push(`${h.gaspLagSec}s lag`);
              checkLines.push(
                `<div class="ag-check-line is-ok"><span class="ag-check-icon">✓</span><span class="ag-check-name">Overlay sync</span><span class="ag-check-copy">${esc(syncBits.join(" · "))}</span></div>`
              );
            }

            return `<div class="ag-row${isAttention ? " is-broken" : ""}${isOpen ? " is-open" : ""}" role="listitem">
              <div class="ag-row-main">
                <div class="ag-row-ident">
                  <span class="live-ai-dot ${dotCls}" aria-hidden="true"></span>
                  <div class="ag-row-inline">
                    <span class="ag-row-name">${esc(cleanHubHostLabel(h.url))}</span>
                    <span class="ag-row-status${isAttention ? " is-bad" : ""}">${esc(statusText)}</span>
                  </div>
                </div>
                <div class="ag-row-controls">
                  <button type="button" class="ag-details-btn" data-toggle-hub="${esc(key)}" aria-expanded="${isOpen ? "true" : "false"}">${isOpen ? "Hide" : "Details"}</button>
                  <button type="button" class="rx-switch${h.connected ? " is-on" : ""}" role="switch" aria-checked="${h.connected ? "true" : "false"}" aria-label="${h.connected ? "Disconnect" : "Connect"} ${esc(cleanHubHostLabel(h.url))}" title="${h.connected ? "Connected - click to disconnect" : "Click to connect"}" data-switch-hub="${esc(h.url)}" data-switch-next="${h.connected ? "0" : "1"}"${testingAny ? " disabled" : ""}><span class="rx-switch-knob"></span></button>
                </div>
              </div>
              ${
                isOpen
                  ? `<div class="ag-row-drawer">
                      <div class="ag-drawer-checks">${checkLines.join("")}</div>
                      <div class="ag-drawer-actions">
                        <button type="button" class="ghost-btn sm" data-test-hub="${esc(h.url)}"${testingAny ? " disabled" : ""}>${isTestingThis ? "Testing..." : "Test Hub"}</button>
                        ${h.connected ? `<button type="button" class="ghost-btn sm" data-sync-hub="${esc(h.url)}"${isSyncingThis ? " disabled" : ""}>${isSyncingThis ? "Syncing..." : "Sync Hub"}</button>` : ""}
                        <button type="button" class="ghost-btn sm" data-token-hub="${esc(h.url)}">Admin token...</button>
                      </div>
                    </div>`
                  : ""
              }
            </div>`;
          })
          .join("")}
      </div>`
    : `<div class="empty-quiet" style="padding:16px 2px 4px">No Hubs configured yet. Paste a Hub URL above (such as <code>https://overlay.nektar.run</code>) to connect.</div>`;

  // 2. Multi-device E2E Sync card (`nektar sync`)
  const devices = Array.isArray(syncSt.devices) ? syncSt.devices.filter((d) => !d.revoked) : [];
  const syncSummaryMeta = isPaired
    ? `${Math.max(devices.length, 1)} ${Math.max(devices.length, 1) === 1 ? "device" : "devices"} · ${friendlySyncTransport(syncSt.transport)}${syncSt.lastPushAt ? ` · Synced ${formatAge(syncSt.lastPushAt)} ago` : ""}`
    : "Not paired · Sync memories and rules across your computers (end-to-end encrypted)";
  const syncAutoOpen = isPaired || Boolean(hubsState.latestPairToken) || hubsState.syncOpen;

  const pairBannerHTML = hubsState.latestPairToken
    ? `<div class="hub-pair-box">
        <div class="hub-pair-head">
          <strong>One-time pairing code (valid 10 minutes)</strong>
          <button type="button" class="primary-btn sm" id="hub-copy-pair">Copy code</button>
        </div>
        <div class="hub-pair-code mono">${esc(hubsState.latestPairToken)}</div>
        <div class="section-sub">Paste this code under <strong>Join with code</strong> on your second computer, or run <code>nektar sync join ${esc(hubsState.latestPairToken)}</code>.</div>
      </div>`
    : "";

  const devicesListHTML = devices.length
    ? `<div class="ag-list">
        ${devices
          .map((d) => {
            const devId = String(d.deviceId || d.id || d.pubHex || "");
            const isLocal = devId && syncSt.localDeviceId && devId === syncSt.localDeviceId;
            const lbl = d.label || (isLocal ? "This computer" : `Device ${devId.slice(0, 8)}`);
            return `<div class="ag-row">
              <div class="ag-row-main" style="padding:10px 2px">
                <div class="ag-row-ident">
                  <span class="live-ai-dot is-verified" aria-hidden="true"></span>
                  <div class="ag-row-inline">
                    <span class="ag-row-name">${esc(lbl)}</span>
                    <span class="ag-row-status">${isLocal ? "This computer" : "Paired"}</span>
                  </div>
                </div>
                <div class="ag-row-controls">
                  ${!isLocal && devId ? `<button type="button" class="ghost-btn danger-subtle sm" data-revoke-dev="${esc(devId)}">Revoke</button>` : ""}
                </div>
              </div>
            </div>`;
          })
          .join("")}
      </div>`
    : "";

  const curTransport = String(syncSt.transport || "auto").toLowerCase();

  // 3. Self-hosted Hub & Moderation card (`nektar hub up|down|status|logs|moderate`)
  const localRunning = Boolean(localHub.running);
  const localUrl = String(localHub.url || `http://127.0.0.1:${hubsState.localPortDraft || "18421"}`);
  const localAlreadyJoined = hubs.some((h) => h.connected && normHubURL(h.url).toLowerCase() === normHubURL(localUrl).toLowerCase());
  const localOpen = localRunning || modRules.length > 0 || hubsState.localHubOpen;

  const modRowsHTML = modRules.length
    ? `<div class="ag-list">
        ${modRules
          .map(
            (r) => `<div class="ag-row">
              <div class="ag-row-main" style="padding:9px 2px">
                <div class="ag-row-inline">
                  <span class="mono" style="font-size:13px;color:var(--ink)">${esc(r.entry || r.Entry || "")}</span>
                  <span class="ag-row-status">${esc(r.reason || r.Reason || "")}</span>
                </div>
                <button type="button" class="ghost-btn sm" data-unblock-entry="${esc(r.entry || r.Entry || "")}">Unblock</button>
              </div>
            </div>`
          )
          .join("")}
      </div>`
    : "";

  root.innerHTML = `
    <div class="ag-page-stack" data-hubs-root="1">
      ${shell.renderTopBarHTML(connectedCount)}

      <section class="card ag-main-card">
        <div class="ag-head">
          <div class="ag-head-copy">
            <h2 class="ag-title">Connected Hubs</h2>
            <p class="ag-subtitle">Relay encrypted sync and 32-byte timestamps without seeing your plaintext notes. <span class="ag-summary-count num">${esc(summaryParts.join(" · "))}</span></p>
          </div>
          <div class="ag-head-actions">
            ${isOffline ? `<button id="hub-go-online" class="primary-btn sm" type="button">Go online</button>` : ""}
            <button id="hub-test-all" class="ghost-btn sm" type="button"${testingAny || !hubs.length ? " disabled" : ""}>${hubsState.testingAll ? "Testing..." : "Test all"}</button>
          </div>
        </div>

        <form id="hub-join-form" class="hub-join-bar">
          <input id="hub-join-in" class="text-input" type="text" value="${esc(hubsState.joinDraft)}" placeholder="Connect a Hub domain or URL (e.g. https://overlay.nektar.run or http://127.0.0.1:18421)" autocomplete="off">
          <button class="primary-btn sm" type="submit"${hubsState.joining ? " disabled" : ""}>${hubsState.joining ? "Connecting..." : "Connect Hub"}</button>
        </form>

        ${hubRowsHTML}
      </section>

      <details class="card ag-health-card" id="hub-sync-card"${syncAutoOpen ? " open" : ""}>
        <summary class="ag-health-summary">
          <div class="ag-health-lead">
            <span class="live-ai-dot ${isPaired ? "is-verified" : "is-off"}" aria-hidden="true"></span>
            <span class="ag-health-title">Multi-device sync</span>
            <span class="ag-health-meta num">${esc(syncSummaryMeta)}</span>
          </div>
          <span class="ag-more-hint">${isPaired ? "Manage" : "Set up"}</span>
        </summary>
        <div class="hub-subcard-body">
          ${pairBannerHTML}
          <div class="hub-sync-actions">
            <button type="button" class="ghost-btn sm" id="hub-pair-btn"${hubsState.syncBusy ? " disabled" : ""}>Pair another computer...</button>
            ${isPaired ? `<button type="button" class="ghost-btn sm" id="hub-sync-now"${hubsState.syncBusy ? " disabled" : ""}>Sync now</button>` : ""}
            <button type="button" class="ghost-btn sm" id="hub-sync-projects">Synced projects...</button>
            <select id="hub-sync-mode" class="select-input hub-mode-select" aria-label="Sync transport mode">
              <option value="auto"${curTransport === "auto" || !curTransport ? " selected" : ""}>Auto (Direct P2P + Hub fallback)</option>
              <option value="p2p"${curTransport === "p2p" ? " selected" : ""}>Direct P2P only</option>
              <option value="ring"${curTransport === "ring" ? " selected" : ""}>Hub relay</option>
              <option value="blogs"${curTransport === "blogs" ? " selected" : ""}>On-chain anchored log</option>
            </select>
          </div>
          <form id="hub-sync-join-form" class="hub-join-bar">
            <input id="hub-sync-join-in" class="text-input mono" type="text" value="${esc(hubsState.syncJoinDraft)}" placeholder="Join with a nektarsync1.* pairing code from another computer" autocomplete="off">
            <button class="ghost-btn sm" type="submit"${hubsState.syncBusy ? " disabled" : ""}>Join</button>
          </form>
          ${syncSt.lastError ? `<div class="ag-row-status is-bad">${esc(syncSt.lastError)}</div>` : ""}
          ${devicesListHTML}
        </div>
      </details>

      <details class="card ag-health-card" id="hub-local-card"${localOpen ? " open" : ""}>
        <summary class="ag-health-summary">
          <div class="ag-health-lead">
            <span class="live-ai-dot ${localRunning ? "is-verified" : "is-off"}" aria-hidden="true"></span>
            <span class="ag-health-title">Self-hosted Hub</span>
            <span class="ag-health-meta num">${localRunning ? `Running on :${esc(localHub.port || "18421")}` : "Run or moderate a zero-Docker Hub on this computer"}</span>
          </div>
          <span class="ag-more-hint">Inspect</span>
        </summary>
        <div class="hub-subcard-body">
          ${
            localRunning
              ? `<div class="hub-local-running">
                  <span class="ag-row-status">Local Hub active at <code class="mono">${esc(localUrl)}</code></span>
                  <div class="hub-sync-actions">
                    ${!localAlreadyJoined ? `<button type="button" class="primary-btn sm" id="hub-connect-local">Connect this Hub</button>` : ""}
                    <button type="button" class="ghost-btn sm" id="hub-local-logs">View logs</button>
                    <button type="button" class="ghost-btn danger-subtle sm" id="hub-local-down"${hubsState.localHubBusy ? " disabled" : ""}>${hubsState.localHubBusy ? "Stopping..." : "Stop Hub"}</button>
                  </div>
                </div>`
              : `<form id="hub-local-up-form" class="hub-join-bar">
                  <input id="hub-local-port" class="text-input mono" style="max-width:120px" type="text" value="${esc(hubsState.localPortDraft)}" placeholder="18421" aria-label="Local Hub port">
                  <input id="hub-local-domain" class="text-input" type="text" value="${esc(hubsState.localDomainDraft)}" placeholder="Optional public domain (leave blank for local :18421)">
                  <button class="ghost-btn sm" type="submit"${hubsState.localHubBusy ? " disabled" : ""}>${hubsState.localHubBusy ? "Starting..." : "Start local Hub"}</button>
                </form>`
          }
          <div class="hub-mod-sec">
            <div class="section-sub" style="margin-bottom:6px"><strong>Moderation blocklist</strong> (<code>nektar hub moderate</code>)</div>
            <form id="hub-mod-form" class="hub-join-bar">
              <input id="hub-mod-entry" class="text-input mono" type="text" value="${esc(hubsState.modEntryDraft)}" placeholder="Identifier to block (e.g. txid:... or pubkey:...)">
              <label class="hub-check-inline"><input id="hub-mod-tomb" type="checkbox"${hubsState.modTombstone ? " checked" : ""}> Tombstone</label>
              <button class="ghost-btn sm" type="submit">Block</button>
            </form>
            ${modRowsHTML}
          </div>
        </div>
      </details>
    </div>`;

  shell.bindTopBarEvents(root);
  bindHubsViewEvents(root, shell, hubs, syncSt, localUrl);
}

function bindHubsViewEvents(root, shell, hubs, syncSt, localUrl) {
  const rerender = () => void renderHubsInsideAgents(root, shell);

  const syncCard = root.querySelector("#hub-sync-card");
  if (syncCard) syncCard.ontoggle = () => { hubsState.syncOpen = syncCard.open; };

  const localCard = root.querySelector("#hub-local-card");
  if (localCard) localCard.ontoggle = () => { hubsState.localHubOpen = localCard.open; };

  const goOnlineBtn = root.querySelector("#hub-go-online");
  if (goOnlineBtn) {
    goOnlineBtn.onclick = async () => {
      try {
        const r = await apiFetch("/api/host/mode", { method: "POST", body: { mode: "Offline", arg: "online" } });
        showToast(r.detail || "Online mode resumed");
        await refreshSlices(["hubs", "judge", "host"]);
        rerender();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const runCanaryForUrls = async (urls, singleUrl = "") => {
    if (!urls.length) return;
    if (singleUrl) {
      hubsState.testingUrl = singleUrl;
      hubsState.expandedUrls.add(singleUrl.toLowerCase());
    } else {
      hubsState.testingAll = true;
    }
    rerender();
    try {
      const [canaryRes] = await Promise.all([
        apiFetch("/api/host/hub-canary", { method: "POST", body: { hubs: urls.join(",") } }).catch(() => null),
        apiFetch("/api/judge/v1/hubs/probe", { method: "POST", body: {} }).catch(() => null),
      ]);
      if (canaryRes && Array.isArray(canaryRes.hubs)) {
        for (const h of canaryRes.hubs) {
          if (h && h.url) {
            hubsState.canaryByUrl[normHubURL(h.url).toLowerCase()] = h;
          }
        }
        hubsState.parityOk = canaryRes.parityOk !== false;
        hubsState.parityNote = String(canaryRes.parityNote || "");
        showToast(canaryRes.ok ? "Hub health & lookup verified" : "One or more Hub checks need attention", !canaryRes.ok);
      } else {
        showToast("Refreshed Hub status");
      }
    } catch (e) {
      showToast(e.message, true);
    } finally {
      hubsState.testingAll = false;
      hubsState.testingUrl = "";
      rerender();
    }
  };

  const testAllBtn = root.querySelector("#hub-test-all");
  if (testAllBtn) {
    testAllBtn.onclick = () => {
      const targets = hubs.filter((h) => h.connected).map((h) => h.url);
      void runCanaryForUrls(targets.length ? targets : hubs.map((h) => h.url));
    };
  }

  const joinForm = root.querySelector("#hub-join-form");
  const joinIn = root.querySelector("#hub-join-in");
  if (joinIn) {
    joinIn.oninput = () => { hubsState.joinDraft = joinIn.value; };
  }
  if (joinForm) {
    joinForm.onsubmit = async (ev) => {
      ev.preventDefault();
      const target = normHubURL(joinIn ? joinIn.value : "");
      if (!target) return;
      hubsState.joining = true;
      rerender();
      try {
        const res = await apiFetch("/api/judge/v1/hubs", { method: "POST", body: { url: target, host: target } });
        hubsState.joinDraft = "";
        showToast(`Connected ${cleanHubHostLabel(res.url || target)}`);
        await refreshSlices(["hubs", "judge", "host"]);
      } catch (e) {
        showToast(e.message, true);
      } finally {
        hubsState.joining = false;
        rerender();
      }
    };
  }

  root.querySelectorAll("[data-toggle-hub]").forEach((btn) => {
    btn.onclick = () => {
      const key = btn.dataset.toggleHub;
      if (hubsState.expandedUrls.has(key)) hubsState.expandedUrls.delete(key);
      else hubsState.expandedUrls.add(key);
      rerender();
    };
  });

  root.querySelectorAll("[data-switch-hub]").forEach((btn) => {
    btn.onclick = async () => {
      const u = btn.dataset.switchHub;
      const shouldJoin = btn.dataset.switchNext === "1";
      try {
        if (shouldJoin) {
          await apiFetch("/api/judge/v1/hubs", { method: "POST", body: { url: u, host: u } });
          showToast(`Connected ${cleanHubHostLabel(u)}`);
        } else {
          await apiFetch(`/api/judge/v1/hubs?url=${encodeURIComponent(u)}`, { method: "DELETE", body: { url: u, host: u } });
          showToast(`Disconnected ${cleanHubHostLabel(u)}`);
        }
        await refreshSlices(["hubs", "judge", "host"]);
        rerender();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });

  root.querySelectorAll("[data-test-hub]").forEach((btn) => {
    btn.onclick = () => void runCanaryForUrls([btn.dataset.testHub], btn.dataset.testHub);
  });

  root.querySelectorAll("[data-sync-hub]").forEach((btn) => {
    btn.onclick = async () => {
      const u = btn.dataset.syncHub;
      hubsState.syncingUrl = u;
      rerender();
      try {
        await apiFetch("/api/judge/v1/hubs/sync", { method: "POST", body: { url: u } });
        showToast(`Synced with ${cleanHubHostLabel(u)}`);
      } catch (e) {
        showToast(e.message, true);
      } finally {
        hubsState.syncingUrl = "";
        rerender();
      }
    };
  });

  root.querySelectorAll("[data-token-hub]").forEach((btn) => {
    btn.onclick = () => {
      const u = btn.dataset.tokenHub;
      openModal(
        `Admin metrics token · ${cleanHubHostLabel(u)}`,
        `<form id="hub-tok-form" class="form-stack">
          <div class="section-sub">Optional Bearer token for reading private Prometheus metrics on a self-hosted Hub. Leave blank to clear.</div>
          <input id="hub-tok-in" class="text-input mono" type="password" placeholder="Bearer token" autocomplete="off">
          <div style="display:flex;justify-content:flex-end;gap:8px">
            <button type="button" class="ghost-btn sm" id="hub-tok-cancel">Cancel</button>
            <button type="submit" class="primary-btn sm">Save token</button>
          </div>
        </form>`,
        (m) => {
          m.querySelector("#hub-tok-cancel").onclick = closeModal;
          m.querySelector("#hub-tok-form").onsubmit = async (ev) => {
            ev.preventDefault();
            try {
              await apiFetch("/api/judge/v1/hubs/metrics-token", {
                method: "PUT",
                body: { url: u, token: m.querySelector("#hub-tok-in").value.trim() },
              });
              closeModal();
              showToast(`Saved token for ${cleanHubHostLabel(u)}`);
              rerender();
            } catch (e) {
              showToast(e.message, true);
            }
          };
        }
      );
    };
  });

  // Multi-device Sync bindings (`nektar sync`)
  const copyPairBtn = root.querySelector("#hub-copy-pair");
  if (copyPairBtn) {
    copyPairBtn.onclick = () => void copyTextSafe(hubsState.latestPairToken);
  }

  const pairBtn = root.querySelector("#hub-pair-btn");
  if (pairBtn) {
    pairBtn.onclick = () => {
      openModal(
        "Pair another computer",
        `<form id="sync-pair-form" class="form-stack">
          <div class="section-sub">Generates a 10-minute end-to-end encrypted pairing code (0 sats). Hubs never see your plaintext memories or rules.</div>
          <div>
            <label class="field-label" for="sp-label">This computer's name (optional)</label>
            <input id="sp-label" class="text-input" type="text" value="${esc(syncSt.localLabel || "")}" placeholder="e.g. Work Desktop">
          </div>
          <label class="section-sub" style="display:flex;align-items:center;gap:8px;cursor:pointer">
            <input id="sp-vault" type="checkbox"${syncSt.includeLockedVault ? " checked" : ""}>
            Also sync encrypted <code>[!LOCK]</code> Vault notes (Secret Doors always stay on this device)
          </label>
          <div style="display:flex;justify-content:flex-end;gap:8px">
            <button type="button" class="ghost-btn sm" id="sp-cancel">Cancel</button>
            <button type="submit" class="primary-btn sm">Generate pairing code</button>
          </div>
        </form>`,
        (m) => {
          m.querySelector("#sp-cancel").onclick = closeModal;
          m.querySelector("#sync-pair-form").onsubmit = async (ev) => {
            ev.preventDefault();
            try {
              const res = await apiFetch("/api/judge/v1/sync/pair", {
                method: "POST",
                body: {
                  label: m.querySelector("#sp-label").value.trim(),
                  includeLockedVault: m.querySelector("#sp-vault").checked,
                },
              });
              hubsState.latestPairToken = String(res.token || "");
              hubsState.syncOpen = true;
              closeModal();
              if (hubsState.latestPairToken) {
                await copyTextSafe(hubsState.latestPairToken);
              }
              rerender();
            } catch (e) {
              showToast(e.message, true);
            }
          };
        }
      );
    };
  }

  const syncNowBtn = root.querySelector("#hub-sync-now");
  if (syncNowBtn) {
    syncNowBtn.onclick = async () => {
      hubsState.syncBusy = true;
      rerender();
      try {
        const res = await apiFetch("/api/judge/v1/sync/now", { method: "POST", body: {} });
        const r = res.result || {};
        showToast(`Sync complete (${Number(r.pushedShards || 0)} pushed, ${Number(r.pulledFrames || 0)} pulled)`);
        await refreshSlices(["hubs", "judge", "host"]);
      } catch (e) {
        showToast(e.message, true);
      } finally {
        hubsState.syncBusy = false;
        rerender();
      }
    };
  }

  const syncModeSel = root.querySelector("#hub-sync-mode");
  if (syncModeSel) {
    syncModeSel.onchange = async () => {
      try {
        await apiFetch("/api/judge/v1/sync/config", { method: "POST", body: { transport: syncModeSel.value } });
        showToast(`Sync mode: ${friendlySyncTransport(syncModeSel.value)}`);
        rerender();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const syncProjBtn = root.querySelector("#hub-sync-projects");
  if (syncProjBtn) {
    syncProjBtn.onclick = () => {
      const workingSpaces = (state.spaces || [])
        .map((s) => String(s.repo || s.name || "").trim())
        .filter((n) => n && !isSyntheticTestSpace(n));
      const excluded = new Set(syncSt.excludedShards || []);
      openModal(
        "Synced projects",
        `<form id="sync-proj-form" class="form-stack">
          <div class="section-sub">Checked projects sync across your paired computers. Uncheck any project to keep it local to this machine only.</div>
          <div class="stack-list">
            ${
              workingSpaces.length
                ? workingSpaces
                    .map(
                      (s) => `<label class="todo-item">
                        <input type="checkbox" class="sp-proj-cb" value="${esc(s)}"${excluded.has(s) ? "" : " checked"}>
                        <span>${esc(s)}</span>
                      </label>`
                    )
                    .join("")
                : `<div class="empty-quiet">No active projects yet.</div>`
            }
          </div>
          <div style="display:flex;justify-content:flex-end;gap:8px">
            <button type="button" class="ghost-btn sm" id="sp-proj-close">Done</button>
          </div>
        </form>`,
        (m) => {
          m.querySelector("#sp-proj-close").onclick = () => {
            closeModal();
            rerender();
          };
          m.querySelectorAll(".sp-proj-cb").forEach((cb) => {
            cb.onchange = async () => {
              try {
                const body = cb.checked ? { includeShard: cb.value } : { excludeShard: cb.value };
                await apiFetch("/api/judge/v1/sync/config", { method: "POST", body });
                showToast(cb.checked ? `Included ${cb.value} in sync` : `Kept ${cb.value} local-only`);
              } catch (e) {
                showToast(e.message, true);
              }
            };
          });
        }
      );
    };
  }

  const syncJoinForm = root.querySelector("#hub-sync-join-form");
  const syncJoinIn = root.querySelector("#hub-sync-join-in");
  if (syncJoinIn) {
    syncJoinIn.oninput = () => { hubsState.syncJoinDraft = syncJoinIn.value; };
  }
  if (syncJoinForm) {
    syncJoinForm.onsubmit = async (ev) => {
      ev.preventDefault();
      const tok = (syncJoinIn ? syncJoinIn.value : "").trim();
      if (!tok) return;
      hubsState.syncBusy = true;
      rerender();
      try {
        await apiFetch("/api/judge/v1/sync/join", { method: "POST", body: { token: tok } });
        hubsState.syncJoinDraft = "";
        hubsState.syncOpen = true;
        showToast("Paired and synced with device group");
        await refreshSlices(["hubs", "judge", "host"]);
      } catch (e) {
        showToast(e.message, true);
      } finally {
        hubsState.syncBusy = false;
        rerender();
      }
    };
  }

  root.querySelectorAll("[data-revoke-dev]").forEach((btn) => {
    btn.onclick = async () => {
      try {
        await apiFetch("/api/judge/v1/sync/revoke", { method: "POST", body: { target: btn.dataset.revokeDev } });
        showToast("Revoked device and rotated sync key");
        rerender();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });

  // Self-hosted Hub & Moderation bindings (`nektar hub up|down|logs|moderate`)
  const localUpForm = root.querySelector("#hub-local-up-form");
  const portIn = root.querySelector("#hub-local-port");
  const domIn = root.querySelector("#hub-local-domain");
  if (portIn) portIn.oninput = () => { hubsState.localPortDraft = portIn.value; };
  if (domIn) domIn.oninput = () => { hubsState.localDomainDraft = domIn.value; };
  if (localUpForm) {
    localUpForm.onsubmit = async (ev) => {
      ev.preventDefault();
      hubsState.localHubBusy = true;
      hubsState.localHubOpen = true;
      rerender();
      try {
        await apiFetch("/api/host/local-hub", {
          method: "POST",
          body: {
            op: "up",
            port: (portIn ? portIn.value : "18421").trim() || "18421",
            domain: (domIn ? domIn.value : "").trim(),
          },
        });
        showToast("Started local Hub");
        await refreshSlices(["hubs", "judge", "host"]);
      } catch (e) {
        showToast(e.message, true);
      } finally {
        hubsState.localHubBusy = false;
        rerender();
      }
    };
  }

  const localDownBtn = root.querySelector("#hub-local-down");
  if (localDownBtn) {
    localDownBtn.onclick = async () => {
      hubsState.localHubBusy = true;
      rerender();
      try {
        await apiFetch("/api/host/local-hub", { method: "POST", body: { op: "down" } });
        showToast("Stopped local Hub");
      } catch (e) {
        showToast(e.message, true);
      } finally {
        hubsState.localHubBusy = false;
        rerender();
      }
    };
  }

  const connectLocalBtn = root.querySelector("#hub-connect-local");
  if (connectLocalBtn) {
    connectLocalBtn.onclick = async () => {
      try {
        await apiFetch("/api/judge/v1/hubs", { method: "POST", body: { url: localUrl, host: localUrl } });
        showToast(`Connected ${cleanHubHostLabel(localUrl)}`);
        await refreshSlices(["hubs", "judge", "host"]);
        rerender();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const localLogsBtn = root.querySelector("#hub-local-logs");
  if (localLogsBtn) {
    localLogsBtn.onclick = async () => {
      try {
        const res = await apiFetch("/api/host/local-hub", { method: "POST", body: { op: "logs" } });
        openModal(
          "Local Hub logs",
          `<div class="form-stack">
            <pre class="pf-raw-pre">${esc(res.logs || "No log entries yet.")}</pre>
            <div style="display:flex;justify-content:flex-end">
              <button type="button" class="ghost-btn sm" id="hub-log-close">Close</button>
            </div>
          </div>`,
          (m) => { m.querySelector("#hub-log-close").onclick = closeModal; }
        );
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const modForm = root.querySelector("#hub-mod-form");
  const modEntryIn = root.querySelector("#hub-mod-entry");
  const modTombCb = root.querySelector("#hub-mod-tomb");
  if (modEntryIn) modEntryIn.oninput = () => { hubsState.modEntryDraft = modEntryIn.value; };
  if (modTombCb) modTombCb.onchange = () => { hubsState.modTombstone = modTombCb.checked; };
  if (modForm) {
    modForm.onsubmit = async (ev) => {
      ev.preventDefault();
      const entry = (modEntryIn ? modEntryIn.value : "").trim();
      if (!entry) return;
      try {
        await apiFetch("/api/host/hub-moderate", {
          method: "POST",
          body: {
            op: modTombCb && modTombCb.checked ? "tombstone" : "block",
            entry,
          },
        });
        hubsState.modEntryDraft = "";
        hubsState.localHubOpen = true;
        showToast(`Blocked ${entry}`);
        rerender();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  root.querySelectorAll("[data-unblock-entry]").forEach((btn) => {
    btn.onclick = async () => {
      try {
        await apiFetch("/api/host/hub-moderate", {
          method: "POST",
          body: { op: "unblock", entry: btn.dataset.unblockEntry },
        });
        showToast(`Unblocked ${btn.dataset.unblockEntry}`);
        rerender();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });
}
