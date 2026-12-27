import {
  state,
  esc,
  formatAge,
  apiFetch,
  showToast,
  openModal,
  closeModal,
  switchTab,
  openOverflowView,
  refreshSlices,
  isSyntheticTestSpace,
  openNewProjectModal,
} from "./app.js";
import { getActiveMarketPolicy } from "./policy_view.js";

const vaultState = {
  allItems: [],
  spaces: [],
  error: "",
  revealedId: "",
  revealedValue: "",
  revealSecondsLeft: 0,
  rotatingId: "",
  rotateShowPlain: false,
  rotateDraft: "",
  confirmShredId: "",
  historyOpen: null, // null = auto (open when version > 1), boolean = explicit toggle
  historyLoading: false,
  historyId: "",
  historyVersions: [],
  historyAudit: [],
  historyExpandedVer: 0,
  recordOpen: false,
  menuOpen: false,
};

let revealInterval = null;
let outsideMenuBound = false;

function bindVaultMenuOutsideClose() {
  if (outsideMenuBound) return;
  outsideMenuBound = true;
  document.addEventListener("click", () => {
    if (!vaultState.menuOpen) return;
    vaultState.menuOpen = false;
    const pop = document.getElementById("vt-frag-pop");
    if (pop) pop.classList.add("hidden");
  });
}

export function clearVaultReveal() {
  if (revealInterval) {
    clearInterval(revealInterval);
    revealInterval = null;
  }
  vaultState.revealedId = "";
  vaultState.revealedValue = "";
  vaultState.revealSecondsLeft = 0;
}

export function isVaultRevealedOrEditing() {
  return Boolean(
    vaultState.revealedId ||
      vaultState.rotatingId ||
      vaultState.confirmShredId ||
      vaultState.menuOpen
  );
}

export function resetVaultItemTransientState() {
  clearVaultReveal();
  vaultState.rotatingId = "";
  vaultState.rotateDraft = "";
  vaultState.rotateShowPlain = false;
  vaultState.confirmShredId = "";
  vaultState.menuOpen = false;
  vaultState.historyOpen = null;
  vaultState.historyExpandedVer = 0;
}

function startRevealCountdown(root, onExpireRepaint) {
  if (revealInterval) clearInterval(revealInterval);
  vaultState.revealSecondsLeft = 30;
  revealInterval = setInterval(() => {
    vaultState.revealSecondsLeft -= 1;
    const stillInMemory = state.activeTab === "memory" && !state.overflowView;
    if (vaultState.revealSecondsLeft <= 0 || !stillInMemory) {
      clearVaultReveal();
      if (stillInMemory && onExpireRepaint) onExpireRepaint();
      return;
    }
    const timerEl = root && root.querySelector("#vault-reveal-timer");
    if (timerEl) timerEl.textContent = `${vaultState.revealSecondsLeft}s`;
    const btnEl = root && root.querySelector("#vt-act-reveal");
    if (btnEl) btnEl.textContent = `Hide · ${vaultState.revealSecondsLeft}s`;
  }, 1000);
}

async function callVaultRPC(payload) {
  const res = await apiFetch("/api/memory/v1/rpc", {
    method: "POST",
    body: payload,
  });
  return res && typeof res.result === "object" && res.result !== null ? res.result : res;
}

function normalizeDisplaySpace(raw) {
  const s = String(raw || "").trim();
  if (!s || s.toLowerCase() === "brain") return "personal";
  return s;
}

export function humanizeRawVaultTitle(it) {
  if (it.title && !/^fragment-[0-9a-f]+#__lock_/i.test(it.title)) {
    return String(it.title);
  }
  const nm = String(it.name || "").trim();
  if (!nm) {
    return it.seq ? `Locked note #${Number(it.seq)}` : "Unnamed secret";
  }
  const mSyn = nm.match(/^fragment-[0-9a-f]+#__lock_(\d+)$/i);
  if (mSyn) {
    const idx = Number(mSyn[1] || 0);
    return idx > 0 ? `Locked passage #${Number(it.seq || 0)} (block ${idx + 1})` : `Locked passage #${Number(it.seq || 0)}`;
  }
  const lockIdx = nm.indexOf("#__lock_");
  if (lockIdx > 0) {
    const base = nm.slice(0, lockIdx);
    const blk = Number(nm.slice(lockIdx + 8) || 0);
    return blk > 0 ? `${base} (locked block ${blk + 1})` : `${base} (locked block)`;
  }
  return nm;
}

function formatBreakableHeading(raw) {
  return String(raw || "")
    .split("/")
    .map((slashPart) =>
      slashPart
        .split("_")
        .map((seg) => esc(seg))
        .join("_<wbr>")
    )
    .join("/<wbr>");
}

function inferItemSubpath(it) {
  if (it.subpath) return String(it.subpath).trim();
  if (it.kind !== "door") return "";
  const nm = String(it.name || "").trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
  const idx = nm.lastIndexOf("/");
  return idx > 0 ? nm.slice(0, idx).toLowerCase() : "";
}

function shortHash(val, len = 18) {
  const s = String(val || "").trim();
  if (!s) return "";
  return s.length > len ? `${s.slice(0, len)}...` : s;
}

export function getVaultTotalCount() {
  if (vaultState.spaces.length) {
    return vaultState.spaces
      .filter((s) => s && s.name && !isSyntheticTestSpace(s.name))
      .reduce((acc, s) => acc + Number(s.totalCount || 0), 0);
  }
  const h = state.hygiene || {};
  const fallback = Number(h.lockedVaultNotes || 0) + Object.keys((state.doorsHall && state.doorsHall.doors) || {}).length;
  return vaultState.allItems.length || fallback;
}

export async function fetchUnifiedVaultData(spaceFilter = "") {
  vaultState.error = "";
  try {
    const res = await callVaultRPC({
      op: "vault.list",
      space: "",
    });
    const rawItems = (Array.isArray(res.items) ? res.items : []).map((it) =>
      Object.assign({}, it, { space: normalizeDisplaySpace(it.space) })
    );
    const rawSpaces = Array.isArray(res.spaces) ? res.spaces : [];
    vaultState.allItems = rawItems.filter(
      (it) => !isSyntheticTestSpace(it.space) || it.space === spaceFilter
    );
    vaultState.spaces = rawSpaces.filter(
      (s) => s && s.name && (!isSyntheticTestSpace(s.name) || s.name === spaceFilter)
    );
  } catch (err) {
    vaultState.error = String(err?.message || "");
    vaultState.allItems = [];
    vaultState.spaces = [];
  }

  const spacesByName = new Map();
  for (const s of vaultState.spaces) {
    const spName = normalizeDisplaySpace(s.name);
    spacesByName.set(spName, (spacesByName.get(spName) || 0) + Number(s.totalCount || 0));
  }
  if (!spacesByName.size) {
    for (const it of vaultState.allItems) {
      spacesByName.set(it.space, (spacesByName.get(it.space) || 0) + 1);
    }
  }

  const items = spaceFilter
    ? vaultState.allItems.filter((it) => it.space.toLowerCase() === spaceFilter.toLowerCase())
    : vaultState.allItems;

  return {
    items,
    spacesByName,
    totalCount: vaultState.allItems.length,
    error: vaultState.error,
  };
}

export function mapVaultItemToMemoryEntry(it, viewerKind = "owner") {
  const sp = normalizeDisplaySpace(it.space);
  const title = humanizeRawVaultTitle(it);
  const subpath = inferItemSubpath(it);
  const handle = it.handle || (it.kind === "door" ? `bsecret://${it.name}` : "");
  const isOwner = viewerKind === "owner";
  const itemKey = String(it.id || (it.kind === "door" ? `door:${sp}:${it.name}` : `lock:${sp}#${Number(it.seq || 0)}`));

  let sealReason = "Stored separately in Vault";
  if (!isOwner && viewerKind === "agent" && it.kind === "door") {
    sealReason = `${title} (handle only, secret hidden)`;
  }

  return {
    itemKey,
    isVaultItem: true,
    vaultKind: it.kind === "door" ? "door" : "lock",
    space: sp,
    seq: Number(it.seq || 0),
    name: String(it.name || ""),
    title,
    subpath,
    handle,
    zone: "vault",
    accessZone: "Vault",
    domain: subpath || "vault",
    epoch: Number(it.epoch || 1),
    hdp: String(it.contentHash || ""),
    leaf: String(it.leaf || ""),
    ehShort: String(it.ehShort || ""),
    anchorTxid: String(it.anchorTxid || ""),
    batchN: it.batchN,
    version: Math.max(Number(it.version || 1), 1),
    hasHistory: Boolean(it.hasHistory || Number(it.version || 1) > 1),
    author: "owner",
    authorLabel: it.authorLabel || "you",
    why: String(it.why || ""),
    previewText: title,
    createdAt: Number(it.createdAt || 0),
    vaultTop: Boolean(it.top),
    vaultStale: Boolean(it.stale),
    linkedMemories: Array.isArray(it.linkedMemories) ? it.linkedMemories : [],
    visible: isOwner,
    sealReason,
  };
}

export function matchesVaultSearchQuery(entry, rawQuery) {
  const q = String(rawQuery || "").trim().toLowerCase();
  if (!q) return true;
  const kindWords = entry.vaultKind === "door" ? "vault secret handle token key" : "vault secret locked note passage";
  return (
    String(entry.title || "").toLowerCase().includes(q) ||
    String(entry.name || "").toLowerCase().includes(q) ||
    String(entry.subpath || "").toLowerCase().includes(q) ||
    String(entry.handle || "").toLowerCase().includes(q) ||
    String(entry.space || "").toLowerCase().includes(q) ||
    String(entry.why || "").toLowerCase().includes(q) ||
    kindWords.includes(q)
  );
}

export async function loadVaultEntryHistory(entry, viewerKind = "owner", force = false) {
  bindVaultMenuOutsideClose();
  if (!entry || !entry.isVaultItem || viewerKind !== "owner") {
    vaultState.historyId = "";
    vaultState.historyVersions = [];
    vaultState.historyAudit = [];
    return;
  }
  if (
    !force &&
    vaultState.historyId === entry.itemKey &&
    (vaultState.historyVersions.length > 0 || vaultState.historyAudit.length > 0)
  ) {
    return;
  }
  const verCount = Number(entry.version || 1);
  const wantLoad = force || vaultState.historyOpen === true || verCount > 1 || Boolean(entry.hasHistory);
  if (!wantLoad) {
    vaultState.historyId = entry.itemKey;
    vaultState.historyVersions = [];
    vaultState.historyAudit = [];
    return;
  }
  try {
    const res = await callVaultRPC({
      op: "vault.history",
      kind: entry.vaultKind,
      space: entry.space,
      name: entry.name,
      seq: entry.seq || 0,
    });
    vaultState.historyId = entry.itemKey;
    const vers = Array.isArray(res.versions) ? res.versions : [];
    vaultState.historyVersions = vers;
    vaultState.historyAudit = Array.isArray(res.audit) ? res.audit : [];
    if (
      !vaultState.historyExpandedVer ||
      !vers.some((v) => Number(v.version) === Number(vaultState.historyExpandedVer))
    ) {
      const activeNode = vers.find((v) => v.isActive) || vers[vers.length - 1];
      vaultState.historyExpandedVer = activeNode ? Number(activeNode.version || 1) : 0;
    }
  } catch {
    vaultState.historyId = entry.itemKey;
    vaultState.historyVersions = [];
    vaultState.historyAudit = [];
  }
}

export function getVaultHistorySignature() {
  return [
    vaultState.revealedId,
    vaultState.rotatingId,
    vaultState.confirmShredId,
    vaultState.historyId,
    vaultState.historyVersions.length,
    vaultState.historyAudit.length,
    vaultState.historyOpen === null ? "auto" : String(vaultState.historyOpen),
    vaultState.historyExpandedVer,
    vaultState.recordOpen ? "rec1" : "rec0",
  ].join(":");
}

function openVaultTargetInRules(space, pattern) {
  clearVaultReveal();
  switchTab("law", {
    draftVaultTarget: {
      space: space || state.activeSpace || "personal",
      pattern: pattern || "*",
    },
  });
}

/* ---------------- PURE MEMORY-STYLED SHEET RENDERER FOR VAULT ITEMS ---------------- */

export function renderVaultEntrySheetHTML(entry, ctx = {}) {
  bindVaultMenuOutsideClose();
  const viewerKind = ctx.viewerKind || "owner";
  const viewerLabel = ctx.viewerLabel || "this viewer";
  const trailHTML = ctx.trailHTML || "";
  const isOwner = viewerKind === "owner";

  const isRev = isOwner && vaultState.revealedId === entry.itemKey;
  const isRot = isOwner && vaultState.rotatingId === entry.itemKey;
  const isShredding = isOwner && vaultState.confirmShredId === entry.itemKey;
  const verCount = Math.max(Number(entry.version || 1), vaultState.historyVersions.length || 1);
  const hasMultiVer = Boolean(entry.hasHistory || verCount > 1 || vaultState.historyAudit.length > 0);
  const isHistoryVisible = isOwner && (vaultState.historyOpen === null ? hasMultiVer : Boolean(vaultState.historyOpen));
  const rawAuthor = String(entry.authorLabel || "you").trim();
  const author = rawAuthor.toLowerCase() === "you" || rawAuthor.toLowerCase() === "owner" ? "you" : rawAuthor;

  // 1. Calm Provenance Line & 3-Control Action Cluster (matching Memory sheet head 1:1)
  const provBits = [`<strong>Sealed by ${esc(author)}</strong>`];
  if (entry.createdAt) provBits.push(`<span class="num">${esc(formatAge(entry.createdAt))} ago</span>`);
  provBits.push(`<span>Vault</span>`);
  if (entry.subpath) provBits.push(`<span>Folder: ${esc(entry.subpath)}</span>`);
  if (entry.vaultTop) {
    provBits.push(`<span class="mem-pin-word" title="Requires human approval before any AI tool can use this handle">Requires approval</span>`);
  }

  const actionsHTML =
    isOwner && !isRot
      ? `<div class="mem-sheet-actions">
          <button id="vt-act-reveal" class="${isRev ? "ghost-btn" : "primary-btn"} sm" type="button">${
            isRev ? `Hide · ${vaultState.revealSecondsLeft}s` : "Reveal 30s"
          }</button>
          <button id="vt-act-hist" class="ghost-btn sm${isHistoryVisible ? " is-active-new" : ""}" type="button" title="Inspect non-destructive encrypted version history">
            History${verCount > 1 ? ` · v${verCount}` : ""}
          </button>
          <button id="vt-act-marketize" class="ghost-btn sm" type="button" title="Sell E2E to a verified buyer (redacted teaser only on public Hubs)">Marketize (E2E)</button>
          <div class="menu-wrap">
            <button id="vt-frag-menu-btn" class="icon-btn sm" type="button" aria-label="More actions for this Vault secret" title="More actions">
              <svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/></svg>
            </button>
            <div id="vt-frag-pop" class="popover${vaultState.menuOpen ? "" : " hidden"}" style="min-width:236px">
              <button id="vt-act-rotate" class="pop-item" type="button"><span>Rotate secret value...</span></button>
              ${
                entry.vaultKind === "door"
                  ? `<button id="vt-act-copy-handle" class="pop-item" type="button"><span>Copy bsecret:// handle</span></button>`
                  : ""
              }
              <button id="vt-act-guard-rules" class="pop-item" type="button">
                <span>${entry.subpath ? `Guard ${esc(entry.subpath)}/* in Rules...` : "Guard in Rules..."}</span>
              </button>
              <div class="pop-sep"></div>
              <button id="vt-act-shred-ask" class="pop-item danger" type="button"><span>Shred permanently...</span></button>
            </div>
          </div>
        </div>`
      : "";

  // 2. Conditional Notice Bars (zero banners when healthy)
  const notices = [];
  if (isOwner && entry.vaultStale && !isRot) {
    notices.push(`<div class="mem-notice is-warn">
      <span>90+ days since last rotation. Rotate when convenient to keep credentials fresh.</span>
      <button id="vt-stale-rot-btn" type="button" class="link-inline-btn">Rotate</button>
    </div>`);
  }
  if (isShredding) {
    notices.push(`<div class="mem-notice is-bad">
      <span>Permanently shred <strong>${esc(entry.title)}</strong>? Active ciphertext is erased and cannot be recovered.</span>
      <div style="display:flex;gap:8px">
        <button id="vt-shred-cancel" type="button" class="ghost-btn sm">Cancel</button>
        <button id="vt-shred-confirm" type="button" class="primary-btn sm">Shred</button>
      </div>
    </div>`);
  }

  // 3. Main Prose / Inline Rotation Editor / Simulated Viewer Sealed State (exact .mem-prose & .mem-struct-block rhythm)
  let bodyHTML = "";
  if (!isOwner) {
    const isAgentDoor = viewerKind === "agent" && entry.vaultKind === "door";
    bodyHTML = `<div class="mem-sealed-sheet">
      <strong>${isAgentDoor ? `Secret value hidden from ${esc(viewerLabel)}` : "Stored separately in Vault"}</strong>
      <p class="section-sub">${
        isAgentDoor
          ? `${esc(viewerLabel)} never sees the real secret in prompts. When your Rules allow it, tools only reference the safe handle <code>${esc(entry.handle)}</code>.`
          : `${esc(viewerLabel)} cannot read or recall Vault secrets under your privacy scope.`
      }</p>
    </div>`;
  } else if (isRot) {
    const inputControl =
      entry.vaultKind === "door"
        ? `<div class="section-head" style="margin-bottom:4px">
            <label class="field-label" for="vt-rot-input" style="margin:0">New secret value for <code>${esc(entry.name)}</code></label>
            <button id="vt-rot-vis" type="button" class="mem-quiet-btn">${vaultState.rotateShowPlain ? "Hide" : "Show"}</button>
          </div>
          <input id="vt-rot-input" class="text-input mono" type="${vaultState.rotateShowPlain ? "text" : "password"}" value="${esc(vaultState.rotateDraft)}" autocomplete="off" spellcheck="false" placeholder="Paste replacement API key, token, or password...">`
        : `<label class="field-label" for="vt-rot-ta">Updated locked note</label>
          <textarea id="vt-rot-ta" class="textarea-input mem-edit-ta" rows="6" placeholder="Enter replacement locked note or recovery codes...">${esc(vaultState.rotateDraft)}</textarea>`;

    bodyHTML = `<form id="vt-rotate-form" class="mem-editor-box">
      ${inputControl}
      <div class="mem-editor-foot">
        <span class="section-sub">Saves as version <strong class="num">v${verCount + 1}</strong> without erasing earlier ciphertext commitments.</span>
        <div style="display:flex;gap:8px">
          <button id="vt-rot-cancel" class="ghost-btn sm" type="button">Cancel</button>
          <button class="primary-btn sm" type="submit">Save version</button>
        </div>
      </div>
    </form>`;
  } else {
    const kindLabel = entry.vaultKind === "door" ? "Secret handle" : "Locked note";
    const headRight = isRev
      ? `<span class="section-sub">Auto-hides in <strong id="vault-reveal-timer" class="num">${vaultState.revealSecondsLeft}s</strong> · <button type="button" class="link-inline-btn" data-vt-copy="${esc(vaultState.revealedValue)}">Copy value</button></span>`
      : `<button type="button" class="mem-quiet-btn" id="vt-inline-rot-link">Rotate</button>`;

    const valueRowHTML = isRev
      ? `<div class="mem-struct-row">
          <span class="mem-struct-k">Value</span>
          <span class="mem-struct-v mono mem-vault-plain">${esc(vaultState.revealedValue)}</span>
        </div>`
      : `<div class="mem-struct-row">
          <span class="mem-struct-k">Value</span>
          <span class="mem-struct-v"><span class="mono">••••••••••••</span> <span class="section-sub">· Encrypted on device</span></span>
        </div>`;

    const handleRowHTML =
      entry.vaultKind === "door" && entry.handle
        ? `<div class="mem-struct-row">
            <span class="mem-struct-k">AI handle</span>
            <span class="mem-struct-v"><button type="button" class="mem-copy-hash mono" data-vt-copy="${esc(entry.handle)}" title="Click to copy bsecret:// handle">${esc(entry.handle)}</button></span>
          </div>`
        : "";

    const visibilityRowHTML = `<div class="mem-struct-row">
      <span class="mem-struct-k">AI access</span>
      <span class="mem-struct-v">${
        entry.vaultKind === "door"
          ? "Handle only (secret value never enters AI prompts)"
          : "Isolated from AI recall, prompts, and shared packs"
      }</span>
    </div>`;

    bodyHTML = `<div class="mem-prose">
      <div class="md-body">
        <p><strong>${formatBreakableHeading(entry.title)}</strong></p>
        ${entry.why ? `<p>${esc(entry.why)}</p>` : ""}
      </div>
      <div class="mem-struct-block${isRev ? " is-amber" : ""}" style="margin-top:14px;margin-bottom:0">
        <div class="mem-struct-head" style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap">
          <span>${esc(kindLabel)}${entry.subpath ? ` · ${esc(entry.subpath)}` : ""}</span>
          ${headRight}
        </div>
        ${valueRowHTML}
        ${handleRowHTML}
        ${visibilityRowHTML}
      </div>
    </div>`;
  }

  // 4. Non-Destructive Version Timeline + Connected Memories + Record Details (exact Memory section order)
  const timelineHTML = isHistoryVisible ? renderVaultVersionTimelineHTML(entry) : "";
  const connectionsHTML = isOwner ? renderVaultConnectedMemoriesHTML(entry) : "";
  const recordFooterHTML = renderVaultRecordDisclosureHTML(entry);

  return `
    ${trailHTML}
    <div class="mem-sheet-head">
      <div class="mem-prov-line">${provBits.join(` <span class="mem-dot-sep">·</span> `)}</div>
      ${actionsHTML}
    </div>
    ${notices.join("")}
    ${bodyHTML}
    ${timelineHTML}
    ${connectionsHTML}
    ${recordFooterHTML}`;
}

function renderVaultVersionTimelineHTML(entry) {
  if (vaultState.historyLoading) {
    return `<section class="mem-section" aria-label="Version history">
      <div class="mem-sec-head"><h3 class="mem-sec-title">Version history</h3></div>
      <div class="section-sub">Loading encrypted version chain...</div>
    </section>`;
  }

  const versions = vaultState.historyVersions || [];
  const audit = vaultState.historyAudit || [];
  const ordered = [...versions].sort((a, b) => Number(b.version || 0) - Number(a.version || 0));

  const stepsHTML = ordered.length
    ? ordered
        .map((v) => {
          const ver = Number(v.version || 1);
          const isExpanded = Number(vaultState.historyExpandedVer) === ver;
          const who = v.authorLabel || "You";
          const age = v.createdAt ? `${formatAge(v.createdAt)} ago` : "";
          const summary = v.summary || (ver === 1 ? "Initial sealed version" : "Rotated sealed version");
          const snapMeta = [
            v.seq ? `Snapshot ${v.space || entry.space}#${Number(v.seq)}` : "",
            v.epoch ? `Key epoch ${Number(v.epoch)}` : "",
            v.ehShort ? `Ciphertext ${v.ehShort}` : "",
          ]
            .filter(Boolean)
            .join(" · ");

          const snapshotBlock = isExpanded
            ? `<div class="mem-vstep-body">
                <div class="section-sub">${esc(snapMeta || "Sealed on device")} · Secret value never stored in history.</div>
              </div>`
            : "";

          return `
            <div class="mem-vstep${isExpanded ? " is-open" : ""}${v.isActive ? " is-current" : ""}">
              <div class="mem-vrail"><span class="mem-vnode"></span></div>
              <div class="mem-vcontent">
                <button type="button" class="mem-vhead" data-vt-hist-ver="${ver}" aria-expanded="${isExpanded ? "true" : "false"}">
                  <span class="mem-vnum num">v${ver}</span>
                  <strong class="mem-vwho">${esc(who)}</strong>
                  ${v.isActive ? `<span class="mem-vtag">Current</span>` : ""}
                  <span class="mem-vsum">${esc(summary)}</span>
                  ${age ? `<span class="mem-vage num">${esc(age)}</span>` : ""}
                </button>
                ${snapshotBlock}
              </div>
            </div>`;
        })
        .join("")
    : `<div class="section-sub">Original sealed version (<code>v${Number(entry.version || 1)}</code>). Future rotations append a new encrypted version without overwriting history.</div>`;

  const auditHTML = audit.length
    ? `<div class="mem-conn-group" style="padding-top:6px;border-top:1px solid var(--line)">
        <div class="mem-conn-label">Recent activity</div>
        <div class="mem-conn-list">
          ${audit
            .slice(0, 5)
            .map((a) => {
              const age = a.createdAt ? `${formatAge(a.createdAt)} ago` : "";
              return `<div class="vault-audit-row">
                <span><strong>${esc(a.label)}</strong> · ${esc(a.actorLabel || "You")}${a.fingerprint ? ` · <span class="mono section-sub">${esc(a.fingerprint)}</span>` : ""}</span>
                <span class="section-sub num">${esc(age)}</span>
              </div>`;
            })
            .join("")}
        </div>
      </div>`
    : "";

  return `
    <section class="mem-section" aria-label="Version history">
      <div class="mem-sec-head">
        <div>
          <h3 class="mem-sec-title">Version history</h3>
          <p class="mem-sec-sub">Rotations append a new ciphertext commitment so past states stay verifiable.</p>
        </div>
      </div>
      <div class="mem-vlist">${stepsHTML}</div>
      ${auditHTML}
    </section>`;
}

function renderVaultConnectedMemoriesHTML(entry) {
  const links = Array.isArray(entry.linkedMemories) ? entry.linkedMemories : [];
  if (!links.length) return "";

  const extracted = links.filter((lk) => lk.relation === "extracted_from");
  const referenced = links.filter((lk) => lk.relation !== "extracted_from");
  const groups = [
    ["Extracted from", extracted, "Parent memory"],
    ["Referenced by", referenced, "Placeholder in"],
  ].filter(([, arr]) => arr.length > 0);

  const groupsHTML = groups
    .map(([groupLabel, arr, verb]) => {
      const rows = arr
        .map((lk) => {
          const loc = `${lk.space}#${Number(lk.seq)}`;
          return `<button type="button" class="mem-conn-row" data-explore-space="${esc(lk.space)}" data-explore-seq="${Number(lk.seq)}">
            <div class="mem-conn-main">
              <span class="mem-conn-title">${esc(lk.title || loc)}</span>
              <span class="mem-conn-meta">${esc(verb)} · <span class="mono">${esc(loc)}</span></span>
            </div>
            <span class="mem-conn-arrow">→</span>
          </button>`;
        })
        .join("");
      return `<div class="mem-conn-group">
        <div class="mem-conn-label">${esc(groupLabel)}</div>
        <div class="mem-conn-list">${rows}</div>
      </div>`;
    })
    .join("");

  return `
    <section class="mem-section" aria-label="Connected memories">
      <div class="mem-sec-head">
        <h3 class="mem-sec-title">Connected memories</h3>
      </div>
      <div class="mem-conn-groups">${groupsHTML}</div>
    </section>`;
}

function renderVaultRecordDisclosureHTML(entry) {
  const epoch = Number(entry.epoch || 1);
  const recordRef =
    entry.vaultKind === "lock" && entry.seq > 0
      ? `${entry.space}#${entry.seq}`
      : (entry.handle || entry.name);
  const hasBatch = entry.batchN !== undefined && entry.batchN !== null && Number(entry.batchN) > 0;
  const isAnchored = Boolean(entry.anchorTxid || hasBatch);
  const anchorLabel = isAnchored ? "Timestamped" : "Sealed on device";

  const rows = [
    { k: "Record ID", v: recordRef, mono: true, copy: recordRef, full: String(recordRef || "").length > 30 },
    { k: "Privacy scope", v: `Vault · Project ${entry.space} · Key epoch ${epoch}` },
    {
      k: "AI visibility",
      v: entry.vaultKind === "door" ? "Handle only (value never enters prompts)" : "Hidden from AI recall and exports",
    },
    { k: "Encryption", v: "ECDH + AES-256-GCM sealed on device (CLKA GGM lattice)" },
  ];

  const cipherCommit = entry.hdp || entry.ehShort || "";
  if (cipherCommit) {
    rows.push({
      k: entry.vaultKind === "lock" ? "Content hash (HDP)" : "Ciphertext commitment",
      v: shortHash(cipherCommit, 22),
      mono: true,
      copy: cipherCommit,
    });
  }
  if (entry.leaf) {
    rows.push({ k: "Merkle leaf", v: shortHash(entry.leaf, 22), mono: true, copy: entry.leaf });
  }
  if (entry.vaultKind === "lock") {
    rows.push({
      k: "Timestamp status",
      v: entry.anchorTxid
        ? `${hasBatch ? `Batch #${Number(entry.batchN)} · ` : ""}Tx ${shortHash(entry.anchorTxid, 18)}`
        : "Signed on device (zero plaintext on-chain)",
      mono: Boolean(entry.anchorTxid),
      copy: entry.anchorTxid || "",
    });
  }

  const footHTML =
    entry.vaultKind === "lock" && entry.seq > 0
      ? `<div class="mem-record-foot">
          <span class="section-sub">Check offline commitments in the Proofs tab.</span>
          <button id="vt-go-proofs-tab" type="button" class="link-inline-btn">Open in Proofs →</button>
        </div>`
      : `<div class="mem-record-foot">
          <span class="section-sub">Control which AI agents may use this handle in Rules.</span>
          <button id="vt-go-rules-tab" type="button" class="link-inline-btn">Guard in Rules →</button>
        </div>`;

  return `
    <details class="mem-record"${vaultState.recordOpen ? " open" : ""}>
      <summary class="mem-record-summary">
        <span>Record <span class="mono">${esc(shortHash(recordRef, 32))}</span> · Epoch <span class="num">${epoch}</span> · ${esc(anchorLabel)}</span>
        <span class="mem-record-toggle">Record details</span>
      </summary>
      <div class="mem-record-body">
        <div class="mem-record-dl">
          ${rows
            .map(
              (row) => `<div class="mem-record-row${row.full ? " is-full" : ""}">
                <span class="mem-record-k">${esc(row.k)}</span>
                <span class="mem-record-v${row.mono ? " mono" : ""}">
                  ${
                    row.copy
                      ? `<button type="button" class="mem-copy-hash mono" data-vt-copy="${esc(row.copy)}" title="Click to copy full value">${esc(row.v)}</button>`
                      : esc(row.v)
                  }
                </span>
              </div>`
            )
            .join("")}
        </div>
        ${footHTML}
      </div>
    </details>`;
}

/* ---------------- SHEET EVENT BINDINGS FOR VAULT ITEMS ---------------- */

export function bindVaultEntrySheetEvents(root, sheet, entry, callbacks = {}) {
  if (!sheet || !entry) return;
  const repaintSheet = callbacks.repaintSheet || (() => {});
  const onReloadAfterMutation = callbacks.onReloadAfterMutation || (async () => {});

  const revBtn = sheet.querySelector("#vt-act-reveal");
  if (revBtn) {
    revBtn.onclick = async () => {
      if (vaultState.revealedId === entry.itemKey) {
        clearVaultReveal();
        repaintSheet();
        return;
      }
      revBtn.disabled = true;
      try {
        const res = await callVaultRPC({
          op: "vault.reveal",
          kind: entry.vaultKind,
          space: entry.space,
          name: entry.name,
          seq: entry.seq || 0,
        });
        vaultState.revealedId = entry.itemKey;
        vaultState.revealedValue = String(res.value ?? "");
        vaultState.rotatingId = "";
        vaultState.confirmShredId = "";
        startRevealCountdown(root, () => repaintSheet());
        repaintSheet();
      } catch (err) {
        showToast(err.message, true);
      } finally {
        revBtn.disabled = false;
      }
    };
  }

  const histBtn = sheet.querySelector("#vt-act-hist");
  if (histBtn) {
    histBtn.onclick = async () => {
      const verCount = Math.max(Number(entry.version || 1), vaultState.historyVersions.length || 1);
      const hasMulti = Boolean(entry.hasHistory || verCount > 1 || vaultState.historyAudit.length > 0);
      const curOpen = vaultState.historyOpen === null ? hasMulti : Boolean(vaultState.historyOpen);
      if (curOpen) {
        vaultState.historyOpen = false;
        repaintSheet();
        return;
      }
      vaultState.historyOpen = true;
      vaultState.historyLoading = true;
      repaintSheet();
      await loadVaultEntryHistory(entry, "owner", true);
      vaultState.historyLoading = false;
      repaintSheet();
    };
  }

  const mktBtn = sheet.querySelector("#vt-act-marketize");
  if (mktBtn) {
    mktBtn.onclick = () => {
      clearVaultReveal();
      vaultState.menuOpen = false;
      const pol = getActiveMarketPolicy();
      if (!pol.capabilities.human.publishVault || pol.publish.vaultSaleMode === "disabled") {
        showToast("Vault E2E sales are locked by default. Enable Vault sale mode in Market Policy first.");
        openOverflowView("policy");
        return;
      }
      if (pol.publish.vaultSaleMode === "locked_notes_only" && entry.vaultKind === "door") {
        showToast("Raw bsecret:// handles are locked in Locked Notes Only mode. Adjust Market Policy to allow.");
        openOverflowView("policy");
        return;
      }
      const targetSeq = Number(entry.seq || entry.linkedMemories?.[0]?.seq || 0);
      const targetSpace = entry.seq ? entry.space : (entry.linkedMemories?.[0]?.space || entry.space);
      if (targetSeq <= 0) {
        showToast("Save this credential inside a [!LOCK] Vault note fragment to package as an E2E MemoryPacket.", true);
        return;
      }
      switchTab("market", {
        marketizeItems: [
          {
            space: targetSpace,
            seq: targetSeq,
            zone: "vault",
            accessLevel: 80,
            vaultKind: entry.vaultKind === "door" ? "door" : "locked_note",
            title: entry.title,
            domain: entry.domain || "vault",
            epistemicBasis: "owner_asserted",
          },
        ],
      });
    };
  }

  sheet.querySelectorAll("[data-vt-hist-ver]").forEach((btn) => {
    btn.onclick = () => {
      const ver = Number(btn.dataset.vtHistVer || 0);
      vaultState.historyExpandedVer = vaultState.historyExpandedVer === ver ? 0 : ver;
      repaintSheet();
    };
  });

  const menuBtn = sheet.querySelector("#vt-frag-menu-btn");
  const menuPop = sheet.querySelector("#vt-frag-pop");
  if (menuBtn && menuPop) {
    menuBtn.onclick = (e) => {
      e.stopPropagation();
      const morePop = root.querySelector("#br-more-pop");
      if (morePop) morePop.classList.add("hidden");
      vaultState.menuOpen = !vaultState.menuOpen;
      menuPop.classList.toggle("hidden", !vaultState.menuOpen);
    };
    menuPop.onclick = (e) => e.stopPropagation();
  }

  const openRotateEditor = () => {
    clearVaultReveal();
    vaultState.menuOpen = false;
    vaultState.confirmShredId = "";
    vaultState.rotatingId = entry.itemKey;
    vaultState.rotateDraft = "";
    vaultState.rotateShowPlain = false;
    repaintSheet();
    const inp = sheet.querySelector("#vt-rot-input, #vt-rot-ta");
    if (inp) inp.focus();
  };

  sheet.querySelectorAll("#vt-act-rotate, #vt-stale-rot-btn, #vt-inline-rot-link").forEach((b) => {
    b.onclick = openRotateEditor;
  });

  const rotVis = sheet.querySelector("#vt-rot-vis");
  if (rotVis) {
    rotVis.onclick = () => {
      const inp = sheet.querySelector("#vt-rot-input");
      if (inp) vaultState.rotateDraft = inp.value;
      vaultState.rotateShowPlain = !vaultState.rotateShowPlain;
      repaintSheet();
    };
  }

  const rotCancel = sheet.querySelector("#vt-rot-cancel");
  if (rotCancel) {
    rotCancel.onclick = () => {
      vaultState.rotatingId = "";
      vaultState.rotateDraft = "";
      repaintSheet();
    };
  }

  const rotForm = sheet.querySelector("#vt-rotate-form");
  if (rotForm) {
    rotForm.onsubmit = async (ev) => {
      ev.preventDefault();
      const inp = sheet.querySelector("#vt-rot-input, #vt-rot-ta");
      const nextVal = inp ? inp.value.trim() : "";
      if (!nextVal) {
        showToast("Enter a replacement secret value", true);
        return;
      }
      try {
        const res = await callVaultRPC({
          op: "vault.rotate",
          kind: entry.vaultKind,
          space: entry.space,
          name: entry.name,
          seq: entry.seq || 0,
          value: nextVal,
        });
        vaultState.rotatingId = "";
        vaultState.rotateDraft = "";
        vaultState.historyId = "";
        const nextKey =
          entry.vaultKind === "lock" && res.seq
            ? `lock:${entry.space}#${Number(res.seq)}`
            : `door:${entry.space}:${res.name || entry.name}`;
        showToast(`Rotated ${entry.title}`);
        await refreshSlices(["vault", "hygiene"]);
        await onReloadAfterMutation(nextKey);
      } catch (err) {
        showToast(err.message, true);
      }
    };
  }

  const copyHandleMenu = sheet.querySelector("#vt-act-copy-handle");
  if (copyHandleMenu && entry.handle) {
    copyHandleMenu.onclick = async () => {
      vaultState.menuOpen = false;
      try {
        await navigator.clipboard.writeText(entry.handle);
        showToast("Copied bsecret:// handle");
      } catch {
        showToast("Could not copy automatically", true);
      }
      repaintSheet();
    };
  }

  sheet.querySelectorAll("#vt-act-guard-rules, #vt-go-rules-tab").forEach((b) => {
    b.onclick = () => {
      vaultState.menuOpen = false;
      const pattern = entry.subpath ? `${entry.subpath}/*` : (entry.name || "*");
      openVaultTargetInRules(entry.space, pattern);
    };
  });

  const shredAsk = sheet.querySelector("#vt-act-shred-ask");
  if (shredAsk) {
    shredAsk.onclick = () => {
      clearVaultReveal();
      vaultState.menuOpen = false;
      vaultState.rotatingId = "";
      vaultState.confirmShredId = entry.itemKey;
      repaintSheet();
    };
  }

  const shredCancel = sheet.querySelector("#vt-shred-cancel");
  if (shredCancel) {
    shredCancel.onclick = () => {
      vaultState.confirmShredId = "";
      repaintSheet();
    };
  }

  const shredConfirm = sheet.querySelector("#vt-shred-confirm");
  if (shredConfirm) {
    shredConfirm.onclick = async () => {
      try {
        await callVaultRPC({
          op: "vault.shred",
          kind: entry.vaultKind,
          space: entry.space,
          name: entry.name,
          seq: entry.seq || 0,
        });
        clearVaultReveal();
        vaultState.confirmShredId = "";
        vaultState.historyId = "";
        showToast(`Shredded ${entry.title}`);
        await refreshSlices(["vault", "hygiene"]);
        await onReloadAfterMutation("");
      } catch (err) {
        showToast(err.message, true);
      }
    };
  }

  const goProofs = sheet.querySelector("#vt-go-proofs-tab");
  if (goProofs && entry.seq > 0) {
    goProofs.onclick = () => {
      clearVaultReveal();
      state.activeSpace = entry.space;
      switchTab("proofs", {
        label: `${entry.space}#${entry.seq}`,
        space: entry.space,
        seq: Number(entry.seq),
      });
    };
  }

  const recDetails = sheet.querySelector(".mem-record");
  if (recDetails) {
    recDetails.ontoggle = () => {
      vaultState.recordOpen = recDetails.open;
    };
  }

  sheet.querySelectorAll("[data-vt-copy]").forEach((btn) => {
    btn.onclick = async () => {
      const val = btn.dataset.vtCopy || "";
      if (!val) return;
      try {
        await navigator.clipboard.writeText(val);
        showToast("Copied to clipboard");
      } catch {
        showToast("Could not copy automatically", true);
      }
    };
  });
}

/* ---------------- SEAL SECRET MODAL & COMPATIBILITY ENTRYPOINTS ---------------- */

function collectModalSpaces() {
  const set = new Set();
  for (const s of state.spaces || []) {
    const n = String(s.repo || s.name || "").trim();
    if (n && !isSyntheticTestSpace(n) && n.toLowerCase() !== "brain") set.add(n);
  }
  for (const sp of vaultState.spaces || []) {
    if (sp.name && !isSyntheticTestSpace(sp.name) && sp.name.toLowerCase() !== "brain") set.add(sp.name);
  }
  if (!set.size) set.add(state.activeSpace || "personal");
  return Array.from(set).sort();
}

export function collectKnownVaultFolders(spaceFilter = "") {
  const folders = new Set();
  const lowSp = String(spaceFilter || "").trim().toLowerCase();
  for (const it of vaultState.allItems || []) {
    if (lowSp && String(it.space || "").toLowerCase() !== lowSp) continue;
    const sub = inferItemSubpath(it);
    if (sub) folders.add(sub);
  }
  return Array.from(folders).sort();
}

export function openNewVaultSecretModal(opts = {}) {
  const spaces = collectModalSpaces();
  let initialSpace = opts.space || state.memorySpaceFilter || state.activeSpace || spaces[0] || "personal";
  if (!spaces.includes(initialSpace)) spaces.unshift(initialSpace);
  const initFolder = String(opts.subpath || "").trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
  const existingFolders = collectKnownVaultFolders(initialSpace);

  openModal(
    `Seal a secret in Vault`,
    `<form id="vt-create-form" class="form-stack">
      <div class="section-sub">Encrypted inside the selected project's <strong>Vault</strong> and excluded from AI prompts, search, and shared packs.</div>
      <div class="mid-grid">
        <div>
          <label class="field-label" for="vtc-space">Project</label>
          <select id="vtc-space" class="select-input">
            ${spaces.map((sp) => `<option value="${esc(sp)}"${sp === initialSpace ? " selected" : ""}>${esc(sp)}</option>`).join("")}
            <option value="__new_project__">+ New project…</option>
          </select>
        </div>
        <div>
          <label class="field-label">Secret type</label>
          <div class="seg-control" style="width:100%;display:flex">
            <button type="button" class="seg-btn active" style="flex:1" data-vtc-kind="door">Key or token</button>
            <button type="button" class="seg-btn" style="flex:1" data-vtc-kind="lock">Locked note</button>
          </div>
        </div>
      </div>

      <div id="vtc-name-wrap" class="form-stack" style="gap:8px">
        <div class="mid-grid">
          <div>
            <label class="field-label" for="vtc-folder">Vault folder (optional)</label>
            <input id="vtc-folder" class="text-input mono" type="text" value="${esc(initFolder)}" placeholder="e.g. aws/prod or github" autocomplete="off" spellcheck="false">
          </div>
          <div>
            <label class="field-label" for="vtc-name">Handle name</label>
            <input id="vtc-name" class="text-input mono" type="text" value="${esc(opts.name || "")}" placeholder="e.g. STRIPE_API_KEY" autocomplete="off" spellcheck="false">
          </div>
        </div>
        ${existingFolders.length ? `
          <div style="display:flex;align-items:center;gap:6px;flex-wrap:wrap">
            <span class="section-sub">Existing folders:</span>
            ${existingFolders.slice(0, 8).map((f) => `<button type="button" class="mem-proj-chip" style="padding:2px 9px;font-size:12px" data-vtc-pick-folder="${esc(f)}">📁 ${esc(f)}</button>`).join("")}
          </div>` : ""}
        <div class="section-sub">AI agents only see <code>bsecret://project/[folder/]NAME</code> when permitted by your Rules.</div>
      </div>

      <div id="vtc-door-val-wrap">
        <div class="section-head" style="margin-bottom:4px">
          <label class="field-label" for="vtc-val" style="margin:0">Secret value</label>
          <button id="vtc-toggle-vis" type="button" class="mem-quiet-btn">Show</button>
        </div>
        <input id="vtc-val" class="text-input mono" type="password" autocomplete="off" placeholder="Paste API key, token, or password...">
      </div>

      <div id="vtc-lock-val-wrap" class="hidden">
        <label class="field-label" for="vtc-lock-ta">Private note or recovery codes</label>
        <textarea id="vtc-lock-ta" class="textarea-input" rows="5" placeholder="Paste recovery codes, PINs, or private credentials..."></textarea>
      </div>

      <div id="vtc-why-wrap">
        <label class="field-label" for="vtc-why">Purpose note (optional, visible without revealing secret)</label>
        <input id="vtc-why" class="text-input" type="text" autocomplete="off" placeholder="e.g. Production billing webhook key">
      </div>

      <div style="display:flex;justify-content:flex-end;gap:8px;padding-top:4px">
        <button type="button" class="ghost-btn sm" id="vtc-cancel">Cancel</button>
        <button type="submit" class="primary-btn sm">Seal in Vault</button>
      </div>
    </form>`,
    (mroot) => {
      let curKind = "door";
      const spaceSel = mroot.querySelector("#vtc-space");
      const nameWrap = mroot.querySelector("#vtc-name-wrap");
      const doorValWrap = mroot.querySelector("#vtc-door-val-wrap");
      const lockValWrap = mroot.querySelector("#vtc-lock-val-wrap");
      const whyWrap = mroot.querySelector("#vtc-why-wrap");
      const folderInp = mroot.querySelector("#vtc-folder");
      const nameInp = mroot.querySelector("#vtc-name");
      const valInp = mroot.querySelector("#vtc-val");
      const lockTa = mroot.querySelector("#vtc-lock-ta");
      const visBtn = mroot.querySelector("#vtc-toggle-vis");

      spaceSel.onchange = () => {
        if (spaceSel.value === "__new_project__") {
          spaceSel.value = initialSpace;
          openNewProjectModal({
            onCreated: (createdSp) => {
              openNewVaultSecretModal(Object.assign({}, opts, {
                space: createdSp,
                subpath: folderInp?.value || opts.subpath,
                name: nameInp?.value || opts.name,
              }));
            },
          });
          return;
        }
        initialSpace = spaceSel.value || "personal";
      };

      mroot.querySelectorAll("[data-vtc-pick-folder]").forEach((chip) => {
        chip.onclick = () => {
          if (folderInp) folderInp.value = chip.dataset.vtcPickFolder || "";
          nameInp?.focus();
        };
      });

      mroot.querySelector("#vtc-cancel").onclick = closeModal;
      visBtn.onclick = () => {
        const nextType = valInp.type === "password" ? "text" : "password";
        valInp.type = nextType;
        visBtn.textContent = nextType === "password" ? "Show" : "Hide";
      };

      mroot.querySelectorAll("[data-vtc-kind]").forEach((btn) => {
        btn.onclick = () => {
          curKind = btn.dataset.vtcKind;
          mroot.querySelectorAll("[data-vtc-kind]").forEach((b) => b.classList.toggle("active", b === btn));
          const isDoor = curKind === "door";
          nameWrap.classList.toggle("hidden", !isDoor);
          doorValWrap.classList.toggle("hidden", !isDoor);
          whyWrap.classList.toggle("hidden", !isDoor);
          lockValWrap.classList.toggle("hidden", isDoor);
          if (isDoor) nameInp.focus();
          else lockTa.focus();
        };
      });

      mroot.querySelector("#vt-create-form").onsubmit = async (ev) => {
        ev.preventDefault();
        const sp = mroot.querySelector("#vtc-space").value || "personal";
        if (curKind === "door") {
          const cleanFolder = (folderInp?.value || "").trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
          const rawName = nameInp.value.trim().replace(/\\/g, "/").replace(/^\/+|\/+$/g, "");
          const nm = cleanFolder && rawName ? `${cleanFolder}/${rawName}` : rawName;
          const vl = valInp.value;
          const why = mroot.querySelector("#vtc-why").value.trim();
          if (!nm || !vl) {
            showToast("Enter both a handle name and secret value", true);
            return;
          }
          try {
            const res = await callVaultRPC({ op: "vault.add", space: sp, name: nm, value: vl, reason: why });
            closeModal();
            showToast(`Sealed ${res.name || nm} in Vault`);
            await refreshSlices(["vault", "hygiene"]);
            switchTab("memory", {
              space: state.memorySpaceFilter || "",
              zone: "Vault",
              selectKey: `door:${sp}:${res.name || nm}`,
            });
          } catch (err) {
            showToast(err.message, true);
          }
        } else {
          const txt = lockTa.value.trim();
          if (!txt) {
            showToast("Enter content to seal in Vault", true);
            return;
          }
          try {
            const res = await callVaultRPC({ op: "vault.add", space: sp, value: txt });
            closeModal();
            showToast(`Sealed locked note ${sp}#${res.seq}`);
            await refreshSlices(["vault", "hygiene"]);
            switchTab("memory", {
              space: state.memorySpaceFilter || "",
              zone: "Vault",
              selectKey: `lock:${sp}#${Number(res.seq)}`,
            });
          } catch (err) {
            showToast(err.message, true);
          }
        }
      };

      setTimeout(() => nameInp.focus(), 20);
    }
  );
}

export async function renderVaultInsideMemory(_root, opts = {}) {
  switchTab("memory", Object.assign({}, opts, { zone: "Vault" }));
}

export async function renderVaultView(opts = {}) {
  switchTab("memory", Object.assign({}, opts, { zone: "Vault" }));
}
