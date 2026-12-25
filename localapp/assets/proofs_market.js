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
  applyTheme,
  getThemePref,
  refreshAll,
} from "./app.js";
import { renderQRCodeSVG } from "./qr.js";
import { freshnessBadgeClass, formatFreshnessVerdict, renderFreshnessUTXOPanel } from "./memory_view.js";

const HONESTY_NOTICE =
  "Proofs show a note or rule check was recorded at that time and never altered — not whether external claims are true in the real world.";

const proofsState = {
  space: "",
  scope: "space",   // "space" | "all"
  kind: "all",      // "all" | "notes" | "rules"
  noteReceipts: {}, // `${space}#${seq}` -> "nektarr1...."
  mintingKey: "",
  checkInput: "",
  checkLabel: "",
  checkResult: null,
  checking: false,
};

function firstCleanLine(text, fallback) {
  const line = String(text || "")
    .split("\n")
    .map((l) => l.replace(/^[#>*\-\s]+/, "").trim())
    .find((l) => l.length > 0);
  return line ? line.slice(0, 120) : fallback;
}

function firstVerbatimLine(text, fallback) {
  const line = String(text || "")
    .split(/\r?\n/)
    .map((l) => l.trim())
    .find((l) => l.length >= 4);
  return line ? line.slice(0, 200) : fallback;
}

function normalizeSpaceSlug(sp) {
  return String(sp || "").trim().toLowerCase().replace(/\//g, "-");
}

function sameSpaceName(a, b) {
  const la = String(a || "").trim().toLowerCase();
  const lb = String(b || "").trim().toLowerCase();
  if (!la || !lb) return false;
  return la === lb || normalizeSpaceSlug(la) === normalizeSpaceSlug(lb);
}

function extractRuleSpace(g, fallbackSpace = "") {
  const direct = String(g.ruleSpace || g.space || g.shard || "").trim();
  if (direct) return direct;
  const why = String(g.why || "");
  const m = why.match(/\bon\s+([a-z0-9._/-]+)\)?\s*$/i);
  if (m && m[1]) return m[1];
  return fallbackSpace;
}

function humanizeRuleSummary(raw, verdictLabel, toolClass) {
  const s = String(raw || "").trim();
  if (!s) return verdictLabel === "Blocked" ? "Action blocked by rule" : "Action checked and allowed";

  // "PROVEN (shell on eval-safety)" -> "Shell command allowed"
  const mProven = s.match(/^(PROVEN|DENIED|UNPROVABLE)\s*\(\s*([a-z0-9_-]+)\s+on\s+[^)]+\)$/i);
  if (mProven) {
    const tool = mProven[2].toLowerCase();
    const noun = tool === "shell" || tool === "cmd" ? "Shell command" : tool === "write" ? "File edit" : tool === "read" ? "File read" : tool === "mcp" ? "MCP tool call" : `${tool} action`;
    return verdictLabel === "Blocked" ? `${noun} blocked` : `${noun} allowed`;
  }

  // "self-protection fence blocked access to protected credential/hook path (.claude/settings.json)"
  const mFence = s.match(/self-protection fence blocked access to .*?\(([^)]+)\)/i);
  if (mFence && mFence[1]) {
    return `Protected file blocked: ${mFence[1]}`;
  }

  // Ground Mangle atom e.g. allow_cmd("git status") or forbid_write(".env")
  const mAtom = s.match(/^([a-z0-9_]+)\((.+)\)$/i);
  if (mAtom) {
    const rawPred = mAtom[1].toLowerCase();
    const arg = mAtom[2].replace(/^"+|"+$/g, "");
    const predMap = {
      allow_cmd: "Command",
      forbid_cmd: "Command",
      allow_write: "File edit",
      forbid_write: "File edit",
      allow_read: "File read",
      forbid_read: "File read",
      allow_mcp: "MCP tool",
      forbid_mcp: "MCP tool",
    };
    const label = predMap[rawPred] || rawPred.replace(/_/g, " ").replace(/^\w/, (c) => c.toUpperCase());
    return `${label}: ${arg}`;
  }

  if (toolClass && s.length < 4) return `${toolClass} check`;
  return s;
}

function shortToken(tok) {
  const s = String(tok || "");
  if (s.length <= 28) return s;
  return `${s.slice(0, 18)}…${s.slice(-6)}`;
}

async function copyTextSafe(txt) {
  if (navigator.clipboard && navigator.clipboard.writeText) {
    try {
      await navigator.clipboard.writeText(txt);
      return true;
    } catch {}
  }
  const ta = document.createElement("textarea");
  ta.value = txt;
  ta.style.position = "fixed";
  ta.style.opacity = "0";
  document.body.appendChild(ta);
  ta.select();
  let ok = false;
  try { ok = document.execCommand("copy"); } catch {}
  document.body.removeChild(ta);
  return ok;
}

function readFileAsBase64(file) {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onerror = () => reject(new Error("Could not read file"));
    reader.onload = () => {
      const res = String(reader.result || "");
      const idx = res.indexOf(",");
      resolve(idx >= 0 ? res.slice(idx + 1) : res);
    };
    reader.readAsDataURL(file);
  });
}

async function loadSpaceNotesForProofs(sp) {
  const viewRes = await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/view-as`, {
    method: "POST",
    body: { space: sp, viewerKind: "owner", limit: 60 },
  }).catch(() => null);
  const rawFrags = (viewRes && Array.isArray(viewRes.fragments)) ? viewRes.fragments : [];
  if (rawFrags.length > 0) {
    const isVaultZone = (z) => String(z || "").toLowerCase().includes("vault");
    const shareable = rawFrags.filter((f) => !isVaultZone(f.accessZone));
    const lockedCount = rawFrags.filter((f) => isVaultZone(f.accessZone)).length;
    return { notes: shareable, lockedCount };
  }

  // Fallback to recall if view-as returned empty (e.g. older daemon or unindexed space).
  const rec = await apiFetch("/api/memory/v1/recall", {
    method: "POST",
    body: { space: sp, limit: 40, ownerView: true, allowUnanchoredDraft: true },
  }).catch(() => null);
  const recNotes = (rec && Array.isArray(rec.notes)) ? rec.notes : [];
  const mapped = recNotes
    .filter((n) => Number(n.level || 0) < 80)
    .map((n) => ({
      seq: n.seq,
      accessZone: n.public ? "Public" : "Context",
      previewText: n.text || "",
      anchorTxid: n.anchorTxid || "",
      anchored: Boolean(n.anchorTxid),
      createdAt: n.createdAt || 0,
      visible: true,
    }));
  const lockedCount = recNotes.filter((n) => Number(n.level || 0) >= 80).length;
  return { notes: mapped, lockedCount };
}

/* ---------------- 4. PROOFS TAB (DEAD-SIMPLE 2-PART: VERIFY BAR + YOUR PROOFS) ---------------- */
export async function renderProofsView() {
  const root = document.getElementById("view-proofs");
  if (!root) return;
  const sp = state.activeSpace || "personal";
  if (proofsState.space !== sp) {
    proofsState.space = sp;
  }
  const shard = normalizeSpaceSlug(sp);

  const [notesData, transitions] = await Promise.all([
    loadSpaceNotesForProofs(sp),
    apiFetch(`/api/judge/v1/ledger/${encodeURIComponent(shard)}/transitions`).catch(() => ({ transitions: [] })),
  ]);

  const spaceNotes = notesData.notes || [];
  const lockedCount = Number(notesData.lockedCount || 0);

  // Collect rule checks (from live gate events + signed transitions for current space) and deduplicate.
  const allRuleItems = [];
  const seenRuleKey = new Set();
  for (const g of state.host.gate || []) {
    const blocked = String(g.decision || "").toUpperCase() === "BLOCKED";
    const verdict = blocked ? "Blocked" : "Allowed";
    const rSpace = extractRuleSpace(g, "");
    const receipt = String(g.receipt || g.receiptToken || "");
    const ts = Number(g.atUnix || 0);
    const dedup = receipt || `${verdict}|${rSpace}|${g.why || g.target || ""}|${ts}`;
    if (seenRuleKey.has(dedup)) continue;
    seenRuleKey.add(dedup);
    allRuleItems.push({
      kind: "rule",
      verdict,
      cls: blocked ? "pill-bad" : "pill-ok",
      title: humanizeRuleSummary(g.why || g.target || g.category, verdict, g.toolClass),
      space: rSpace,
      receipt,
      ts,
    });
  }
  for (const tr of (transitions.transitions || []).slice(-20).reverse()) {
    const v = String(tr.verdict || "").toUpperCase();
    const verdict = v === "DENIED" ? "Blocked" : v === "PROVEN" ? "Allowed" : "Unproven";
    const cls = v === "DENIED" ? "pill-bad" : v === "PROVEN" ? "pill-ok" : "pill-warn";
    const receipt = String(tr.receiptToken || "");
    const ts = Number(tr.timestamp || tr.createdAt || 0);
    const dedup = receipt || `${verdict}|${sp}|${tr.queryAtom || ""}|${ts}`;
    if (seenRuleKey.has(dedup)) continue;
    seenRuleKey.add(dedup);
    allRuleItems.push({
      kind: "rule",
      verdict,
      cls,
      title: humanizeRuleSummary(tr.queryAtom, verdict, ""),
      space: sp,
      receipt,
      ts,
    });
  }

  const spaceRuleItems = allRuleItems.filter((r) => sameSpaceName(r.space, sp));
  const visibleRuleItems = proofsState.scope === "all" ? allRuleItems : spaceRuleItems;

  const noteItems = spaceNotes.map((f) => {
    const key = `${sp}#${f.seq}`;
    const receipt = proofsState.noteReceipts[key] || "";
    const anchored = Boolean(f.anchored || f.anchorTxid);
    return {
      kind: "note",
      seq: f.seq,
      key,
      space: sp,
      title: firstCleanLine(f.previewText, `Note #${f.seq}`),
      rawText: f.previewText || "",
      zone: f.accessZone || "Context",
      anchored,
      receipt,
      ts: Number(f.createdAt || 0),
    };
  });

  const shownNotes = proofsState.kind === "rules" ? [] : noteItems;
  const shownRules = proofsState.kind === "notes" ? [] : visibleRuleItems;
  const combined = [...shownNotes, ...shownRules].sort((a, b) => (b.ts || 0) - (a.ts || 0));

  const cr = proofsState.checkResult;
  const freshnessEntries = cr && cr.freshness && typeof cr.freshness === "object"
    ? Object.entries(cr.freshness)
    : [];
  const freshnessHTML = freshnessEntries.length
    ? `<div style="width:100%;display:flex;flex-direction:column;gap:6px;margin-top:4px">
        ${freshnessEntries.map(([ref, rawV]) => {
          const fv = formatFreshnessVerdict(rawV || {});
          return `<div>
            <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
              <span class="mono section-sub">${esc(ref)}</span>
              <span class="pill ${freshnessBadgeClass(fv.badge)}">${esc(fv.label)}</span>
              <span class="section-sub">${esc(fv.summary)}</span>
            </div>
            ${renderFreshnessUTXOPanel(fv)}
          </div>`;
        }).join("")}
      </div>`
    : "";

  const verdictHTML = cr
    ? `<div class="banner verify-verdict ${cr.ok ? "banner-ok" : "banner-err"}">
        <div class="verify-verdict-head">
          <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap">
            <span class="pill ${cr.ok ? "pill-ok" : "pill-bad"}">${cr.ok ? "Valid proof" : "Invalid or tampered"}</span>
            <span>${cr.ok ? "Signature and record hash verified offline on this machine." : "This proof failed verification."}</span>
            ${proofsState.checkLabel ? `<span class="proof-space-tag">${esc(proofsState.checkLabel)}</span>` : ""}
          </div>
          <button id="pf-clear-verify" type="button" class="ghost-btn sm">Clear</button>
        </div>
        ${freshnessHTML}
        ${cr.detail ? `<details class="tech-details" style="width:100%"><summary>Technical details</summary><pre style="margin:6px 0 0;white-space:pre-wrap;font-size:12px">${esc(cr.detail)}</pre></details>` : ""}
      </div>`
    : "";

  const rowsHTML = combined.map((it) => {
    if (it.kind === "note") {
      const isMinting = proofsState.mintingKey === it.key;
      const statusPill = it.anchored
        ? `<span class="pill pill-ok">Anchored</span>`
        : `<span class="pill">Note #${it.seq}</span>`;
      const actions = it.receipt
        ? `<button type="button" class="ghost-btn sm" data-check-rcpt="${esc(it.receipt)}" data-check-label="${esc(it.key)}">Verify</button>
           <button type="button" class="ghost-btn sm" data-copy-rcpt="${esc(it.receipt)}">Copy</button>`
        : `<button type="button" class="ghost-btn sm" data-mint-seq="${it.seq}" ${isMinting ? "disabled" : ""}>${isMinting ? "Signing…" : "Get proof"}</button>`;
      return `
        <div class="proof-row">
          <div class="proof-row-main">
            <div class="proof-row-top">
              ${statusPill}
              <button type="button" class="proof-title-link" data-jump-seq="${it.seq}">${esc(it.title)}</button>
            </div>
            <div class="proof-row-meta">
              <span>${esc(it.zone)}</span>
              ${it.ts ? `<span>· ${formatAge(it.ts)} ago</span>` : ""}
              ${it.receipt ? `<span>·</span><span class="proof-token-chip">${esc(shortToken(it.receipt))}</span>` : ""}
            </div>
          </div>
          <div class="proof-row-actions">${actions}</div>
        </div>`;
    }

    const showSpace = proofsState.scope === "all" && it.space;
    return `
      <div class="proof-row">
        <div class="proof-row-main">
          <div class="proof-row-top">
            <span class="pill ${it.cls}">${esc(it.verdict)}</span>
            <span class="proof-row-title">${esc(it.title)}</span>
            ${showSpace ? `<span class="proof-space-tag">${esc(it.space)}</span>` : ""}
          </div>
          <div class="proof-row-meta">
            <span>Rule check</span>
            ${it.ts ? `<span>· ${formatAge(it.ts)} ago</span>` : ""}
            ${it.receipt ? `<span>·</span><span class="proof-token-chip">${esc(shortToken(it.receipt))}</span>` : `<span>· Local gate log</span>`}
          </div>
        </div>
        <div class="proof-row-actions">
          ${it.receipt ? `<button type="button" class="ghost-btn sm" data-check-rcpt="${esc(it.receipt)}" data-check-label="${esc(it.title)}">Verify</button>` : ""}
          ${it.receipt ? `<button type="button" class="ghost-btn sm" data-copy-rcpt="${esc(it.receipt)}">Copy</button>` : ""}
        </div>
      </div>`;
  }).join("");

  let emptyHTML = "";
  if (combined.length === 0) {
    if (proofsState.kind === "rules" && proofsState.scope === "space" && allRuleItems.length > 0) {
      emptyHTML = `<div class="empty-quiet">No rule checks in <code>${esc(sp)}</code> yet. <button type="button" class="link-inline-btn" id="pf-show-all-inline">Show ${allRuleItems.length} across all spaces</button></div>`;
    } else if (proofsState.kind === "notes") {
      emptyHTML = `<div class="empty-quiet">No shareable notes in <code>${esc(sp)}</code> yet. Save a note in <strong>Memory</strong> to create a proof for it.</div>`;
    } else {
      emptyHTML = `<div class="empty-quiet">Nothing in <code>${esc(sp)}</code> yet.${allRuleItems.length > 0 && proofsState.scope === "space" ? ` <button type="button" class="link-inline-btn" id="pf-show-all-inline">Show ${allRuleItems.length} rule check(s) from other spaces</button>` : ""}</div>`;
    }
  }

  root.innerHTML = `
    <!-- 1. COMPACT VERIFY BAR (PASTE TOKEN OR DROP FILE) -->
    <section id="pf-verify-card" class="card verify-card">
      <div class="section-head" style="margin-bottom:10px">
        <div>
          <h2 class="section-title">Verify a proof</h2>
          <div class="section-sub" style="margin-top:2px">Paste a <code>nektarr1.…</code> proof or drop a proof file (<code>.json</code> / <code>.zip</code>) to verify it offline</div>
        </div>
      </div>
      <form id="pf-token-form" class="verify-row">
        <input id="pf-token-in" class="text-input mono" type="text" value="${esc(proofsState.checkInput)}" placeholder="Paste nektarr1.… proof or drop a proof file here…">
        <input id="pf-file-in" type="file" accept=".json,.zip,.txt,.md,.html" class="hidden">
        <button id="pf-upload-btn" class="ghost-btn sm" type="button">Upload file</button>
        <button class="primary-btn sm" type="submit" ${proofsState.checking ? "disabled" : ""}>${proofsState.checking ? "Verifying…" : "Verify"}</button>
      </form>
      <div id="pf-verify-out">${verdictHTML}</div>
    </section>

    <!-- 2. YOUR PROOFS (NOTES + RULE CHECKS IN PLAIN ENGLISH) -->
    <section class="card">
      <div class="proof-toolbar">
        <div>
          <h2 class="section-title">Your proofs</h2>
          <div class="section-sub" style="margin-top:2px">Create a tamper-proof proof for a saved note, or inspect past rule checks</div>
        </div>
        <div class="proof-controls">
          <div class="seg-control" role="group" aria-label="Space scope">
            <button type="button" class="seg-btn ${proofsState.scope === "space" ? "active" : ""}" data-scope="space">${esc(sp)}</button>
            <button type="button" class="seg-btn ${proofsState.scope === "all" ? "active" : ""}" data-scope="all">All spaces</button>
          </div>
          <div class="seg-control" role="group" aria-label="Proof type">
            <button type="button" class="seg-btn ${proofsState.kind === "all" ? "active" : ""}" data-kind="all">All (${noteItems.length + visibleRuleItems.length})</button>
            <button type="button" class="seg-btn ${proofsState.kind === "notes" ? "active" : ""}" data-kind="notes">Notes (${noteItems.length})</button>
            <button type="button" class="seg-btn ${proofsState.kind === "rules" ? "active" : ""}" data-kind="rules">Rules (${visibleRuleItems.length})</button>
          </div>
        </div>
      </div>

      <div class="stack-list">${rowsHTML || emptyHTML}</div>

      <div class="proof-footer-note">
        <span>${esc(HONESTY_NOTICE)}</span>
        ${lockedCount > 0 ? `<span style="color:var(--vault)">🔒 ${lockedCount} Vault secret${lockedCount === 1 ? "" : "s"} stay private on this machine</span>` : ""}
      </div>
    </section>`;

  const runCheckToken = async (tok, label = "") => {
    const val = String(tok || "").trim();
    if (!val) return;
    proofsState.checkInput = val;
    proofsState.checkLabel = label;
    proofsState.checking = true;
    renderProofsView();
    try {
      const r = await apiFetch("/api/host/verify", { method: "POST", body: { input: val } });
      let freshness = null;
      if (r.ok && val.startsWith("nektarr1.")) {
        const live = await apiFetch(`/api/judge/v1/verify/${encodeURIComponent(val)}`).catch(() => null);
        if (live && live.freshness) freshness = live.freshness;
      }
      proofsState.checkResult = { ok: Boolean(r.ok), detail: r.detail || "", freshness };
    } catch (e) {
      proofsState.checkResult = { ok: false, detail: e.message, freshness: null };
    } finally {
      proofsState.checking = false;
      await renderProofsView();
      const card = document.getElementById("pf-verify-card");
      if (card) card.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  };

  const runCheckFile = async (file) => {
    if (!file) return;
    proofsState.checkLabel = file.name;
    proofsState.checking = true;
    renderProofsView();
    try {
      const b64 = await readFileAsBase64(file);
      const r = await apiFetch("/api/host/verify", {
        method: "POST",
        body: { filename: file.name, payloadBase64: b64 },
      });
      proofsState.checkResult = { ok: Boolean(r.ok), detail: r.detail || "", freshness: null };
    } catch (e) {
      proofsState.checkResult = { ok: false, detail: e.message, freshness: null };
    } finally {
      proofsState.checking = false;
      renderProofsView();
    }
  };

  const verifyCard = root.querySelector("#pf-verify-card");
  const fileIn = root.querySelector("#pf-file-in");
  root.querySelector("#pf-upload-btn").onclick = () => fileIn.click();
  fileIn.onchange = () => {
    if (fileIn.files && fileIn.files[0]) runCheckFile(fileIn.files[0]);
  };
  verifyCard.ondragover = (ev) => {
    ev.preventDefault();
    verifyCard.classList.add("drag-over");
  };
  verifyCard.ondragleave = () => verifyCard.classList.remove("drag-over");
  verifyCard.ondrop = (ev) => {
    ev.preventDefault();
    verifyCard.classList.remove("drag-over");
    const file = ev.dataTransfer && ev.dataTransfer.files && ev.dataTransfer.files[0];
    if (file) runCheckFile(file);
  };

  root.querySelector("#pf-token-form").onsubmit = (ev) => {
    ev.preventDefault();
    runCheckToken(root.querySelector("#pf-token-in").value, "");
  };
  const clearBtn = root.querySelector("#pf-clear-verify");
  if (clearBtn) {
    clearBtn.onclick = () => {
      proofsState.checkResult = null;
      proofsState.checkInput = "";
      proofsState.checkLabel = "";
      renderProofsView();
    };
  }

  root.querySelectorAll("[data-scope]").forEach((b) => {
    b.onclick = () => {
      proofsState.scope = b.dataset.scope;
      renderProofsView();
    };
  });
  root.querySelectorAll("[data-kind]").forEach((b) => {
    b.onclick = () => {
      proofsState.kind = b.dataset.kind;
      renderProofsView();
    };
  });
  const showAllInline = root.querySelector("#pf-show-all-inline");
  if (showAllInline) {
    showAllInline.onclick = () => {
      proofsState.scope = "all";
      renderProofsView();
    };
  }

  root.querySelectorAll("[data-jump-seq]").forEach((b) => {
    b.onclick = () => switchTab("memory", { seq: Number(b.dataset.jumpSeq) });
  });

  root.querySelectorAll("[data-mint-seq]").forEach((b) => {
    b.onclick = async () => {
      const seq = Number(b.dataset.mintSeq);
      const item = noteItems.find((n) => n.seq === seq);
      if (!item) return;
      proofsState.mintingKey = item.key;
      renderProofsView();
      try {
        const claimTxt = firstVerbatimLine(item.rawText, item.title);
        const gr = await apiFetch("/api/memory/v1/ground", {
          method: "POST",
          body: {
            claims: [{ text: claimTxt, cites: [{ shard: sp, seq }] }],
            allowUnanchoredDraft: true,
          },
        });
        if (!gr || !gr.receiptToken) throw new Error("Could not sign proof for this note");
        proofsState.noteReceipts[item.key] = gr.receiptToken;
        await copyTextSafe(gr.receiptToken);
        showToast(`Signed & copied proof for #${seq}`);
      } catch (e) {
        showToast(e.message, true);
      } finally {
        proofsState.mintingKey = "";
        renderProofsView();
      }
    };
  });

  root.querySelectorAll("[data-check-rcpt]").forEach((b) => {
    b.onclick = () => runCheckToken(b.dataset.checkRcpt, b.dataset.checkLabel || "");
  });
  root.querySelectorAll("[data-copy-rcpt]").forEach((b) => {
    b.onclick = async () => {
      await copyTextSafe(b.dataset.copyRcpt);
      showToast("Copied proof to clipboard");
    };
  });
}

/* ---------------- OVERFLOW VIEWS: AGENTS · CREATOR ORACLES (#SEQ-BASED) · SETTINGS ---------------- */
export async function renderOverflowView() {
  const root = document.getElementById("view-overflow");
  if (!root) return;
  if (state.overflowView === "agents") return renderAgentsView(root);
  if (state.overflowView === "oracles") return renderCreatorOraclesView(root);
  return renderSettingsView(root);
}

async function renderAgentsView(root) {
  const doc = await apiFetch("/api/judge/v1/tools/doctor", { method: "POST", body: {} }).catch(() => ({ checks: [] }));
  const workingSpaces = state.spaces.filter((s) => !String(s.repo || s.name).startsWith("proof-")).map((s) => s.repo || s.name);

  root.innerHTML = `
    <div class="card">
      <div class="section-head">
        <div><strong>Connected AI Agents &amp; Space Isolation</strong></div>
        <div style="display:flex;gap:6px">
          <button id="ag-wire-all" class="primary-btn sm" type="button">Connect All Detected</button>
          <button id="ag-back" class="ghost-btn sm" type="button">← Live</button>
        </div>
      </div>
      <div class="mid-grid">
        <div class="stack-list">${
          (state.clients || []).map((c) => {
            const g = state.grants[c.id];
            const scope = g?.spaces?.length ? g.spaces.join(", ") : "All active Spaces (Vault excluded)";
            return `<div class="list-row">
              <div style="flex:1">
                <strong>${esc(c.label || c.id)}</strong> ${c.docked ? `<span class="pill pill-ok">Connected</span>` : `<span class="pill">Unwired</span>`}
                <div class="section-sub">Spaces: ${esc(scope)}</div>
              </div>
              <div style="display:flex;gap:5px">
                <button type="button" class="ghost-btn sm" data-viewas-ag="${esc(c.id)}">View as</button>
                <button type="button" class="ghost-btn sm" data-grant-ag="${esc(c.id)}" data-grant-lbl="${esc(c.label || c.id)}">Spaces…</button>
                <button type="button" class="ghost-btn sm" data-wire-ag="${esc(c.id)}">${c.docked ? "Re-sync" : "Connect"}</button>
              </div>
            </div>`;
          }).join("") || `<div class="empty-quiet">No local AI clients detected yet.</div>`
        }</div>
        <div class="stack-list">${
          (doc.checks || []).slice(0, 9).map((c) =>
            `<div class="list-row"><span><strong>${esc(c.name)}</strong> · <span class="section-sub">${esc(c.detail || "")}</span></span><span class="pill ${c.status === "green" ? "pill-ok" : c.status === "red" ? "pill-bad" : "pill-warn"}">${esc(c.status)}</span></div>`
          ).join("") || `<div class="empty-quiet">All local health checks green.</div>`
        }</div>
      </div>
    </div>`;

  root.querySelector("#ag-back").onclick = () => switchTab("live");
  root.querySelector("#ag-wire-all").onclick = async () => {
    try { const r = await apiFetch("/api/host/connect-agent", { method: "POST", body: { agentId: "" } }); showToast(r.detail); await refreshAll(); renderAgentsView(root); }
    catch (e) { showToast(e.message, true); }
  };
  root.querySelectorAll("[data-viewas-ag]").forEach((b) => {
    b.onclick = () => switchTab("memory", { viewer: "agent", clientId: b.dataset.viewasAg });
  });
  root.querySelectorAll("[data-wire-ag]").forEach((b) => {
    b.onclick = async () => {
      try { const r = await apiFetch("/api/host/connect-agent", { method: "POST", body: { agentId: b.dataset.wireAg } }); showToast(r.detail); await refreshAll(); renderAgentsView(root); }
      catch (e) { showToast(e.message, true); }
    };
  });
  root.querySelectorAll("[data-grant-ag]").forEach((b) => {
    b.onclick = () => {
      const id = b.dataset.grantAg;
      const cur = new Set(state.grants[id]?.spaces || []);
      openModal(
        `Space Scope · ${b.dataset.grantLbl}`,
        `<form id="grant-form" class="form-stack">
          <div class="section-sub">Tick specific Spaces to isolate this agent, or leave unchecked to grant all non-paused working Spaces (Vault stays isolated).</div>
          <div class="stack-list">${workingSpaces.map((s) => `<label class="todo-item"><input type="checkbox" class="gr-cb" value="${esc(s)}" ${cur.has(s) ? "checked" : ""}><span>${esc(s)}</span></label>`).join("")}</div>
          <div style="display:flex;justify-content:flex-end;gap:8px"><button class="primary-btn sm" type="submit">Save Scope</button></div>
        </form>`,
        (m) => {
          m.querySelector("#grant-form").onsubmit = async (ev) => {
            ev.preventDefault();
            const spaces = Array.from(m.querySelectorAll(".gr-cb:checked")).map((c) => c.value);
            await apiFetch("/api/memory/v1/dock/grants", { method: "POST", body: { clientId: id, spaces } });
            closeModal();
            showToast(`Updated Space scope for ${id}`);
            await refreshAll();
            renderAgentsView(root);
          };
        }
      );
    };
  });
}

async function renderCreatorOraclesView(root) {
  const sp = state.activeSpace || "personal";
  const sub = state.overflowSubtab || "publish";

  root.innerHTML = `
    <div class="card">
      <div class="section-head">
        <div>
          <strong>Creator Expansion · Live Pay-Per-Answer BRC-105 Oracles</strong>
          <div class="section-sub">Raw fragments stay on your machine; buyers only receive matched <code>[Public]</code> answers + <code>nektarr1.*</code> proofs.</div>
        </div>
        <button id="or-back" class="ghost-btn sm" type="button">← Live</button>
      </div>
      <div class="seg-control" style="margin-bottom:12px">
        ${[
          ["publish", `Publish Fragments (${sp})`],
          ["discover", "Discover & Trusted Mounts"],
          ["selling", `Active Oracles (${(state.wallet.selling || []).length})`],
          ["wallet", `Wallet & SpendGuard (${formatSats(state.judge.balanceSats || 0)})`],
        ].map(([id, lbl]) => `<button type="button" class="seg-btn ${sub === id ? "active" : ""}" data-or-tab="${id}">${esc(lbl)}</button>`).join("")}
      </div>
      <div id="or-pane">Loading…</div>
    </div>`;

  root.querySelector("#or-back").onclick = () => switchTab("live");
  root.querySelectorAll("[data-or-tab]").forEach((b) => {
    b.onclick = () => { state.overflowSubtab = b.dataset.orTab; renderCreatorOraclesView(root); };
  });

  const pane = root.querySelector("#or-pane");
  if (sub === "publish") {
    const vr = await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/fragments?limit=100`).catch(() => ({ fragments: [] }));
    const eligible = (vr.fragments || []).filter((f) => !String(f.accessZone || "").toLowerCase().includes("vault") && f.visible);
    pane.innerHTML = `<form id="or-pub-form" class="form-stack">
      <label class="field-label">1. Select Memory Fragments by <code>#seq</code> to secret-scan &amp; promote to [Public] (Vault secrets are excluded)</label>
      <div class="stack-list" style="max-height:210px;overflow-y:auto">${
        eligible.length
          ? eligible.map((f) => `<label class="list-row" style="cursor:pointer">
              <div style="display:flex;align-items:center;gap:8px;min-width:0;flex:1">
                <input type="checkbox" class="or-seq-cb" value="${f.seq}" ${f.accessZone === "Public" ? "checked" : ""}>
                <span class="frag-seq">#${f.seq}</span>
                <span class="pill mono">${esc(f.domain || "default")}</span>
                <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap">${esc((f.previewText || "").split("\n")[0] || `Fragment #${f.seq}`)}</span>
              </div>
              <span class="pill ${f.accessZone === "Public" ? "pill-ok" : "pill-amber"}">${f.accessZone === "Public" ? "Public" : "Promote → Public"}</span>
            </label>`).join("")
          : `<div class="empty-quiet">No eligible non-Vault fragments in <code>${esc(sp)}</code> yet.</div>`
      }</div>
      <div class="mid-grid">
        <div><label class="field-label">Oracle Title</label><input id="or-title" class="text-input" type="text" value="${esc(sp)} Live Oracle" required></div>
        <div><label class="field-label">Price per Answer (sats)</label><input id="or-price" class="text-input" type="number" min="1" value="25" required></div>
      </div>
      <input id="or-sum" class="text-input" type="text" placeholder="Short description shown on Overlay Hub…">
      <div style="display:flex;justify-content:flex-end"><button class="primary-btn sm" type="submit">Secret-Scan Fragments &amp; Publish Live Oracle</button></div>
    </form>`;
    pane.querySelector("#or-pub-form").onsubmit = async (ev) => {
      ev.preventDefault();
      const seqs = Array.from(pane.querySelectorAll(".or-seq-cb:checked")).map((c) => Number(c.value));
      if (!seqs.length) return showToast("Select at least one fragment #seq", true);
      const shard = sp.toLowerCase().replace(/[^a-z0-9_-]+/g, "-").replace(/^-+|-+$/g, "") || "personal";
      try {
        await apiFetch(`/api/host/promote-public?space=${encodeURIComponent(sp)}`, {
          method: "POST",
          body: { seqs, syncToRules: true },
        });
        await apiFetch("/api/judge/v1/offers/publish", {
          method: "POST",
          body: {
            shard,
            title: pane.querySelector("#or-title").value.trim(),
            summary: pane.querySelector("#or-sum").value.trim(),
            tunnel: true,
            verdictPriceSats: Number(pane.querySelector("#or-price").value || 25),
            allowPublicMemory: true,
            memorySpace: sp,
          },
        });
        showToast("Published Live Oracle on Overlay");
        await refreshAll();
        state.overflowSubtab = "selling";
        renderCreatorOraclesView(root);
      } catch (e) { showToast(e.message, true); }
    };
  } else if (sub === "discover") {
    const disc = await apiFetch("/api/judge/v1/offers/discover").catch(() => ({ offers: [] }));
    const mounts = new Map((state.wallet.mounts || []).map((m) => [`${m.hubUrl}|${m.offerId}`.toLowerCase(), m]));
    pane.innerHTML = `<div class="stack-list">${
      (disc.offers || []).map((item) => {
        const o = item.offer || {};
        const mnt = mounts.get(`${item.hubUrl}|${o.id}`.toLowerCase());
        return `<div class="list-row">
          <div><strong>${esc(o.title || o.id)}</strong> <span class="pill">${formatSats(o.verdictPriceSats)}/answer</span> ${mnt?.enabled ? `<span class="pill pill-ok">TRUSTED MOUNT</span>` : ""}<div class="section-sub">${esc(o.summary || "")} · ${esc(item.hubUrl)}</div></div>
          <button type="button" class="${mnt?.enabled ? "ghost-btn danger-subtle" : "primary-btn"} sm" data-mnt="${esc(o.id)}" data-hub="${esc(item.hubUrl)}" data-price="${o.verdictPriceSats}" data-title="${esc(o.title || o.id)}" data-on="${mnt?.enabled ? "1" : "0"}">${mnt?.enabled ? "Unmount" : "Trusted Mount"}</button>
        </div>`;
      }).join("") || `<div class="empty-quiet">No external Live Oracles discovered on connected Hubs right now.</div>`
    }</div>`;
    pane.querySelectorAll("[data-mnt]").forEach((b) => {
      b.onclick = async () => {
        try {
          if (b.dataset.on === "1") {
            await apiFetch(`/api/judge/v1/offers/mounts?hubUrl=${encodeURIComponent(b.dataset.hub)}&offerId=${encodeURIComponent(b.dataset.mnt)}`, { method: "DELETE" });
          } else {
            await apiFetch("/api/judge/v1/offers/mounts", { method: "POST", body: { hubUrl: b.dataset.hub, offerId: b.dataset.mnt, title: b.dataset.title, maxPriceSats: Math.max(Number(b.dataset.price || 25), 1), enabled: true } });
          }
          await refreshAll();
          renderCreatorOraclesView(root);
        } catch (e) { showToast(e.message, true); }
      };
    });
  } else if (sub === "selling") {
    const selling = state.wallet.selling || [];
    pane.innerHTML = `<div class="stack-list">${
      selling.map((s) => `<div class="list-row">
        <div><strong>${esc(s.space)}</strong> <span class="pill pill-ok">${formatSats(s.priceSats)}/answer</span><div class="section-sub">${s.answers || 0} answers · Earned ${formatSats(s.sats || 0)}</div></div>
        <button type="button" class="ghost-btn danger-subtle sm" data-rev-off="${esc(s.offerId)}" data-hub="${esc(s.hubUrl || "")}" data-sp="${esc(s.space)}">Stop Oracle</button>
      </div>`).join("") || `<div class="empty-quiet">No active Live Oracles running.</div>`
    }</div>`;
    pane.querySelectorAll("[data-rev-off]").forEach((b) => {
      b.onclick = async () => {
        await apiFetch("/api/judge/v1/offers/revoke", { method: "DELETE", body: { hubUrl: b.dataset.hub, offerId: b.dataset.revOff, shard: b.dataset.sp } });
        await refreshAll();
        renderCreatorOraclesView(root);
      };
    });
  } else {
    const addr = state.judge.fundAddress || "";
    const sg = state.judge.spendGuard || {};
    const qrSVG = addr ? renderQRCodeSVG(addr, 128) : "";
    pane.innerHTML = `<div class="mid-grid">
      <div class="card">
        <div class="section-title">Balance &amp; SpendGuard</div>
        <div style="font-size:22px;font-weight:700;margin:6px 0">${formatSats(state.judge.balanceSats || 0)}</div>
        <div class="section-sub">SpendGuard daily cap: ${formatSats(sg.spentToday || 0)} / ${formatSats(sg.maxPerDay || 0)}</div>
        <div class="section-sub">Local Memory &amp; Rules usage is always $0 / 0 sats.</div>
      </div>
      <div class="card" style="text-align:center">
        <div class="section-title">Funding Address</div>
        ${qrSVG ? `<div class="qr-box">${qrSVG}</div>` : ""}
        <div class="section-sub mono" style="word-break:break-all">${esc(addr || "Start engines to view address")}</div>
      </div>
    </div>`;
  }
}

async function renderSettingsView(root) {
  const pref = getThemePref();
  const disc = state.host.discipline || {};
  const freezeVal = Array.isArray(disc.freezePaths) ? disc.freezePaths.join(", ") : "";
  const online = state.judge.online || state.memory.online;
  const bak = await apiFetch("/api/judge/v1/ops/backup/status").catch(() => ({}));
  const bakSt = bak.status || bak || {};

  root.innerHTML = `
    <div class="card form-stack">
      <div class="section-head">
        <strong>Settings &amp; Brand Theme</strong>
        <button id="st-back" class="ghost-btn sm" type="button">← Live</button>
      </div>
      <div class="list-row">
        <div><strong>Appearance</strong><div class="section-sub">Unified Espresso &amp; Honey Dark (default) or Warm Parchment Light</div></div>
        <div class="seg-control">
          <button type="button" class="seg-btn ${pref === "dark" ? "active" : ""}" data-th="dark">Espresso Dark</button>
          <button type="button" class="seg-btn ${pref === "light" ? "active" : ""}" data-th="light">Warm Parchment</button>
          <button type="button" class="seg-btn ${pref === "auto" ? "active" : ""}" data-th="auto">System</button>
        </div>
      </div>
      <div class="list-row">
        <div><strong>Offline Mode</strong><div class="section-sub">Disable external Hub 32-byte timestamping</div></div>
        <button id="st-off" class="ghost-btn sm" type="button">${state.host.offline ? "Go Online" : "Go Offline"}</button>
      </div>
      <form id="st-frz" class="list-row">
        <div><strong>Freeze Edit Scopes</strong><div class="section-sub">Lock AI file edits to comma-separated folders</div></div>
        <div class="inline-form">
          <input id="st-frz-in" class="text-input mono" type="text" value="${esc(freezeVal)}" placeholder="internal/, cmd/">
          <button class="ghost-btn sm" type="submit">Save</button>
        </div>
      </form>
      <div class="list-row">
        <div><strong>Encrypted Local Backups</strong><div class="section-sub">${bakSt.totalBackups ? `${bakSt.totalBackups} saved · ${formatAge(bakSt.lastBackupAt)}` : "None yet"}</div></div>
        <button id="st-bak" class="ghost-btn sm" type="button">Backup Now</button>
      </div>
      <div class="list-row">
        <div><strong>Runtime</strong><div class="section-sub mono">v${esc(state.host.version || "")} · ${esc(state.host.network || "main")} · ${esc(state.host.dataDir || "")}</div></div>
        <button id="st-pwr" class="ghost-btn danger-subtle sm" type="button">${online ? "Stop Nektar" : "Start Nektar"}</button>
      </div>
    </div>`;

  root.querySelector("#st-back").onclick = () => switchTab("live");
  root.querySelectorAll("[data-th]").forEach((b) => {
    b.onclick = () => { applyTheme(b.dataset.th); renderSettingsView(root); };
  });
  root.querySelector("#st-off").onclick = async () => {
    try {
      const r = await apiFetch("/api/host/mode", { method: "POST", body: { mode: "Offline", arg: state.host.offline ? "online" : "offline" } });
      showToast(r.detail);
      refreshAll();
    } catch (e) { showToast(e.message, true); }
  };
  root.querySelector("#st-frz").onsubmit = async (ev) => {
    ev.preventDefault();
    const arg = root.querySelector("#st-frz-in").value.trim();
    try {
      await apiFetch("/api/host/mode", { method: "POST", body: { mode: arg ? "Freeze" : "Guardrail", arg } });
      showToast(arg ? `Frozen to ${arg}` : "Cleared freeze");
      refreshAll();
    } catch (e) { showToast(e.message, true); }
  };
  root.querySelector("#st-bak").onclick = async () => {
    try { await apiFetch("/api/judge/v1/ops/backup/now", { method: "POST", body: {} }); showToast("Encrypted backup saved"); renderSettingsView(root); }
    catch (e) { showToast(e.message, true); }
  };
  root.querySelector("#st-pwr").onclick = async () => {
    await apiFetch(online ? "/api/host/stop-engines" : "/api/host/start-engines", { method: "POST", body: {} });
    refreshAll();
  };
}
