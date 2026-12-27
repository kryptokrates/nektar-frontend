import {
  state,
  esc,
  formatSats,
  apiFetch,
  showToast,
  switchTab,
  refreshSlices,
  collectSelectableProjects,
} from "./app.js";

const SECRET_TEASER_RE =
  /(?:\bsk-[a-zA-Z0-9_-]{12,}|\bsk_(?:live|test)_[a-zA-Z0-9]{12,}|\bgh[pousr]_[a-zA-Z0-9]{16,}|\bAKIA[0-9A-Z]{12,}|-----BEGIN [A-Z ]*PRIVATE KEY-----|\bbsecret:\/\/|\[!LOCK\])/i;

export const PRESET_DEFINITIONS = [
  {
    id: "guardrail",
    label: "Guardrail",
    badge: "Default",
    summary: "Balanced defaults: free & paid buys up to 2,500 sats, AI drafts & Vault locked, adopts into seller quarantine.",
  },
  {
    id: "open_creator",
    label: "Open Creator",
    badge: "Publisher",
    summary: "Streamlined publishing for Public & E2E Context memories with pre-filled 250-sat pricing and Refines lineage.",
  },
  {
    id: "strict_buyer",
    label: "Strict Buyer",
    badge: "Tight Caps",
    summary: "AI agents read-only on paid actions; tight 500-sat per-action cap, strict origin & UTXO freshness required.",
  },
  {
    id: "free_zero_spend",
    label: "Free / Zero-Spend",
    badge: "0 Sats",
    summary: "100% wallet-free mode: allows 0-sat free drops and verified adoptions while blocking all outbound satoshi spend.",
  },
];

export function defaultGuardrailPolicy() {
  return {
    schema: "nektar-market-policy/v1",
    preset: "guardrail",
    network: state.host?.network || "main",
    capabilities: {
      human: {
        discover: true,
        publishPublic: true,
        publishContext: true,
        publishVault: false,
        retract: true,
        buyFree: true,
        buyPaid: true,
        bountyPost: true,
        bountyFulfill: true,
        reclaim: true,
        policyAdmin: true,
      },
      agent: {
        discover: true,
        publishPublic: false,
        publishContext: false,
        publishVault: false,
        retract: false,
        buyFree: true,
        buyPaid: false,
        bountyPost: false,
        bountyFulfill: false,
        reclaim: false,
        policyAdmin: false,
      },
    },
    publish: {
      allowedSpaces: [],
      blockedSpaces: [],
      allowedDomains: [],
      blockedDomains: [],
      blockUnverifiedAiDrafts: true,
      scanPublicTeaserForSecrets: true,
      vaultSaleMode: "disabled",
      vaultAllowedBuyers: [],
      autoIncludeRefinesLineage: true,
      defaultPriceSats: 0,
      defaultTtlHours: 168,
      defaultHubs: [],
      defaultProductKind: "memory_packet",
      defaultEpochSpan: 4,
    },
    spend: {
      perTxCapSats: 2500,
      periodCapSats: 10000,
      periodWindowSec: 86400,
      totalBudgetSats: 50000,
      maxFeeSats: 250,
      zeroConfMaxSats: 10000,
      destAllowlist: [],
      blockedHandles: [],
      destCaps: [],
      rateLimitPerMin: 6,
      cbBurstPerMin: 6,
      cbMaxNewCounterparties: 5,
      escalateOverPerTx: true,
      escalateOffAllowlist: true,
    },
    incoming: {
      requireOriginSignature: true,
      requireFreshUtxo: true,
      defaultAdoptMode: "quarantine_by_seller",
      neverAutoCompileRules: true,
    },
    spaceOverrides: {},
  };
}

export function getActivePolicyEnvelope() {
  const env = state.marketPolicy || state.market?.policy || null;
  if (env && env.policy) return env;
  return {
    schema: "nektar-market-policy/v1",
    policy: defaultGuardrailPolicy(),
    humanManifestFingerprint: "",
    agentManifestFingerprint: "",
    policyDigest: "",
  };
}

export function getActiveMarketPolicy() {
  const base = defaultGuardrailPolicy();
  const cur = getActivePolicyEnvelope().policy || {};
  return {
    schema: cur.schema || base.schema,
    preset: cur.preset || base.preset,
    network: cur.network || base.network,
    capabilities: {
      human: Object.assign({}, base.capabilities.human, cur.capabilities?.human || {}),
      agent: Object.assign({}, base.capabilities.agent, cur.capabilities?.agent || {}, {
        publishVault: false,
        policyAdmin: false,
      }),
    },
    publish: Object.assign({}, base.publish, cur.publish || {}),
    spend: Object.assign({}, base.spend, cur.spend || {}),
    incoming: Object.assign({}, base.incoming, cur.incoming || {}, { neverAutoCompileRules: true }),
    spaceOverrides: Object.assign({}, cur.spaceOverrides || {}),
  };
}

function cleanSellerSlug(handle, pubHex) {
  const raw = String(handle || "").trim().replace(/^@+/, "");
  const local = raw.split("@")[0] || String(pubHex || "").slice(0, 10) || "peer";
  return local.toLowerCase().replace(/[^a-z0-9._-]+/g, "-").replace(/^-+|-+$/g, "") || "peer";
}

function listIncludesFold(list, val) {
  const needle = String(val || "").trim().toLowerCase();
  if (!needle || !Array.isArray(list)) return false;
  return list.some((x) => String(x || "").trim().toLowerCase() === needle);
}

// 0-ms deterministic client-side mirror of nektar-core/marketpolicy.Evaluate so every Picker row,
// Discover listing, and Bounty shows immediate Policy-First feedback without round-trips.
export function evaluatePolicyClientSide(req = {}) {
  const pol = getActiveMarketPolicy();
  const space = String(req.space || "").trim();
  const ov = (space && pol.spaceOverrides && pol.spaceOverrides[space.toLowerCase()]) || null;
  const effPerTx =
    ov && Number(ov.maxPerTxCapSats || 0) > 0 && (pol.spend.perTxCapSats === 0 || ov.maxPerTxCapSats < pol.spend.perTxCapSats)
      ? Number(ov.maxPerTxCapSats)
      : Number(pol.spend.perTxCapSats || 0);

  const level = Number(req.accessLevel || 0);
  const deliveryMode = level >= 80 ? "vault_e2e" : level >= 25 ? "context_e2e" : "public";
  const targetSpace =
    req.targetSpace ||
    (pol.incoming.defaultAdoptMode === "quarantine_by_seller"
      ? `market/${cleanSellerSlug(req.counterpartyHandle, req.counterpartyPubHex)}`
      : state.activeSpace || "personal");

  const deny = (code, reason, canOverride = false) => ({
    verdict: canOverride ? "ESCALATE" : "DENY",
    code,
    reason,
    canHumanOverride: canOverride,
    deliveryMode,
    resolvedTargetSpace: targetSpace,
  });

  const caps = pol.capabilities.human;
  const act = String(req.action || "publish").toLowerCase();
  const sats = Math.max(0, Number(req.priceSats || 0));

  if (act === "publish") {
    if (ov?.disablePublish) return deny("SPACE_ATTENUATED", `Publishing is disabled for project ${space}`);
    if (level >= 80) {
      if (!caps.publishVault || pol.publish.vaultSaleMode === "disabled" || ov?.disableVault) {
        return deny("VAULT_DISABLED", "Vault E2E sales are locked in Market Policy");
      }
      if (pol.publish.vaultSaleMode === "locked_notes_only" && req.vaultKind === "door") {
        return deny("VAULT_DOOR_BLOCKED", "Raw bsecret:// handles are locked (Locked Notes Only mode)");
      }
      if (pol.publish.vaultAllowedBuyers?.length && req.recipientHandle) {
        if (!listIncludesFold(pol.publish.vaultAllowedBuyers, req.recipientHandle)) {
          return deny("VAULT_BUYER_RESTRICTED", `Buyer ${req.recipientHandle} is not in Vault Allowed Buyers`);
        }
      }
    } else if (level >= 25) {
      if (!caps.publishContext || ov?.disableContext) {
        return deny("BRC179_DISABLED", "Private Context publishing is turned off in Market Policy");
      }
    } else if (!caps.publishPublic) {
      return deny("BRC179_DISABLED", "Public publishing is turned off in Market Policy");
    }

    if (space) {
      if (listIncludesFold(pol.publish.blockedSpaces, space)) {
        return deny("SPACE_BLOCKED", `Project ${space} is in Blocked Spaces`);
      }
      if (pol.publish.allowedSpaces?.length && !listIncludesFold(pol.publish.allowedSpaces, space)) {
        return deny("SPACE_NOT_ALLOWED", `Project ${space} is outside Allowed Spaces`);
      }
    }
    const blockedDoms = [...(pol.publish.blockedDomains || []), ...(ov?.blockedDomains || [])];
    for (const d of req.domains || []) {
      if (listIncludesFold(blockedDoms, d)) return deny("DOMAIN_BLOCKED", `Topic #${d} is blocked by Policy`);
      if (pol.publish.allowedDomains?.length && !listIncludesFold(pol.publish.allowedDomains, d)) {
        return deny("DOMAIN_NOT_ALLOWED", `Topic #${d} is outside Allowed Topics`);
      }
    }
    if (pol.publish.blockUnverifiedAiDrafts && req.epistemicBasis === "agent_unverified" && !req.humanOverrideConfirmed) {
      return deny("AI_DRAFT_BLOCKED", "Unverified AI draft (confirm in Memory first or override)", true);
    }
    if (pol.publish.scanPublicTeaserForSecrets && req.teaserTitle && SECRET_TEASER_RE.test(req.teaserTitle)) {
      return deny("TEASER_SECRET_DETECTED", "Public teaser contains a secret/token pattern");
    }
    return {
      verdict: "ALLOW",
      code: "OK",
      reason:
        level >= 80
          ? "Owner Vault E2E: Hub sees redacted teaser only; seals E2E to verified buyer"
          : level >= 25
            ? "Private Context E2E: Hub sees redacted teaser only; seals E2E to buyer"
            : "Passes Policy · Public verified fragment",
      canHumanOverride: false,
      deliveryMode,
      resolvedTargetSpace: targetSpace,
    };
  }

  if (act === "buy" || act === "bounty_post") {
    if (act === "buy") {
      if (sats === 0 && !caps.buyFree) return deny("BRC179_DISABLED", "Free adoptions are disabled in Market Policy");
      if (sats > 0 && !caps.buyPaid) return deny("BRC179_DISABLED", "Paid purchases are disabled in Market Policy");
      if (
        listIncludesFold(pol.spend.blockedHandles, req.counterpartyHandle) ||
        listIncludesFold(pol.spend.blockedHandles, req.counterpartyPubHex)
      ) {
        return deny("BLOCKED_COUNTERPARTY", "Seller is in Blocked Counterparties");
      }
    }
    if (act === "bounty_post" && !caps.bountyPost) {
      return deny("BRC179_DISABLED", "Posting Wanted bounties is disabled in Market Policy");
    }
    if (sats > 0 && !req.humanOverrideConfirmed) {
      if (effPerTx > 0 && sats > effPerTx) {
        return deny("OVER_PER_TX_CAP", `Exceeds ${formatSats(effPerTx)} per-action cap`, Boolean(pol.spend.escalateOverPerTx));
      }
      const spentToday = Number(state.market?.metrics?.spentSats || 0);
      if (pol.spend.periodCapSats > 0 && spentToday + sats > pol.spend.periodCapSats) {
        return deny("OVER_PERIOD_CAP", `Exceeds ${formatSats(pol.spend.periodCapSats)} 24h cap`, Boolean(pol.spend.escalateOverPerTx));
      }
      if (pol.spend.totalBudgetSats > 0 && spentToday + sats > pol.spend.totalBudgetSats) {
        return deny("OVER_TOTAL_BUDGET", `Exceeds ${formatSats(pol.spend.totalBudgetSats)} budget`, Boolean(pol.spend.escalateOverPerTx));
      }
    }
    return {
      verdict: "ALLOW",
      code: "OK",
      reason: act === "buy" ? `Passes Policy · adopts into ${targetSpace}` : "Passes Policy",
      canHumanOverride: false,
      deliveryMode,
      resolvedTargetSpace: targetSpace,
    };
  }

  return { verdict: "ALLOW", code: "OK", reason: "Passes Policy", canHumanOverride: false, deliveryMode, resolvedTargetSpace: targetSpace };
}

function csvJoin(arr) {
  return Array.isArray(arr) ? arr.join(", ") : "";
}

function csvSplit(str) {
  return String(str || "")
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

export async function fetchMarketPolicyFresh() {
  const res = await apiFetch("/api/judge/v1/market/policy").catch(() => null);
  if (res && res.envelope) {
    state.marketPolicy = res.envelope;
  }
  return getActivePolicyEnvelope();
}

export async function renderPolicyView(root) {
  if (!root) return;
  if (!state.marketPolicy) {
    await fetchMarketPolicyFresh();
  }
  const env = getActivePolicyEnvelope();
  const pol = getActiveMarketPolicy();
  const projects = collectSelectableProjects(state.activeSpace || "personal");
  const fpShort = env.humanManifestFingerprint ? env.humanManifestFingerprint.slice(0, 14) : "local";
  const agFpShort = env.agentManifestFingerprint ? env.agentManifestFingerprint.slice(0, 14) : "locked";
  const overridesEntries = Object.entries(pol.spaceOverrides || {});

  const capRows = [
    ["discover", "Browse & search Overlay Hub offers", "Tier 0 · Read-only"],
    ["publishPublic", "Publish Public memories", "Tier 2 · Public listing"],
    ["publishContext", "Publish Private Context memories (sealed E2E)", "Tier 3 · Buyer-encrypted"],
    ["publishVault", "Publish Vault items (Owner E2E release only)", "Tier 7 · Human owner only", true],
    ["buyFree", "Claim & adopt 0-sat free bundles", "Tier 1 · Quarantine import"],
    ["buyPaid", "Purchase paid memories within BRC-181 caps", "Tier 4 · Value transfer"],
    ["bountyPost", "Post Wanted bounties (bcommon/race)", "Tier 4 · Held reward"],
    ["bountyFulfill", "Fulfill Wanted bounties from local Memory", "Tier 3 · Rank claim"],
    ["retract", "Retract listings & sweep L1 carrier slots", "Tier 2 · Kill-switch"],
    ["reclaim", "Reclaim expired unfulfilled bounties/orders", "Tier 2 · Recovery"],
  ];

  root.innerHTML = `<div class="pol-shell">
    <div class="ag-top-bar">
      <button id="pol-back-mkt" class="ag-back-link" type="button">← Back to Market</button>
      <div class="pol-top-actions">
        <span class="pill mono" title="Deterministic BRC-179 SHA-256 Capability Manifest Fingerprint">BRC-179 #${esc(fpShort)}</span>
        <button id="pol-export-btn" class="ghost-btn sm" type="button">Export .policy.json</button>
        <label class="ghost-btn sm pol-import-lbl" for="pol-import-file">Import .policy.json</label>
        <input id="pol-import-file" type="file" accept=".json,application/json" class="hidden">
      </div>
    </div>

    <section class="card pol-hero-card">
      <div class="pol-hero-head">
        <div>
          <h2 class="ag-title">Market Policy</h2>
          <p class="ag-subtitle">Evaluated first in &lt;1 ms across the App, CLI, and MCP agents (BRC-179 Capabilities + BRC-181 Spend &amp; Quarantine Policy).</p>
        </div>
        <span class="pill pill-ok">Active: ${esc(pol.preset || "custom")}</span>
      </div>

      <div class="pol-preset-grid">
        ${PRESET_DEFINITIONS.map(
          (pr) => `<button type="button" class="pol-preset-tile${pol.preset === pr.id ? " is-active" : ""}" data-pol-preset="${esc(pr.id)}">
            <div class="pol-preset-top">
              <strong>${esc(pr.label)}</strong>
              <span class="pill">${esc(pr.badge)}</span>
            </div>
            <span class="section-sub">${esc(pr.summary)}</span>
          </button>`
        ).join("")}
      </div>
    </section>

    <form id="pol-main-form" class="pol-grid-stack">
      <section class="card form-stack">
        <div class="section-head">
          <div>
            <strong>1. Capabilities (BRC-179 Manifest)</strong>
            <div class="section-sub">What you can do in the UI/CLI versus what autonomous AI agents (MCP) may execute without asking. Agent digest: <code class="mono">#${esc(agFpShort)}</code></div>
          </div>
        </div>
        <div class="pol-cap-table">
          <div class="pol-cap-hdr">
            <span>Capability</span>
            <span>Risk tier</span>
            <span>You (App/CLI)</span>
            <span>AI Agents (MCP)</span>
          </div>
          ${capRows
            .map(
              ([key, label, tier, agentHardLocked]) => `<div class="pol-cap-row">
                <span><strong>${esc(label)}</strong></span>
                <span class="section-sub mono">${esc(tier)}</span>
                <label class="pol-cb-cell"><input type="checkbox" data-cap-human="${esc(key)}" ${pol.capabilities.human[key] ? "checked" : ""}><span>Allow</span></label>
                ${
                  agentHardLocked
                    ? `<span class="pill pill-bad" title="Permanently hard-blocked in code: AI agents can never touch Vault items">Hard-locked OFF</span>`
                    : `<label class="pol-cb-cell"><input type="checkbox" data-cap-agent="${esc(key)}" ${pol.capabilities.agent[key] ? "checked" : ""}><span>Allow</span></label>`
                }
              </div>`
            )
            .join("")}
        </div>
      </section>

      <div class="pol-two-col">
        <section class="card form-stack">
          <div>
            <strong>2. Publishing Defaults &amp; Private / Vault E2E Safety</strong>
            <div class="section-sub">Pre-fills the Publish picker automatically. Private Context and Vault payloads never touch public Hubs in plaintext.</div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-def-sats">Default price (sats)</label>
              <input id="pol-def-sats" class="text-input mono" type="number" min="0" value="${Number(pol.publish.defaultPriceSats || 0)}">
            </div>
            <div>
              <label class="field-label" for="pol-def-ttl">Default listing TTL (hours)</label>
              <input id="pol-def-ttl" class="text-input mono" type="number" min="1" max="720" value="${Number(pol.publish.defaultTtlHours || 168)}">
            </div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-vault-mode">Vault E2E sale mode (Human owner only)</label>
              <select id="pol-vault-mode" class="select-input">
                <option value="disabled"${pol.publish.vaultSaleMode === "disabled" ? " selected" : ""}>Disabled (Vault completely off-market)</option>
                <option value="locked_notes_only"${pol.publish.vaultSaleMode === "locked_notes_only" ? " selected" : ""}>Locked Notes Only (E2E to buyer; raw bsecret:// blocked)</option>
                <option value="all_with_confirmation"${pol.publish.vaultSaleMode === "all_with_confirmation" ? " selected" : ""}>All Vault items with explicit owner confirmation (E2E)</option>
              </select>
            </div>
            <div>
              <label class="field-label" for="pol-vault-buyers">Vault allowed buyers (optional @handles)</label>
              <input id="pol-vault-buyers" class="text-input mono" type="text" value="${esc(csvJoin(pol.publish.vaultAllowedBuyers))}" placeholder="@alice@nektar.run, @audit@corp.com">
            </div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-allow-spaces">Allowed Project Spaces (blank = all non-blocked)</label>
              <input id="pol-allow-spaces" class="text-input mono" type="text" value="${esc(csvJoin(pol.publish.allowedSpaces))}" placeholder="personal, nektar">
            </div>
            <div>
              <label class="field-label" for="pol-block-spaces">Blocked Project Spaces</label>
              <input id="pol-block-spaces" class="text-input mono" type="text" value="${esc(csvJoin(pol.publish.blockedSpaces))}" placeholder="client-nda, internal-hr">
            </div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-block-doms">Blocked Topics (#domains)</label>
              <input id="pol-block-doms" class="text-input mono" type="text" value="${esc(csvJoin(pol.publish.blockedDomains))}" placeholder="credentials, customer-pii">
            </div>
            <div>
              <label class="field-label" for="pol-def-hubs">Default Overlay Hubs</label>
              <input id="pol-def-hubs" class="text-input mono" type="text" value="${esc(csvJoin(pol.publish.defaultHubs))}" placeholder="Use active connected Hubs">
            </div>
          </div>
          <label class="todo-item"><input id="pol-inc-refines" type="checkbox" ${pol.publish.autoIncludeRefinesLineage ? "checked" : ""}><span>Auto-include upstream <code>Refines</code> lineage so cross-user links never break</span></label>
          <label class="todo-item"><input id="pol-blk-drafts" type="checkbox" ${pol.publish.blockUnverifiedAiDrafts ? "checked" : ""}><span>Block unverified AI drafts until human-confirmed (or 1-click overridden)</span></label>
          <label class="todo-item"><input id="pol-scan-teaser" type="checkbox" ${pol.publish.scanPublicTeaserForSecrets ? "checked" : ""}><span>Scan public Hub teaser titles for accidental secrets before broadcast</span></label>
        </section>

        <section class="card form-stack">
          <div>
            <strong>3. Spend Caps &amp; Circuit Breakers (BRC-181)</strong>
            <div class="section-sub">Caps outbound satoshis across purchases and Wanted bounties, with 1-click human override on soft caps.</div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-cap-tx">Per-action cap (sats)</label>
              <input id="pol-cap-tx" class="text-input mono" type="number" min="0" value="${Number(pol.spend.perTxCapSats || 0)}">
            </div>
            <div>
              <label class="field-label" for="pol-cap-day">24-hour period cap (sats)</label>
              <input id="pol-cap-day" class="text-input mono" type="number" min="0" value="${Number(pol.spend.periodCapSats || 0)}">
            </div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-cap-life">Lifetime total budget (sats, 0 = unlimited)</label>
              <input id="pol-cap-life" class="text-input mono" type="number" min="0" value="${Number(pol.spend.totalBudgetSats || 0)}">
            </div>
            <div>
              <label class="field-label" for="pol-cap-fee">Max network fee (sats)</label>
              <input id="pol-cap-fee" class="text-input mono" type="number" min="1" value="${Number(pol.spend.maxFeeSats || 250)}">
            </div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-zeroconf">0-conf fast-accept max (sats)</label>
              <input id="pol-zeroconf" class="text-input mono" type="number" min="0" value="${Number(pol.spend.zeroConfMaxSats || 10000)}">
            </div>
            <div>
              <label class="field-label" for="pol-burst">Burst circuit breaker (paid actions/min)</label>
              <input id="pol-burst" class="text-input mono" type="number" min="1" value="${Number(pol.spend.cbBurstPerMin || 6)}">
            </div>
          </div>
          <div class="mid-grid">
            <div>
              <label class="field-label" for="pol-dest-allow">Trusted Hubs / Sellers allowlist (blank = all)</label>
              <input id="pol-dest-allow" class="text-input mono" type="text" value="${esc(csvJoin(pol.spend.destAllowlist))}" placeholder="https://overlay.nektar.run">
            </div>
            <div>
              <label class="field-label" for="pol-blk-handles">Blocked Seller @handles or pubkeys</label>
              <input id="pol-blk-handles" class="text-input mono" type="text" value="${esc(csvJoin(pol.spend.blockedHandles))}" placeholder="@spam@example.com">
            </div>
          </div>
          <label class="todo-item"><input id="pol-esc-tx" type="checkbox" ${pol.spend.escalateOverPerTx ? "checked" : ""}><span>Allow 1-click human override when an action exceeds soft satoshi caps</span></label>
          <label class="todo-item"><input id="pol-esc-dest" type="checkbox" ${pol.spend.escalateOffAllowlist ? "checked" : ""}><span>Allow 1-click human override for new Hubs/sellers outside allowlist</span></label>
        </section>
      </div>

      <section class="card form-stack">
        <div>
          <strong>4. Incoming Trust, Quarantine &amp; Per-Project Tightening</strong>
          <div class="section-sub">Controls how purchased or free memories enter your device and lets individual projects tighten global caps monotonically.</div>
        </div>
        <div class="mid-grid">
          <div>
            <label class="field-label" for="pol-adopt-mode">Default adopt destination</label>
            <select id="pol-adopt-mode" class="select-input">
              <option value="quarantine_by_seller"${pol.incoming.defaultAdoptMode === "quarantine_by_seller" ? " selected" : ""}>Quarantine in market/&lt;seller&gt; (Tainted &amp; unpinned · Recommended)</option>
              <option value="active_space"${pol.incoming.defaultAdoptMode === "active_space" ? " selected" : ""}>Active Project Space (still marked Tainted &amp; unpinned)</option>
            </select>
          </div>
          <div style="display:flex;flex-direction:column;justify-content:center;gap:6px">
            <label class="todo-item"><input id="pol-req-sig" type="checkbox" ${pol.incoming.requireOriginSignature ? "checked" : ""}><span>Require verified creator signature &amp; unbroken <code>TransferHop</code> chain</span></label>
            <label class="todo-item"><input id="pol-req-utxo" type="checkbox" ${pol.incoming.requireFreshUtxo ? "checked" : ""}><span>Reject superseded, contradicted, or forgotten fragments on Overlay freshness check</span></label>
            <label class="todo-item"><input type="checkbox" checked disabled><span>Never auto-compile executable Mangle Rules from adopted memories (permanently enforced)</span></label>
          </div>
        </div>

        <div class="pol-attenuate-box">
          <div class="section-head">
            <span class="field-label" style="margin:0">Optional Per-Project Tightening (BRC-181 Monotonic Attenuation · can only tighten, never loosen)</span>
          </div>
          ${
            overridesEntries.length
              ? `<div class="stack-list" style="margin-bottom:8px">
                  ${overridesEntries
                    .map(
                      ([spName, ov]) => `<div class="list-row">
                        <span class="mono"><strong>${esc(spName)}</strong> · ${[
                          ov.disablePublish ? "publish disabled" : "",
                          ov.disableContext ? "no Context" : "",
                          ov.disableVault ? "no Vault" : "",
                          ov.maxPerTxCapSats ? `max ${formatSats(ov.maxPerTxCapSats)}` : "",
                        ]
                          .filter(Boolean)
                          .join(", ") || "tightened"}</span>
                        <button type="button" class="ghost-btn sm" data-del-space-ov="${esc(spName)}">Remove</button>
                      </div>`
                    )
                    .join("")}
                </div>`
              : ""
          }
          <div class="pol-ov-bar">
            <select id="pol-ov-space" class="select-input mono">
              ${projects.map((p) => `<option value="${esc(p)}">${esc(p)}</option>`).join("")}
            </select>
            <label class="pol-cb-cell"><input id="pol-ov-nopub" type="checkbox"><span>Disable publish</span></label>
            <label class="pol-cb-cell"><input id="pol-ov-noctx" type="checkbox"><span>Block Context/Vault</span></label>
            <input id="pol-ov-cap" class="text-input mono" type="number" min="0" placeholder="Tighter max sats">
            <button type="button" class="ghost-btn sm" id="pol-ov-add">Add project override</button>
          </div>
        </div>

        <div style="display:flex;justify-content:flex-end;gap:10px">
          <button type="submit" class="primary-btn" id="pol-save-btn">Save &amp; Sign Market Policy</button>
        </div>
      </section>
    </form>
  </div>`;

  bindPolicyViewEvents(root, pol);
}

function collectPolicyFromForm(root, basePol) {
  const next = JSON.parse(JSON.stringify(basePol));
  next.preset = "custom";
  root.querySelectorAll("[data-cap-human]").forEach((cb) => {
    next.capabilities.human[cb.dataset.capHuman] = Boolean(cb.checked);
  });
  root.querySelectorAll("[data-cap-agent]").forEach((cb) => {
    next.capabilities.agent[cb.dataset.capAgent] = Boolean(cb.checked);
  });
  const vaultMode = root.querySelector("#pol-vault-mode").value;
  next.publish.vaultSaleMode = vaultMode;
  if (vaultMode !== "disabled") {
    next.capabilities.human.publishVault = true;
  }
  next.publish.defaultPriceSats = Math.max(0, Number(root.querySelector("#pol-def-sats").value || 0));
  next.publish.defaultTtlHours = Math.max(1, Number(root.querySelector("#pol-def-ttl").value || 168));
  next.publish.vaultAllowedBuyers = csvSplit(root.querySelector("#pol-vault-buyers").value);
  next.publish.allowedSpaces = csvSplit(root.querySelector("#pol-allow-spaces").value);
  next.publish.blockedSpaces = csvSplit(root.querySelector("#pol-block-spaces").value);
  next.publish.blockedDomains = csvSplit(root.querySelector("#pol-block-doms").value);
  next.publish.defaultHubs = csvSplit(root.querySelector("#pol-def-hubs").value);
  next.publish.autoIncludeRefinesLineage = Boolean(root.querySelector("#pol-inc-refines").checked);
  next.publish.blockUnverifiedAiDrafts = Boolean(root.querySelector("#pol-blk-drafts").checked);
  next.publish.scanPublicTeaserForSecrets = Boolean(root.querySelector("#pol-scan-teaser").checked);

  next.spend.perTxCapSats = Math.max(0, Number(root.querySelector("#pol-cap-tx").value || 0));
  next.spend.periodCapSats = Math.max(0, Number(root.querySelector("#pol-cap-day").value || 0));
  next.spend.totalBudgetSats = Math.max(0, Number(root.querySelector("#pol-cap-life").value || 0));
  next.spend.maxFeeSats = Math.max(1, Number(root.querySelector("#pol-cap-fee").value || 250));
  next.spend.zeroConfMaxSats = Math.max(0, Number(root.querySelector("#pol-zeroconf").value || 0));
  next.spend.cbBurstPerMin = Math.max(1, Number(root.querySelector("#pol-burst").value || 6));
  next.spend.rateLimitPerMin = next.spend.cbBurstPerMin;
  next.spend.destAllowlist = csvSplit(root.querySelector("#pol-dest-allow").value);
  next.spend.blockedHandles = csvSplit(root.querySelector("#pol-blk-handles").value);
  next.spend.escalateOverPerTx = Boolean(root.querySelector("#pol-esc-tx").checked);
  next.spend.escalateOffAllowlist = Boolean(root.querySelector("#pol-esc-dest").checked);

  next.incoming.defaultAdoptMode = root.querySelector("#pol-adopt-mode").value;
  next.incoming.requireOriginSignature = Boolean(root.querySelector("#pol-req-sig").checked);
  next.incoming.requireFreshUtxo = Boolean(root.querySelector("#pol-req-utxo").checked);
  next.incoming.neverAutoCompileRules = true;
  return next;
}

function bindPolicyViewEvents(root, pol) {
  root.querySelector("#pol-back-mkt").onclick = () => switchTab("market");

  root.querySelectorAll("[data-pol-preset]").forEach((btn) => {
    btn.onclick = async () => {
      try {
        const res = await apiFetch("/api/judge/v1/market/policy", {
          method: "POST",
          body: { preset: btn.dataset.polPreset },
        });
        if (res?.envelope) state.marketPolicy = res.envelope;
        showToast(`Applied ${btn.dataset.polPreset} Market Policy preset`);
        await renderPolicyView(root);
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });

  root.querySelector("#pol-export-btn").onclick = async () => {
    try {
      const res = await apiFetch("/api/judge/v1/market/policy/export");
      const raw = res?.raw || JSON.stringify(res?.envelope || getActivePolicyEnvelope(), null, 2);
      const blob = new Blob([raw], { type: "application/json;charset=utf-8" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = res?.filename || "nektar-market.policy.json";
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      setTimeout(() => URL.revokeObjectURL(url), 1000);
      showToast("Exported signed nektar-market.policy.json");
    } catch (e) {
      showToast(e.message, true);
    }
  };

  const impInput = root.querySelector("#pol-import-file");
  impInput.onchange = async () => {
    const file = impInput.files && impInput.files[0];
    if (!file) return;
    try {
      const text = await file.text();
      const res = await apiFetch("/api/judge/v1/market/policy/import", {
        method: "POST",
        body: { raw: text },
      });
      if (res?.envelope) state.marketPolicy = res.envelope;
      showToast(`Verified and imported ${file.name}`);
      await renderPolicyView(root);
    } catch (e) {
      showToast(`Policy import rejected: ${e.message}`, true);
    } finally {
      impInput.value = "";
    }
  };

  root.querySelectorAll("[data-del-space-ov]").forEach((btn) => {
    btn.onclick = async () => {
      const next = collectPolicyFromForm(root, pol);
      delete next.spaceOverrides[btn.dataset.delSpaceOv];
      try {
        const res = await apiFetch("/api/judge/v1/market/policy", { method: "POST", body: { policy: next } });
        if (res?.envelope) state.marketPolicy = res.envelope;
        showToast(`Removed override for ${btn.dataset.delSpaceOv}`);
        await renderPolicyView(root);
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });

  root.querySelector("#pol-ov-add").onclick = async () => {
    const sp = String(root.querySelector("#pol-ov-space").value || "").trim().toLowerCase();
    if (!sp) return;
    const next = collectPolicyFromForm(root, pol);
    next.spaceOverrides = next.spaceOverrides || {};
    next.spaceOverrides[sp] = {
      disablePublish: Boolean(root.querySelector("#pol-ov-nopub").checked),
      disableContext: Boolean(root.querySelector("#pol-ov-noctx").checked),
      disableVault: Boolean(root.querySelector("#pol-ov-noctx").checked),
      maxPerTxCapSats: Math.max(0, Number(root.querySelector("#pol-ov-cap").value || 0)),
    };
    try {
      const res = await apiFetch("/api/judge/v1/market/policy", { method: "POST", body: { policy: next } });
      if (res?.envelope) state.marketPolicy = res.envelope;
      showToast(`Saved project tightening for ${sp}`);
      await renderPolicyView(root);
    } catch (e) {
      showToast(e.message, true);
    }
  };

  root.querySelector("#pol-main-form").onsubmit = async (ev) => {
    ev.preventDefault();
    const saveBtn = root.querySelector("#pol-save-btn");
    saveBtn.disabled = true;
    saveBtn.textContent = "Signing...";
    try {
      const next = collectPolicyFromForm(root, pol);
      const res = await apiFetch("/api/judge/v1/market/policy", { method: "POST", body: { policy: next } });
      if (res?.envelope) state.marketPolicy = res.envelope;
      showToast("Signed and saved Market Policy");
      await refreshSlices(["marketPolicy", "market"]);
      await renderPolicyView(root);
    } catch (e) {
      saveBtn.disabled = false;
      saveBtn.textContent = "Save & Sign Market Policy";
      showToast(e.message, true);
    }
  };
}
