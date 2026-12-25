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
  spaceFilter: "", // "" = All Spaces unified feed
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
  selectedSpace: "",
  selectedSeq: 0,
  editingInline: false,
  editDraftText: "",
  historyOpen: false,
  historyNodes: [],
  historySelectedVer: 0,
  feedSpaces: [],
  vaultTotal: 0,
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

  if (String(opts.zone || "").toLowerCase().includes("vault")) {
    switchTab("vault", opts.space ? { space: opts.space } : {});
    return;
  }

  if (opts.space !== undefined) {
    memoryState.spaceFilter = opts.space || "";
    if (opts.space) {
      state.activeSpace = opts.space;
    }
    memoryState.editingInline = false;
    memoryState.historyOpen = false;
    memoryState.historyNodes = [];
  }
  if (opts.viewer) {
    memoryState.viewerKind = opts.viewer;
    memoryState.viewerClient = opts.clientId || "claude";
    memoryState.viewerKeyring = opts.clearanceRoot || "";
  }
  if (opts.zone !== undefined) memoryState.zone = opts.zone;
  const selSeqOpt = opts.selectSeq || opts.seq;
  if (selSeqOpt) {
    const targetSp = opts.space || memoryState.spaceFilter || state.activeSpace || "personal";
    memoryState.selectedSpace = targetSp;
    memoryState.selectedSeq = Number(selSeqOpt);
    memoryState.pinnedJump = true;
    memoryState.editingInline = false;
    memoryState.historyOpen = false;
    if (!opts.skipNavPush) {
      pushNavEntry(targetSp, memoryState.selectedSeq);
    }
  }

  const activeSp = memoryState.spaceFilter || memoryState.selectedSpace || state.activeSpace || "personal";
  memoryState.space = activeSp;
  await loadMemoryData(activeSp);
  if (memoryState.selectedSeq > 0 && memoryState.navStack.length === 0) {
    pushNavEntry(memoryState.selectedSpace || activeSp, memoryState.selectedSeq);
  }
  paintMemoryStage(root, memoryState.selectedSpace || activeSp);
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

async function callMemoryRPC(payload) {
  const res = await apiFetch("/api/memory/v1/rpc", {
    method: "POST",
    body: payload,
  });
  return res && typeof res.result === "object" && res.result !== null ? res.result : res;
}

function mapRPCCardToFragment(c) {
  const zLabel = c.zone === "public" || c.zoneLabel === "Public" ? "Public" : "Context";
  return {
    space: c.space,
    seq: Number(c.seq),
    hdp: c.hdp || "",
    zone: c.zone || (zLabel === "Public" ? "public" : "context"),
    accessZone: zLabel,
    domain: c.domain || "default",
    epoch: c.epoch || 1,
    previewText: c.text || "",
    createdAt: c.createdAt || 0,
    anchorTxid: c.anchorTxid || "",
    version: Number(c.version || 1),
    hasHistory: Boolean(c.hasHistory || Number(c.version || 1) > 1),
    author: c.author || "",
    authorLabel: c.authorLabel || "",
    isHumanTruth: Boolean(c.isHumanTruth),
    isAuthority: Boolean(c.isHumanTruth),
    epistemicBasis: c.epistemicBasis || (c.isHumanTruth ? "owner_asserted" : ""),
    freshnessStatus: c.freshnessStatus || "",
    canEdit: c.canEdit !== false,
    canMakePublic: c.canMakePublic !== false,
    publicBlockReason: c.publicBlockReason || "",
    visible: true,
  };
}

async function loadMemoryData(sp) {
  memoryState.viewError = "";
  const krSpace = memoryState.spaceFilter || sp || "personal";
  const krPromise = apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(krSpace)}/keyrings`).catch(() => ({ keyrings: [] }));

  let viewRes = null;
  if (memoryState.viewerKind === "owner") {
    const zonesReq = memoryState.zone
      ? [memoryState.zone.toLowerCase() === "public" ? "public" : "context"]
      : ["context", "public"];
    const rpcRes = await callMemoryRPC({
      op: "memory.feed",
      spaces: memoryState.spaceFilter ? [memoryState.spaceFilter] : [],
      zones: zonesReq,
      search: memoryState.query,
      limit: 120,
    }).catch((err) => {
      memoryState.viewError = String(err?.message || "Could not load Memory feed.");
      return null;
    });
    if (rpcRes && Array.isArray(rpcRes.items)) {
      memoryState.feedSpaces = Array.isArray(rpcRes.spaces) ? rpcRes.spaces : [];
      memoryState.vaultTotal = Number(rpcRes.vaultTotal || 0);
      const frags = rpcRes.items.map(mapRPCCardToFragment);
      viewRes = {
        fragments: frags,
        visibleCount: frags.length,
        sealedCount: memoryState.vaultTotal,
      };
    } else {
      viewRes = { fragments: [], visibleCount: 0, sealedCount: 0 };
    }
  } else {
    const simSp = memoryState.spaceFilter || sp || "personal";
    viewRes = await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(simSp)}/view-as`, {
      method: "POST",
      body: {
        space: simSp,
        viewerKind: memoryState.viewerKind,
        clientId: memoryState.viewerClient,
        clearanceRoot: memoryState.viewerKeyring,
        query: memoryState.query,
        domain: memoryState.domain,
        zone: memoryState.zone,
        limit: 120,
      },
    }).catch((err) => {
      memoryState.viewError = String(err?.message || "Could not load simulated view.");
      return { fragments: [], currentEpoch: 1, activeLawCount: 0, visibleCount: 0, sealedCount: 0 };
    });
    viewRes.fragments = (viewRes.fragments || [])
      .map((f) => Object.assign({}, f, { space: f.space || simSp, accessZone: zoneLabelFromItem(f) }))
      .filter((f) => f.accessZone !== "Vault");
  }

  const krRes = await krPromise;
  memoryState.keyrings = krRes.keyrings || [];
  memoryState.viewRes = viewRes;

  if (memoryState.query && memoryState.whyOpen) {
    memoryState.recallExplain = await apiFetch("/api/memory/v1/recall", {
      method: "POST",
      body: {
        space: memoryState.spaceFilter || "",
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
  const matchesSelected = (f) =>
    f.seq === memoryState.selectedSeq &&
    (!memoryState.selectedSpace || !f.space || f.space === memoryState.selectedSpace);
  if (!memoryState.selectedSeq || (!memoryState.pinnedJump && !frags.some(matchesSelected))) {
    if (frags.length) {
      memoryState.selectedSeq = frags[0].seq;
      memoryState.selectedSpace = frags[0].space || sp;
    } else {
      memoryState.selectedSeq = 0;
    }
  }
  const expSpace = memoryState.selectedSpace || sp;
  if (memoryState.selectedSeq > 0 && expSpace) {
    const expRes = await fetchFragmentExplore(expSpace, memoryState.selectedSeq);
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
  if (z === "Public" || z === "public") return "zone-public";
  if (z === "Vault" || z === "vault") return "zone-vault";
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
  if (raw === "Vault" || low === "vault" || low.includes("lock") || low.includes("secret")) return "Vault";
  if (raw === "Context" || low === "context" || low === "working_memory" || low === "working memory") return "Context";
  const hasLevel = item && item.level !== undefined && item.level !== null && item.level !== "";
  if (hasLevel) {
    const lvl = Number(item.level);
    if (lvl >= 80) return "Vault";
    if (lvl === 0) return "Public";
  }
  return "Context";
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
  const hit = frags.find(
    (f) => f.seq === memoryState.selectedSeq && (!memoryState.selectedSpace || !f.space || f.space === memoryState.selectedSpace)
  );
  if (hit) return hit;
  if (memoryState.pinnedJump && memoryState.selectedSeq > 0 && memoryState.explore && memoryState.explore.seq === memoryState.selectedSeq && memoryState.explore.root) {
    const r = memoryState.explore.root;
    const zone = zoneLabelFromItem(r);
    const isOwner = memoryState.viewerKind === "owner";
    const isVault = zone === "Vault";
    return {
      space: r.space || memoryState.selectedSpace || sp,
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
          ? "Sealed in Vault"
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
        const fSp = f.space || sp;
        const isSel = sel && sel.seq === f.seq && (sel.space || sp) === fSp;
        const exp = memoryState.recallExplain?.explanations?.[`${fSp}#${f.seq}`];
        const sigPills = hasExplainSignals(exp)
          ? exp.signals.slice(0, 2).map((s) => `<span class="pill mono">${esc(s.kind)}</span>`).join("")
          : "";
        const summary = f.visible
          ? firstLineSummary(f.previewText, `Note #${f.seq}`)
          : (f.sealReason || "Hidden from this viewer");
        const dom = f.domain && f.domain !== "default" ? `<span class="pill mono">${esc(f.domain)}</span>` : "";
        const fv = memoryState.freshVerdicts[`${fSp}#${f.seq}`];
        const livePill = fv && fv.status !== "UNCHECKED_SNAPSHOT"
          ? `<span class="pill ${freshnessBadgeClass(fv.badge)}" title="${esc(fv.summary || fv.status)}">${esc(fv.label)}</span>`
          : "";
        const seqLabel = memoryState.spaceFilter ? `#${f.seq}` : `${fSp}#${f.seq}`;
        return `<button type="button" class="frag-card ${isSel ? "selected" : ""} ${!f.visible && memoryState.viewerKind !== "owner" ? "sealed-dim" : ""}" data-frag-space="${esc(fSp)}" data-frag-seq="${f.seq}">
          <div class="frag-top">
            <span class="frag-seq">${esc(seqLabel)}</span>
            <span class="frag-hdp">${formatAge(f.createdAt)}</span>
          </div>
          <div class="frag-summary">${esc(summary)}</div>
          <div class="frag-meta">
            <span class="pill ${zoneBadgeClass(f.accessZone)}">${esc(f.accessZone)}</span>
            ${f.isHumanTruth || f.isAuthority ? `<span class="pill pill-amber">Human</span>` : ""}
            ${Number(f.version || 1) > 1 ? `<span class="pill mono">v${Number(f.version)}</span>` : ""}
            ${dom}
            ${isRuledOut(f) ? `<span class="pill pill-bad">Ruled Out</span>` : ""}
            ${f.enforcedGate ? `<span class="pill pill-ok">Rule</span>` : ""}
            ${f.authorityConflictSeq ? `<span class="pill pill-bad">Conflicts #${f.authorityConflictSeq}</span>` : ""}
            ${f.freshnessStatus === "drifted" || f.freshnessStatus === "stale" ? `<span class="pill pill-warn">${isRuledOut(f) ? "Re-check" : "Code changed"}</span>` : ""}
            ${livePill}
            ${f.paused ? `<span class="pill pill-warn">Paused</span>` : ""}
            ${sigPills}
          </div>
        </button>`;
      }).join("")
    : `<div class="card mem-empty-list">
        <div class="section-sub"><strong>No AI memories here${memoryState.query ? " match your search" : ""}.</strong></div>
        <div style="display:flex;flex-direction:column;gap:6px;margin-top:10px">
          <button id="br-empty-add" class="primary-btn sm" type="button">+ Save a memory</button>
          ${memoryState.spaceFilter ? `<button type="button" class="ghost-btn sm" data-space-pill="">Show All Spaces →</button>` : ""}
        </div>
      </div>`;

  const spaceChips = memoryState.feedSpaces.length
    ? memoryState.feedSpaces
    : (state.spaces || [])
        .map((s) => ({ name: s.repo || s.name, totalCount: Number(s.noteCount || 0) }))
        .filter((s) => s.name && !String(s.name).startsWith("__") && !String(s.name).startsWith("proof-"));
  const allCount = spaceChips.reduce((acc, c) => acc + Number(c.totalCount || 0), 0);
  const spacePillsHTML = [
    `<button type="button" class="pill ${memoryState.spaceFilter === "" ? "pill-amber" : ""}" style="cursor:pointer" data-space-pill="">All Spaces${allCount ? ` (${allCount})` : ""}</button>`,
    ...spaceChips.map(
      (c) =>
        `<button type="button" class="pill ${memoryState.spaceFilter === c.name ? "pill-amber" : ""}" style="cursor:pointer" data-space-pill="${esc(c.name)}">${esc(c.name)}${c.totalCount ? ` (${c.totalCount})` : ""}</button>`
    ),
  ].join(" ");

  const moreOpenCls = memoryState.moreOpen ? "" : " hidden";
  const selSpace = (sel && sel.space) || memoryState.spaceFilter || sp;
  root.innerHTML = `
    ${activeLawStrip}
    ${errBanner}
    ${viewAsBanner}
    <div class="card" style="padding:10px 14px">
      <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;margin-bottom:8px">
        <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center">${spacePillsHTML}</div>
        <button id="br-go-vault-tab" class="ghost-btn sm" type="button" title="Secrets live separately in Vault">🔒 Vault${memoryState.vaultTotal ? ` (${memoryState.vaultTotal})` : ""} →</button>
      </div>
      <div class="memory-toolbar">
        <input id="br-q" class="text-input" style="flex:1;min-width:180px" type="text" value="${esc(memoryState.query)}" placeholder="Search Context &amp; Public memory across Spaces…">
        <select id="br-filter" class="select-input" style="width:146px">
          <option value=""${filterVal === "" ? " selected" : ""}>All (Context + Public)</option>
          <option value="Context"${filterVal === "Context" ? " selected" : ""}>Context</option>
          <option value="Public"${filterVal === "Public" ? " selected" : ""}>Public</option>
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
            <button id="br-keys-btn" class="pop-item" type="button"><span>Shared Keys (${esc(selSpace)})</span><span class="pill">${memoryState.keyrings.length}</span></button>
            <button id="br-triage-btn" class="pop-item" type="button"><span>Health Check</span></button>
            <div class="pop-sep"></div>
            <button id="br-pause-sp" class="pop-item" type="button"><span>${spPaused ? `Resume ${esc(selSpace)} for AI` : `Pause ${esc(selSpace)} for AI`}</span></button>
          </div>
        </div>
      </div>
    </div>
    ${whyBanner}
    <div class="memory-grid">
      <div class="frag-stream">${streamHTML}</div>
      <div class="stage" id="br-detail-stage">${renderSelectedFragmentHTML(selSpace, sel, otherWithNotes)}</div>
    </div>`;

  bindBrainEvents(root, selSpace, sel, spPaused);
}

function renderSelectedFragmentHTML(sp, sel, otherWithNotes) {
  if (!sel) {
    return `<div class="md-preview-body mem-empty-state">
      <div>
        <h3 style="margin:0 0 6px;font-size:16px">Your shared AI Context &amp; Public memory live here.</h3>
        <div class="section-sub" style="max-width:440px;margin:0 auto">Save or edit any decision once — every connected AI remembers it, while secrets stay separated in your <strong>Vault</strong>.</div>
        <div style="display:flex;gap:8px;justify-content:center;flex-wrap:wrap;margin-top:14px">
          <button id="br-empty-add-main" class="primary-btn sm" type="button">+ Save a memory</button>
          <button id="br-empty-open-vault" class="ghost-btn sm" type="button">Open Vault →</button>
        </div>
      </div>
    </div>`;
  }
  const selSp = sel.space || sp;
  const exp = memoryState.explore && memoryState.explore.seq === sel.seq ? memoryState.explore : null;
  const expRoot = (exp && exp.root) || {};
  const isVault = sel.accessZone === "Vault";

  let bodyHTML = "";
  if (memoryState.editingInline && sel.visible && !isVault) {
    bodyHTML = `<div class="form-stack">
      <textarea id="br-inline-edit-ta" class="textarea-input" rows="7" style="min-height:140px">${esc(memoryState.editDraftText)}</textarea>
      <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">
        <span class="section-sub">Saves as latest version and marks as <strong>Protected Human Truth</strong> so AI cannot silently overwrite it.</span>
        <div style="display:flex;gap:6px">
          <button id="br-inline-cancel" class="ghost-btn sm" type="button">Cancel</button>
          <button id="br-inline-save" class="primary-btn sm" type="button">Save Edit</button>
        </div>
      </div>
    </div>`;
  } else if (!sel.visible) {
    bodyHTML = `<div class="banner banner-warn">
      <div>
        <strong>${esc(sel.sealReason || "Hidden memory")}</strong>
        <div class="section-sub">${
          isVault
            ? "Secrets are isolated in the separated Vault tab."
            : "This viewer doesn't have permission to read this memory."
        }</div>
      </div>
      ${isVault ? `<button id="br-open-vault-item" class="primary-btn sm" type="button">Open Vault →</button>` : ""}
    </div>`;
  } else {
    bodyHTML = renderMarkdownSafe(sel.previewText);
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
  const explorerHTML = renderFragmentExplorerHTML(selSp, sel, exp);
  const isPublic = sel.accessZone === "Public" || sel.zone === "public";
  const nextZoneLabel = isPublic ? "Move to Context" : "Make Public";
  const publicBlocked = !isPublic && sel.canMakePublic === false;
  const verCount = Number(sel.version || 1);
  const hasHist = Boolean(sel.hasHistory || verCount > 1);

  const activeHist = memoryState.historyNodes.length
    ? (memoryState.historyNodes.find((n) => Number(n.version) === Number(memoryState.historySelectedVer)) ||
        memoryState.historyNodes[memoryState.historyNodes.length - 1])
    : null;
  const historyDrawerHTML = memoryState.historyOpen
    ? `<div class="card" style="margin:10px 0;padding:10px 12px">
        <div class="section-head" style="margin-bottom:6px">
          <strong>Read-only History · ${esc(selSp)}#${sel.seq} (${memoryState.historyNodes.length} version${memoryState.historyNodes.length === 1 ? "" : "s"})</strong>
          <button id="br-close-hist" class="ghost-btn sm" type="button">Hide</button>
        </div>
        ${
          memoryState.historyNodes.length
            ? `<div style="display:flex;gap:5px;flex-wrap:wrap;margin-bottom:8px">
                ${memoryState.historyNodes
                  .map(
                    (n) => `<button type="button" class="pill ${activeHist && Number(activeHist.version) === Number(n.version) ? "pill-ok" : "mono"}" data-hist-ver="${Number(n.version)}" style="cursor:pointer">v${Number(n.version)} · ${esc(n.authorLabel || n.author || "Local")}${n.isActive ? " *" : ""}</button>`
                  )
                  .join("")}
              </div>`
            : ""
        }
        <div class="stack-list">${
          activeHist
            ? `<div class="list-row" style="align-items:flex-start;flex-direction:column;gap:6px">
                <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap">
                  <span class="pill ${activeHist.isActive ? "pill-ok" : "mono"}">v${Number(activeHist.version)} ${activeHist.isActive ? "(current)" : "(past version · read-only)"}</span>
                  <span class="pill pill-amber">Who said it: ${esc(activeHist.authorLabel || activeHist.author || "Local")}</span>
                  <span class="mono section-sub">#${Number(activeHist.seq)}</span>
                  <span class="pill ${zoneBadgeClass(activeHist.zoneLabel || activeHist.zone)}">${esc(activeHist.zoneLabel || activeHist.zone)}</span>
                  ${activeHist.createdAt ? `<span class="section-sub">${formatAge(activeHist.createdAt)}</span>` : ""}
                </div>
                <div class="section-sub" style="white-space:pre-wrap;color:var(--ink)">${esc(activeHist.text || "")}</div>
                ${activeHist.diffSummary || activeHist.hdp ? `<div class="mono section-sub">${esc(activeHist.diffSummary || "")}${activeHist.hdp ? ` · HDP ${esc(String(activeHist.hdp).slice(0, 12))}…` : ""}</div>` : ""}
                ${
                  Array.isArray(activeHist.diffLines) && activeHist.diffLines.length
                    ? `<pre class="mono section-sub" style="margin:0;padding:6px 8px;border-radius:6px;background:rgba(128,128,128,0.08);white-space:pre-wrap">${activeHist.diffLines.map((ln) => esc(ln)).join("\n")}</pre>`
                    : ""
                }
              </div>`
            : `<div class="empty-quiet">No history recorded.</div>`
        }</div>
      </div>`
    : "";

  return `
    <div class="stage-head">
      <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
        <span class="frag-seq" style="font-size:15px">${esc(selSp)}#${sel.seq}</span>
        ${sel.authorLabel || sel.author ? `<span class="pill mono" title="Who said it">${esc(sel.authorLabel || sel.author)}</span>` : ""}
        ${sel.createdAt ? `<span class="section-sub">${formatAge(sel.createdAt)}</span>` : ""}
        <button id="br-act-hist" class="pill mono" style="cursor:pointer" type="button">v${verCount} · History${hasHist ? " ▾" : ""}</button>
        ${rootDangling ? `<span class="pill pill-bad">Dangling</span>` : ""}
        ${rootForgotten ? `<span class="pill pill-warn">Forgotten</span>` : ""}
      </div>
      <div style="display:flex;gap:5px;flex-wrap:wrap;align-items:center">
        <span class="pill ${zoneBadgeClass(sel.accessZone)}">${esc(sel.accessZone)}</span>
        ${domChip}
        ${sel.isHumanTruth || sel.isAuthority ? `<span class="pill pill-amber">Human Truth</span>` : ""}
        ${sel.enforcedGate ? `<span class="pill pill-ok">Rule</span>` : ""}
        ${(() => {
          const leaf = expRoot.leaf || sel.leaf || "";
          if (!leaf) return "";
          const key = `${selSp}#${sel.seq}`;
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
    ${historyDrawerHTML}
    ${renderFreshnessUTXOPanel(memoryState.freshVerdicts && memoryState.freshVerdicts[`${selSp}#${sel.seq}`])}
    <div class="spine-bar">
      <div class="section-sub">
        <strong>${esc(basisLabel((exp && exp.epistemicBasis) || sel.epistemicBasis))}</strong>${esc(decayNote)} · ${esc(driftDetail)}
      </div>
      <div style="display:flex;gap:6px;flex-wrap:wrap;padding-top:2px">
        ${sel.visible && !isVault && !sel.syntheticFromExplore && !memoryState.editingInline ? `<button id="br-act-edit" class="primary-btn sm" type="button">Edit</button>` : ""}
        ${sel.visible && !isVault && !sel.syntheticFromExplore ? `<button id="br-act-zone" class="ghost-btn sm" type="button" title="${esc(publicBlocked ? sel.publicBlockReason : `Switch between Context and Public`)}">${esc(nextZoneLabel)}${publicBlocked ? " 🔒" : ""}</button>` : ""}
        ${!isVault && !sel.syntheticFromExplore ? `<button id="br-act-del" class="ghost-btn danger-subtle sm" type="button">Delete</button>` : ""}
        ${!isVault && !sel.syntheticFromExplore ? `<button id="br-act-law" class="ghost-btn sm" type="button">Make Rule…</button>` : ""}
        ${!isVault && !sel.syntheticFromExplore ? `<button id="br-act-auth" class="ghost-btn sm" type="button">${sel.isAuthority ? "Unpin" : "Pin Truth"}</button>` : ""}
        ${!sel.syntheticFromExplore && (((exp && exp.epistemicBasis) === "agent_unverified") || sel.authorityConflictSeq) ? `<button id="br-act-confirm" class="ghost-btn sm" type="button">Verify note</button>` : ""}
        ${!isVault && !sel.syntheticFromExplore ? `<button id="br-act-refute" class="ghost-btn sm" type="button">Rule Out…</button>` : ""}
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
  const isVault = zone === "Vault";
  const crossSpace = Boolean(sp && sp !== curSpace);
  const title = seq > 0 ? `${sp}#${seq}` : (node.hdp ? `hdp:${shortHash(node.hdp, 12)}` : "unresolved target");
  const snipRaw = isVault ? "Sealed in Vault" : String(node.snippet || "").trim();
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
    <div class="section-title">Linked Proofs <span class="mono">(${receipts.length})</span></div>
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
      : `<div class="empty-quiet">No linked <code>nektarr1.*</code> proofs recorded for this fragment.</div>`}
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
  const curSpace = memoryState.selectedSpace || memoryState.space || state.activeSpace || "personal";
  if (opts.push !== false && memoryState.selectedSeq > 0) {
    pushNavEntry(curSpace, memoryState.selectedSeq);
  }
  if (opts.push !== false) {
    pushNavEntry(sp, seq);
  }
  memoryState.editingInline = false;
  memoryState.historyOpen = false;
  memoryState.pinnedJump = true;
  memoryState.selectedSpace = sp;
  memoryState.selectedSeq = seq;
  await renderMemoryView({ space: memoryState.spaceFilter ? sp : "", selectSeq: seq, skipNavPush: true });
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

  root.querySelectorAll("#br-go-vault-tab, #br-empty-open-vault, #br-open-vault-item").forEach((b) => {
    b.onclick = () => switchTab("vault", memoryState.spaceFilter ? { space: memoryState.spaceFilter } : {});
  });
  root.querySelectorAll("[data-space-pill]").forEach((b) => {
    b.onclick = () => {
      const nextSp = b.dataset.spacePill || "";
      memoryState.spaceFilter = nextSp;
      memoryState.selectedSeq = 0;
      memoryState.selectedSpace = nextSp;
      memoryState.pinnedJump = false;
      memoryState.editingInline = false;
      memoryState.historyOpen = false;
      if (nextSp) {
        state.activeSpace = nextSp;
        state.spaceUserSelected = true;
      }
      renderMemoryView();
    };
  });

  root.querySelectorAll("#br-empty-add, #br-empty-add-main").forEach((b) => {
    b.onclick = () => openNewFragmentModal({ space: sp });
  });
  root.querySelectorAll("[data-switch-space]").forEach((b) => {
    b.onclick = async () => {
      memoryState.spaceFilter = b.dataset.switchSpace || "";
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
      const fSp = btn.dataset.fragSpace || sp;
      memoryState.selectedSpace = fSp;
      memoryState.selectedSeq = seq;
      memoryState.pinnedJump = false;
      memoryState.editingInline = false;
      memoryState.historyOpen = false;
      pushNavEntry(fSp, seq);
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
        showToast("Copied proof token");
      } catch {
        showToast("Copy failed — select token manually", true);
      }
    };
  });

  if (!sel) return;
  const selSp = sel.space || sp;

  const actEdit = root.querySelector("#br-act-edit");
  if (actEdit) {
    actEdit.onclick = () => {
      memoryState.editingInline = true;
      memoryState.editDraftText = sel.previewText || "";
      paintMemoryStage(root, selSp);
      const ta = root.querySelector("#br-inline-edit-ta");
      if (ta) ta.focus();
    };
  }
  const inlineCancel = root.querySelector("#br-inline-cancel");
  if (inlineCancel) {
    inlineCancel.onclick = () => {
      memoryState.editingInline = false;
      paintMemoryStage(root, selSp);
    };
  }
  const inlineSave = root.querySelector("#br-inline-save");
  if (inlineSave) {
    inlineSave.onclick = async () => {
      const ta = root.querySelector("#br-inline-edit-ta");
      const nextText = (ta ? ta.value : "").trim();
      if (!nextText) {
        showToast("Memory text cannot be empty", true);
        return;
      }
      try {
        const res = await callMemoryRPC({
          op: "memory.edit",
          space: selSp,
          seq: sel.seq,
          text: nextText,
        });
        memoryState.editingInline = false;
        memoryState.historyOpen = false;
        const newSeq = Number((res.item && res.item.seq) || res.seq || sel.seq);
        memoryState.selectedSpace = selSp;
        memoryState.selectedSeq = newSeq;
        showToast(`Saved ${selSp}#${newSeq} (pinned as Human Truth)`);
        await refreshAll();
        await renderMemoryView();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const actZone = root.querySelector("#br-act-zone");
  if (actZone) {
    actZone.onclick = async () => {
      const isPublic = sel.accessZone === "Public" || sel.zone === "public";
      if (!isPublic && sel.canMakePublic === false) {
        showToast(sel.publicBlockReason || "Blocked: note contains secret or [!LOCK] span", true);
        return;
      }
      const nextZone = isPublic ? "context" : "public";
      try {
        const res = await callMemoryRPC({
          op: "memory.set_zone",
          space: selSp,
          seq: sel.seq,
          zone: nextZone,
        });
        const newSeq = Number((res.item && res.item.seq) || res.seq || sel.seq);
        memoryState.selectedSpace = selSp;
        memoryState.selectedSeq = newSeq;
        showToast(`Moved to ${nextZone === "public" ? "Public" : "Context"} (${selSp}#${newSeq})`);
        await refreshAll();
        await renderMemoryView();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const actDel = root.querySelector("#br-act-del");
  if (actDel) {
    actDel.onclick = async () => {
      try {
        await callMemoryRPC({
          op: "memory.delete",
          space: selSp,
          seq: sel.seq,
        });
        showToast(`Deleted ${selSp}#${sel.seq} from active Memory`);
        memoryState.selectedSeq = 0;
        memoryState.editingInline = false;
        memoryState.historyOpen = false;
        await refreshAll();
        await renderMemoryView();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const actHist = root.querySelector("#br-act-hist");
  if (actHist) {
    actHist.onclick = async () => {
      if (memoryState.historyOpen) {
        memoryState.historyOpen = false;
        paintMemoryStage(root, selSp);
        return;
      }
      try {
        const res = await callMemoryRPC({
          op: "memory.history",
          space: selSp,
          seq: sel.seq,
        });
        const list = Array.isArray(res.history) ? res.history : (Array.isArray(res.versions) ? res.versions : []);
        memoryState.historyNodes = list;
        memoryState.historySelectedVer = list.length ? Number(list[list.length - 1].version || list.length) : 0;
        memoryState.historyOpen = true;
        paintMemoryStage(root, selSp);
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }
  const closeHist = root.querySelector("#br-close-hist");
  if (closeHist) {
    closeHist.onclick = () => {
      memoryState.historyOpen = false;
      paintMemoryStage(root, selSp);
    };
  }
  root.querySelectorAll("[data-hist-ver]").forEach((b) => {
    b.onclick = () => {
      memoryState.historySelectedVer = Number(b.dataset.histVer || 0);
      paintMemoryStage(root, selSp);
    };
  });

  const actLaw = root.querySelector("#br-act-law");
  if (actLaw) actLaw.onclick = () => openPromoteToLawModal(selSp, sel.seq, sel.previewText);

  const actAuth = root.querySelector("#br-act-auth");
  if (actAuth) {
    actAuth.onclick = async () => {
      try {
        await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(selSp)}/fragments/${sel.seq}/authority`, {
          method: "POST",
          body: { pinned: !sel.isAuthority },
        });
        showToast(sel.isAuthority ? `Unpinned ${selSp}#${sel.seq}` : `Pinned ${selSp}#${sel.seq} as Human Truth`);
        await refreshAll();
        renderMemoryView();
      } catch (e) { showToast(e.message, true); }
    };
  }
  const actConf = root.querySelector("#br-act-confirm");
  if (actConf) {
    actConf.onclick = async () => {
      try {
        await apiFetch("/api/memory/v1/hygiene/confirm", { method: "POST", body: { space: selSp, seq: sel.seq } });
        showToast(`Confirmed ${selSp}#${sel.seq} as Owner`);
        renderMemoryView();
      } catch (e) { showToast(e.message, true); }
    };
  }

  const actRef = root.querySelector("#br-act-refute");
  if (actRef) {
    actRef.onclick = () => {
      openModal(
        `Refute Fragment ${selSp}#${sel.seq}`,
        `<div class="form-stack">
          <div class="section-sub">Retracts <code>${esc(selSp)}#${sel.seq}</code> append-only (history stays auditable).</div>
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
              await apiFetch("/api/memory/v1/hygiene/supersede", { method: "POST", body: { space: selSp, seq: sel.seq, newText: "", reason: why } });
              if (saveRO) {
                await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(selSp)}/ruled-out`, {
                  method: "POST",
                  body: { space: selSp, rejected: firstLineSummary(sel.previewText, `Fragment #${sel.seq}`), reason: why },
                });
              }
              closeModal();
              showToast(saveRO ? `Refuted ${selSp}#${sel.seq} & saved Ruled Out warning` : `Refuted fragment ${selSp}#${sel.seq}`);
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
      await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(selSp)}/fragments/${sel.seq}/pause`, {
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
    const key = `${selSp}#${sel.seq}`;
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
          shard: selSp,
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
      if (ok) renderMemoryView();
    }
  };
  const freshBtn = root.querySelector("#br-check-fresh");
  if (freshBtn) {
    freshBtn.onclick = () => runFreshnessCheck(true, false);
    const key = `${selSp}#${sel.seq}`;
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
        <span><strong>Keyless Lattice Scoping (Zero Master Key):</strong> Handoff Keys derive bounded GGM keys for <code>[MinEpoch..MaxEpoch]</code> and selected Domains only. Vault secrets are mathematically unreachable.</span>
      </div>
      <form id="mint-kr-form" class="card form-stack" style="padding:11px 13px">
        <div class="section-title">Mint New Scoped Handoff Key</div>
        <div class="mid-grid">
          <input id="mk-label" class="text-input" type="text" placeholder="Label (e.g. Auditor / Contractor)">
          <input id="mk-dom" class="text-input mono" type="text" value="default" placeholder="Domains (comma-separated)">
        </div>
        <div class="mid-grid">
          <select id="mk-pub" class="select-input">
            <option value="0">Public + Context</option>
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
