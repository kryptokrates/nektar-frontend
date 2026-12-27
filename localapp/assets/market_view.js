import {
  state,
  esc,
  formatSats,
  formatAge,
  apiFetch,
  showToast,
  openModal,
  closeModal,
  switchTab,
  openOverflowView,
  refreshSlices,
  isSyntheticTestSpace,
  collectSelectableProjects,
} from "./app.js";
import {
  renderHoneyLoomHTML,
  bindHoneyLoomEvents,
  triggerHoneyLoomPulse,
} from "./market_loom.js";
import {
  getActiveMarketPolicy,
  getActivePolicyEnvelope,
  evaluatePolicyClientSide,
} from "./policy_view.js";
import {
  fetchUnifiedVaultData,
  humanizeRawVaultTitle,
} from "./vault_view.js";

const marketUI = {
  lens: "published", // "published" | "bounties" | "discover" | "purchased"
  search: "",
  loomFilter: null, // { kind: "fragment"|"hub"|"peer", value: string }
  ledgerDir: "all", // "all" | "in" | "out" | "self"
  expandedPreviews: new Set(),
  expandedLedgerIds: new Set(),
  confirmRetractId: "",
  busyOfferId: "",
  busyWantId: "",
  loading: false,
  lastSig: "",
  searchTimer: null,
};

function cleanHubLabel(rawUrl) {
  return String(rawUrl || "")
    .trim()
    .replace(/^https?:\/\//i, "")
    .replace(/\/+$/, "") || "local";
}

function formatPeerDisplay(handle, pubHex) {
  const h = String(handle || "").trim();
  if (h) return h.startsWith("@") ? h : `@${h}`;
  const p = String(pubHex || "").trim();
  if (p.length > 14) return `${p.slice(0, 8)}..${p.slice(-4)}`;
  return p || "local";
}

function cleanSnippetTitle(rawText, fallbackRef) {
  const lines = String(rawText || "")
    .replace(/\r\n/g, "\n")
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean);
  for (const line of lines) {
    if (line.startsWith("> [!") || line.startsWith("<!--")) continue;
    const stripped = line.replace(/^#+\s*/, "").replace(/^[*-]\s+/, "").trim();
    if (stripped) {
      return stripped.length > 78 ? `${stripped.slice(0, 75)}...` : stripped;
    }
  }
  return fallbackRef || "Selected memory";
}

function cleanSnippetPreview(rawText, titleText) {
  const flat = String(rawText || "")
    .replace(/\r\n/g, "\n")
    .replace(/^\s*>\s*\[!(?:LOCK|ONLY[-_]ME)\].*$/gim, "")
    .replace(/^#+\s*/gm, "")
    .split("\n")
    .map((l) => l.trim())
    .filter(Boolean)
    .join(" · ");
  const rest = flat.startsWith(titleText) ? flat.slice(titleText.length).replace(/^\s*·\s*/, "") : flat;
  if (!rest) return "";
  return rest.length > 110 ? `${rest.slice(0, 107)}...` : rest;
}

function computeOverviewSig(ov) {
  if (!ov) return "empty";
  const m = ov.metrics || {};
  const env = getActivePolicyEnvelope();
  return [
    m.earnedSats || 0,
    m.spentSats || 0,
    m.activeListings || 0,
    m.activeHubs || 0,
    m.openBounties || 0,
    (ov.published || []).length,
    (ov.discover || []).length,
    (ov.purchased || []).length,
    (ov.bounties || []).length,
    (ov.history || []).length,
    env.policyDigest || env.policy?.preset || "",
    marketUI.lens,
    marketUI.search,
    marketUI.ledgerDir,
    marketUI.loomFilter ? `${marketUI.loomFilter.kind}:${marketUI.loomFilter.value}` : "",
    marketUI.confirmRetractId,
  ].join("|");
}

export function handleMarketLiveEvent(rawEvent) {
  const d = rawEvent || {};
  const topic = String(d.topic || "").toLowerCase();
  if (!topic.startsWith("market")) return;
  const p = d.payload && typeof d.payload === "object" ? d.payload : d;
  const action = String(p.action || d.kind || topic.split(":")[1] || "published").toLowerCase();
  triggerHoneyLoomPulse(action, p);
}

async function fetchMarketOverviewFresh() {
  const data = await apiFetch("/api/judge/v1/market/overview").catch(() => null);
  if (data && data.ok) {
    state.market = data;
    if (data.policy) {
      state.marketPolicy = data.policy;
    }
  }
  return state.market || {
    ok: true,
    metrics: {},
    loom: {},
    published: [],
    discover: [],
    purchased: [],
    bounties: [],
    history: [],
    localPublishable: [],
    suggestedGaps: [],
  };
}

function matchesLoomAndSearch(textBlob, hubsList, fragRefs, handleStr) {
  const q = marketUI.search.trim().toLowerCase();
  if (q && !String(textBlob || "").toLowerCase().includes(q)) {
    return false;
  }
  const lf = marketUI.loomFilter;
  if (!lf || !lf.value) return true;
  const val = String(lf.value).toLowerCase();
  if (lf.kind === "fragment") {
    return (
      (fragRefs || []).some((r) => String(r).toLowerCase() === val) ||
      String(textBlob || "").toLowerCase().includes(val)
    );
  }
  if (lf.kind === "hub") {
    return (hubsList || []).some(
      (h) =>
        String(h).toLowerCase() === val ||
        cleanHubLabel(h).toLowerCase() === cleanHubLabel(val).toLowerCase()
    );
  }
  if (lf.kind === "peer") {
    const cleanPeer = val.replace(/^@/, "");
    return String(handleStr || "").toLowerCase().includes(cleanPeer);
  }
  return true;
}

export async function renderMarketView(opts = {}) {
  const root = document.getElementById("view-market");
  if (!root) return;

  if (opts.lens && ["published", "bounties", "discover", "purchased"].includes(opts.lens)) {
    marketUI.lens = opts.lens;
  }

  const ov = opts.background && state.market && state.market.ok
    ? state.market
    : await fetchMarketOverviewFresh();

  if (!opts.background && !opts.lens && !root.children.length) {
    if ((ov.published || []).length > 0) marketUI.lens = "published";
    else if ((ov.bounties || []).length > 0) marketUI.lens = "bounties";
    else if ((ov.discover || []).length > 0) marketUI.lens = "discover";
  }

  const nextSig = computeOverviewSig(ov);
  if (
    opts.background &&
    nextSig === marketUI.lastSig &&
    root.children.length > 0 &&
    !opts.marketizeItems &&
    !opts.publishSpace &&
    !opts.publishSeq
  ) {
    return;
  }
  marketUI.lastSig = nextSig;

  paintMarketView(root, ov);

  if (Array.isArray(opts.marketizeItems) && opts.marketizeItems.length > 0) {
    openPublishFragmentModal({ marketizeItems: opts.marketizeItems });
  } else if (opts.publishSpace || opts.publishSeq) {
    const sp = opts.publishSpace || state.activeSpace || "personal";
    const sq = Number(opts.publishSeq || 0);
    openPublishFragmentModal(
      sq > 0
        ? { marketizeItems: [{ space: sp, seq: sq, zone: "public", accessLevel: 0 }] }
        : { space: sp }
    );
  } else if (opts.postBountyQuery) {
    openPostBountyModal({ query: opts.postBountyQuery });
  } else if (opts.scrollLedger) {
    const led = root.querySelector("#mkt-ledger-section");
    if (led) led.scrollIntoView({ behavior: "smooth", block: "start" });
  }
}

function renderHubPresencePillsHTML(confirmedHubs = [], missingHubs = []) {
  const pills = [];
  for (const h of confirmedHubs || []) {
    pills.push(
      `<span class="mkt-hub-pill is-ok" title="Verified replica on ${esc(h)}"><span class="mkt-hub-dot"></span>${esc(cleanHubLabel(h))}</span>`
    );
  }
  for (const h of missingHubs || []) {
    pills.push(
      `<span class="mkt-hub-pill is-warn" title="Missing or syncing on ${esc(h)}"><span class="mkt-hub-dot"></span>${esc(cleanHubLabel(h))}</span>`
    );
  }
  if (!pills.length) {
    pills.push(`<span class="mkt-hub-pill"><span class="mkt-hub-dot"></span>local carrier</span>`);
  }
  return pills.join("");
}

function renderSharedVsPrivateDrawerHTML(item) {
  const shared = Array.isArray(item.shared) ? item.shared : [];
  const kept = Array.isArray(item.keptPrivate) ? item.keptPrivate : [];
  const isE2E = item.accessTier === "context_e2e" || item.accessTier === "vault_e2e";
  return `<div class="mkt-trust-grid">
    <div class="mkt-trust-col is-shared">
      <div class="mkt-trust-head">${isE2E ? `Public Hub teaser & E2E buyer seal (${shared.length})` : `Shared in this listing (${shared.length})`}</div>
      ${
        shared.length
          ? shared
              .map(
                (s) => `<div class="mkt-trust-item"><span class="mkt-trust-icon">+</span><div><strong>${esc(s.label)}</strong>${s.detail ? `<div class="section-sub">${esc(s.detail)}</div>` : ""}</div></div>`
              )
              .join("")
          : `<div class="section-sub">Scoped metadata & hash commitment only.</div>`
      }
    </div>
    <div class="mkt-trust-col is-private">
      <div class="mkt-trust-head">Kept private on your computer (${Math.max(kept.length, 1)})</div>
      ${
        kept.length
          ? kept
              .map(
                (k) => `<div class="mkt-trust-item"><span class="mkt-trust-icon">🔒</span><div><strong>${esc(k.label)}</strong>${k.detail ? `<div class="section-sub">${esc(k.detail)}</div>` : ""}</div></div>`
              )
              .join("")
          : `<div class="mkt-trust-item"><span class="mkt-trust-icon">🔒</span><div><strong>All unselected notes & Vault secrets</strong><div class="section-sub">Never published to public CHIRP or Overlay Hubs.</div></div></div>`
      }
    </div>
  </div>`;
}

function renderListingCardHTML(item, mode) {
  const frags = Array.isArray(item.fragments) ? item.fragments : [];
  const refs = frags.map((f) => f.ref).filter(Boolean);
  const isKeyRing = item.productKind === "keyring_pass";
  const isRetracted = item.status === "retracted";
  const isOpenPreview = marketUI.expandedPreviews.has(item.offerId);
  const priceLabel = Number(item.priceSats || 0) > 0 ? formatSats(item.priceSats) : "Free · 0 sats";
  const seller = formatPeerDisplay(item.sellerHandle, item.sellerPubHex);
  const isConfirmingRetract = marketUI.confirmRetractId === item.offerId;
  const isBusy = marketUI.busyOfferId === item.offerId;

  const refChipsHTML = isKeyRing
    ? `<span class="mkt-frag-chip is-keyring mono">${esc(item.space)} · epochs ${Number(item.minEpoch || 1)}..${Number(item.maxEpoch || 1)}</span>`
    : refs
        .map((r) => {
          const [sp, sq] = String(r).split("#");
          return `<button type="button" class="mkt-frag-chip mono" data-jump-space="${esc(sp)}" data-jump-seq="${esc(sq || "")}" title="Inspect ${esc(r)} in Memory">${esc(r)}</button>`;
        })
        .join("");

  const tierChipHTML =
    item.accessTier === "vault_e2e"
      ? `<span class="pill pill-warn" title="Public Hub carries redacted teaser & hash commitment only; payload seals E2E to verified buyer">🔒 Vault · E2E</span>`
      : item.accessTier === "context_e2e"
        ? `<span class="pill" title="Public Hub carries redacted teaser & hash commitment only; payload seals E2E to buyer">🔒 Context · E2E</span>`
        : "";

  let policyChipHTML = "";
  let primaryActionsHTML = "";
  if (mode === "published") {
    if (!isRetracted) {
      primaryActionsHTML = isConfirmingRetract
        ? `<button type="button" class="ghost-btn sm" data-cancel-retract="${esc(item.offerId)}">Keep live</button>
           <button type="button" class="primary-btn sm mkt-danger-btn" data-exec-retract="${esc(item.offerId)}"${isBusy ? " disabled" : ""}>${isBusy ? "Sweeping..." : "Confirm L1 Retract"}</button>`
        : `<button type="button" class="ghost-btn danger-subtle sm" data-ask-retract="${esc(item.offerId)}">Retract</button>`;
    } else {
      primaryActionsHTML = `<span class="pill pill-bad">Retracted on L1</span>`;
    }
  } else if (mode === "discover") {
    if (item.purchased) {
      primaryActionsHTML = `<button type="button" class="ghost-btn sm" data-open-adopted="${esc(item.adoptedSpace || item.space)}">Open in Memory →</button>`;
    } else if (item.isMine) {
      primaryActionsHTML = `<span class="pill">Your listing</span>`;
    } else {
      const verdict = evaluatePolicyClientSide({
        action: "buy",
        priceSats: Number(item.priceSats || 0),
        counterpartyHandle: item.sellerHandle || "",
        counterpartyPubHex: item.sellerPubHex || "",
        hubUrls: item.confirmedHubs || item.targetHubs || [],
        space: state.activeSpace || "personal",
      });
      if (verdict.verdict === "DENY") {
        policyChipHTML = `<span class="mkt-pol-chip is-deny" title="${esc(verdict.reason)}">✕ ${esc(verdict.reason)}</span>`;
        primaryActionsHTML = `<button type="button" class="ghost-btn sm" data-open-policy="1">Blocked · Adjust Policy →</button>`;
      } else if (verdict.verdict === "ESCALATE") {
        policyChipHTML = `<span class="mkt-pol-chip is-esc" title="${esc(verdict.reason)}">⚡ ${esc(verdict.reason)}</span>`;
        const ovLbl = isBusy ? "Adopting..." : `Override & Buy · ${formatSats(item.priceSats)}`;
        primaryActionsHTML = `<button type="button" class="primary-btn sm" data-buy-offer="${esc(item.offerId)}" data-buy-override="1"${isBusy ? " disabled" : ""}>${esc(ovLbl)}</button>`;
      } else {
        policyChipHTML = `<span class="mkt-pol-chip is-allow" title="Policy adopts into ${esc(verdict.resolvedTargetSpace)}">✓ -> ${esc(verdict.resolvedTargetSpace)}</span>`;
        const btnLbl = isBusy
          ? "Adopting..."
          : Number(item.priceSats || 0) > 0
            ? `Buy & Adopt · ${formatSats(item.priceSats)}`
            : "Get Free & Adopt";
        primaryActionsHTML = `<button type="button" class="primary-btn sm" data-buy-offer="${esc(item.offerId)}"${isBusy ? " disabled" : ""}>${esc(btnLbl)}</button>`;
      }
    }
  } else if (mode === "purchased") {
    primaryActionsHTML = `<button type="button" class="primary-btn sm" data-open-adopted="${esc(item.adoptedSpace || item.space)}">Open in Memory →</button>`;
  }

  return `<article class="mkt-row-card${isRetracted ? " is-retracted" : ""}">
    <div class="mkt-row-top">
      <div class="mkt-row-main">
        <div class="mkt-chip-row">
          ${refChipsHTML}
          ${tierChipHTML}
          ${item.originVerified ? `<span class="mkt-verify-tag">Signed origin</span>` : ""}
          ${(item.domains || []).map((d) => `<span class="mkt-domain-tag">#${esc(d)}</span>`).join("")}
          ${policyChipHTML}
        </div>
        <h4 class="mkt-row-title">${esc(item.title || item.space)}</h4>
        <div class="mkt-row-meta">
          <span>${mode === "published" ? `Published ${formatAge(item.createdAt) ? `${formatAge(item.createdAt)} ago` : "just now"}` : `By ${esc(seller)}`}</span>
          <span>·</span>
          <strong class="num">${esc(priceLabel)}</strong>
          ${
            mode === "published" && Number(item.soldCount || 0) > 0
              ? `<span>·</span><span class="mkt-earn-inline num">${Number(item.soldCount)} sold (+${formatSats(item.earnedSats)})</span>`
              : ""
          }
          ${
            mode === "purchased" && item.adoptedSpace
              ? `<span>·</span><span>Adopted into <code>${esc(item.adoptedSpace)}</code></span>`
              : ""
          }
        </div>
        <div class="mkt-hub-strip">
          <span class="mkt-hub-label">On Hubs:</span>
          ${renderHubPresencePillsHTML(item.confirmedHubs, item.missingHubs)}
        </div>
      </div>
      <div class="mkt-row-actions">
        <button type="button" class="ghost-btn sm" data-toggle-preview="${esc(item.offerId)}">${isOpenPreview ? "Hide boundary" : "Shared vs. Private"}</button>
        ${primaryActionsHTML}
      </div>
    </div>
    ${isOpenPreview ? renderSharedVsPrivateDrawerHTML(item) : ""}
  </article>`;
}

function renderBountyCardHTML(b, localPublishable = []) {
  const matches = Array.isArray(b.matchedLocal) ? b.matchedLocal : [];
  const firstMatch = matches[0] || null;
  const poster = b.isMine ? "You" : formatPeerDisplay(b.posterHandle, b.posterPubHex);
  const isBusy = marketUI.busyWantId === b.wantId;
  const isOpen = b.status === "open";
  const nowSec = Math.floor(Date.now() / 1000);
  const canReclaim = b.isMine && isOpen && Number(b.expiresAt || 0) > 0 && nowSec > Number(b.expiresAt) + 3600;
  const pol = getActiveMarketPolicy();
  const fulfillAllowed = Boolean(pol.capabilities.human.bountyFulfill);

  const payouts = Array.isArray(b.rankPayouts) && b.rankPayouts.length > 1
    ? `Rank split: ${b.rankPayouts.map((s, idx) => `#${idx + 1} ${formatSats(s)}`).join(" · ")}`
    : `Winner receives ${formatSats(b.rewardSats)}`;

  let actionHTML = "";
  if (!isOpen) {
    actionHTML = `<span class="pill ${b.status === "fulfilled" ? "pill-ok" : ""}">${esc(b.status)}${b.fulfilledByRef ? ` · ${esc(b.fulfilledByRef)}` : ""}</span>`;
  } else if (!fulfillAllowed) {
    actionHTML = `<button type="button" class="ghost-btn sm" data-open-policy="1">Fulfill locked in Policy →</button>`;
  } else if (firstMatch) {
    actionHTML = `<button type="button" class="primary-btn sm" data-fulfill-want="${esc(b.wantId)}" data-fulfill-space="${esc(firstMatch.space)}" data-fulfill-seq="${Number(firstMatch.seq)}"${isBusy ? " disabled" : ""}>${isBusy ? "Fulfilling..." : `Fulfill with ${esc(firstMatch.ref)} · +${formatSats(b.rankPayouts?.[0] || b.rewardSats)}`}</button>`;
  } else if (localPublishable.length > 0) {
    actionHTML = `<button type="button" class="ghost-btn sm" data-pick-fulfill="${esc(b.wantId)}">Fulfill from Memory...</button>`;
  }
  if (canReclaim) {
    actionHTML += ` <button type="button" class="ghost-btn sm" data-reclaim-id="${esc(b.wantId)}">Reclaim sats</button>`;
  }

  return `<article class="mkt-row-card${firstMatch && isOpen ? " is-bounty-match" : ""}">
    <div class="mkt-row-top">
      <div class="mkt-row-main">
        <div class="mkt-chip-row">
          <span class="mkt-bounty-badge">WANTED · ${esc(formatSats(b.rewardSats))}</span>
          ${(b.domains || []).map((d) => `<span class="mkt-domain-tag">#${esc(d)}</span>`).join("")}
          ${firstMatch && isOpen ? `<span class="mkt-match-pill">★ Matches your local ${esc(firstMatch.ref)}</span>` : ""}
        </div>
        <h4 class="mkt-row-title">${esc(b.query)}</h4>
        <div class="mkt-row-meta">
          <span>Posted by ${esc(poster)}</span>
          <span>·</span>
          <span class="num">${esc(payouts)}</span>
        </div>
        <div class="mkt-hub-strip">
          <span class="mkt-hub-label">On Hubs:</span>
          ${renderHubPresencePillsHTML(b.confirmedHubs, [])}
        </div>
      </div>
      <div class="mkt-row-actions">
        ${actionHTML}
      </div>
    </div>
  </article>`;
}

function renderLedgerSectionHTML(history = []) {
  const filtered = (history || []).filter((row) => {
    if (marketUI.ledgerDir !== "all" && row.direction !== marketUI.ledgerDir) return false;
    const blob = `${row.headline || ""} ${row.space || ""} ${(row.fragmentRefs || []).join(" ")} ${row.counterpartyHandle || ""} ${row.hubUrl || ""}`;
    return matchesLoomAndSearch(blob, row.hubUrl ? [row.hubUrl] : [], row.fragmentRefs || [], row.counterpartyHandle || "");
  });

  const rowsHTML = filtered.length
    ? filtered
        .map((row) => {
          const isOpen = marketUI.expandedLedgerIds.has(row.id);
          const dirCls = row.direction === "in" ? "is-in" : row.direction === "out" ? "is-out" : "is-self";
          const sign = row.direction === "in" ? "+" : row.direction === "out" ? "-" : "";
          const netText = Number(row.netSats || 0) === 0 && row.status === "free"
            ? "0 sats (free)"
            : `${sign}${formatSats(row.netSats)}`;
          const who = formatPeerDisplay(row.counterpartyHandle, row.counterpartyPubHex);
          const hub = row.hubUrl ? cleanHubLabel(row.hubUrl) : "local";
          const statusTone =
            row.status === "settled" || row.status === "free"
              ? "pill-ok"
              : row.status === "held"
                ? "pill-warn"
                : "";
          return `<div class="mkt-ledger-item ${dirCls}">
            <button type="button" class="mkt-ledger-row" data-toggle-ledger="${esc(row.id)}" aria-expanded="${isOpen ? "true" : "false"}">
              <span class="mkt-led-age num">${esc(formatAge(row.atUnix) ? `${formatAge(row.atUnix)} ago` : "now")}</span>
              <span class="mkt-led-what">
                <strong>${esc(row.headline)}</strong>
                ${(row.fragmentRefs || []).map((r) => `<code class="mkt-led-ref">${esc(r)}</code>`).join("")}
              </span>
              <span class="mkt-led-who mono">${esc(who)}</span>
              <span class="mkt-led-hub mono">${esc(hub)}</span>
              <span class="mkt-led-amounts num">
                <strong class="mkt-led-net">${esc(netText)}</strong>
                ${Number(row.feeSats || 0) > 0 ? `<span class="mkt-led-fee">gross ${Number(row.grossSats)} · fee ${Number(row.feeSats)}</span>` : ""}
              </span>
              <span class="pill ${statusTone}">${esc(row.status || "settled")}</span>
            </button>
            ${
              isOpen
                ? `<div class="mkt-ledger-drawer mono">
                    <div>Event: ${esc(row.eventKind || "market")}${row.offerId ? ` · Offer: ${esc(row.offerId)}` : ""}${row.wantId ? ` · Bounty: ${esc(row.wantId)}` : ""}</div>
                    ${row.txid ? `<div>TxID: ${esc(row.txid)} <button type="button" class="link-inline-btn" data-copy-txt="${esc(row.txid)}">Copy txid</button></div>` : ""}
                    ${row.derivationPrefix ? `<div>BRC-29 derivation: prefix=${esc(row.derivationPrefix)} · suffix=${esc(row.derivationSuffix || "market-0")}</div>` : ""}
                  </div>`
                : ""
            }
          </div>`;
        })
        .join("")
    : `<div class="empty-quiet">No commercial events match this filter yet. Free daily Memory &amp; Rules usage costs 0 sats.</div>`;

  return `<section id="mkt-ledger-section" class="card mkt-ledger-card">
    <div class="mkt-ledger-head">
      <div>
        <h3 class="mkt-sec-title">Where the money went</h3>
        <p class="section-sub">Every satoshi earned, spent, paid in miner/relay fees, or reclaimed, tied to exact fragments and Hubs.</p>
      </div>
      <div class="mkt-ledger-controls">
        <div class="seg-control">
          <button type="button" class="seg-btn${marketUI.ledgerDir === "all" ? " active" : ""}" data-led-dir="all">All</button>
          <button type="button" class="seg-btn${marketUI.ledgerDir === "in" ? " active" : ""}" data-led-dir="in">Earned</button>
          <button type="button" class="seg-btn${marketUI.ledgerDir === "out" ? " active" : ""}" data-led-dir="out">Spent</button>
          <button type="button" class="seg-btn${marketUI.ledgerDir === "self" ? " active" : ""}" data-led-dir="self">Reclaims</button>
        </div>
        <button type="button" class="ghost-btn sm" id="mkt-export-csv">Export CSV</button>
      </div>
    </div>
    <div class="mkt-ledger-list">${rowsHTML}</div>
  </section>`;
}

function paintMarketView(root, ov) {
  const m = ov.metrics || {};
  const pol = getActiveMarketPolicy();
  const env = getActivePolicyEnvelope();
  const fpShort = String(env.policyDigest || env.humanManifestFingerprint || "active").slice(0, 8);

  const published = (ov.published || []).filter((it) =>
    matchesLoomAndSearch(
      `${it.title} ${it.space} ${(it.domains || []).join(" ")} ${(it.fragments || []).map((f) => f.ref).join(" ")}`,
      [...(it.confirmedHubs || []), ...(it.missingHubs || [])],
      (it.fragments || []).map((f) => f.ref),
      it.sellerHandle
    )
  );
  const bounties = (ov.bounties || []).filter((b) =>
    matchesLoomAndSearch(
      `${b.query} ${(b.domains || []).join(" ")} ${(b.matchedLocal || []).map((f) => f.ref).join(" ")}`,
      b.confirmedHubs || [],
      (b.matchedLocal || []).map((f) => f.ref),
      b.posterHandle
    )
  );
  const discover = (ov.discover || []).filter((it) =>
    matchesLoomAndSearch(
      `${it.title} ${it.space} ${(it.domains || []).join(" ")} ${(it.fragments || []).map((f) => f.ref).join(" ")}`,
      [...(it.confirmedHubs || []), ...(it.missingHubs || [])],
      (it.fragments || []).map((f) => f.ref),
      it.sellerHandle
    )
  );
  const purchased = (ov.purchased || []).filter((it) =>
    matchesLoomAndSearch(
      `${it.title} ${it.space} ${it.adoptedSpace || ""} ${(it.fragments || []).map((f) => f.ref).join(" ")}`,
      it.confirmedHubs || [],
      (it.fragments || []).map((f) => f.ref),
      it.sellerHandle
    )
  );

  let activeCardsHTML = "";
  if (marketUI.lens === "published") {
    activeCardsHTML = published.length
      ? published.map((it) => renderListingCardHTML(it, "published")).join("")
      : `<div class="empty-quiet">No fragments published yet. Click <strong>+ Publish Memory</strong> (or <strong>Marketize</strong> on any Memory) to select real memories with Policy-First preview.</div>`;
  } else if (marketUI.lens === "bounties") {
    const gaps = Array.isArray(ov.suggestedGaps) ? ov.suggestedGaps.slice(0, 3) : [];
    const gapStrip = gaps.length
      ? `<div class="mkt-gap-strip">
          <span>Unanswered local rule/query gaps you can incentivize:</span>
          ${gaps.map((g) => `<button type="button" class="mkt-gap-chip mono" data-prefill-gap="${esc(g)}">+ ${esc(g.slice(0, 44))}</button>`).join("")}
        </div>`
      : "";
    activeCardsHTML =
      gapStrip +
      (bounties.length
        ? bounties.map((b) => renderBountyCardHTML(b, ov.localPublishable || [])).join("")
        : `<div class="empty-quiet">No Wanted bounties open right now. Click <strong>+ Post Bounty</strong> to incentivize peers on 1bsv Overlay Hubs to publish missing knowledge.</div>`);
  } else if (marketUI.lens === "discover") {
    activeCardsHTML = discover.length
      ? discover.map((it) => renderListingCardHTML(it, "discover")).join("")
      : `<div class="empty-quiet">No external fragment listings discovered yet. Connect 1bsv Overlay Hubs under <strong>⋯ → AI tools &amp; Hubs</strong> or publish the first bundle.</div>`;
  } else {
    activeCardsHTML = purchased.length
      ? purchased.map((it) => renderListingCardHTML(it, "purchased")).join("")
      : `<div class="empty-quiet">No purchased or adopted Market bundles yet.</div>`;
  }

  const hubSummaryText =
    Number(m.activeHubs || 0) > 0
      ? `${Number(m.activeListings || 0)} active · ${Number(m.activeHubs)} Hub${Number(m.activeHubs) === 1 ? "" : "s"} ${m.allHubsAgree ? "in sync" : "syncing"}`
      : `${Number(m.activeListings || 0)} active · local carrier`;

  const filterBannerHTML = marketUI.loomFilter
    ? `<div class="mkt-active-filter">
        <span>Filtered by ${esc(marketUI.loomFilter.kind)}: <strong class="mono">${esc(marketUI.loomFilter.value)}</strong></span>
        <button type="button" class="link-inline-btn" id="mkt-clear-loom-filter">Clear filter</button>
      </div>`
    : "";

  root.innerHTML = `<div class="mkt-shell">
    <section class="card mkt-hero-card">
      <div class="mkt-masthead">
        <div class="mkt-title-block">
          <div style="display:flex;align-items:center;gap:10px;flex-wrap:wrap">
            <h2 class="mkt-title">Memory Market</h2>
            <button type="button" id="mkt-open-policy-btn" class="mkt-policy-pill mono" title="Edit BRC-179 & BRC-181 Market Policy defaults and caps">
              Policy: ${esc(pol.preset)} · #${esc(fpShort)}
            </button>
          </div>
          <p class="mkt-sub">Select real memories from Public, Context (E2E), or Vault (Owner E2E). Your Market Policy runs first on every publish, purchase, and bounty.</p>
        </div>
        <div class="mkt-cta-cluster">
          <button type="button" class="ghost-btn sm" id="mkt-post-bounty-btn">+ Post Bounty</button>
          <button type="button" class="primary-btn sm" id="mkt-publish-btn">+ Publish Memory</button>
        </div>
      </div>

      <div class="mkt-metrics-strip">
        <div class="mkt-metric">
          <span class="mkt-metric-lbl">Earned</span>
          <strong class="mkt-metric-val is-earn num">+${esc(formatSats(m.earnedSats || 0))}</strong>
        </div>
        <div class="mkt-metric">
          <span class="mkt-metric-lbl">Spent</span>
          <strong class="mkt-metric-val num">${esc(formatSats(m.spentSats || 0))}</strong>
        </div>
        <div class="mkt-metric">
          <span class="mkt-metric-lbl">Hub Presence</span>
          <strong class="mkt-metric-val num">${esc(hubSummaryText)}</strong>
        </div>
      </div>

      ${renderHoneyLoomHTML(ov.loom || {}, m, marketUI.loomFilter)}
      ${filterBannerHTML}
    </section>

    <section class="card mkt-list-card">
      <div class="mkt-toolbar">
        <div class="seg-control mkt-lens-tabs" role="tablist">
          <button type="button" class="seg-btn${marketUI.lens === "published" ? " active" : ""}" data-mkt-lens="published">Published by me (${(ov.published || []).length})</button>
          <button type="button" class="seg-btn${marketUI.lens === "bounties" ? " active" : ""}" data-mkt-lens="bounties">
            Wanted Bounties (${(ov.bounties || []).length})${Number(m.matchedBounties || 0) > 0 ? ` <span class="mkt-inline-star">★ ${Number(m.matchedBounties)}</span>` : ""}
          </button>
          <button type="button" class="seg-btn${marketUI.lens === "discover" ? " active" : ""}" data-mkt-lens="discover">Discover (${(ov.discover || []).length})</button>
          <button type="button" class="seg-btn${marketUI.lens === "purchased" ? " active" : ""}" data-mkt-lens="purchased">Purchased (${(ov.purchased || []).length})</button>
        </div>
        <input id="mkt-search-in" class="text-input mkt-search-in" type="search" value="${esc(marketUI.search)}" placeholder="Filter fragment, Hub, topic, or @handle...">
      </div>

      <div class="mkt-cards-stack">${activeCardsHTML}</div>
    </section>

    ${renderLedgerSectionHTML(ov.history || [])}
  </div>`;

  bindMarketEvents(root, ov);
}

function bindMarketEvents(root, ov) {
  bindHoneyLoomEvents(root, (kind, value) => {
    if (
      marketUI.loomFilter &&
      marketUI.loomFilter.kind === kind &&
      marketUI.loomFilter.value === value
    ) {
      marketUI.loomFilter = null;
    } else {
      marketUI.loomFilter = { kind, value };
    }
    paintMarketView(root, ov);
  });

  const polBtn = root.querySelector("#mkt-open-policy-btn");
  if (polBtn) {
    polBtn.onclick = () => openOverflowView("policy");
  }
  root.querySelectorAll("[data-open-policy]").forEach((btn) => {
    btn.onclick = () => openOverflowView("policy");
  });

  const clearBtn = root.querySelector("#mkt-clear-loom-filter");
  if (clearBtn) {
    clearBtn.onclick = () => {
      marketUI.loomFilter = null;
      paintMarketView(root, ov);
    };
  }

  root.querySelector("#mkt-publish-btn").onclick = () => openPublishFragmentModal();
  root.querySelector("#mkt-post-bounty-btn").onclick = () => openPostBountyModal();

  root.querySelectorAll("[data-mkt-lens]").forEach((btn) => {
    btn.onclick = () => {
      marketUI.lens = btn.dataset.mktLens;
      marketUI.confirmRetractId = "";
      paintMarketView(root, ov);
    };
  });

  const searchIn = root.querySelector("#mkt-search-in");
  if (searchIn) {
    searchIn.oninput = () => {
      marketUI.search = searchIn.value;
      const pos = searchIn.selectionStart;
      clearTimeout(marketUI.searchTimer);
      marketUI.searchTimer = setTimeout(() => {
        paintMarketView(root, ov);
        const nextIn = root.querySelector("#mkt-search-in");
        if (nextIn) {
          nextIn.focus();
          if (pos !== null) nextIn.setSelectionRange(pos, pos);
        }
      }, 80);
    };
  }

  root.querySelectorAll("[data-toggle-preview]").forEach((btn) => {
    btn.onclick = () => {
      const id = btn.dataset.togglePreview;
      if (marketUI.expandedPreviews.has(id)) marketUI.expandedPreviews.delete(id);
      else marketUI.expandedPreviews.add(id);
      paintMarketView(root, ov);
    };
  });

  root.querySelectorAll("[data-jump-space]").forEach((btn) => {
    btn.onclick = () => {
      const sp = btn.dataset.jumpSpace;
      const sq = Number(btn.dataset.jumpSeq || 0);
      switchTab("memory", sq > 0 ? { space: sp, selectSpace: sp, selectSeq: sq } : { space: sp });
    };
  });

  root.querySelectorAll("[data-open-adopted]").forEach((btn) => {
    btn.onclick = () => switchTab("memory", { space: btn.dataset.openAdopted });
  });

  root.querySelectorAll("[data-ask-retract]").forEach((btn) => {
    btn.onclick = () => {
      marketUI.confirmRetractId = btn.dataset.askRetract;
      paintMarketView(root, ov);
    };
  });

  root.querySelectorAll("[data-cancel-retract]").forEach((btn) => {
    btn.onclick = () => {
      marketUI.confirmRetractId = "";
      paintMarketView(root, ov);
    };
  });

  root.querySelectorAll("[data-exec-retract]").forEach((btn) => {
    btn.onclick = async () => {
      const offerId = btn.dataset.execRetract;
      marketUI.busyOfferId = offerId;
      paintMarketView(root, ov);
      try {
        await apiFetch("/api/judge/v1/market/retract", { method: "POST", body: { offerId } });
        marketUI.confirmRetractId = "";
        marketUI.busyOfferId = "";
        triggerHoneyLoomPulse("retracted", { offerId });
        showToast(`Retracted ${offerId} and swept L1 carrier slot`);
        await refreshSlices(["market", "marketPolicy", "wallet", "judge", "spaces", "memory"]);
      } catch (e) {
        marketUI.busyOfferId = "";
        showToast(e.message, true);
        paintMarketView(root, ov);
      }
    };
  });

  root.querySelectorAll("[data-buy-offer]").forEach((btn) => {
    btn.onclick = async () => {
      const offerId = btn.dataset.buyOffer;
      const humanOverrideConfirmed = btn.dataset.buyOverride === "1";
      marketUI.busyOfferId = offerId;
      paintMarketView(root, ov);
      try {
        const res = await apiFetch("/api/judge/v1/market/buy", {
          method: "POST",
          body: { offerId, targetSpace: "", humanOverrideConfirmed },
        });
        marketUI.busyOfferId = "";
        triggerHoneyLoomPulse("bought", { offerId, sats: res?.listing?.priceSats || 0 });
        showToast(`Verified and adopted into ${res?.adoptedSpace || "Memory"}`);
        await refreshSlices(["market", "marketPolicy", "wallet", "judge", "spaces", "memory"]);
      } catch (e) {
        marketUI.busyOfferId = "";
        showToast(e.message, true);
        paintMarketView(root, ov);
      }
    };
  });

  root.querySelectorAll("[data-prefill-gap]").forEach((btn) => {
    btn.onclick = () => openPostBountyModal({ query: btn.dataset.prefillGap });
  });

  root.querySelectorAll("[data-fulfill-want]").forEach((btn) => {
    btn.onclick = async () => {
      const wantId = btn.dataset.fulfillWant;
      const space = btn.dataset.fulfillSpace;
      const seq = Number(btn.dataset.fulfillSeq || 0);
      marketUI.busyWantId = wantId;
      paintMarketView(root, ov);
      try {
        const res = await apiFetch("/api/judge/v1/market/bounty", {
          method: "POST",
          body: { op: "fulfill", wantId, space, seq },
        });
        marketUI.busyWantId = "";
        triggerHoneyLoomPulse("bounty_fulfilled", { wantId, sats: res?.bounty?.rewardSats || 0 });
        showToast(`Fulfilled bounty with ${space}#${seq}`);
        await refreshSlices(["market", "marketPolicy", "wallet", "judge", "spaces", "memory"]);
      } catch (e) {
        marketUI.busyWantId = "";
        showToast(e.message, true);
        paintMarketView(root, ov);
      }
    };
  });

  root.querySelectorAll("[data-pick-fulfill]").forEach((btn) => {
    btn.onclick = () => openFulfillPickerModal(btn.dataset.pickFulfill, ov.localPublishable || []);
  });

  root.querySelectorAll("[data-reclaim-id]").forEach((btn) => {
    btn.onclick = async () => {
      const id = btn.dataset.reclaimId;
      try {
        await apiFetch("/api/judge/v1/market/reclaim", { method: "POST", body: { id } });
        triggerHoneyLoomPulse("reclaimed", { id });
        showToast(`Reclaimed funds for ${id}`);
        await refreshSlices(["market", "marketPolicy", "wallet", "judge", "spaces", "memory"]);
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });

  root.querySelectorAll("[data-led-dir]").forEach((btn) => {
    btn.onclick = () => {
      marketUI.ledgerDir = btn.dataset.ledDir;
      paintMarketView(root, ov);
    };
  });

  root.querySelectorAll("[data-toggle-ledger]").forEach((btn) => {
    btn.onclick = () => {
      const id = btn.dataset.toggleLedger;
      if (marketUI.expandedLedgerIds.has(id)) marketUI.expandedLedgerIds.delete(id);
      else marketUI.expandedLedgerIds.add(id);
      paintMarketView(root, ov);
    };
  });

  root.querySelectorAll("[data-copy-txt]").forEach((btn) => {
    btn.onclick = async (ev) => {
      ev.stopPropagation();
      try {
        await navigator.clipboard.writeText(btn.dataset.copyTxt || "");
        showToast("Copied to clipboard");
      } catch {
        showToast("Could not copy automatically", true);
      }
    };
  });

  const csvBtn = root.querySelector("#mkt-export-csv");
  if (csvBtn) {
    csvBtn.onclick = async () => {
      try {
        const res = await apiFetch(`/api/judge/v1/market/history?format=csv&direction=${encodeURIComponent(marketUI.ledgerDir)}`);
        const blob = new Blob([res.raw || ""], { type: "text/csv;charset=utf-8" });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = "nektar-market-ledger.csv";
        document.body.appendChild(a);
        a.click();
        document.body.removeChild(a);
        setTimeout(() => URL.revokeObjectURL(url), 1000);
        showToast("Saved nektar-market-ledger.csv");
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }
}

/* ---------------- + PUBLISH MEMORY MODAL (LIVE MEMORY PICKER + POLICY-FIRST GATE) ---------------- */

function pickerKey(space, seq) {
  return `${String(space || "personal").trim()}#${Number(seq || 0)}`;
}

export function openPublishFragmentModal(opts = {}) {
  const pol = getActiveMarketPolicy();
  const ov = state.market || {};
  const publishable = Array.isArray(ov.localPublishable) ? ov.localPublishable : [];
  const preItems = Array.isArray(opts.marketizeItems)
    ? opts.marketizeItems.filter((it) => Number(it.seq || 0) > 0)
    : [];
  const firstPre = preItems[0] || null;
  const initSpace =
    (firstPre && firstPre.space) ||
    opts.space ||
    (publishable[0] && publishable[0].space) ||
    state.activeSpace ||
    "personal";
  const projects = collectSelectableProjects(initSpace);
  const knownHubs = (state.hubsSummary?.hubs || []).map((h) => h.url).filter(Boolean);
  const defaultHubs =
    Array.isArray(pol.publish.defaultHubs) && pol.publish.defaultHubs.length > 0
      ? pol.publish.defaultHubs
      : knownHubs;
  const initKind = opts.productKind || pol.publish.defaultProductKind || "memory_packet";
  const initPrice =
    opts.priceSats !== undefined
      ? Number(opts.priceSats)
      : Number(pol.publish.defaultPriceSats || 0);
  const initEpochSpan = Math.max(1, Number(pol.publish.defaultEpochSpan || 4));
  const initDomains =
    opts.domains ||
    (firstPre && firstPre.domain && firstPre.domain !== "default" ? firstPre.domain : "general");

  const pickerState = {
    itemsByKey: new Map(),
    selectedKeys: new Set(preItems.map((it) => pickerKey(it.space || initSpace, it.seq))),
    accessFilter: "all",
    search: "",
    titleTouched: Boolean(opts.title),
    domainsTouched: Boolean(opts.domains),
    loading: true,
  };

  for (const pre of preItems) {
    const sp = pre.space || initSpace;
    const sq = Number(pre.seq);
    const k = pickerKey(sp, sq);
    const lvl = Number(pre.accessLevel ?? (pre.zone === "vault" ? 80 : pre.zone === "context" ? 25 : 0));
    pickerState.itemsByKey.set(k, {
      key: k,
      space: sp,
      seq: sq,
      ref: `${sp}#${sq}`,
      zone: lvl >= 80 ? "vault" : lvl >= 25 ? "context" : "public",
      accessLevel: lvl,
      vaultKind: pre.vaultKind || (lvl >= 80 ? "locked_note" : ""),
      title: pre.title || `${sp}#${sq}`,
      snippet: "",
      domain: pre.domain || "general",
      version: Number(pre.version || 1),
      epistemicBasis: pre.epistemicBasis || "",
    });
  }
  for (const f of publishable) {
    if (!f || !f.space || Number(f.seq || 0) <= 0) continue;
    const k = pickerKey(f.space, f.seq);
    if (!pickerState.itemsByKey.has(k)) {
      pickerState.itemsByKey.set(k, {
        key: k,
        space: f.space,
        seq: Number(f.seq),
        ref: f.ref || k,
        zone: "public",
        accessLevel: 0,
        vaultKind: "",
        title: f.title || k,
        snippet: "",
        domain: f.domain || "general",
        version: 1,
        epistemicBasis: "",
      });
    }
  }

  openModal(
    "Marketize Memory (Policy-First)",
    `<form id="mkt-pub-form" class="form-stack">
      <div class="section-sub">Select one or more memories directly from <strong>Public</strong>, <strong>Context (E2E)</strong>, or <strong>Vault (Owner E2E)</strong>, or publish a revocable <strong>Epoch Pass</strong>. Defaults and safety checks come from your active Market Policy (<code>${esc(pol.preset)}</code>).</div>
      <div class="mid-grid">
        <div>
          <label class="field-label" for="mp-kind">What to publish</label>
          <select id="mp-kind" class="select-input">
            <option value="memory_packet"${initKind === "memory_packet" ? " selected" : ""}>Fragment Bundle (MemoryPacket)</option>
            <option value="keyring_pass"${initKind === "keyring_pass" ? " selected" : ""}>Live Epoch Pass (KeyRing window)</option>
          </select>
        </div>
        <div>
          <label class="field-label" for="mp-space">Project Space</label>
          <select id="mp-space" class="select-input">
            <option value="">All projects (filter picker)</option>
            ${projects.map((p) => `<option value="${esc(p)}"${p === initSpace ? " selected" : ""}>${esc(p)}</option>`).join("")}
          </select>
        </div>
      </div>

      <div id="mp-frag-wrap" class="mp-picker-box${initKind === "keyring_pass" ? " hidden" : ""}">
        <div class="mp-picker-bar">
          <div class="seg-control" id="mp-zone-tabs">
            <button type="button" class="seg-btn active" data-mp-zone="all">All</button>
            <button type="button" class="seg-btn" data-mp-zone="public">Public</button>
            <button type="button" class="seg-btn" data-mp-zone="context">Context · E2E</button>
            <button type="button" class="seg-btn" data-mp-zone="vault">Vault · E2E</button>
          </div>
          <input id="mp-picker-search" class="text-input sm" type="search" placeholder="Search title, text, #topic, or space#seq...">
        </div>
        <div id="mp-picker-list" class="mp-picker-list" role="listbox" aria-multiselectable="true">
          <div class="section-sub" style="padding:12px">Loading local memories...</div>
        </div>
        <div class="mp-picker-foot">
          <span id="mp-sel-summary" class="section-sub mono">0 memories selected</span>
          <label class="todo-item" style="margin:0">
            <input id="mp-inc-lineage" type="checkbox"${pol.publish.autoIncludeRefinesLineage !== false ? " checked" : ""}>
            <span>Include upstream <code>Refines</code> lineage</span>
          </label>
        </div>
      </div>

      <div id="mp-epoch-wrap" class="mid-grid${initKind === "keyring_pass" ? "" : " hidden"}">
        <div>
          <label class="field-label" for="mp-min-ep">Start Epoch</label>
          <input id="mp-min-ep" class="text-input mono" type="number" min="1" value="1">
        </div>
        <div>
          <label class="field-label" for="mp-max-ep">End Epoch</label>
          <input id="mp-max-ep" class="text-input mono" type="number" min="1" value="${1 + initEpochSpan}">
        </div>
      </div>

      <div class="mid-grid">
        <div>
          <label class="field-label" for="mp-title">Public Hub teaser title (scanned for accidental secrets)</label>
          <input id="mp-title" class="text-input" type="text" value="${esc(opts.title || (firstPre && firstPre.title) || "")}" placeholder="e.g. SQLite WAL busy_timeout retry fix">
        </div>
        <div>
          <label class="field-label" for="mp-sats">Price in satoshis (<code>0</code> = Free drop)</label>
          <input id="mp-sats" class="text-input mono" type="number" min="0" value="${initPrice}">
        </div>
      </div>

      <div class="mid-grid">
        <div>
          <label class="field-label" for="mp-domains">Topic tags (1 to 3, comma-separated)</label>
          <input id="mp-domains" class="text-input mono" type="text" value="${esc(initDomains)}" placeholder="sqlite, go, auth">
        </div>
        <div>
          <label class="field-label" for="mp-hubs">Target 1bsv Overlay Hubs</label>
          <input id="mp-hubs" class="text-input mono" type="text" value="${esc(defaultHubs.join(", "))}" placeholder="Default connected Hubs">
        </div>
      </div>

      <div id="mp-e2e-wrap" class="mp-e2e-box hidden">
        <div class="section-sub"><strong>🔒 E2E Buyer-Only Sealing:</strong> Public Overlay Hubs receive only your redacted teaser title, <code>#domains</code>, and hash commitment. Full content seals E2E via BRC-169 <code>boxrec</code>.</div>
        <div>
          <label class="field-label" for="mp-recipient">Restrict / Seal to Buyer Handle (optional for Context · recommended for Vault)</label>
          <input id="mp-recipient" class="text-input mono" type="text" value="${esc(opts.recipientHandle || "")}" placeholder="@buyer@nektar.run">
        </div>
        <label id="mp-vault-confirm-row" class="todo-item hidden">
          <input id="mp-vault-confirm" type="checkbox">
          <span>I confirm as human owner sealing this Vault item E2E to the verified buyer (zero plaintext on public Hubs).</span>
        </label>
      </div>

      <div id="mp-policy-bar"></div>
      <div id="mp-preview-box"></div>

      <div style="display:flex;justify-content:space-between;gap:8px;flex-wrap:wrap">
        <button type="button" class="ghost-btn sm" id="mp-dryrun-btn">Preview Shared vs. Private</button>
        <div style="display:flex;gap:8px;margin-left:auto">
          <button type="button" class="ghost-btn sm" id="mp-cancel">Cancel</button>
          <button type="submit" class="primary-btn sm" id="mp-submit">Publish to Hubs</button>
        </div>
      </div>
    </form>`,
    (mroot) => {
      const kindSel = mroot.querySelector("#mp-kind");
      const spSel = mroot.querySelector("#mp-space");
      const searchIn = mroot.querySelector("#mp-picker-search");
      const listEl = mroot.querySelector("#mp-picker-list");
      const selSummaryEl = mroot.querySelector("#mp-sel-summary");
      const incLinCb = mroot.querySelector("#mp-inc-lineage");
      const titleIn = mroot.querySelector("#mp-title");
      const satsIn = mroot.querySelector("#mp-sats");
      const domIn = mroot.querySelector("#mp-domains");
      const hubsIn = mroot.querySelector("#mp-hubs");
      const minEpIn = mroot.querySelector("#mp-min-ep");
      const maxEpIn = mroot.querySelector("#mp-max-ep");
      const e2eWrap = mroot.querySelector("#mp-e2e-wrap");
      const recIn = mroot.querySelector("#mp-recipient");
      const vaultRow = mroot.querySelector("#mp-vault-confirm-row");
      const vaultCb = mroot.querySelector("#mp-vault-confirm");
      const fragWrap = mroot.querySelector("#mp-frag-wrap");
      const epWrap = mroot.querySelector("#mp-epoch-wrap");
      const polBar = mroot.querySelector("#mp-policy-bar");
      const prevBox = mroot.querySelector("#mp-preview-box");
      const submitBtn = mroot.querySelector("#mp-submit");

      let overrideChecked = false;

      mroot.querySelector("#mp-cancel").onclick = closeModal;

      const getSelectedItems = () =>
        Array.from(pickerState.selectedKeys)
          .map((k) => pickerState.itemsByKey.get(k))
          .filter(Boolean);

      const evaluateBundlePolicy = () => {
        const isKR = kindSel.value === "keyring_pass";
        const selected = getSelectedItems();
        const bundleSpace = (!isKR && selected[0]?.space) || spSel.value || initSpace || "personal";
        const maxLevel = isKR ? 0 : selected.reduce((mx, it) => Math.max(mx, Number(it.accessLevel || 0)), 0);
        const vaultItem = selected.find((it) => Number(it.accessLevel || 0) >= 80);
        const draftItem = selected.find((it) => it.epistemicBasis === "agent_unverified");
        const doms = domIn.value.split(",").map((s) => s.trim()).filter(Boolean).slice(0, 3);
        return evaluatePolicyClientSide({
          action: "publish",
          space: bundleSpace,
          accessLevel: maxLevel,
          vaultKind: vaultItem ? vaultItem.vaultKind || "locked_note" : "",
          domains: doms,
          epistemicBasis: draftItem ? "agent_unverified" : "",
          teaserTitle: titleIn.value.trim(),
          recipientHandle: recIn.value.trim(),
          priceSats: Math.max(0, Number(satsIn.value || 0)),
          humanOverrideConfirmed: overrideChecked,
        });
      };

      const syncDerivedFieldsAndPolicy = () => {
        const isKR = kindSel.value === "keyring_pass";
        const selected = getSelectedItems();
        const maxLevel = isKR ? 0 : selected.reduce((mx, it) => Math.max(mx, Number(it.accessLevel || 0)), 0);
        const hasVault = maxLevel >= 80;
        const hasE2E = maxLevel >= 25;

        if (!isKR) {
          if (selected.length > 0 && !pickerState.titleTouched) {
            titleIn.value =
              selected.length === 1
                ? selected[0].title
                : `${selected[0].title} (+${selected.length - 1} more)`;
          }
          if (selected.length > 0 && !pickerState.domainsTouched) {
            const uniqDoms = Array.from(
              new Set(
                selected
                  .map((it) => it.domain)
                  .filter((d) => d && d !== "default")
              )
            ).slice(0, 3);
            if (uniqDoms.length > 0) {
              domIn.value = uniqDoms.join(", ");
            }
          }
          selSummaryEl.textContent = selected.length
            ? `${selected.length} selected (${selected.map((s) => s.ref).join(", ")})`
            : "Select 1 or more memories from a project";
        }

        e2eWrap.classList.toggle("hidden", !hasE2E);
        vaultRow.classList.toggle("hidden", !hasVault);

        const verdict = evaluateBundlePolicy();
        const missingSelection = !isKR && selected.length === 0;
        const missingVaultConfirm = !isKR && hasVault && !vaultCb.checked;

        if (verdict.verdict === "DENY") {
          polBar.innerHTML = `<div class="mem-notice is-bad">
            <span><strong>Blocked by Market Policy:</strong> ${esc(verdict.reason)}</span>
            <button type="button" class="link-inline-btn" id="mp-open-pol-link">Adjust Market Policy →</button>
          </div>`;
        } else if (verdict.verdict === "ESCALATE") {
          polBar.innerHTML = `<div class="mem-notice is-warn">
            <label class="todo-item" style="margin:0">
              <input type="checkbox" id="mp-override-cb"${overrideChecked ? " checked" : ""}>
              <span><strong>Policy requires confirmation:</strong> ${esc(verdict.reason)} (check to override)</span>
            </label>
          </div>`;
        } else {
          polBar.innerHTML = `<div class="mem-notice is-calm">
            <span>✓ <strong>Policy-First OK:</strong> ${esc(verdict.reason)}</span>
          </div>`;
        }

        const polLink = polBar.querySelector("#mp-open-pol-link");
        if (polLink) {
          polLink.onclick = () => {
            closeModal();
            openOverflowView("policy");
          };
        }
        const ovCb = polBar.querySelector("#mp-override-cb");
        if (ovCb) {
          ovCb.onchange = () => {
            overrideChecked = ovCb.checked;
            syncDerivedFieldsAndPolicy();
          };
        }

        submitBtn.disabled =
          missingSelection ||
          missingVaultConfirm ||
          verdict.verdict === "DENY" ||
          (verdict.verdict === "ESCALATE" && !overrideChecked);
      };

      const renderPickerList = () => {
        const q = pickerState.search.trim().toLowerCase();
        const zf = pickerState.accessFilter;
        const spFilter = spSel.value.trim().toLowerCase();
        const allItems = Array.from(pickerState.itemsByKey.values()).sort((a, b) => {
          const aSel = pickerState.selectedKeys.has(a.key) ? 1 : 0;
          const bSel = pickerState.selectedKeys.has(b.key) ? 1 : 0;
          if (aSel !== bSel) return bSel - aSel;
          if (a.space !== b.space) return a.space.localeCompare(b.space);
          return b.seq - a.seq;
        });

        const visible = allItems.filter((it) => {
          if (zf !== "all" && it.zone !== zf) return false;
          if (spFilter && it.space.toLowerCase() !== spFilter) return false;
          if (q) {
            const hay = `${it.ref} ${it.title} ${it.snippet} ${it.domain} ${it.zone}`.toLowerCase();
            if (!hay.includes(q)) return false;
          }
          return true;
        });

        if (!visible.length) {
          listEl.innerHTML = `<div class="empty-quiet" style="padding:14px">${
            pickerState.loading
              ? "Loading memories..."
              : "No memories match this filter. Try switching Project Space to All projects or clearing search."
          }</div>`;
          syncDerivedFieldsAndPolicy();
          return;
        }

        listEl.innerHTML = visible
          .map((it) => {
            const checked = pickerState.selectedKeys.has(it.key);
            const rowV = evaluatePolicyClientSide({
              action: "publish",
              space: it.space,
              accessLevel: it.accessLevel,
              vaultKind: it.vaultKind,
              domains: [it.domain || "general"],
              epistemicBasis: it.epistemicBasis,
              recipientHandle: recIn.value.trim(),
              humanOverrideConfirmed: overrideChecked,
            });
            const zoneBadge =
              it.zone === "vault"
                ? `<span class="pill pill-warn">🔒 Vault · E2E</span>`
                : it.zone === "context"
                  ? `<span class="pill">🔒 Context · E2E</span>`
                  : `<span class="pill pill-ok">Public</span>`;
            const polChip =
              rowV.verdict === "DENY"
                ? `<span class="mkt-pol-chip is-deny" title="${esc(rowV.reason)}">✕ ${esc(rowV.code === "VAULT_DISABLED" ? "Locked in Policy" : rowV.reason)}</span>`
                : rowV.verdict === "ESCALATE"
                  ? `<span class="mkt-pol-chip is-esc" title="${esc(rowV.reason)}">⚡ Override needed</span>`
                  : `<span class="mkt-pol-chip is-allow">✓ Policy OK</span>`;

            return `<label class="mp-pick-row${checked ? " is-checked" : ""}${rowV.verdict === "DENY" ? " is-denied" : ""}">
              <input type="checkbox" data-mp-pick="${esc(it.key)}"${checked ? " checked" : ""}>
              <div class="mp-pick-body">
                <div class="mp-pick-top">
                  <strong class="mp-pick-title">${esc(it.title)}</strong>
                  <code class="mkt-led-ref">${esc(it.ref)}</code>
                  ${zoneBadge}
                  ${it.domain && it.domain !== "default" ? `<span class="mkt-domain-tag">#${esc(it.domain)}</span>` : ""}
                  ${polChip}
                </div>
                ${it.snippet ? `<div class="mp-pick-sub">${esc(it.snippet)}</div>` : ""}
              </div>
            </label>`;
          })
          .join("");

        listEl.querySelectorAll("[data-mp-pick]").forEach((cb) => {
          cb.onchange = () => {
            const key = cb.dataset.mpPick;
            const item = pickerState.itemsByKey.get(key);
            if (!item) return;
            if (cb.checked) {
              // Keep multi-select bundles within one atomic Project Space.
              for (const existingKey of Array.from(pickerState.selectedKeys)) {
                const ex = pickerState.itemsByKey.get(existingKey);
                if (ex && ex.space !== item.space) {
                  pickerState.selectedKeys.delete(existingKey);
                }
              }
              pickerState.selectedKeys.add(key);
              if (spSel.value && spSel.value !== item.space) {
                spSel.value = item.space;
              }
            } else {
              pickerState.selectedKeys.delete(key);
            }
            renderPickerList();
          };
        });

        syncDerivedFieldsAndPolicy();
      };

      const loadPickerMemories = async () => {
        const [feedRaw, vaultData] = await Promise.all([
          apiFetch("/api/memory/v1/rpc", {
            method: "POST",
            body: { op: "memory.feed", space: "", limit: 160 },
          }).catch(() => null),
          fetchUnifiedVaultData("").catch(() => ({ items: [] })),
        ]);

        const feedRes =
          feedRaw && typeof feedRaw.result === "object" && feedRaw.result !== null
            ? feedRaw.result
            : feedRaw || {};
        const cards = Array.isArray(feedRes.items)
          ? feedRes.items
          : Array.isArray(feedRes.cards)
            ? feedRes.cards
            : [];

        for (const c of cards) {
          const sp = String(c.space || "").trim();
          const sq = Number(c.seq || 0);
          if (!sp || sq <= 0 || isSyntheticTestSpace(sp)) continue;
          const k = pickerKey(sp, sq);
          const isPub = c.zone === "public" || c.zoneLabel === "Public";
          const title = cleanSnippetTitle(c.text, k);
          pickerState.itemsByKey.set(k, {
            key: k,
            space: sp,
            seq: sq,
            ref: k,
            zone: isPub ? "public" : "context",
            accessLevel: isPub ? 0 : 25,
            vaultKind: "",
            title,
            snippet: cleanSnippetPreview(c.text, title),
            domain: c.domain || "general",
            version: Number(c.version || 1),
            epistemicBasis: c.epistemicBasis || (c.isHumanTruth ? "owner_asserted" : ""),
          });
        }

        for (const v of vaultData.items || []) {
          const sp = String(v.space || "personal").trim();
          const sq = Number(v.seq || v.linkedMemories?.[0]?.seq || 0);
          if (!sp || sq <= 0 || isSyntheticTestSpace(sp)) continue;
          const k = pickerKey(sp, sq);
          const vKind = v.kind === "door" ? "door" : "locked_note";
          pickerState.itemsByKey.set(k, {
            key: k,
            space: sp,
            seq: sq,
            ref: k,
            zone: "vault",
            accessLevel: 80,
            vaultKind: vKind,
            title: humanizeRawVaultTitle(v),
            snippet: vKind === "door"
              ? "Vault credential handle (E2E buyer-sealed only)"
              : "Vault [!LOCK] note (public Hub receives redacted teaser & hash commitment only)",
            domain: v.subpath || "vault",
            version: Number(v.version || 1),
            epistemicBasis: "owner_asserted",
          });
        }

        // Rebuild project selector options if new spaces appeared.
        const knownProjects = new Set(collectSelectableProjects(initSpace));
        for (const it of pickerState.itemsByKey.values()) knownProjects.add(it.space);
        const curSp = spSel.value;
        spSel.innerHTML =
          `<option value="">All projects (filter picker)</option>` +
          Array.from(knownProjects)
            .map((p) => `<option value="${esc(p)}"${p === curSp ? " selected" : ""}>${esc(p)}</option>`)
            .join("");

        pickerState.loading = false;
        renderPickerList();
        if (pickerState.selectedKeys.size > 0) {
          void runDryRun();
        }
      };

      kindSel.onchange = () => {
        const isKR = kindSel.value === "keyring_pass";
        fragWrap.classList.toggle("hidden", isKR);
        epWrap.classList.toggle("hidden", !isKR);
        syncDerivedFieldsAndPolicy();
      };
      spSel.onchange = renderPickerList;
      searchIn.oninput = () => {
        pickerState.search = searchIn.value;
        renderPickerList();
      };
      mroot.querySelectorAll("[data-mp-zone]").forEach((btn) => {
        btn.onclick = () => {
          pickerState.accessFilter = btn.dataset.mpZone;
          mroot.querySelectorAll("[data-mp-zone]").forEach((b) =>
            b.classList.toggle("active", b.dataset.mpZone === pickerState.accessFilter)
          );
          renderPickerList();
        };
      });

      titleIn.oninput = () => {
        pickerState.titleTouched = Boolean(titleIn.value.trim());
        syncDerivedFieldsAndPolicy();
      };
      domIn.oninput = () => {
        pickerState.domainsTouched = Boolean(domIn.value.trim());
        syncDerivedFieldsAndPolicy();
      };
      satsIn.oninput = syncDerivedFieldsAndPolicy;
      recIn.oninput = renderPickerList;
      vaultCb.onchange = syncDerivedFieldsAndPolicy;

      const buildBody = (dryRun) => {
        const isKR = kindSel.value === "keyring_pass";
        const selected = getSelectedItems();
        const seqs = isKR ? [] : selected.map((it) => Number(it.seq)).filter((n) => n > 0);
        const space = (!isKR && selected[0]?.space) || spSel.value || initSpace || "personal";
        const maxLevel = isKR ? 0 : selected.reduce((mx, it) => Math.max(mx, Number(it.accessLevel || 0)), 0);
        const vaultItem = selected.find((it) => Number(it.accessLevel || 0) >= 80);
        const draftItem = selected.find((it) => it.epistemicBasis === "agent_unverified");
        return {
          space,
          seq: seqs[0] || 0,
          seqs,
          productKind: kindSel.value,
          accessLevel: maxLevel,
          vaultKind: vaultItem ? vaultItem.vaultKind || "locked_note" : "",
          epistemicBasis: draftItem ? "agent_unverified" : "",
          includeLineage: Boolean(incLinCb.checked),
          title: titleIn.value.trim(),
          priceSats: Math.max(0, Number(satsIn.value || 0)),
          domains: domIn.value.split(",").map((s) => s.trim()).filter(Boolean).slice(0, 3),
          hubs: hubsIn.value.split(",").map((s) => s.trim()).filter(Boolean),
          minEpoch: Number(minEpIn.value || 1),
          maxEpoch: Number(maxEpIn.value || 1 + initEpochSpan),
          recipientHandle: recIn.value.trim(),
          ownerVaultConfirmed: Boolean(vaultCb.checked),
          humanOverrideConfirmed: Boolean(overrideChecked),
          dryRun,
        };
      };

      const runDryRun = async () => {
        if (kindSel.value !== "keyring_pass" && pickerState.selectedKeys.size === 0) {
          prevBox.innerHTML = `<div class="section-sub">Select at least one memory above to preview the Shared vs. Kept Private boundary.</div>`;
          return;
        }
        prevBox.innerHTML = `<div class="section-sub">Computing Shared vs. Kept Private boundary...</div>`;
        try {
          const res = await apiFetch("/api/judge/v1/market/publish", { method: "POST", body: buildBody(true) });
          if (res && res.listing) {
            prevBox.innerHTML = renderSharedVsPrivateDrawerHTML(res.listing);
          }
        } catch (e) {
          prevBox.innerHTML = `<div class="banner banner-warn"><span>${esc(e.message)}</span></div>`;
        }
      };

      mroot.querySelector("#mp-dryrun-btn").onclick = runDryRun;

      mroot.querySelector("#mkt-pub-form").onsubmit = async (ev) => {
        ev.preventDefault();
        submitBtn.disabled = true;
        submitBtn.textContent = "Publishing...";
        try {
          const body = buildBody(false);
          const res = await apiFetch("/api/judge/v1/market/publish", { method: "POST", body });
          closeModal();
          marketUI.lens = "published";
          triggerHoneyLoomPulse("published", res?.listing || {});
          showToast(`Published ${res?.listing?.title || body.space} (${res?.listing?.offerId || "live"})`);
          await refreshSlices(["market", "marketPolicy", "wallet", "judge", "spaces", "memory"]);
          if (state.activeTab !== "market") switchTab("market", { lens: "published" });
        } catch (e) {
          syncDerivedFieldsAndPolicy();
          submitBtn.textContent = "Publish to Hubs";
          showToast(e.message, true);
        }
      };

      renderPickerList();
      void loadPickerMemories();
    }
  );
}

/* ---------------- + POST BOUNTY & FULFILL PICKER MODALS ---------------- */

export function openPostBountyModal(opts = {}) {
  const pol = getActiveMarketPolicy();
  const defReward =
    opts.sats !== undefined
      ? Number(opts.sats)
      : pol.spend.perTxCapSats > 0
        ? Math.min(500, Number(pol.spend.perTxCapSats))
        : 500;

  openModal(
    "Post a Wanted Memory Bounty",
    `<form id="mkt-bounty-form" class="form-stack">
      <div class="section-sub">Broadcast a <code>WantAd</code> across 1bsv Overlay Hubs so peers with verified fixes or domain memories are paid automatically by rank (<code>bcommon/race</code>).</div>
      <div>
        <label class="field-label" for="mb-query">What memory or verified fix do you want?</label>
        <input id="mb-query" class="text-input" type="text" required value="${esc(opts.query || "")}" placeholder="e.g. Deterministic Go 1.27 zero-CGO SQLite busy_timeout configuration">
      </div>
      <div class="mid-grid">
        <div>
          <label class="field-label" for="mb-sats">Total bounty reward (satoshis)</label>
          <input id="mb-sats" class="text-input mono" type="number" min="1" required value="${Math.max(1, defReward)}">
        </div>
        <div>
          <label class="field-label" for="mb-ranks">Payout ranks (<code>1</code> = winner-take-all)</label>
          <select id="mb-ranks" class="select-input">
            <option value="1" selected>Top 1 (100% to first valid fulfillment)</option>
            <option value="2">Top 2 (rank-weighted split)</option>
            <option value="3">Top 3 (rank-weighted split)</option>
          </select>
        </div>
      </div>
      <div>
        <label class="field-label" for="mb-domains">Topic tags (1 to 3, comma-separated)</label>
        <input id="mb-domains" class="text-input mono" type="text" value="${esc(opts.domains || "general")}" placeholder="sqlite, go">
      </div>
      <div id="mb-policy-banner"></div>
      <div style="display:flex;justify-content:flex-end;gap:8px">
        <button type="button" class="ghost-btn sm" id="mb-cancel">Cancel</button>
        <button type="submit" class="primary-btn sm" id="mb-submit">Post Bounty</button>
      </div>
    </form>`,
    (mroot) => {
      mroot.querySelector("#mb-cancel").onclick = closeModal;
      const qIn = mroot.querySelector("#mb-query");
      const satsIn = mroot.querySelector("#mb-sats");
      const bannerEl = mroot.querySelector("#mb-policy-banner");
      const btn = mroot.querySelector("#mb-submit");
      let requiresOverride = false;

      const syncBountyPolicy = () => {
        const sats = Math.max(1, Number(satsIn.value || 1));
        const v = evaluatePolicyClientSide({
          action: "bounty_post",
          priceSats: sats,
          space: state.activeSpace || "personal",
        });
        requiresOverride = v.verdict === "ESCALATE";
        if (v.verdict === "DENY") {
          bannerEl.innerHTML = `<div class="mem-notice is-bad">
            <span><strong>Blocked by Market Policy:</strong> ${esc(v.reason)}</span>
            <button type="button" class="link-inline-btn" id="mb-open-pol">Adjust Policy →</button>
          </div>`;
          btn.disabled = true;
          btn.textContent = "Blocked by Policy";
        } else if (v.verdict === "ESCALATE") {
          bannerEl.innerHTML = `<div class="mem-notice is-warn"><span>⚡ <strong>Soft cap warning:</strong> ${esc(v.reason)}</span></div>`;
          btn.disabled = false;
          btn.textContent = `Override & Post · ${formatSats(sats)}`;
        } else {
          bannerEl.innerHTML = `<div class="mem-notice is-calm"><span>✓ Passes BRC-181 spend policy (${formatSats(sats)})</span></div>`;
          btn.disabled = false;
          btn.textContent = "Post Bounty";
        }
        const openPol = bannerEl.querySelector("#mb-open-pol");
        if (openPol) {
          openPol.onclick = () => {
            closeModal();
            openOverflowView("policy");
          };
        }
      };

      satsIn.oninput = syncBountyPolicy;
      syncBountyPolicy();
      setTimeout(() => qIn.focus(), 20);

      mroot.querySelector("#mkt-bounty-form").onsubmit = async (ev) => {
        ev.preventDefault();
        btn.disabled = true;
        btn.textContent = "Posting...";
        try {
          const res = await apiFetch("/api/judge/v1/market/bounty", {
            method: "POST",
            body: {
              op: "post",
              query: qIn.value.trim(),
              sats: Math.max(1, Number(satsIn.value || 500)),
              maxRanks: Number(mroot.querySelector("#mb-ranks").value || 1),
              domains: mroot.querySelector("#mb-domains").value.split(",").map((s) => s.trim()).filter(Boolean).slice(0, 3),
              humanOverrideConfirmed: requiresOverride,
            },
          });
          closeModal();
          marketUI.lens = "bounties";
          triggerHoneyLoomPulse("bounty_posted", res?.bounty || {});
          showToast(`Posted Wanted bounty (${formatSats(res?.bounty?.rewardSats || 0)})`);
          await refreshSlices(["market", "marketPolicy", "wallet", "judge", "spaces", "memory"]);
        } catch (e) {
          syncBountyPolicy();
          showToast(e.message, true);
        }
      };
    }
  );
}

function openFulfillPickerModal(wantId, publishable = []) {
  openModal(
    "Fulfill Wanted Bounty from Memory",
    `<form id="mkt-fulfill-form" class="form-stack">
      <div class="section-sub">Choose a non-Vault fragment from your local Memory to seal and submit against bounty <code>${esc(wantId)}</code>.</div>
      <div>
        <label class="field-label" for="mf-ref">Local Memory Fragment</label>
        <select id="mf-ref" class="select-input mono">
          ${publishable.map((f) => `<option value="${esc(f.space)}|${Number(f.seq)}">${esc(f.ref)} · ${esc((f.title || "").slice(0, 56))}</option>`).join("")}
        </select>
      </div>
      <div style="display:flex;justify-content:flex-end;gap:8px">
        <button type="button" class="ghost-btn sm" id="mf-cancel">Cancel</button>
        <button type="submit" class="primary-btn sm" id="mf-submit">Fulfill &amp; Claim Bounty</button>
      </div>
    </form>`,
    (mroot) => {
      mroot.querySelector("#mf-cancel").onclick = closeModal;
      mroot.querySelector("#mkt-fulfill-form").onsubmit = async (ev) => {
        ev.preventDefault();
        const [space, seqStr] = String(mroot.querySelector("#mf-ref").value || "").split("|");
        try {
          const res = await apiFetch("/api/judge/v1/market/bounty", {
            method: "POST",
            body: { op: "fulfill", wantId, space, seq: Number(seqStr || 0) },
          });
          closeModal();
          triggerHoneyLoomPulse("bounty_fulfilled", { wantId, sats: res?.bounty?.rewardSats || 0 });
          showToast(`Fulfilled bounty with ${space}#${seqStr}`);
          await refreshSlices(["market", "marketPolicy", "wallet", "judge", "spaces", "memory"]);
        } catch (e) {
          showToast(e.message, true);
        }
      };
    }
  );
}
