import {
  state,
  esc,
  formatAge,
  renderMarkdownSafe,
  apiFetch,
  showToast,
  openModal,
  closeModal,
  switchTab,
  openNewFragmentModal,
  openNewRuledOutModal,
  openPromoteToLawModal,
  refreshAll,
} from "./app.js";

const memoryState = {
  space: "",
  viewerKind: "owner",
  viewerClient: "",
  viewerKeyring: "",
  query: "",
  since: "",
  domain: "",
  zone: "",
  ruledOutOnly: false,
  whyOpen: false,
  selectedSeq: 0,
  revealedVaultSeq: 0,
  revealedVaultText: "",
  keyrings: [],
  viewRes: null,
  viewError: "",
  recallExplain: null,
  explore: null,
  exploreFallback: false,
  exploreError: "",
  navStack: [],
  navIndex: -1,
  pinnedJump: false,
  moreOpen: false,
  freshVerdicts: {},
  freshInFlight: {},
  freshFailed: {},
};

export function freshnessBadgeClass(badge) {
  if (badge === "green") return "pill-ok";
  if (badge === "red") return "pill-bad";
  if (badge === "orange") return "pill-warn";
  return "";
}

export function formatFreshnessVerdict(v) {
  const statusLabels = {
    CURRENT_AT_TIP: "Current",
    LATEST_BATCH_UNSPENT: "Latest batch (unspent)",
    SUPERSEDED: "Outdated",
    CONTRADICTED: "Outdated",
    FORGOTTEN: "Outdated",
    NEW_BATCHES_UNWITNESSED: "Newer batch unverified",
    EQUIVOCATION_DETECTED: "Fork conflict",
    UNCHECKED_SNAPSHOT: "Snapshot",
  };
  const badgeFallback = { green: "Current", red: "Outdated", orange: "Newer batches", gray: "Snapshot" };
  return {
    label: statusLabels[v.status] || badgeFallback[v.badge] || v.status || "Snapshot",
    badge: v.badge || "gray",
    status: v.status || "UNCHECKED_SNAPSHOT",
    summary: v.summary || "",
    latestUtxo: v.latestUtxo || null,
  };
}

const ANCESTOR_ORDER = [
  "refines",
  "supersedes",
  "contradicts",
  "qualifies",
  "corroborates",
  "derived_from",
  "fragment_ref",
];

const ANCESTOR_LABELS = {
  refines: "Refines",
  supersedes: "Supersedes",
  contradicts: "Contradicts",
  qualifies: "Qualifies",
  corroborates: "Corroborates",
  derived_from: "Derived from",
  fragment_ref: "References",
};

const DESCENDANT_LABELS = {
  supersedes: "Superseded by",
  superseded_by: "Superseded by",
  refines: "Refined by",
  refined_by: "Refined by",
  contradicts: "Contradicted by",
  contradicted_by: "Contradicted by",
  qualifies: "Qualified by",
  qualified_by: "Qualified by",
  corroborates: "Corroborated by",
  corroborated_by: "Corroborated by",
  derived_from: "Derived by",
  derived_by: "Derived by",
  fragment_ref: "Cited by",
  cited_by: "Cited by",
  backlink: "Back-references",
};

const DESCENDANT_ORDER = [
  "supersedes",
  "refines",
  "contradicts",
  "qualifies",
  "corroborates",
  "derived_from",
  "fragment_ref",
  "backlink",
];

function pushNavEntry(space, seq) {
  const sp = String(space || "").trim();
  const n = Number(seq || 0);
  if (!sp || n <= 0) return;
  const cur = memoryState.navStack[memoryState.navIndex];
  if (cur && cur.space === sp && cur.seq === n) return;
  const next = memoryState.navStack.slice(0, memoryState.navIndex + 1);
  next.push({ space: sp, seq: n });
  if (next.length > 40) next.shift();
  memoryState.navStack = next;
  memoryState.navIndex = next.length - 1;
}

export async function renderMemoryView(opts = {}) {
  const root = document.getElementById("view-memory");
  if (!root) return;

  const sp = opts.space || state.activeSpace || "personal";
  if (opts.space) {
    state.activeSpace = opts.space;
  }
  if (memoryState.space !== sp) {
    memoryState.space = sp;
    memoryState.selectedSeq = 0;
    memoryState.revealedVaultSeq = 0;
    memoryState.revealedVaultText = "";
    memoryState.explore = null;
    memoryState.exploreFallback = false;
    memoryState.exploreError = "";
    memoryState.pinnedJump = false;
  }
  if (opts.viewer) {
    memoryState.viewerKind = opts.viewer;
    memoryState.viewerClient = opts.clientId || "claude";
    memoryState.viewerKeyring = opts.clearanceRoot || "";
  }
  if (opts.zone !== undefined) memoryState.zone = opts.zone;
  if (opts.selectSeq) {
    memoryState.selectedSeq = Number(opts.selectSeq);
    memoryState.pinnedJump = true;
    if (!opts.skipNavPush) {
      pushNavEntry(sp, memoryState.selectedSeq);
    }
  }

  await loadMemoryData(sp);
  if (memoryState.selectedSeq > 0 && memoryState.navStack.length === 0) {
    pushNavEntry(sp, memoryState.selectedSeq);
  }
  paintMemoryStage(root, sp);
}

async function fetchFragmentExplore(sp, seq) {
  const encSp = encodeURIComponent(sp);
  try {
    const data = await apiFetch(`/api/memory/v1/spaces/${encSp}/fragments/${seq}/explore`);
    return { data, fallback: false, error: "" };
  } catch (err) {
    if (err && err.status === 404) {
      try {
        const lin = await apiFetch(`/api/memory/v1/spaces/${encSp}/fragments/${seq}/lineage`);
        return {
          data: {
            space: sp,
            seq,
            root: {
              space: sp,
              seq,
              commitHash: lin.commitHash || "",
            },
            ancestors: [],
            descendants: [],
            edges: [],
            receipts: [],
            backlinks: [],
            vertices: lin.vertices || [],
            freshness: lin.freshness || null,
            epistemicBasis: lin.epistemicBasis || "",
            decayRemainingSec: lin.decayRemainingSec || 0,
            commitHash: lin.commitHash || "",
          },
          fallback: true,
          error: "",
        };
      } catch (lErr) {
        return { data: null, fallback: true, error: String(lErr?.message || "Could not load fragment lineage.") };
      }
    }
    return { data: null, fallback: false, error: String(err?.message || "Could not load fragment explorer.") };
  }
}

async function loadMemoryData(sp) {
  memoryState.viewError = "";
  const [krRes, viewRes] = await Promise.all([
    apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/keyrings`).catch(() => ({ keyrings: [] })),
    apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/view-as`, {
      method: "POST",
      body: {
        space: sp,
        viewerKind: memoryState.viewerKind,
        clientId: memoryState.viewerClient,
        clearanceRoot: memoryState.viewerKeyring,
        query: memoryState.query,
        domain: memoryState.domain,
        zone: memoryState.zone,
        limit: 120,
      },
    }).catch((err) => {
      memoryState.viewError = String(err?.message || "Could not load notes for this space.");
      return { fragments: [], currentEpoch: 1, activeLawCount: 0, visibleCount: 0, sealedCount: 0 };
    }),
  ]);
  memoryState.keyrings = krRes.keyrings || [];
  memoryState.viewRes = viewRes;

  if (memoryState.query && memoryState.whyOpen) {
    memoryState.recallExplain = await apiFetch("/api/memory/v1/recall", {
      method: "POST",
      body: {
        space: sp,
        query: memoryState.query,
        domain: memoryState.domain,
        since: memoryState.since,
        explain: true,
        ownerView: memoryState.viewerKind === "owner",
        limit: 20,
      },
    }).catch(() => null);
  } else {
    memoryState.recallExplain = null;
  }

  const frags = viewRes.fragments || [];
  if (!memoryState.selectedSeq || (!memoryState.pinnedJump && !frags.some((f) => f.seq === memoryState.selectedSeq))) {
    memoryState.selectedSeq = frags.length ? frags[0].seq : 0;
  }
  if (memoryState.selectedSeq > 0) {
    const expRes = await fetchFragmentExplore(sp, memoryState.selectedSeq);
    memoryState.explore = expRes.data;
    memoryState.exploreFallback = expRes.fallback;
    memoryState.exploreError = expRes.error;
  } else {
    memoryState.explore = null;
    memoryState.exploreFallback = false;
    memoryState.exploreError = "";
  }
}

function firstLineSummary(text, fallback) {
  const clean = String(text || "")
    .replace(/^\[⚠[^\]]+\]\s*/g, "")
    .split("\n")
    .map((l) => l.replace(/^[#>*\-\s]+/, "").trim())
    .find((l) => l.length > 0);
  return clean ? clean.slice(0, 88) : fallback;
}

function zoneBadgeClass(z) {
  if (z === "Public") return "zone-public";
  if (z === "Locked Vault") return "zone-vault";
  return "zone-work";
}

function basisLabel(basis) {
  switch (String(basis || "")) {
    case "agent_unverified": return "Saved by AI (unverified)";
    case "grounded": return "Verified against code";
    case "owner_asserted":
    default: return "Saved by you";
  }
}

function hasExplainSignals(exp) {
  return Boolean(exp && Array.isArray(exp.signals) && exp.signals.length > 0);
}

function zoneLabelFromItem(item) {
  const raw = String(item?.zone || item?.accessZone || "").trim();
  const low = raw.toLowerCase();
  if (raw === "Public" || low === "public") return "Public";
  if (raw === "Locked Vault" || low.includes("lock") || low.includes("secret")) return "Locked Vault";
  if (raw === "Working Memory" || low === "working_memory" || low === "working memory") return "Working Memory";
  const hasLevel = item && item.level !== undefined && item.level !== null && item.level !== "";
  if (hasLevel) {
    const lvl = Number(item.level);
    if (lvl >= 80) return "Locked Vault";
    if (lvl === 0) return "Public";
  }
  return "Working Memory";
}

function hasExplicitZone(item) {
  if (!item) return false;
  if (item.zone || item.accessZone) return true;
  return item.level !== undefined && item.level !== null && item.level !== "";
}

function normRelKey(raw) {
  return String(raw || "").trim().toLowerCase().replace(/-/g, "_");
}

function canonicalDescGroupKey(raw) {
  const k = normRelKey(raw);
  if (k === "superseded_by") return "supersedes";
  if (k === "refined_by") return "refines";
  if (k === "contradicted_by") return "contradicts";
  if (k === "qualified_by") return "qualifies";
  if (k === "corroborated_by") return "corroborates";
  if (k === "derived_by") return "derived_from";
  if (k === "cited_by") return "fragment_ref";
  return k || "backlink";
}

function shortHash(val, len = 14) {
  const s = String(val || "").trim();
  if (!s) return "";
  return s.length > len ? `${s.slice(0, len)}…` : s;
}

function resolveSelectedFragment(sp, frags) {
  const hit = frags.find((f) => f.seq === memoryState.selectedSeq);
  if (hit) return hit;
  if (memoryState.pinnedJump && memoryState.selectedSeq > 0 && memoryState.explore && memoryState.explore.seq === memoryState.selectedSeq && memoryState.explore.root) {
    const r = memoryState.explore.root;
    const zone = zoneLabelFromItem(r);
    const isOwner = memoryState.viewerKind === "owner";
    const isVault = zone === "Locked Vault";
    return {
      seq: r.seq || memoryState.selectedSeq,
      accessZone: zone,
      domain: r.domain || "default",
      epoch: r.epoch || 1,
      hdp: r.hdp || "",
      leaf: r.leaf || "",
      path: r.path || "",
      class: r.class || "",
      anchorTxid: r.anchorTxid || "",
      previewText: isOwner && !isVault ? (r.text || "") : "",
      visible: isOwner && !isVault && !r.dangling,
      sealReason: r.dangling
        ? "Dangling fragment reference"
        : isVault
          ? "Sealed in Locked Vault"
          : r.forgotten
            ? "Forgotten fragment"
            : "Hidden from this viewer",
      dangling: Boolean(r.dangling),
      forgotten: Boolean(r.forgotten),
      syntheticFromExplore: true,
    };
  }
  return null;
}

function paintMemoryStage(root, sp) {
  const vr = memoryState.viewRes || { fragments: [] };
  const allFrags = vr.fragments || [];
  const isRuledOut = (f) => f && (f.class === "ruled_out" || String(f.previewText || "").includes("::EXCLUDE{"));
  const frags = memoryState.ruledOutOnly ? allFrags.filter(isRuledOut) : allFrags;
  const sel = resolveSelectedFragment(sp, frags);
  const laws = (state.activeLaw && state.activeLaw.activeLaw) || [];
  const spObj = state.spaces.find((s) => (s.repo || s.name) === sp) || { state: "active" };
  const spPaused = spObj.state === "paused";
  const otherWithNotes = (state.spaces || []).filter((s) => (s.repo || s.name) !== sp && Number(s.noteCount || 0) > 0);

  const viewerVal = memoryState.viewerKind === "agent"
    ? `agent:${memoryState.viewerClient}`
    : memoryState.viewerKind === "keyring"
      ? `keyring:${memoryState.viewerKeyring}`
      : memoryState.viewerKind;
  const filterVal = memoryState.ruledOutOnly ? "__ruled_out__" : (memoryState.zone || "");

  const agentNames = { claude: "Claude", cursor: "Cursor", codex: "Codex", hermes: "Hermes", gemini: "Gemini" };
  const agentOpts = Object.entries(agentNames).map(([id, label]) =>
    `<option value="agent:${id}"${viewerVal === `agent:${id}` ? " selected" : ""}>Viewing as: ${label}</option>`
  ).join("");
  const krOpts = memoryState.keyrings.map((k) => {
    const root8 = String(k.clearanceRoot || "").slice(0, 8);
    const st = k.revokedUnix > 0 ? "revoked" : `E${k.minEpoch}..E${k.maxEpoch}`;
    const val = `keyring:${k.clearanceRoot}`;
    return `<option value="${esc(val)}"${viewerVal === val ? " selected" : ""}>Viewing as Key: ${esc(k.label || root8)} (${st})</option>`;
  }).join("");

  const activeViewerName = memoryState.viewerKind === "agent"
    ? (agentNames[memoryState.viewerClient] || memoryState.viewerClient)
    : memoryState.viewerKind === "untrusted"
      ? "a stranger's webpage"
      : memoryState.viewerKind === "keyring"
        ? "a shared Handoff Key"
        : "You";

  const activeLawStrip = laws.length
    ? `<div class="active-law-strip">
        <div>
          <strong style="color:var(--ok)">${laws.length} Rule${laws.length > 1 ? "s" : ""} active</strong>
          <span class="section-sub"> — blocked automatically outside the AI: </span>
          ${laws.slice(0, 3).map((g) => `<span class="pill pill-ok mono">#${g.seq} ${esc((g.targetPattern || g.templateKind || "rule").slice(0, 26))}</span>`).join(" ")}
        </div>
        <button id="br-go-law" class="ghost-btn sm" type="button">Test Rules →</button>
      </div>`
    : "";

  const viewAsBanner = memoryState.viewerKind !== "owner"
    ? `<div class="banner banner-warn">
        <div>
          <strong>Viewing as ${esc(activeViewerName)}</strong>
          <span class="section-sub"> — ${vr.visibleCount || 0} note(s) visible · ${vr.sealedCount || 0} hidden.</span>
        </div>
        <button id="br-reset-owner" class="primary-btn sm" type="button">Back to You</button>
      </div>`
    : "";

  const errBanner = memoryState.viewError
    ? `<div class="banner banner-bad">
        <div><strong>Couldn't load notes for ${esc(sp)}:</strong> ${esc(memoryState.viewError)}</div>
        <button id="br-retry-load" class="ghost-btn sm" type="button">Retry</button>
      </div>`
    : "";

  let whyBanner = "";
  if (memoryState.whyOpen && memoryState.recallExplain) {
    const sup = memoryState.recallExplain.suppressed || {};
    const supParts = [
      sup.lockedWithheld ? `${sup.lockedWithheld} secret(s) hidden` : "",
      sup.paused ? `${sup.paused} paused` : "",
      sup.superseded ? `${sup.superseded} replaced` : "",
      sup.timeFiltered ? `${sup.timeFiltered} older than filter` : "",
      sup.domainFiltered ? `${sup.domainFiltered} other topic` : "",
      sup.authorityDemoted ? `${sup.authorityDemoted} conflicting note(s) ranked lower` : "",
    ].filter(Boolean);
    whyBanner = `<div class="banner banner-info">
      <div>
        <strong>Why these notes matched</strong>
        <span class="section-sub"> — exact keyword, code link &amp; Pinned Rule matching (zero AI guessing). ${esc(supParts.join(" · ") || "Nothing hidden.")}</span>
      </div>
    </div>`;
  }

  const streamHTML = frags.length
    ? frags.map((f) => {
        const isSel = sel && sel.seq === f.seq;
        const exp = memoryState.recallExplain?.explanations?.[`${sp}#${f.seq}`];
        const sigPills = hasExplainSignals(exp)
          ? exp.signals.slice(0, 2).map((s) => `<span class="pill mono">${esc(s.kind)}</span>`).join("")
          : "";
        const summary = f.visible
          ? firstLineSummary(f.previewText, `Note #${f.seq}`)
          : (f.sealReason || "Hidden from this viewer");
        const dom = f.domain && f.domain !== "default" ? `<span class="pill mono">${esc(f.domain)}</span>` : "";
        const fv = memoryState.freshVerdicts[`${sp}#${f.seq}`];
        const livePill = fv && fv.status !== "UNCHECKED_SNAPSHOT"
          ? `<span class="pill ${freshnessBadgeClass(fv.badge)}" title="${esc(fv.summary || fv.status)}">${esc(fv.label)}</span>`
          : "";
        return `<button type="button" class="frag-card ${isSel ? "selected" : ""} ${!f.visible && memoryState.viewerKind !== "owner" ? "sealed-dim" : ""}" data-frag-seq="${f.seq}">
          <div class="frag-top">
            <span class="frag-seq">#${f.seq}</span>
            <span class="frag-hdp">${formatAge(f.createdAt)}</span>
          </div>
          <div class="frag-summary">${esc(summary)}</div>
          <div class="frag-meta">
            <span class="pill ${zoneBadgeClass(f.accessZone)}">${esc(f.accessZone)}</span>
            ${dom}
            ${isRuledOut(f) ? `<span class="pill pill-bad">Ruled Out</span>` : ""}
            ${f.enforcedGate ? `<span class="pill pill-ok">Rule</span>` : ""}
            ${f.isAuthority ? `<span class="pill pill-amber">Pinned Rule</span>` : ""}
            ${f.authorityConflictSeq ? `<span class="pill pill-bad">Conflicts #${f.authorityConflictSeq}</span>` : ""}
            ${f.freshnessStatus === "drifted" || f.freshnessStatus === "stale" ? `<span class="pill pill-warn">${isRuledOut(f) ? "Re-check" : "Code changed"}</span>` : ""}
            ${livePill}
            ${f.paused ? `<span class="pill pill-warn">Paused</span>` : ""}
            ${sigPills}
          </div>
        </button>`;
      }).join("")
    : `<div class="card mem-empty-list">
        <div class="section-sub"><strong>No notes here${memoryState.query ? " match your search" : ""}.</strong></div>
        <div style="display:flex;flex-direction:column;gap:6px;margin-top:10px">
          <button id="br-empty-add" class="primary-btn sm" type="button">+ Save a note</button>
          ${otherWithNotes.slice(0, 3).map((o) => {
            const oname = o.repo || o.name;
            return `<button type="button" class="ghost-btn sm" data-switch-space="${esc(oname)}">Open ${esc(oname)} (${o.noteCount}) →</button>`;
          }).join("")}
        </div>
      </div>`;

  const moreOpenCls = memoryState.moreOpen ? "" : " hidden";
  root.innerHTML = `
    ${activeLawStrip}
    ${errBanner}
    ${viewAsBanner}
    <div class="card" style="padding:10px 14px">
      <div class="memory-toolbar">
        <input id="br-q" class="text-input" style="flex:1;min-width:180px" type="text" value="${esc(memoryState.query)}" placeholder="Search notes…">
        <select id="br-filter" class="select-input" style="width:154px">
          <option value=""${filterVal === "" ? " selected" : ""}>All notes</option>
          <option value="Working Memory"${filterVal === "Working Memory" ? " selected" : ""}>Working Memory</option>
          <option value="Public"${filterVal === "Public" ? " selected" : ""}>Public</option>
          <option value="Locked Vault"${filterVal === "Locked Vault" ? " selected" : ""}>Locked Vault</option>
          <option value="__ruled_out__"${filterVal === "__ruled_out__" ? " selected" : ""}>Ruled Out</option>
        </select>
        <select id="br-viewas" class="select-input" style="width:190px">
          <option value="owner"${viewerVal === "owner" ? " selected" : ""}>Viewing as: You</option>
          ${agentOpts}
          <option value="untrusted"${viewerVal === "untrusted" ? " selected" : ""}>Viewing as: Stranger (Web)</option>
          ${krOpts}
        </select>
        <div class="menu-wrap">
          <button id="br-more-btn" class="ghost-btn sm" type="button">More ▾</button>
          <div id="br-more-pop" class="popover${moreOpenCls}" style="min-width:236px">
            <div style="padding:4px 8px 6px">
              <label class="field-label" style="margin-bottom:3px">Date range</label>
              <select id="br-since" class="select-input">
                <option value=""${memoryState.since === "" ? " selected" : ""}>All time</option>
                <option value="24h"${memoryState.since === "24h" ? " selected" : ""}>Last 24 hours</option>
                <option value="7d"${memoryState.since === "7d" ? " selected" : ""}>Last 7 days</option>
                <option value="30d"${memoryState.since === "30d" ? " selected" : ""}>Last 30 days</option>
              </select>
            </div>
            <div class="pop-sep"></div>
            <button id="br-ro-new" class="pop-item" type="button"><span>+ Rule out a bad idea…</span></button>
            <button id="br-why-btn" class="pop-item" type="button"><span>${memoryState.whyOpen ? "Hide match reasons" : "Why these results?"}</span></button>
            <button id="br-keys-btn" class="pop-item" type="button"><span>Shared Keys</span><span class="pill">${memoryState.keyrings.length}</span></button>
            <button id="br-triage-btn" class="pop-item" type="button"><span>Health Check</span></button>
            <div class="pop-sep"></div>
            <button id="br-pause-sp" class="pop-item" type="button"><span>${spPaused ? "Resume space for AI" : "Pause space for AI"}</span></button>
          </div>
        </div>
      </div>
    </div>
    ${whyBanner}
    <div class="memory-grid">
      <div class="frag-stream">${streamHTML}</div>
      <div class="stage" id="br-detail-stage">${renderSelectedFragmentHTML(sp, sel, otherWithNotes)}</div>
    </div>`;

  bindBrainEvents(root, sp, sel, spPaused);
}

function renderSelectedFragmentHTML(sp, sel, otherWithNotes) {
  if (!sel) {
    return `<div class="md-preview-body mem-empty-state">
      <div>
        <h3 style="margin:0 0 6px;font-size:16px">Your shared AI notes live here.</h3>
        <div class="section-sub" style="max-width:440px;margin:0 auto">Save a decision, fix, or rule once — every connected AI remembers it, while secrets inside <code>[!LOCK]</code> stay hidden.</div>
        <div style="display:flex;gap:8px;justify-content:center;flex-wrap:wrap;margin-top:14px">
          <button id="br-empty-add-main" class="primary-btn sm" type="button">+ Save a note</button>
          ${(otherWithNotes || []).slice(0, 2).map((o) => {
            const oname = o.repo || o.name;
            return `<button type="button" class="ghost-btn sm" data-switch-space="${esc(oname)}">Open ${esc(oname)} (${o.noteCount}) →</button>`;
          }).join("")}
        </div>
      </div>
    </div>`;
  }
  const exp = memoryState.explore && memoryState.explore.seq === sel.seq ? memoryState.explore : null;
  const expRoot = (exp && exp.root) || {};
  const isVault = sel.accessZone === "Locked Vault";
  const vaultRevealed = isVault && memoryState.revealedVaultSeq === sel.seq;

  let bodyHTML = "";
  if (!sel.visible && !vaultRevealed) {
    bodyHTML = `<div class="banner banner-warn">
      <div>
        <strong>${esc(sel.sealReason || "Hidden note")}</strong>
        <div class="section-sub">${
          isVault && memoryState.viewerKind === "owner"
            ? "Hidden from all AI search, chat bots, and shared keys. You can peek at it briefly here."
            : "This viewer doesn't have permission to read this note."
        }</div>
      </div>
      ${isVault && memoryState.viewerKind === "owner" ? `<button id="br-reveal-vault" class="primary-btn sm" type="button">Reveal briefly</button>` : ""}
    </div>`;
  } else {
    const mdText = vaultRevealed ? memoryState.revealedVaultText : sel.previewText;
    bodyHTML = `${vaultRevealed ? `<div class="banner banner-warn" style="margin-bottom:10px"><span>Shown briefly in memory only — switching notes hides it again.</span></div>` : ""}
      ${renderMarkdownSafe(mdText)}`;
  }

  const fr = (exp && exp.freshness) || {};
  const driftDetail = fr.driftedFiles?.length
    ? `Code changed: ${fr.driftedFiles.join(", ")}`
    : fr.missingFiles?.length
      ? `File missing: ${fr.missingFiles.join(", ")}`
      : (sel.freshnessStatus === "drifted" || sel.freshnessStatus === "stale")
        ? "Code changed since commit"
        : "Matches current code";
  const decayNote = exp && exp.decayRemainingSec
    ? ` · expires in ${Math.ceil(exp.decayRemainingSec / 86400)}d if unverified`
    : "";
  const domVal = expRoot.domain || sel.domain || "default";
  const domChip = domVal && domVal !== "default"
    ? `<span class="pill mono">${esc(domVal)}</span>`
    : "";
  const rootForgotten = Boolean(expRoot.forgotten || sel.forgotten);
  const rootDangling = Boolean(expRoot.dangling || sel.dangling);
  const explorerHTML = renderFragmentExplorerHTML(sp, sel, exp);

  return `
    <div class="stage-head">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <span class="frag-seq" style="font-size:15px">${esc(sp)}#${sel.seq}</span>
        ${sel.createdAt ? `<span class="section-sub">${formatAge(sel.createdAt)}</span>` : ""}
        ${rootDangling ? `<span class="pill pill-bad">Dangling</span>` : ""}
        ${rootForgotten ? `<span class="pill pill-warn">Forgotten</span>` : ""}
      </div>
      <div style="display:flex;gap:5px;flex-wrap:wrap;align-items:center">
        <span class="pill ${zoneBadgeClass(sel.accessZone)}">${esc(sel.accessZone)}</span>
        ${domChip}
        ${sel.isAuthority ? `<span class="pill pill-amber">Pinned Rule</span>` : ""}
        ${sel.enforcedGate ? `<span class="pill pill-ok">Rule</span>` : ""}
        ${(() => {
          const leaf = expRoot.leaf || sel.leaf || "";
          if (!leaf) return "";
          const key = `${sp}#${sel.seq}`;
          const fv = memoryState.freshVerdicts[key];
          const inFlight = Boolean(memoryState.freshInFlight[key]);
          const cls = fv ? freshnessBadgeClass(fv.badge) : "explorer-crumb";
          const txt = inFlight ? "Checking…" : (fv ? fv.label : "Check live");
          const tip = (fv && fv.summary) || "Click to re-check Overlay Hubs + latest on-chain UTXO";
          return `<button id="br-check-fresh" type="button" class="pill ${cls}" title="${esc(tip)}">${esc(txt)}</button>`;
        })()}
      </div>
    </div>
    <div class="md-preview-body">${bodyHTML}</div>
    ${renderFreshnessUTXOPanel(memoryState.freshVerdicts && memoryState.freshVerdicts[`${sp}#${sel.seq}`])}
    <div class="spine-bar">
      <div class="section-sub">
        <strong>${esc(basisLabel((exp && exp.epistemicBasis) || sel.epistemicBasis))}</strong>${esc(decayNote)} · ${esc(driftDetail)}
      </div>
      <div style="display:flex;gap:6px;flex-wrap:wrap;padding-top:2px">
        ${!isVault && !sel.syntheticFromExplore ? `<button id="br-act-law" class="primary-btn sm" type="button">Make Rule…</button>` : ""}
        ${!isVault && !sel.syntheticFromExplore ? `<button id="br-act-auth" class="ghost-btn sm" type="button">${sel.isAuthority ? "Unpin Rule" : "Pin as Rule"}</button>` : ""}
        ${!sel.syntheticFromExplore && (((exp && exp.epistemicBasis) === "agent_unverified") || sel.authorityConflictSeq) ? `<button id="br-act-confirm" class="ghost-btn sm" type="button">Verify note</button>` : ""}
        ${sel.visible && !isVault && !sel.syntheticFromExplore ? `<button id="br-act-sup" class="ghost-btn sm" type="button">Edit…</button>` : ""}
        ${!isVault && !sel.syntheticFromExplore ? `<button id="br-act-refute" class="ghost-btn danger-subtle sm" type="button">Mark Wrong</button>` : ""}
        ${!sel.syntheticFromExplore ? `<button id="br-act-pause" class="ghost-btn sm" type="button">${sel.paused ? "Resume for AI" : "Pause for AI"}</button>` : ""}
      </div>
    </div>
    ${explorerHTML}`;
}

export function renderFreshnessUTXOPanel(fv) {
  if (!fv || !fv.latestUtxo) return "";
  const u = fv.latestUtxo;
  const shortHex = (s) => (s && s.length > 16 ? `${s.slice(0, 12)}…${s.slice(-4)}` : (s || "—"));
  const stateLabel = u.unspent ? "UNSPENT" : "SPENT";
  const hopNote = u.hops > 0 ? ` · ${u.hops} hop(s)` : "";
  const extra = u.closedOrReanchored ? " · closed/reanchored" : (u.truncated ? " · truncated" : "");
  return `
    <details class="spine-bar" style="margin-top:8px">
      <summary class="section-sub" style="cursor:pointer">
        <strong>Latest on-chain output:</strong> ${esc(shortHex(u.txid))}:${Number(u.outputIndex || 0)} · ${esc(stateLabel)}${esc(hopNote)}${esc(extra)} (N=${Number(u.n || 0)}, size=${Number(u.size || 0)})
      </summary>
      <div class="section-sub mono" style="padding-top:6px;line-height:1.5;word-break:break-all">
        <div>txid: ${esc(u.txid || "—")}:${Number(u.outputIndex || 0)}</div>
        <div>owner: ${esc(shortHex(u.ownerPub))} · N=${Number(u.n || 0)} · size=${Number(u.size || 0)}</div>
        <div>R: ${esc(shortHex(u.R))} · StateHash: ${esc(shortHex(u.stateHash))} · MmrRoot: ${esc(shortHex(u.mmrRoot))}</div>
        <div style="font-family:inherit;margin-top:3px">Hashes &amp; counters only — no plaintext on-chain. Fragment status uses the blinded SMT proof when available.</div>
      </div>
    </details>`;
}

function renderExplorerNodeRow(curSpace, node, extraLabel = "") {
  const sp = node.space || curSpace;
  const seq = Number(node.seq || 0);
  const dangling = Boolean(node.dangling);
  const forgotten = Boolean(node.forgotten);
  const canJump = Boolean(sp && seq > 0);
  const hasZone = hasExplicitZone(node);
  const zone = hasZone ? zoneLabelFromItem(node) : "";
  const isVault = zone === "Locked Vault";
  const crossSpace = Boolean(sp && sp !== curSpace);
  const title = seq > 0 ? `${sp}#${seq}` : (node.hdp ? `hdp:${shortHash(node.hdp, 12)}` : "unresolved target");
  const snipRaw = isVault ? "Sealed in Locked Vault" : String(node.snippet || "").trim();
  const snippet = snipRaw ? `<div class="explorer-node-snippet">${esc(snipRaw)}</div>` : "";
  return `<button type="button" class="explorer-node-btn" data-explore-space="${esc(sp)}" data-explore-seq="${seq}"${canJump ? "" : " disabled"}>
    <div class="explorer-node-main">
      <div class="explorer-node-top">
        <span class="frag-seq">${esc(title)}</span>
        ${extraLabel ? `<span class="pill">${esc(extraLabel)}</span>` : ""}
        ${crossSpace ? `<span class="pill pill-amber">Cross-space</span>` : ""}
        ${hasZone ? `<span class="pill ${zoneBadgeClass(zone)}">${esc(zone)}</span>` : ""}
        ${node.domain && node.domain !== "default" ? `<span class="pill mono">${esc(node.domain)}</span>` : ""}
        ${node.epoch ? `<span class="pill mono">E${esc(node.epoch)}</span>` : ""}
        ${node.depth > 1 ? `<span class="pill mono">d${esc(node.depth)}</span>` : ""}
        ${dangling ? `<span class="pill pill-bad">Dangling</span>` : ""}
        ${forgotten ? `<span class="pill pill-warn">Forgotten</span>` : ""}
      </div>
      ${snippet}
    </div>
    ${canJump ? `<span class="section-sub mono">→</span>` : ""}
  </button>`;
}

function renderGroupedExplorerSection(title, curSpace, groupsMap, order, labelMap, fallbackLabel) {
  const keys = Array.from(groupsMap.keys());
  if (!keys.length) {
    return `<div class="explorer-section">
      <div class="section-title">${esc(title)}</div>
      <div class="empty-quiet">None recorded.</div>
    </div>`;
  }
  keys.sort((a, b) => {
    const ia = order.indexOf(a);
    const ib = order.indexOf(b);
    if (ia !== -1 && ib !== -1) return ia - ib;
    if (ia !== -1) return -1;
    if (ib !== -1) return 1;
    return a.localeCompare(b);
  });
  const html = keys.map((k) => {
    const items = groupsMap.get(k) || [];
    const lbl = labelMap[k] || fallbackLabel(k);
    return `<div class="explorer-group">
      <div class="explorer-group-label">${esc(lbl)} <span class="mono">(${items.length})</span></div>
      <div class="explorer-node-list">${items.map((it) => renderExplorerNodeRow(curSpace, it.node, it.badge || "")).join("")}</div>
    </div>`;
  }).join("");
  return `<div class="explorer-section">
    <div class="section-title">${esc(title)}</div>
    ${html}
  </div>`;
}

function renderFragmentExplorerHTML(sp, sel, exp) {
  const r = (exp && exp.root) || {};
  const zone = hasExplicitZone(r) ? zoneLabelFromItem(r) : sel.accessZone;
  const domain = r.domain || sel.domain || "default";
  const epoch = r.epoch || sel.epoch || 1;
  const hdp = r.hdp || sel.hdp || "";
  const leaf = r.leaf || sel.leaf || "";
  const commitHash = r.commitHash || (exp && exp.commitHash) || "";
  const transitionHash = r.transitionHash || "";
  const anchorTxid = r.anchorTxid || sel.anchorTxid || "";

  const canBack = memoryState.navIndex > 0;
  const canFwd = memoryState.navIndex >= 0 && memoryState.navIndex < memoryState.navStack.length - 1;
  const crumbsHTML = memoryState.navStack.length > 0
    ? `<div class="explorer-crumbs">
        ${memoryState.navStack.slice(-8).map((c, idx, arr) => {
          const realIdx = memoryState.navStack.length - arr.length + idx;
          const active = realIdx === memoryState.navIndex;
          return `${idx > 0 ? `<span class="section-sub">→</span>` : ""}<button type="button" class="pill explorer-crumb${active ? " active" : ""}" data-nav-idx="${realIdx}">${esc(c.space)}#${c.seq}</button>`;
        }).join("")}
      </div>`
    : "";

  const metaItems = [
    { k: "Fragment", v: `${sp}#${sel.seq}`, mono: true },
    { k: "Access Zone", html: `<span class="pill ${zoneBadgeClass(zone)}">${esc(zone)}</span>` },
    { k: "Domain", v: domain, mono: true },
    { k: "Epoch", v: `E${epoch}`, mono: true },
  ];
  if (hdp) metaItems.push({ k: "HDP", v: shortHash(hdp, 16), title: hdp, mono: true });
  if (leaf) metaItems.push({ k: "Leaf", v: shortHash(leaf, 16), title: leaf, mono: true });
  if (commitHash) metaItems.push({ k: "Commit", v: shortHash(commitHash, 14), title: commitHash, mono: true });
  if (transitionHash) metaItems.push({ k: "Transition", v: shortHash(transitionHash, 14), title: transitionHash, mono: true });
  if (anchorTxid) metaItems.push({ k: "Anchor Tx", v: shortHash(anchorTxid, 16), title: anchorTxid, mono: true });
  if (r.batchN) metaItems.push({ k: "Batch", v: `#${r.batchN}`, mono: true });

  const metaHTML = `<div class="explorer-meta-grid">${metaItems.map((m) =>
    `<div class="explorer-kv">
      <span class="explorer-k">${esc(m.k)}</span>
      <span class="explorer-v${m.mono ? " mono" : ""}"${m.title ? ` title="${esc(m.title)}"` : ""}>${m.html || esc(m.v)}</span>
    </div>`
  ).join("")}</div>`;

  const ancGroups = new Map();
  const seenAnc = new Set();
  const addAnc = (rel, node, badge = "") => {
    const key = normRelKey(rel) || "fragment_ref";
    const id = `${node.space || sp}#${node.seq || 0}|${node.hdp || ""}|${key}`;
    if (seenAnc.has(id)) return;
    seenAnc.add(id);
    if (!ancGroups.has(key)) ancGroups.set(key, []);
    ancGroups.get(key).push({ node, badge });
  };
  for (const a of (exp && exp.ancestors) || []) {
    addAnc(a.relation || "fragment_ref", a);
  }
  for (const e of (exp && exp.edges) || []) {
    if (e.dangling && (!e.fromSpace || e.fromSpace === sp) && Number(e.fromSeq || 0) === sel.seq) {
      addAnc(e.kind || "fragment_ref", {
        space: e.toSpace || sp,
        seq: e.toSeq || 0,
        hdp: e.targetHdp || "",
        leaf: e.targetLeaf || "",
        dangling: true,
      });
    }
  }

  const descGroups = new Map();
  const seenDesc = new Set();
  const addDesc = (rawKind, node, badge = "") => {
    const key = canonicalDescGroupKey(rawKind);
    const id = `${node.space || sp}#${node.seq || 0}|${key}`;
    if (seenDesc.has(id)) return;
    seenDesc.add(id);
    if (!descGroups.has(key)) descGroups.set(key, []);
    descGroups.get(key).push({ node, badge });
  };
  for (const d of (exp && exp.descendants) || []) {
    addDesc(d.relation || "fragment_ref", d);
  }
  for (const b of (exp && exp.backlinks) || []) {
    const bsp = b.space || sp;
    const isCross = bsp !== sp;
    addDesc(b.kind || "backlink", {
      space: bsp,
      seq: b.seq || 0,
      snippet: b.snippet || "",
    }, isCross ? "Cross-space citation" : "");
  }

  const hasExploreEdges = ancGroups.size > 0 || descGroups.size > 0;
  const fallbackVerts = !hasExploreEdges && exp && Array.isArray(exp.vertices) && exp.vertices.length > 0
    ? `<div class="explorer-section">
        <div class="section-title">Lineage ${memoryState.exploreFallback ? `<span class="pill">Fallback</span>` : ""}</div>
        <div class="explorer-node-list">${exp.vertices.map((v) =>
          renderExplorerNodeRow(sp, Object.assign({ space: v.space || sp }, v), v.relation || "")
        ).join("")}</div>
      </div>`
    : "";

  const receipts = (exp && exp.receipts) || [];
  const receiptsHTML = `<div class="explorer-section">
    <div class="section-title">Linked Receipts <span class="mono">(${receipts.length})</span></div>
    ${receipts.length
      ? `<div class="explorer-node-list">${receipts.map((rc) => {
          const tok = String(rc.token || "").trim();
          const h = shortHash(rc.receiptHash, 16);
          return `<div class="explorer-receipt-row">
            <div style="min-width:0;flex:1;display:flex;align-items:center;gap:6px;flex-wrap:wrap">
              ${rc.tier ? `<span class="pill pill-ok">${esc(rc.tier)}</span>` : ""}
              ${h ? `<span class="section-sub mono" title="${esc(rc.receiptHash || "")}">${esc(h)}</span>` : ""}
              ${tok ? `<code class="mono" style="font-size:11.5px;overflow-wrap:anywhere">${esc(shortHash(tok, 30))}</code>` : ""}
              ${rc.createdAt ? `<span class="section-sub">${formatAge(rc.createdAt)}</span>` : ""}
            </div>
            ${tok ? `<button type="button" class="ghost-btn sm" data-copy-receipt="${esc(tok)}">Copy</button>` : ""}
          </div>`;
        }).join("")}</div>`
      : `<div class="empty-quiet">No linked <code>nektarr1.*</code> receipts recorded for this fragment.</div>`}
  </div>`;

  const errHTML = memoryState.exploreError
    ? `<div class="banner banner-warn"><span>${esc(memoryState.exploreError)}</span></div>`
    : "";

  return `<div class="explorer-panel">
    <div class="explorer-head">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <span class="section-title">Fragment Explorer</span>
        ${memoryState.exploreFallback ? `<span class="pill">Lineage fallback</span>` : ""}
      </div>
      <div class="explorer-nav">
        <button id="br-exp-back" class="ghost-btn sm" type="button"${canBack ? "" : " disabled"}>← Back</button>
        <button id="br-exp-fwd" class="ghost-btn sm" type="button"${canFwd ? "" : " disabled"}>Forward →</button>
      </div>
    </div>
    ${crumbsHTML}
    ${errHTML}
    ${metaHTML}
    ${fallbackVerts || `
      ${renderGroupedExplorerSection("Ancestors", sp, ancGroups, ANCESTOR_ORDER, ANCESTOR_LABELS, (k) => k.replace(/_/g, " "))}
      ${renderGroupedExplorerSection("Descendants & Back-References", sp, descGroups, DESCENDANT_ORDER, DESCENDANT_LABELS, (k) => k.replace(/_/g, " "))}
    `}
    ${receiptsHTML}
  </div>`;
}

async function navigateExplorerTo(targetSpace, targetSeq, opts = {}) {
  const sp = String(targetSpace || "").trim();
  const seq = Number(targetSeq || 0);
  if (!sp || seq <= 0) return;
  const curSpace = memoryState.space || state.activeSpace || "personal";
  if (opts.push !== false && memoryState.selectedSeq > 0) {
    pushNavEntry(curSpace, memoryState.selectedSeq);
  }
  if (opts.push !== false) {
    pushNavEntry(sp, seq);
  }
  memoryState.revealedVaultSeq = 0;
  memoryState.revealedVaultText = "";
  memoryState.pinnedJump = true;
  if (sp !== curSpace) {
    state.activeSpace = sp;
    state.spaceUserSelected = true;
    const spSel = document.getElementById("space-select");
    if (spSel && Array.from(spSel.options).some((o) => o.value === sp)) {
      spSel.value = sp;
    }
    if (document.activeElement && typeof document.activeElement.blur === "function" && ["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement.tagName)) {
      document.activeElement.blur();
    }
    state.memoryOpts = { space: sp, selectSeq: seq, skipNavPush: true };
    await refreshAll();
    return;
  }
  await renderMemoryView({ space: sp, selectSeq: seq, skipNavPush: true });
}

function bindBrainEvents(root, sp, sel, spPaused) {
  const gl = root.querySelector("#br-go-law");
  if (gl) gl.onclick = () => switchTab("law");

  const rst = root.querySelector("#br-reset-owner");
  if (rst) rst.onclick = () => {
    memoryState.viewerKind = "owner";
    memoryState.viewerClient = "";
    memoryState.viewerKeyring = "";
    renderMemoryView();
  };
  const retry = root.querySelector("#br-retry-load");
  if (retry) retry.onclick = () => renderMemoryView();

  root.querySelectorAll("#br-empty-add, #br-empty-add-main").forEach((b) => {
    b.onclick = () => openNewFragmentModal({ space: sp });
  });
  root.querySelectorAll("[data-switch-space]").forEach((b) => {
    b.onclick = async () => {
      state.activeSpace = b.dataset.switchSpace;
      state.spaceUserSelected = true;
      await refreshAll();
      renderMemoryView();
    };
  });

  const moreBtn = root.querySelector("#br-more-btn");
  const morePop = root.querySelector("#br-more-pop");
  if (moreBtn && morePop) {
    moreBtn.onclick = (e) => {
      e.stopPropagation();
      memoryState.moreOpen = !memoryState.moreOpen;
      morePop.classList.toggle("hidden", !memoryState.moreOpen);
    };
  }

  const qIn = root.querySelector("#br-q");
  qIn.onchange = () => { memoryState.query = qIn.value.trim(); if (memoryState.query) memoryState.whyOpen = true; renderMemoryView(); };
  root.querySelector("#br-since").onchange = (e) => { memoryState.since = e.target.value; memoryState.moreOpen = false; memoryState.whyOpen = Boolean(memoryState.query); renderMemoryView(); };
  root.querySelector("#br-filter").onchange = (e) => {
    const v = e.target.value;
    if (v === "__ruled_out__") {
      memoryState.ruledOutOnly = true;
      memoryState.zone = "";
    } else {
      memoryState.ruledOutOnly = false;
      memoryState.zone = v;
    }
    memoryState.selectedSeq = 0;
    memoryState.pinnedJump = false;
    renderMemoryView();
  };
  root.querySelector("#br-viewas").onchange = (e) => {
    const v = e.target.value;
    if (v.startsWith("agent:")) { memoryState.viewerKind = "agent"; memoryState.viewerClient = v.slice(6); memoryState.viewerKeyring = ""; }
    else if (v.startsWith("keyring:")) { memoryState.viewerKind = "keyring"; memoryState.viewerKeyring = v.slice(8); memoryState.viewerClient = ""; }
    else { memoryState.viewerKind = v; memoryState.viewerClient = ""; memoryState.viewerKeyring = ""; }
    memoryState.revealedVaultSeq = 0;
    renderMemoryView();
  };
  root.querySelector("#br-ro-new").onclick = () => { memoryState.moreOpen = false; openNewRuledOutModal({ space: sp }); };
  root.querySelector("#br-why-btn").onclick = () => { memoryState.moreOpen = false; memoryState.whyOpen = !memoryState.whyOpen; renderMemoryView(); };
  root.querySelector("#br-keys-btn").onclick = () => { memoryState.moreOpen = false; openHandoffKeysManagerModal(sp); };
  root.querySelector("#br-triage-btn").onclick = () => { memoryState.moreOpen = false; openHygieneTriageModal(sp); };
  root.querySelector("#br-pause-sp").onclick = async () => {
    memoryState.moreOpen = false;
    await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/state`, { method: "POST", body: { state: spPaused ? "active" : "paused" } });
    showToast(spPaused ? `${sp} resumed` : `${sp} paused for AI agents`);
    await refreshAll();
    renderMemoryView();
  };

  root.querySelectorAll("[data-frag-seq]").forEach((btn) => {
    btn.onclick = () => {
      const seq = Number(btn.dataset.fragSeq);
      memoryState.selectedSeq = seq;
      memoryState.pinnedJump = false;
      memoryState.revealedVaultSeq = 0;
      memoryState.revealedVaultText = "";
      pushNavEntry(sp, seq);
      renderMemoryView();
    };
  });
  root.querySelectorAll("[data-explore-seq]").forEach((btn) => {
    btn.onclick = () => {
      if (btn.disabled) return;
      const targetSpace = btn.dataset.exploreSpace || sp;
      const targetSeq = Number(btn.dataset.exploreSeq || 0);
      navigateExplorerTo(targetSpace, targetSeq, { push: true });
    };
  });
  const backBtn = root.querySelector("#br-exp-back");
  if (backBtn) {
    backBtn.onclick = () => {
      if (memoryState.navIndex <= 0) return;
      memoryState.navIndex--;
      const entry = memoryState.navStack[memoryState.navIndex];
      navigateExplorerTo(entry.space, entry.seq, { push: false });
    };
  }
  const fwdBtn = root.querySelector("#br-exp-fwd");
  if (fwdBtn) {
    fwdBtn.onclick = () => {
      if (memoryState.navIndex < 0 || memoryState.navIndex >= memoryState.navStack.length - 1) return;
      memoryState.navIndex++;
      const entry = memoryState.navStack[memoryState.navIndex];
      navigateExplorerTo(entry.space, entry.seq, { push: false });
    };
  }
  root.querySelectorAll("[data-nav-idx]").forEach((btn) => {
    btn.onclick = () => {
      const idx = Number(btn.dataset.navIdx);
      if (Number.isNaN(idx) || idx < 0 || idx >= memoryState.navStack.length) return;
      memoryState.navIndex = idx;
      const entry = memoryState.navStack[idx];
      navigateExplorerTo(entry.space, entry.seq, { push: false });
    };
  });
  root.querySelectorAll("[data-copy-receipt]").forEach((btn) => {
    btn.onclick = async () => {
      const tok = btn.dataset.copyReceipt || "";
      try {
        if (navigator.clipboard && navigator.clipboard.writeText) {
          await navigator.clipboard.writeText(tok);
        }
        showToast("Copied nektarr1 receipt token");
      } catch {
        showToast("Copy failed — select token manually", true);
      }
    };
  });

  if (!sel) return;
  const rev = root.querySelector("#br-reveal-vault");
  if (rev) {
    rev.onclick = async () => {
      try {
        const res = await apiFetch("/api/memory/v1/vault/items/read", { method: "POST", body: { space: sp, seq: sel.seq } });
        memoryState.revealedVaultSeq = sel.seq;
        memoryState.revealedVaultText = res.text || "";
        paintMemoryStage(root, sp);
      } catch (e) { showToast(e.message, true); }
    };
  }
  const actLaw = root.querySelector("#br-act-law");
  if (actLaw) actLaw.onclick = () => openPromoteToLawModal(sp, sel.seq, sel.previewText);

  const actAuth = root.querySelector("#br-act-auth");
  if (actAuth) {
    actAuth.onclick = async () => {
      try {
        await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/fragments/${sel.seq}/authority`, {
          method: "POST",
          body: { pinned: !sel.isAuthority },
        });
        showToast(sel.isAuthority ? `Unpinned ${sp}#${sel.seq}` : `Pinned ${sp}#${sel.seq} as a Rule`);
        await refreshAll();
        renderMemoryView();
      } catch (e) { showToast(e.message, true); }
    };
  }
  const actConf = root.querySelector("#br-act-confirm");
  if (actConf) {
    actConf.onclick = async () => {
      try {
        await apiFetch("/api/memory/v1/hygiene/confirm", { method: "POST", body: { space: sp, seq: sel.seq } });
        showToast(`Confirmed ${sp}#${sel.seq} as Owner`);
        renderMemoryView();
      } catch (e) { showToast(e.message, true); }
    };
  }
  const actSup = root.querySelector("#br-act-sup");
  if (actSup) actSup.onclick = () => openNewFragmentModal({ space: sp, supersedes: sel.seq, domain: sel.domain, initialText: sel.previewText });

  const actRef = root.querySelector("#br-act-refute");
  if (actRef) {
    actRef.onclick = () => {
      openModal(
        `Refute Fragment ${sp}#${sel.seq}`,
        `<div class="form-stack">
          <div class="section-sub">Retracts <code>${esc(sp)}#${sel.seq}</code> append-only (history stays auditable).</div>
          <label class="field-label">Why is this wrong or ruled out?</label>
          <input id="rf-why" class="text-input" type="text" value="Refuted by Owner in Memory view">
          <label class="section-sub" style="display:flex;align-items:center;gap:8px;cursor:pointer">
            <input id="rf-ro" type="checkbox" checked>
            Also save a <strong>Ruled Out</strong> warning so future AIs stop retrying it
          </label>
          <div style="display:flex;justify-content:flex-end;gap:8px">
            <button id="rf-cancel" type="button" class="ghost-btn sm">Cancel</button>
            <button id="rf-go" type="button" class="primary-btn sm">Refute</button>
          </div>
        </div>`,
        (mroot) => {
          mroot.querySelector("#rf-cancel").onclick = closeModal;
          mroot.querySelector("#rf-go").onclick = async () => {
            const why = mroot.querySelector("#rf-why").value.trim() || "Refuted by Owner";
            const saveRO = mroot.querySelector("#rf-ro").checked;
            try {
              await apiFetch("/api/memory/v1/hygiene/supersede", { method: "POST", body: { space: sp, seq: sel.seq, newText: "", reason: why } });
              if (saveRO) {
                await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/ruled-out`, {
                  method: "POST",
                  body: { space: sp, rejected: firstLineSummary(sel.previewText, `Fragment #${sel.seq}`), reason: why },
                });
              }
              closeModal();
              showToast(saveRO ? `Refuted ${sp}#${sel.seq} & saved Ruled Out warning` : `Refuted fragment ${sp}#${sel.seq}`);
              memoryState.selectedSeq = 0;
              await refreshAll();
              renderMemoryView();
            } catch (e) { showToast(e.message, true); }
          };
        }
      );
    };
  }
  const actPause = root.querySelector("#br-act-pause");
  if (actPause) {
    actPause.onclick = async () => {
      await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/fragments/${sel.seq}/pause`, {
        method: "POST",
        body: { paused: !sel.paused },
      });
      showToast(sel.paused ? `Fragment #${sel.seq} resumed` : `Fragment #${sel.seq} paused for AI agents`);
      renderMemoryView();
    };
  }
  const runFreshnessCheck = async (force, silent) => {
    const expRoot = (exp && exp.root) || {};
    const leafHex = expRoot.leaf || sel.leaf || "";
    if (!leafHex) return;
    const key = `${sp}#${sel.seq}`;
    if (memoryState.freshInFlight[key]) return;
    if (!force && (memoryState.freshVerdicts[key] || memoryState.freshFailed[key])) return;
    delete memoryState.freshFailed[key];
    memoryState.freshInFlight[key] = true;
    const btnNow = root.querySelector("#br-check-fresh");
    if (btnNow) btnNow.textContent = "Checking…";
    let ok = false;
    try {
      const v = await apiFetch("/api/judge/v1/freshness/check", {
        method: "POST",
        body: {
          shard: sp,
          shardTag: expRoot.shardTag || "",
          oldBatchN: Number(expRoot.batchN || sel.batchN || 0),
          oldLeafHex: leafHex,
          includeLatestUtxo: true,
          force: Boolean(force),
        },
      });
      memoryState.freshVerdicts[key] = formatFreshnessVerdict(v);
      ok = true;
      if (!silent) showToast(v.summary || v.status, v.badge === "red");
    } catch (e) {
      memoryState.freshFailed[key] = true;
      if (btnNow) btnNow.textContent = "Check live";
      if (!silent) showToast(e.message, true);
    } finally {
      delete memoryState.freshInFlight[key];
      if (ok && memoryState.space === sp) renderMemoryView();
    }
  };
  const freshBtn = root.querySelector("#br-check-fresh");
  if (freshBtn) {
    freshBtn.onclick = () => runFreshnessCheck(true, false);
    const key = `${sp}#${sel.seq}`;
    if (!memoryState.freshVerdicts[key] && !memoryState.freshInFlight[key] && !memoryState.freshFailed[key]) {
      runFreshnessCheck(false, true);
    }
  }
}

/* ---------------- ACTIVE HANDOFF KEYS LIFECYCLE & EPOCH ROTATION MODAL ---------------- */
function openHandoffKeysManagerModal(space) {
  const rowsHTML = memoryState.keyrings.length
    ? memoryState.keyrings.map((k) => {
        const revoked = k.revokedUnix > 0;
        const root12 = String(k.clearanceRoot || "").slice(0, 12);
        return `<div class="list-row">
          <div style="min-width:0;flex:1">
            <div><strong>${esc(k.label || `Key ${root12}`)}</strong> <span class="pill ${revoked ? "pill-bad" : "pill-ok"}">${revoked ? "REVOKED" : `Epochs E${k.minEpoch}..E${k.maxEpoch}`}</span></div>
            <div class="section-sub mono">Zones: ${esc(k.allowedZonesJson || "")} · Domains: ${esc(k.domainsJson || "")} · Root: ${esc(root12)}…</div>
          </div>
          <div style="display:flex;gap:5px">
            <button type="button" class="ghost-btn sm" data-sim-kr="${esc(k.clearanceRoot)}">View as</button>
            ${!revoked ? `<button type="button" class="ghost-btn danger-subtle sm" data-rev-kr="${esc(k.clearanceRoot)}">Revoke &amp; Rotate</button>` : ""}
          </div>
        </div>`;
      }).join("")
    : `<div class="empty-quiet">No scoped Handoff Keys minted for <code>${esc(space)}</code> yet.</div>`;

  openModal(
    `Scoped Handoff Keys & GGM Epochs · ${space}`,
    `<div class="form-stack">
      <div class="banner banner-info">
        <span><strong>Keyless Lattice Scoping (Zero Master Key):</strong> Handoff Keys derive bounded GGM keys for <code>[MinEpoch..MaxEpoch]</code> and selected Domains only. Locked Vault is mathematically unreachable.</span>
      </div>
      <form id="mint-kr-form" class="card form-stack" style="padding:11px 13px">
        <div class="section-title">Mint New Scoped Handoff Key</div>
        <div class="mid-grid">
          <input id="mk-label" class="text-input" type="text" placeholder="Label (e.g. Auditor / Contractor)">
          <input id="mk-dom" class="text-input mono" type="text" value="default" placeholder="Domains (comma-separated)">
        </div>
        <div class="mid-grid">
          <select id="mk-pub" class="select-input">
            <option value="0">Public + Working Memory</option>
            <option value="1">Public Zone Only</option>
          </select>
          <button type="submit" class="primary-btn sm">Mint Key &amp; Copy Handoff</button>
        </div>
      </form>
      <div class="section-title">Issued Handoff Keys (Secret-Free Metadata)</div>
      <div class="stack-list" style="max-height:220px;overflow-y:auto">${rowsHTML}</div>
      <div class="section-sub">Honest Cryptographic Notice: Revoking blocks live queries &amp; child delegations immediately and advances Space to <code>MaxEpoch + 1</code> so future fragments stay unreadable; any offline snapshot already exported retains historical read access to <code>Min..Max</code>.</div>
    </div>`,
    (root) => {
      root.querySelector("#mint-kr-form").onsubmit = async (ev) => {
        ev.preventDefault();
        const doms = root.querySelector("#mk-dom").value.split(",").map((s) => s.trim()).filter(Boolean);
        try {
          await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(space)}/keyring`, {
            method: "POST",
            body: {
              space,
              label: root.querySelector("#mk-label").value.trim(),
              publicOnly: root.querySelector("#mk-pub").value === "1",
              allowedDomains: doms.length ? doms : ["default"],
            },
          });
          await apiFetch("/api/host/handoff", { method: "POST", body: { space } }).catch(() => {});
          closeModal();
          showToast(`Minted scoped Handoff Key for ${space}`);
          renderMemoryView();
        } catch (e) { showToast(e.message, true); }
      };
      root.querySelectorAll("[data-sim-kr]").forEach((b) => {
        b.onclick = () => {
          closeModal();
          memoryState.viewerKind = "keyring";
          memoryState.viewerKeyring = b.dataset.simKr;
          renderMemoryView();
        };
      });
      root.querySelectorAll("[data-rev-kr]").forEach((b) => {
        b.onclick = async () => {
          try {
            const r = await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(space)}/keyrings/revoke`, {
              method: "POST",
              body: { clearanceRoot: b.dataset.revKr, rotateEpoch: true },
            });
            closeModal();
            showToast(`Revoked key & rotated ${space} to Epoch E${r.newBrainEpoch || "next"}`);
            renderMemoryView();
          } catch (e) { showToast(e.message, true); }
        };
      });
    }
  );
}

async function openHygieneTriageModal(space) {
  openModal(`Fragment Hygiene Triage · ${space}`, `<div class="section-sub">Scanning AORG fragment clusters &amp; ::FACT consistency…</div>`);
  try {
    const rep = await apiFetch("/api/memory/v1/brain/consolidate", { method: "POST", body: { space } });
    const dups = rep.duplicates || [];
    const confs = rep.conflicts || [];
    document.getElementById("modal-body").innerHTML = `<div class="form-stack">
      <div class="banner ${rep.ok ? "banner-info" : "banner-warn"}">
        <span><strong>Consolidation Audit:</strong> ${dups.length} near-duplicate cluster(s) · ${confs.length} structured conflict(s)</span>
      </div>
      <div class="stack-list">${
        [...confs.map((c) => `<div class="list-row"><span style="color:var(--bad)">Conflict: ${esc(JSON.stringify(c))}</span></div>`),
         ...dups.map((d) => `<div class="list-row"><span>Duplicate cluster: ${esc(JSON.stringify(d))}</span></div>`)].join("") ||
        `<div class="empty-quiet">All fragments in <code>${esc(space)}</code> are clean and consistent.</div>`
      }</div>
    </div>`;
  } catch (e) {
    document.getElementById("modal-body").innerHTML = `<div class="section-sub">${esc(e.message)}</div>`;
  }
}
