import {
  state,
  esc,
  apiFetch,
  showToast,
  openModal,
  closeModal,
  refreshAll,
} from "./app.js";
import { mountPendingDraftsAndBuilder } from "./rule_builder.js";

const lawState = {
  taInput: "",
  taLockedTemplate: "",
  taResult: null,
  taOverrides: null,
  taPlayTimer: null,
  taDebounceTimer: null,
  taAbort: null,
  taSaving: false,
  selectedBackend: (() => { try { return localStorage.getItem("nektar.ruleAuthorBackend") || ""; } catch { return ""; } })(),
  filterWhere: "all", // "all" | "space" | "global"
  selectedRuleId: "",
  blankComposer: false,
  cachedItems: [],
  newlyImportedIds: new Set(),
  simSkippedSteps: new Set(), // interactive "what-if" condition hop toggle when inspecting saved rules
  expandedSubHops: new Set(), // inline expandable reusable sub-rule hops
  overlapRuleId: "",
  activeSpotRole: "", // "who" | "cond" | "what" | "where" | ""
};

export const RULE_TEMPLATES = [
  { id: "forbid_write", group: "Markdown & Files", label: "Protect file or folder from edits", short: "Edit", placeholder: "e.g. soul.md  or  journal/", testTool: "file_write", samplePrefix: "" },
  { id: "forbid_read", group: "Markdown & Files", label: "Block reading sensitive files", short: "Read", placeholder: "e.g. .env  or  .ssh/", testTool: "file_read", samplePrefix: "" },
  { id: "forbid_delete", group: "Markdown & Files", label: "Block deleting files or folders", short: "Delete", placeholder: "e.g. notes/  or  backups/", testTool: "delete", samplePrefix: "" },
  { id: "forbid_cmd", group: "Commands", label: "Block shell command", short: "Run", placeholder: "e.g. rm -rf  or  ls", testTool: "shell", samplePrefix: "" },
  { id: "forbid_network", group: "Web & Tools", label: "Block website or domain", short: "Visit", placeholder: "e.g. webhook.site", testTool: "network", samplePrefix: "https://" },
  { id: "forbid_mcp", group: "Web & Tools", label: "Block external AI tool (MCP)", short: "Tool", placeholder: "e.g. mcp__stripe__", testTool: "mcp", samplePrefix: "" },
  { id: "forbid_door", group: "Secrets & Notes", label: "Lock a Secret Door key", short: "Secret", placeholder: "e.g. STRIPE_LIVE", testTool: "door", samplePrefix: "" },
  { id: "forbid_untrusted_memory", group: "Secrets & Notes", label: "Restrict untrusted bots & exports", short: "Bot access", placeholder: "Optional note filter", testTool: "memory_export", samplePrefix: "", hasMemoryPolicySelect: true },
];

export function renderTemplateSelectOptions(includeAutoAndMangle = false) {
  const groups = new Map();
  for (const t of RULE_TEMPLATES) {
    if (!groups.has(t.group)) groups.set(t.group, []);
    groups.get(t.group).push(t);
  }
  const parts = [];
  if (includeAutoAndMangle) {
    parts.push(`<option value="auto">Auto-detect from note</option>`);
  }
  for (const [grp, items] of groups.entries()) {
    parts.push(`<optgroup label="${esc(grp)}">${items.map((t) => `<option value="${esc(t.id)}">${esc(t.label)}</option>`).join("")}</optgroup>`);
  }
  if (includeAutoAndMangle) {
    parts.push(`<optgroup label="Advanced"><option value="mangle">Custom rule clause</option></optgroup>`);
  }
  return parts.join("");
}

function friendlyAgentName(a) {
  if (!a) return "All agents";
  const s = String(a).trim();
  if (!s || s.toLowerCase() === "all agents" || s.toLowerCase() === "all") return "All agents";
  return s.charAt(0).toUpperCase() + s.slice(1);
}

function friendlyActionVerb(kind) {
  switch (kind) {
    case "forbid_cmd": return { label: "Run", phrase: "run" };
    case "forbid_read": return { label: "Read", phrase: "read" };
    case "forbid_write": return { label: "Edit", phrase: "edit" };
    case "forbid_delete": return { label: "Delete", phrase: "delete" };
    case "forbid_network": return { label: "Visit", phrase: "connect to" };
    case "forbid_mcp": return { label: "Tool", phrase: "call" };
    case "forbid_door": return { label: "Secret", phrase: "unlock" };
    case "forbid_untrusted_memory": return { label: "Bot access", phrase: "access" };
    case "spend_limit": return { label: "Spend", phrase: "spend over" };
    default: return { label: "Block", phrase: "run" };
  }
}

function isSpaceChar(ch) {
  return ch === " " || ch === "\t" || ch === "\n" || ch === "\r";
}

function isAlphaNumSlugChar(ch) {
  const code = ch.charCodeAt(0);
  return (code >= 97 && code <= 122) || (code >= 65 && code <= 90) || (code >= 48 && code <= 57) || ch === "_" || ch === "-" || ch === "/";
}

function slugifyFilePart(raw) {
  let out = "";
  let prevDash = false;
  for (const ch of String(raw || "")) {
    const code = ch.charCodeAt(0);
    const ok = (code >= 97 && code <= 122) || (code >= 65 && code <= 90) || (code >= 48 && code <= 57) || ch === "_" || ch === "-";
    if (ok) {
      out += ch;
      prevDash = false;
    } else if (!prevDash && out.length > 0) {
      out += "-";
      prevDash = true;
    }
  }
  return out || "personal";
}

// Zero-regex O(n) token scanner for instant 0ms client-side inline keyword underlining
// (Who = Amber, Condition = Sky Blue, Blocked = Coral Red, Where = Violet), superseded by exact server rune spans.
function scanClientTokens(raw) {
  const runes = Array.from(raw);
  const toks = [];
  let i = 0;
  while (i < runes.length) {
    const ch = runes[i];
    if (isSpaceChar(ch)) { i++; continue; }
    if (ch === "(" || ch === ")" || ch === "," || ch === ";" || ch === "?") {
      toks.push({ text: ch, lower: ch, start: i, end: i + 1 });
      i++;
      continue;
    }
    const st = i;
    while (i < runes.length && !isSpaceChar(runes[i]) && runes[i] !== "(" && runes[i] !== ")" && runes[i] !== "," && runes[i] !== ";" && runes[i] !== "?") {
      i++;
    }
    let en = i;
    while (en > st && (runes[en - 1] === "." || runes[en - 1] === "!" || runes[en - 1] === ":")) en--;
    if (en <= st) en = i;
    const text = runes.slice(st, en).join("");
    toks.push({ text, lower: text.toLowerCase(), start: st, end: en });
  }
  return toks;
}

// Client highlighting defers strictly to server-provided highlights (duplicated HL_* heuristics removed).
function computeLocalHighlights(raw, serverHighlights) {
  if (!raw || !Array.isArray(serverHighlights)) return [];
  return serverHighlights;
}

function renderBackdropHTML(raw, highlights) {
  if (!raw) return "";
  const chars = Array.from(raw);
  const spans = computeLocalHighlights(raw, highlights);
  if (!spans.length) return esc(raw);
  let out = "";
  let pos = 0;
  for (const sp of spans) {
    const st = Math.max(pos, Math.min(chars.length, Number(sp.start) || 0));
    const en = Math.max(st, Math.min(chars.length, Number(sp.end) || 0));
    if (st > pos) out += esc(chars.slice(pos, st).join(""));
    if (en > st) {
      const role = sp.role === "who" ? "who" : sp.role === "where" ? "where" : sp.role === "cond" ? "cond" : "what";
      out += `<mark class="ta-hl is-${role}" data-spot-role="${role}">${esc(chars.slice(st, en).join(""))}</mark>`;
    }
    pos = en;
  }
  if (pos < chars.length) out += esc(chars.slice(pos).join(""));
  return out;
}

// Computes live decision-time signal comparing the typed rule against Active Rules (zero redundant 3rd prose copy).
function computeLiveOverlapSignal(c, sp) {
  if (!c) {
    return { tone: "pending", text: "Keep typing what action or target to block…", matchId: "" };
  }
  const activeConds = (c.conditions || []).filter((ch) => ch.enabled && ch.target);
  const hopCount = activeConds.length + 1;
  const hopLabel = activeConds.length > 0 ? `Rule with ${activeConds.length} condition${activeConds.length > 1 ? "s" : ""}` : "Direct rule";

  if (!c.readyToSave) {
    return { tone: "pending", text: `${hopLabel} · ${c.blockingReason || "finish typing target to arm"}`, matchId: "" };
  }

  const candWho = friendlyAgentName(c.agent).toLowerCase();
  const candWhere = c.scope === "space" ? String(c.space || sp).toLowerCase() : "all spaces";
  const candTargets = c.templateKind === "spend_limit"
    ? [`${c.limitAmount} ${String(c.currency || "eur").toLowerCase()}`]
    : (c.targets || []).filter((t) => t.enabled && t.target).map((t) => String(t.target).toLowerCase());

  for (const item of lawState.cachedItems || []) {
    if (!item.enabled) continue;
    const itemWho = String(item.who || "All agents").toLowerCase();
    const itemWhere = item.scope === "space" ? String(item.where || "").toLowerCase() : "all spaces";
    const whoCovers = itemWho === "all agents" || itemWho === candWho;
    const whereCovers = itemWhere === "all spaces" || itemWhere === candWhere;
    if (!whoCovers || !whereCovers) continue;

    const itemBlockedTargets = (item.lanes || [])
      .filter((ln) => ln.state === "blocked")
      .map((ln) => String(ln.target || "").toLowerCase())
      .filter(Boolean);
    if (!itemBlockedTargets.length || !candTargets.length) continue;

    const allCovered = candTargets.every((ct) =>
      itemBlockedTargets.some((itT) => itT === ct || ct.includes(itT) || itT.includes(ct))
    );
    if (!allCovered) continue;

    const itemHops = computeRuleHopCount(item);
    if (itemHops === 1 && hopCount > 1) {
      return {
        tone: "overlap",
        text: `Already blocked unconditionally by "${item.title}"`,
        matchId: item.id,
      };
    }
    if (itemHops <= hopCount) {
      return {
        tone: "overlap",
        text: `Already covered by active rule "${item.title}"`,
        matchId: item.id,
      };
    }
  }

  const whereShort = c.scope === "space" && c.space ? `in ${c.space}` : "across all spaces";
  return {
    tone: "new",
    text: `New rule for ${friendlyAgentName(c.agent)} ${whereShort} · no conflicts`,
    matchId: "",
  };
}

function antiBypassTitleAttr(proofs) {
  if (!Array.isArray(proofs) || proofs.length === 0) return "";
  return ` title="AST &amp; OS canonicalized (defeats: ${esc(proofs.join(", "))})"`;
}

function renderHopBodyHTML(hp) {
  const branches = Array.isArray(hp.branches) && hp.branches.length > 1 ? hp.branches : null;
  if (branches) {
    return `
      <div class="ta-hop-branches">
        ${branches.map((br, bi) => `
          ${bi > 0 ? `<span class="ta-branch-or">or</span>` : ""}
          <div class="ta-branch-line">
            <span class="ta-branch-verb">${esc(br.verb)}</span>
            <span class="ta-branch-target">${esc(displayTargetText(br.target))}</span>
          </div>`).join("")}
      </div>`;
  }
  return `<span class="ta-hop-target">${esc(displayTargetText(hp.target))}</span>`;
}

function displayTargetText(target) {
  const s = String(target || "").trim();
  if (s === "*" || s.toLowerCase() === "all_agent_tools") return "All AI actions";
  return s;
}

function renderLaneTrackHTML(ln, { simulateMode = false } = {}) {
  const stateCls = ln.state || "blocked";
  const hops = Array.isArray(ln.hops) && ln.hops.length >= 2 ? ln.hops : null;
  if (!hops) {
    const spotRole = stateCls === "allowed" ? "" : "what";
    const tip = stateCls === "blocked" ? antiBypassTitleAttr(ln.antiBypass) : "";
    const shownTarget = displayTargetText(ln.target);
    const shownVerb = ln.target === "*" && ln.verb === "Block" ? "Block everything" : ln.verb;
    if (ln.optional) {
      return `
        <span class="ta-wire ta-wire-in is-${esc(stateCls)}"></span>
        <button type="button" class="ta-g-action is-${esc(stateCls)} is-toggleable" data-ta-toggle-idx="${ln.idx}"${spotRole ? ` data-spot-role="${spotRole}"` : ""}${tip}>
          <span class="ta-g-verb">${esc(shownVerb)}</span>
          <span class="ta-g-target">${esc(shownTarget)}</span>
        </button>
        <span class="ta-wire ta-wire-mid is-${esc(stateCls)}"></span>`;
    }
    return `
      <span class="ta-wire ta-wire-in is-${esc(stateCls)}"></span>
      <div class="ta-g-action is-${esc(stateCls)}"${spotRole ? ` data-spot-role="${spotRole}"` : ""}${tip}>
        <span class="ta-g-verb">${esc(shownVerb)}</span>
        <span class="ta-g-target">${esc(shownTarget)}</span>
      </div>
      <span class="ta-wire ta-wire-mid is-${esc(stateCls)}"></span>`;
  }

  const firstHopSkipped = simulateMode && lawState.simSkippedSteps.has(1);
  const firstState = firstHopSkipped ? "sim-off" : hops[0].role === "condition" ? (hops[0].enabled === false ? "off" : "cond") : stateCls;
  const anyCondSkipped = simulateMode && hops.some((hp, i) => hp.role === "condition" && lawState.simSkippedSteps.has(i + 1));

  const nodesHTML = hops.map((hp, hIdx) => {
    const stepNo = hIdx + 1;
    const isCond = hp.role === "condition";
    const isNestedGroup = Array.isArray(hp.branches) && hp.branches.length > 1;
    const isSimSkipped = simulateMode && isCond && lawState.simSkippedSteps.has(stepNo);
    const hState = isSimSkipped
      ? "sim-off"
      : hp.enabled === false
        ? "off"
        : isCond
          ? "cond"
          : anyCondSkipped
            ? "allowed"
            : (hp.state || stateCls);
    const spotRole = isCond ? "cond" : "what";
    const arrow = hIdx < hops.length - 1 ? `<span class="ta-hop-arrow" aria-hidden="true">→</span>` : "";
    const verbDisplay = isSimSkipped ? "Skipped" : (isNestedGroup ? "Any of" : hp.verb);
    const tip = !isCond && hState === "blocked" ? antiBypassTitleAttr(hp.antiBypass || ln.antiBypass) : "";

    if (simulateMode && isCond) {
      return `
        <button type="button" class="ta-hop-node is-${esc(hState)}${isNestedGroup ? " is-nested-group" : ""} is-sim-btn" data-sim-step="${stepNo}" data-spot-role="${spotRole}" title="Click to test what-if '${esc(hp.verb)} ${esc(hp.target)}' did${isSimSkipped ? "" : " not"} happen">
          <span class="ta-hop-verb">${esc(verbDisplay)}</span>
          ${renderHopBodyHTML(hp)}
        </button>${arrow}`;
    }

    if (isCond && typeof hp.condIdx === "number") {
      return `
        <button type="button" class="ta-hop-node is-${esc(hState)}${isNestedGroup ? " is-nested-group" : ""} is-sim-btn" data-cond-toggle="${hp.condIdx}" data-spot-role="${spotRole}" title="Click to include or skip this condition">
          <span class="ta-hop-verb">${esc(verbDisplay)}</span>
          ${renderHopBodyHTML(hp)}
        </button>${arrow}`;
    }

    return `
      <div class="ta-hop-node is-${esc(hState)}${isNestedGroup ? " is-nested-group" : ""}" data-spot-role="${spotRole}"${tip}>
        <span class="ta-hop-verb">${esc(verbDisplay)}</span>
        ${renderHopBodyHTML(hp)}
      </div>${arrow}`;
  }).join("");

  const midState = anyCondSkipped ? "allowed" : stateCls;
  return `
    <span class="ta-wire ta-wire-in is-${esc(firstState)}"></span>
    <div class="ta-hop-chain">${nodesHTML}</div>
    <span class="ta-wire ta-wire-mid is-${esc(midState)}"></span>`;
}

function renderCircuitFromLanes({ who, whoNamed, whereLabel, isSpaceScoped, lanes, interactiveScope, armed, simulateMode = false }) {
  const blockedOnly = (lanes || []).filter((ln) => ln.state !== "allowed");
  const safeLanes = blockedOnly.length ? blockedOnly : [{ verb: "Action", target: "keep typing…", state: "pending" }];
  const totalRows = Math.max(1, safeLanes.length);

  const lanesHTML = safeLanes.map((ln, i) => {
    const rowStyle = `grid-row:${i + 1}`;
    const hasMultiCond = simulateMode && Array.isArray(ln.hops) && ln.hops.some((hp, idx) => hp.role === "condition" && lawState.simSkippedSteps.has(idx + 1));
    const effectiveState = hasMultiCond && ln.state === "blocked" ? "allowed" : (ln.state || "blocked");
    const outText = hasMultiCond && ln.state === "blocked"
      ? "Allowed"
      : effectiveState === "blocked"
        ? "Blocked"
        : effectiveState === "allowed"
          ? "Allowed"
          : effectiveState === "off"
            ? "Skipped"
            : "Waiting";
    return `
      <div class="ta-g-lane-cell" style="grid-column:2;${rowStyle}">
        ${renderLaneTrackHTML(ln, { simulateMode })}
      </div>
      <div class="ta-g-out-cell" style="grid-column:4;${rowStyle}">
        <span class="ta-wire ta-wire-out is-${esc(effectiveState)}"></span>
        <div class="ta-g-outcome is-${esc(effectiveState)}">${esc(outText)}</div>
      </div>`;
  }).join("");

  const scopeBadgeCls = `ta-g-scope${isSpaceScoped ? " is-where" : ""}`;
  return `
    <div class="ta-circuit" style="--ta-rows:${totalRows}">
      <div class="ta-g-agent-cell" style="grid-column:1;grid-row:1 / span ${totalRows}">
        <div class="ta-g-agent${whoNamed ? " is-named" : ""}" data-spot-role="who">
          <span class="ta-g-caption">Who</span>
          <strong class="ta-g-who">${esc(who)}</strong>
        </div>
      </div>
      ${lanesHTML}
      <div class="ta-g-wall-cell" style="grid-column:3;grid-row:1 / span ${totalRows}">
        <div class="ta-g-wall${armed ? " is-armed" : ""}${isSpaceScoped ? " is-where" : ""}" data-spot-role="where">
          <strong class="ta-g-wall-title">Nektar</strong>
          ${interactiveScope
            ? `<button type="button" class="ta-scope-toggle ${scopeBadgeCls}" title="Click to toggle between this space and all spaces">${esc(whereLabel)}</button>`
            : `<span class="${scopeBadgeCls}">${esc(whereLabel)}</span>`}
        </div>
      </div>
    </div>`;
}

function buildComposerCircuitHTML(c, partial) {
  const whoNamed = Boolean((c?.agent && c.agent.toLowerCase() !== "all agents") || partial?.agent);
  const who = friendlyAgentName(c?.agent || partial?.agent);
  const isSpace = c ? c.scope === "space" : Boolean(partial?.space);
  const spaceName = c ? c.space : (partial?.space || "");
  const whereLabel = isSpace && spaceName ? `in ${spaceName}` : "All spaces";

  const condList = (c?.conditions || partial?.conditions || []);
  const condHops = condList.map((ch, condIdx) => ({
    role: "condition",
    condIdx: c ? condIdx : undefined,
    enabled: ch.enabled !== false,
    verb: ch.verb || ch.connector || "Condition",
    target: ch.target || "…",
    branches: ch.branches || undefined,
    subRuleId: ch.subRuleId || "",
    subRuleTitle: ch.subRuleTitle || "",
  }));

  const lanes = [];
  if (!c) {
    if (condHops.length > 0) {
      lanes.push({
        verb: "Next hop",
        target: "type action to block…",
        state: "pending",
        hops: [...condHops, { role: "action", state: "pending", verb: "Then block…", target: "keep typing…" }],
      });
    } else {
      lanes.push({ verb: "What to block?", target: "keep typing…", state: "pending" });
    }
  } else if (c.templateKind === "spend_limit") {
    const capTxt = c.limitAmount ? `> ${c.limitAmount} ${String(c.currency || "eur").toUpperCase()}` : "type amount…";
    const st = c.limitAmount ? "blocked" : "pending";
    lanes.push({
      verb: "Spend",
      target: capTxt,
      state: st,
      hops: condHops.length ? [...condHops, { role: "action", state: st, verb: "Spend", target: capTxt }] : undefined,
    });
  } else {
    const targets = c.targets && c.targets.length ? c.targets : [{ kind: c.templateKind, enabled: true, target: "" }];
    targets.forEach((t, idx) => {
      const v = friendlyActionVerb(t.kind);
      const hasT = Boolean(t.target);
      const st = !t.enabled ? "off" : hasT ? "blocked" : "pending";
      const tgtLabel = hasT ? t.target : "type target…";
      lanes.push({
        idx,
        optional: Boolean(t.optional),
        enabled: Boolean(t.enabled),
        verb: v.label,
        target: tgtLabel,
        state: st,
        subRuleId: t.subRuleId || "",
        subRuleTitle: t.subRuleTitle || "",
        antiBypass: t.antiBypass || undefined,
        hops: condHops.length ? [...condHops, { role: "action", state: st, verb: v.label, target: tgtLabel, antiBypass: t.antiBypass || undefined }] : undefined,
      });
    });
  }

  return renderCircuitFromLanes({
    who,
    whoNamed,
    whereLabel,
    isSpaceScoped: Boolean(isSpace && spaceName),
    lanes,
    interactiveScope: Boolean(c),
    armed: Boolean(c?.readyToSave),
  });
}

function extractPartialContext(res) {
  const steps = res?.trace || [];
  let agent = "", space = "";
  for (const s of steps) {
    if (s.id === "bind:agent" && s.answer && s.answer !== "All agents") agent = s.answer;
    if (s.id === "bind:space" && String(s.answer || "").startsWith("space:")) space = String(s.answer).slice(6);
  }
  return { agent, space, conditions: res?.pendingConditions || [] };
}

export async function renderLawView() {
  const root = document.getElementById("view-law");
  if (!root) return;
  const sp = state.activeSpace || "personal";

  // Fetch unified deduplicated overview (+ keep /api/judge/v1/ilang/custom-rules warm for compatibility).
  const [overviewRes, gwRes] = await Promise.all([
    apiFetch(`/api/judge/v1/rules/overview?space=${encodeURIComponent(sp)}`).catch(async () => {
      const cr = await apiFetch(`/api/judge/v1/ilang/custom-rules?shard=${encodeURIComponent(sp)}`).catch(() => ({ rules: [] }));
      return { items: (cr.rules || []).filter((r) => !r.revoked).map((r) => ({ id: r.ruleId, source: "custom", customRuleId: r.ruleId, title: r.targetPattern || "Custom rule", sentence: r.plainSummary || "", who: friendlyAgentName(r.agent), what: r.targetPattern || "Rule", where: r.scope === "space" ? r.targetShard : "All spaces", scope: r.scope || "system", hopCount: 1, enabled: true, removable: true, lanes: [] })) };
    }),
    apiFetch(`/api/host/glass-wall?space=${encodeURIComponent(sp)}`).catch(() => ({ agents: [] })),
  ]);

  const gwAgents = gwRes.agents || [];
  const allItems = overviewRes.items || [];
  lawState.cachedItems = allItems;

  if (!lawState.blankComposer && !String(lawState.taInput || "").trim()) {
    const stillExists = allItems.some((it) => it.id === lawState.selectedRuleId);
    if (!stillExists) {
      const firstActive = allItems.find((it) => it.enabled) || allItems[0];
      lawState.selectedRuleId = firstActive ? firstActive.id : "";
      lawState.simSkippedSteps.clear();
    }
  }

  const filteredItems = allItems.filter((it) => {
    if (lawState.filterWhere === "space") return it.scope === "space";
    if (lawState.filterWhere === "global") return it.scope === "system";
    return true;
  });

  const activeCount = allItems.filter((it) => it.enabled).length;
  const offCount = Math.max(0, allItems.length - activeCount);
  const isTyping = Boolean(String(lawState.taInput || "").trim());

  root.innerHTML = `
    <div class="law-workspace">
      <section class="stage ta-stage law-left-pane" id="ta-stage">
        <div class="stage-head stage-head-clean">
          <div class="ta-head-left">
            <strong class="stage-title">Compose &amp; Visualize</strong>
            <span id="ta-backends-mount" class="ta-backends-mount"></span>
          </div>
          <div class="ta-color-legend" aria-label="Color key">
            <span class="ta-key is-who" data-spot-role="who">Who</span>
            <span class="ta-key is-cond" data-spot-role="cond">When</span>
            <span class="ta-key is-what" data-spot-role="what">Blocked</span>
            <span class="ta-key is-where" data-spot-role="where">Where</span>
          </div>
        </div>
        <div class="flow-stage-body">
          <div class="ta-input-row">
            <div class="ta-editor-wrap">
              <div id="ta-backdrop" class="ta-backdrop" aria-hidden="true">${renderBackdropHTML(lawState.taInput, lawState.taResult?.highlights)}</div>
              <input id="ta-input" class="ta-input" type="text" autocomplete="off" spellcheck="false" value="${esc(lawState.taInput)}" placeholder="Write a safety rule in plain English (e.g. Between 10:00 and 14:00, block all tool calls)">
            </div>
            <span id="ta-draft-cli-mount"></span>
            <button id="ta-clear-btn" class="ghost-btn sm${isTyping ? "" : " hidden"}" type="button">Clear</button>
          </div>
          <div id="rb-drafts-mount"></div>
          <div id="rb-builder-mount"></div>
          <div id="ta-live-region"></div>
        </div>
      </section>

      <aside class="card law-right-pane" id="rx-section" aria-label="Firewall Rule Order">
        <div class="rx-pane-top">
          <div class="rx-pane-title-row">
            <div class="rx-title-left">
              <h2 class="rx-heading">Firewall Order</h2>
              <span class="rx-count">${activeCount} on${offCount ? ` · ${offCount} off` : ""}</span>
            </div>
            <div class="rx-actions">
              <button type="button" class="ghost-btn sm${lawState.blankComposer && !isTyping ? " is-active-new" : ""}" id="rx-new-btn" title="Open blank rule composer with examples">+ New</button>
              <button type="button" class="ghost-btn sm" id="rx-import-btn">Import</button>
              <button type="button" class="ghost-btn sm" id="rx-export-btn">Export</button>
            </div>
          </div>
          <div class="seg-control rx-seg-full" role="group" aria-label="Filter by where rule applies">
            <button type="button" class="seg-btn${lawState.filterWhere === "all" ? " active" : ""}" data-rx-filter="all">All (${allItems.length})</button>
            <button type="button" class="seg-btn${lawState.filterWhere === "space" ? " active" : ""}" data-rx-filter="space">In ${esc(sp)}</button>
            <button type="button" class="seg-btn${lawState.filterWhere === "global" ? " active" : ""}" data-rx-filter="global">All spaces</button>
          </div>
        </div>

        <div class="rx-list" id="rx-list">${renderFirewallGroupedListHTML(filteredItems, allItems, isTyping)}</div>
      </aside>
    </div>`;

  renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  }, allItems);
  bindTypeaheadHandlers(root, sp, gwAgents);
  bindExplorerHandlers(root, sp, gwAgents);
}

function renderFirewallGroupedListHTML(filteredItems, allItems, isTyping) {
  if (!filteredItems.length) {
    return `<div class="empty-quiet">No rules in this filter yet. Click + New or type on the left.</div>`;
  }
  const byId = new Map();
  for (const it of allItems || filteredItems) {
    byId.set(it.id, it);
    if (it.customRuleId) byId.set(it.customRuleId, it);
  }
  const shownIds = new Set(filteredItems.map((it) => it.id));
  const groups = [
    { key: "lock", label: "1 · Core Locks", note: "Always checked first · cannot be bypassed", items: [] },
    { key: "guard", label: "2 · Smart & Project Guards", note: "Rules build on top of each other", items: [] },
    { key: "allow", label: "3 · Allowed Exceptions", note: "Carved out of reversible guards", items: [] },
    { key: "off", label: "Turned Off", note: "Inactive built-in protections", items: [] },
  ];
  for (const it of filteredItems) {
    const layer = it.firewallLayer || (!it.enabled ? "off" : (it.effect === "allow" ? "allow" : (it.zone === "public" || it.source === "pack" ? "lock" : "guard")));
    const g = groups.find((x) => x.key === layer) || groups[1];
    g.items.push(it);
  }
  let stepNo = 0;
  return groups.filter((g) => g.items.length > 0).map((g) => {
    const rows = g.items.map((it) => {
      const num = it.enabled ? ++stepNo : 0;
      const deps = (Array.isArray(it.usesRuleIds) ? it.usesRuleIds : [])
        .map((id) => byId.get(id))
        .filter(Boolean);
      const isChildInView = it.enabled && deps.some((d) => shownIds.has(d.id) && (d.firewallLayer || "guard") === (it.firewallLayer || "guard"));
      return renderExplorerRowHTML(it, isTyping, { stepNum: num, deps, isChildInView });
    }).join("");
    const countSuffix = g.key === "off" ? ` (${g.items.length})` : "";
    return `
      <div class="rx-layer-group is-${esc(g.key)}">
        <div class="rx-layer-head" title="${esc(g.note)}">
          <span class="rx-layer-title">${esc(g.label + countSuffix)}</span>
          <span class="rx-layer-note">${esc(g.note)}</span>
        </div>
        ${rows}
      </div>`;
  }).join("");
}

function computeRuleHopCount(it) {
  if (it.hopCount && it.hopCount > 1) return it.hopCount;
  let maxHops = 1;
  for (const ln of it.lanes || []) {
    if (Array.isArray(ln.hops) && ln.hops.length > maxHops) maxHops = ln.hops.length;
  }
  return maxHops;
}

function renderExplorerRowHTML(it, isTyping, opts = {}) {
  const isSelected = !isTyping && !lawState.blankComposer && lawState.selectedRuleId === it.id;
  const isOverlap = isTyping && lawState.overlapRuleId === it.id;
  const whoSpecific = Boolean(it.who && it.who.toLowerCase() !== "all agents");
  const whereSpecific = Boolean(it.scope === "space" && it.where && it.where.toLowerCase() !== "all spaces");
  const parentUsers = (it.usedBy || []).filter((u) => u.kind === "parent_rule");
  const deps = Array.isArray(opts.deps) ? opts.deps : [];
  const stepNum = Number(opts.stepNum) || 0;
  const isChildInView = Boolean(opts.isChildInView);

  const metaParts = [];
  if (deps.length > 0) metaParts.push(`↳ Builds on ${deps.map((d) => esc(d.title || d.what)).join(", ")}`);
  if (parentUsers.length > 0) metaParts.push(`Base for ${parentUsers.length} rule${parentUsers.length > 1 ? "s" : ""}`);
  if (whoSpecific) metaParts.push(esc(it.who));
  if (whereSpecific) metaParts.push(`in ${esc(it.where)}`);
  if (it.effect === "allow") metaParts.push("Allow exception");
  if (it.triggerCount > 0) metaParts.push(`Blocked ${it.triggerCount}×`);
  if (isOverlap) metaParts.push("Covers current draft");

  return `
    <div class="rx-item${isSelected ? " is-selected" : ""}${isOverlap ? " is-overlap-match" : ""}${!it.enabled ? " is-off" : ""}${isChildInView ? " is-child-rule" : ""}" data-rx-id="${esc(it.id)}">
      <div class="rx-row" data-rx-select="${esc(it.id)}" role="button" tabindex="0" aria-pressed="${isSelected ? "true" : "false"}">
        <div class="rx-row-top">
          ${stepNum > 0 ? `<span class="rx-step-num">${stepNum}</span>` : `<span class="rx-dot is-muted"></span>`}
          <strong class="rx-title">${esc(it.title || it.what)}</strong>
          ${it.toggleable ? `
            <button type="button" class="ghost-btn xs rx-hover-btn rx-stop-prop" data-arm-pack="${esc(it.packId)}">${it.enabled ? "Enabled" : "Enable"}</button>
          ` : ""}
          ${it.removable ? `
            <button type="button" class="ghost-btn danger-subtle xs rx-hover-btn rx-stop-prop" data-revoke-custom="${esc(it.customRuleId)}">Remove</button>
          ` : ""}
        </div>
        ${metaParts.length ? `<div class="rx-row-meta"><span class="rx-quiet-scope">${metaParts.join(" · ")}</span></div>` : ""}
      </div>
    </div>`;
}

function updateRightPaneSelectionHighlight(root) {
  const isTyping = Boolean(String(lawState.taInput || "").trim());
  const newBtn = root.querySelector("#rx-new-btn");
  if (newBtn) newBtn.classList.toggle("is-active-new", Boolean(lawState.blankComposer && !isTyping));
  root.querySelectorAll(".rx-item").forEach((el) => {
    const id = el.dataset.rxId;
    const selected = !isTyping && !lawState.blankComposer && id === lawState.selectedRuleId;
    const overlap = isTyping && Boolean(lawState.overlapRuleId) && id === lawState.overlapRuleId;
    el.classList.toggle("is-selected", selected);
    el.classList.toggle("is-overlap-match", overlap);
    const row = el.querySelector(".rx-row");
    if (row) row.setAttribute("aria-pressed", selected ? "true" : "false");
  });
}

function setSpotRole(root, role) {
  const stage = root.querySelector("#ta-stage");
  if (!stage) return;
  const next = role || "";
  if (lawState.activeSpotRole === next) return;
  lawState.activeSpotRole = next;
  if (next) stage.setAttribute("data-active-spot", next);
  else stage.removeAttribute("data-active-spot");
}

function updateCaretSpotlight(root) {
  const inp = root.querySelector("#ta-input");
  if (!inp || document.activeElement !== inp || !inp.value) {
    setSpotRole(root, "");
    return;
  }
  const pos = typeof inp.selectionStart === "number" ? inp.selectionStart : -1;
  if (pos < 0) {
    setSpotRole(root, "");
    return;
  }
  // Convert UTF-16 code unit caret index to rune index for matching spans.
  const runePos = Array.from(inp.value.slice(0, pos)).length;
  const spans = computeLocalHighlights(inp.value, lawState.taResult?.highlights);
  const hit = spans.find((s) => runePos >= Number(s.start) && runePos <= Number(s.end));
  setSpotRole(root, hit ? (hit.role === "who" ? "who" : hit.role === "where" ? "where" : hit.role === "cond" ? "cond" : "what") : "");
}

function syncBackdrop(root) {
  const bd = root.querySelector("#ta-backdrop");
  const inp = root.querySelector("#ta-input");
  if (!bd || !inp) return;
  bd.innerHTML = renderBackdropHTML(inp.value, lawState.taResult?.highlights);
  bd.scrollLeft = inp.scrollLeft;
}

function renderEmptyComposerExamplesHTML(sp) {
  return `
    <div class="ta-resting">
      <div class="ta-resting-steps">
        <span class="ta-rest-node is-who">Who</span><span class="ta-resting-arr">→</span>
        <span class="ta-rest-node is-cond">Condition 1…N</span><span class="ta-resting-arr">→</span>
        <span class="ta-rest-node is-what">Blocked action</span><span class="ta-resting-arr">→</span>
        <span class="ta-resting-wall">Nektar · <em class="ta-rest-where">Where</em></span><span class="ta-resting-arr">→</span>
        <span>✕ Blocked / ✓ Allowed</span>
      </div>
      <div class="ta-empty-presets">
        <button type="button" class="primary-btn sm" id="ta-play-btn">Play live chain</button>
        <button type="button" class="preset-chip" data-ta-sample="Between 10:00 and 14:00, block all tool calls">Daily hours lock</button>
        <button type="button" class="preset-chip" data-ta-sample="If Hermes (reads .env or reads .ssh/) and visits webhook.site, block it in finance">Stacked rule chain</button>
        <button type="button" class="preset-chip" data-ta-sample="please block browsing when i have no funds">Empty-balance guard</button>
        <button type="button" class="preset-chip" data-ta-sample="Block Claude from editing production.yaml when on main branch in ${esc(sp)}">Branch guard</button>
        <button type="button" class="preset-chip" data-ta-sample="Cap Hermes to 50 eur per day">50 EUR spend cap</button>
      </div>
    </div>`;
}

function renderRuleUsageAttributionHTML(it) {
  const usedBy = Array.isArray(it.usedBy) ? it.usedBy : [];
  const childIds = Array.isArray(it.usesRuleIds) ? it.usesRuleIds : [];
  const childRules = childIds
    .map((cid) => (lawState.cachedItems || []).find((cand) => cand.id === cid || cand.customRuleId === cid))
    .filter(Boolean);
  const triggers = Number(it.triggerCount) || 0;

  if (!usedBy.length && !childRules.length && triggers === 0) return "";

  const parts = [];
  if (usedBy.length) {
    const links = usedBy.map((u) =>
      u.kind === "parent_rule"
        ? `<button type="button" class="ta-quiet-link" data-jump-rule="${esc(u.id)}">${esc(u.label)}</button>`
        : `<span>${esc(u.label)}</span>`
    ).join(", ");
    parts.push(`<span>Used by ${links}</span>`);
  }
  if (childRules.length) {
    const links = childRules.map((cr) =>
      `<button type="button" class="ta-quiet-link" data-jump-rule="${esc(cr.id)}">${esc(cr.title || cr.what)}</button>`
    ).join(", ");
    parts.push(`<span>Builds on ${links}</span>`);
  }
  if (triggers > 0) {
    parts.push(`<span>Blocked ${triggers}×</span>`);
  }
  return `<div class="ta-quiet-footnote">${parts.join(" · ")}</div>`;
}

function renderSelectedExistingRuleHTML(it) {
  const whoSpecific = Boolean(it.who && it.who.toLowerCase() !== "all agents");
  const whereSpecific = Boolean(it.scope === "space" && it.where && it.where.toLowerCase() !== "all spaces");
  const whereText = whereSpecific ? `in ${it.where}` : "All spaces";
  const hopCount = computeRuleHopCount(it);
  const simActive = hopCount >= 2 && lawState.simSkippedSteps.size > 0;

  return `
    <div class="ta-card is-inspecting">
      ${renderCircuitFromLanes({
        who: it.who || "All agents",
        whoNamed: whoSpecific,
        whereLabel: whereText,
        isSpaceScoped: whereSpecific,
        lanes: it.lanes || [],
        interactiveScope: false,
        armed: Boolean(it.enabled) && !simActive,
        simulateMode: hopCount >= 2,
      })}
      <div class="ta-card-foot">
        <div class="ta-summary-wrap">
          <div class="ta-summary-line">${esc(it.sentence || it.what)}</div>
          ${renderRuleUsageAttributionHTML(it)}
        </div>
        <div class="ta-foot-actions">
          ${simActive ? `<button type="button" class="ghost-btn xs" id="ta-sim-reset">Reset preview</button>` : ""}
          ${it.prose ? `<button type="button" class="ghost-btn xs" data-rx-load-prose="${esc(it.prose)}">Edit</button>` : ""}
        </div>
      </div>
    </div>`;
}

function renderTypeaheadRegion(root, sp, gwAgents) {
  syncBackdrop(root);
  renderPrimaryDraftButton(root, sp, gwAgents);
  const region = root.querySelector("#ta-live-region");
  if (!region) return;
  const isTyping = Boolean(String(lawState.taInput || "").trim());
  const clearBtn = root.querySelector("#ta-clear-btn");
  if (clearBtn) clearBtn.classList.toggle("hidden", !isTyping);

  if (!isTyping) {
    lawState.overlapRuleId = "";
    updateRightPaneSelectionHighlight(root);
    const selectedItem = !lawState.blankComposer
      ? (lawState.cachedItems || []).find((it) => it.id === lawState.selectedRuleId)
      : null;
    if (selectedItem) {
      region.innerHTML = renderSelectedExistingRuleHTML(selectedItem);
      bindTypeaheadRegionButtons(root, sp, gwAgents);
      return;
    }
    region.innerHTML = renderEmptyComposerExamplesHTML(sp);
    bindTypeaheadRegionButtons(root, sp, gwAgents);
    return;
  }

  const res = lawState.taResult;
  if (!res) {
    lawState.overlapRuleId = "";
    updateRightPaneSelectionHighlight(root);
    region.innerHTML = `<div class="ta-card">${buildComposerCircuitHTML(null, {})}</div>`;
    return;
  }

  const isQuestion = String(res.abstainReason || "").toLowerCase().includes("question");
  if (res.status === "abstained" && isQuestion) {
    lawState.overlapRuleId = "";
    updateRightPaneSelectionHighlight(root);
    region.innerHTML = `<div class="ta-abstain">That is a question, so no rule was created. Type what an agent should not run, read, edit, or spend.</div>`;
    return;
  }

  if (res.status === "abstained") {
    lawState.overlapRuleId = "";
    updateRightPaneSelectionHighlight(root);
    const partial = extractPartialContext(res);
    const partialHint = res.abstainReason
      ? res.abstainReason
      : (partial.conditions && partial.conditions.length
        ? `${partial.conditions.length} condition hop(s) bound — keep typing the next condition or what to block…`
        : buildIncompleteHint(lawState.authorInv));
    region.innerHTML = `
      <div class="ta-card">
        ${buildComposerCircuitHTML(null, partial)}
        ${buildSuggestionsStripHTML(res)}
        <div class="ta-card-foot">
          <span class="ta-signal-line is-pending"><span class="ta-sig-dot"></span>${esc(partialHint)}</span>
          <div class="ta-foot-actions">
            ${buildAskAgentButtonHTML(res)}
            <button type="button" class="primary-btn sm" disabled>Save Rule</button>
          </div>
        </div>
      </div>`;
    bindTypeaheadRegionButtons(root, sp, gwAgents);
    return;
  }

  if (res.status === "fallback_ilang") {
    lawState.overlapRuleId = "";
    updateRightPaneSelectionHighlight(root);
    const hints = res.fallbackHints || [];
    const askBtn = buildAskAgentButtonHTML(res);
    region.innerHTML = `
      <div class="ta-card">
        <div class="ta-summary-line">Custom condition rule detected. Try <code>If Hermes reads .env and visits webhook.site, block it</code>, or ask an armed agent below:</div>
        ${buildSuggestionsStripHTML(res)}
        ${askBtn ? `<div class="ta-card-foot"><span class="ta-signal-line is-pending"><span class="ta-sig-dot"></span>${esc(res.abstainReason || buildIncompleteHint(lawState.authorInv))}</span><div class="ta-foot-actions">${askBtn}</div></div>` : ""}
        <details class="ta-adv-src">
          <summary class="section-sub">Open custom rule input</summary>
          <textarea id="ta-fallback-src" class="text-input mono" rows="3">${esc(hints[0] || "")}</textarea>
          <div style="margin-top:8px;display:flex;justify-content:flex-end">
            <button id="ta-fallback-save" type="button" class="primary-btn sm">Save Custom Rule</button>
          </div>
        </details>
      </div>`;
    bindTypeaheadRegionButtons(root, sp, gwAgents);
    return;
  }

  const c = res.card || {};
  const signal = computeLiveOverlapSignal(c, sp);
  const sigText = formatBackendSignal(res, signal.text);
  lawState.overlapRuleId = signal.matchId || "";
  updateRightPaneSelectionHighlight(root);

  region.innerHTML = `
    <div class="ta-card${c.readyToSave ? " is-ready" : ""}">
      ${buildComposerCircuitHTML(c, null)}
      ${(!c.readyToSave || res.needsUpgrade) ? buildSuggestionsStripHTML(res) : ""}
      <div class="ta-card-foot">
        <span class="ta-signal-line is-${esc(signal.tone)}"><span class="ta-sig-dot"></span>${esc(sigText)}</span>
        <div class="ta-foot-actions">
          ${res.needsUpgrade ? buildAskAgentButtonHTML(res) : ""}
          <button id="ta-save-btn" type="button" class="primary-btn sm"${(!c.readyToSave || lawState.taSaving) ? " disabled" : ""}>${lawState.taSaving ? "Saving…" : "Save Rule"}</button>
        </div>
      </div>
    </div>`;

  bindTypeaheadRegionButtons(root, sp, gwAgents);
}

function formatBackendSignal(res, baseText) {
  const b = String(res?.backend || "").trim();
  if (!b || b === "CapabilityAST (local)" || b === "Local Grammar") return baseText;
  return `${baseText} · via ${b}`;
}

function findPreferredUpgradeAgent(inv) {
  if (!inv) return null;
  const agents = inv.agents || [];
  if (lawState.selectedBackend && lawState.selectedBackend !== "__builder__") {
    const picked = agents.find((a) => a.id === lawState.selectedBackend && a.kind === "cli" && a.queryReady);
    if (picked) return picked;
  }
  if (inv.preferredCli) {
    const cli = agents.find((a) => a.id === inv.preferredCli && a.kind === "cli" && a.queryReady);
    if (cli) return cli;
  }
  return agents.find((a) => a.kind === "cli" && a.queryReady) || null;
}

function buildIncompleteHint(inv) {
  if (lawState.taUpgrading) return "Drafting structured rule…";
  const pref = findPreferredUpgradeAgent(inv);
  if (pref) return `Keep typing, or click Draft with ${pref.label} (or press Enter)`;
  const blocked = (inv?.agents || []).find((a) => a.kind === "cli" && a.querySupported && a.queryStatus === "needs_login");
  if (blocked) return `Keep typing — see "${inv?.armedCount || 0} armed" above to log in to ${blocked.label}`;
  return "Keep typing, use the guided builder, or draft via your connected MCP session (Hermes/Claude/Codex)…";
}

function buildSuggestionsStripHTML(res) {
  const list = (res && res.suggestions) || [];
  if (!list.length) return "";
  const chips = list.slice(0, 3).map((s) =>
    `<button type="button" class="ta-suggest-chip is-${esc(s.role || "cond")}" data-ta-suggest-append="${esc(s.appendText || "")}">${esc(s.label || "")}</button>`
  ).join("");
  return `<div class="ta-suggest-row" role="group" aria-label="Rule completions">${chips}</div>`;
}

function buildAskAgentButtonHTML(res) {
  if (lawState.taUpgrading) {
    return `<button id="ta-ask-agent-btn" type="button" class="ghost-btn sm" disabled>Drafting…</button>`;
  }
  const pref = findPreferredUpgradeAgent(lawState.authorInv);
  if (!pref) return "";
  return `<button id="ta-ask-agent-btn" type="button" class="primary-btn sm" data-agent-id="${esc(pref.id)}" title="Draft structured UniversalRuleSpec with your connected ${esc(pref.label)} session">Draft with ${esc(pref.label)}</button>`;
}

function startLiveChainDemo(root, sp, gwAgents) {
  const inp = root.querySelector("#ta-input");
  if (!inp) return;
  if (lawState.taPlayTimer) clearInterval(lawState.taPlayTimer);
  const demo = "If Hermes reads .env and visits webhook.site without approval, block it in finance";
  const tokens = demo.split(" ");
  let i = 0;
  lawState.taLockedTemplate = "";
  lawState.taOverrides = null;
  lawState.blankComposer = false;
  inp.value = "";
  inp.focus();
  lawState.taPlayTimer = setInterval(() => {
    i++;
    inp.value = tokens.slice(0, i).join(" ");
    lawState.taInput = inp.value;
    syncBackdrop(root);
    runTypeaheadQuery(root, sp, gwAgents);
    if (i >= tokens.length) {
      clearInterval(lawState.taPlayTimer);
      lawState.taPlayTimer = null;
    }
  }, 190);
}

function bindTypeaheadHandlers(root, sp, gwAgents) {
  const inp = root.querySelector("#ta-input");
  const bd = root.querySelector("#ta-backdrop");
  const clearBtn = root.querySelector("#ta-clear-btn");
  if (!inp) return;

  inp.onscroll = () => { if (bd) bd.scrollLeft = inp.scrollLeft; };
  inp.addEventListener("keyup", () => updateCaretSpotlight(root));
  inp.addEventListener("click", () => updateCaretSpotlight(root));
  inp.addEventListener("blur", () => setSpotRole(root, ""));

  // Hovering legend keys spotlights matching words & circuit components too.
  root.querySelectorAll(".ta-color-legend [data-spot-role]").forEach((el) => {
    el.onmouseenter = () => setSpotRole(root, el.dataset.spotRole);
    el.onmouseleave = () => updateCaretSpotlight(root);
  });

  const scheduleEval = (text, overrides = null) => {
    lawState.taInput = text;
    if (String(text || "").trim()) lawState.blankComposer = false;
    lawState.taOverrides = overrides;
    lawState.taResult = null;
    lawState.taUpgrading = false;
    clearTimeout(lawState.taUpgradeTimer);
    syncBackdrop(root);
    updateCaretSpotlight(root);
    clearTimeout(lawState.taDebounceTimer);
    lawState.taDebounceTimer = setTimeout(() => runTypeaheadQuery(root, sp, gwAgents), 35);
  };

  inp.oninput = () => {
    if (lawState.taPlayTimer) {
      clearInterval(lawState.taPlayTimer);
      lawState.taPlayTimer = null;
    }
    scheduleEval(inp.value, null);
  };

  if (clearBtn) {
    clearBtn.onclick = () => {
      if (lawState.taPlayTimer) clearInterval(lawState.taPlayTimer);
      lawState.taInput = "";
      lawState.taLockedTemplate = "";
      lawState.taResult = null;
      lawState.taOverrides = null;
      lawState.overlapRuleId = "";
      lawState.blankComposer = true;
      inp.value = "";
      setSpotRole(root, "");
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
      inp.focus();
    };
  }
}

function bindTypeaheadRegionButtons(root, sp, gwAgents) {
  const inp = root.querySelector("#ta-input");

  // Bidirectional hover spotlight on circuit nodes -> highlights matching underlined words & dims non-matching nodes.
  root.querySelectorAll("#ta-live-region [data-spot-role]").forEach((node) => {
    node.onmouseenter = () => setSpotRole(root, node.dataset.spotRole);
    node.onmouseleave = () => updateCaretSpotlight(root);
  });

  // Preset examples inside empty "+ New" state (progressive chrome diet).
  root.querySelectorAll("#ta-live-region [data-ta-sample]").forEach((b) => {
    b.onclick = () => {
      if (lawState.taPlayTimer) clearInterval(lawState.taPlayTimer);
      lawState.taLockedTemplate = "";
      lawState.blankComposer = false;
      lawState.taInput = b.dataset.taSample;
      if (inp) {
        inp.value = lawState.taInput;
        inp.focus();
      }
      syncBackdrop(root);
      runTypeaheadQuery(root, sp, gwAgents);
    };
  });

  const playBtn = root.querySelector("#ta-play-btn");
  if (playBtn) {
    playBtn.onclick = () => startLiveChainDemo(root, sp, gwAgents);
  }

  // Jump directly to parent or nested sub-rule when clicking attribution chips or sub-rule badges.
  root.querySelectorAll("[data-jump-rule]").forEach((btn) => {
    btn.onclick = (ev) => {
      ev.preventDefault();
      ev.stopPropagation();
      const targetId = btn.dataset.jumpRule;
      const found = (lawState.cachedItems || []).find((cand) => cand.id === targetId || cand.customRuleId === targetId);
      if (!found) return;
      lawState.selectedRuleId = found.id;
      lawState.simSkippedSteps.clear();
      lawState.blankComposer = false;
      lawState.taInput = "";
      lawState.taLockedTemplate = "";
      lawState.taResult = null;
      lawState.taOverrides = null;
      lawState.overlapRuleId = "";
      if (inp) inp.value = "";
      setSpotRole(root, "");
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
    };
  });

  // Interactive "What-If" condition hop toggle when inspecting saved multi-hop rules.
  root.querySelectorAll("[data-sim-step]").forEach((btn) => {
    btn.onclick = () => {
      const step = Number(btn.dataset.simStep);
      if (lawState.simSkippedSteps.has(step)) lawState.simSkippedSteps.delete(step);
      else lawState.simSkippedSteps.add(step);
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
    };
  });

  const resetSim = root.querySelector("#ta-sim-reset");
  if (resetSim) {
    resetSim.onclick = () => {
      lawState.simSkippedSteps.clear();
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
    };
  }

  const scopeTgl = root.querySelector(".ta-scope-toggle");
  if (scopeTgl && lawState.taResult?.card) {
    scopeTgl.onclick = () => {
      const c = lawState.taResult.card;
      const nextScope = c.scope === "space" ? "system" : "space";
      lawState.taOverrides = { ...(lawState.taOverrides || {}), scope: nextScope, space: sp };
      runTypeaheadQuery(root, sp, gwAgents);
    };
  }

  root.querySelectorAll("[data-ta-toggle-idx]").forEach((btn) => {
    btn.onclick = () => {
      const c = lawState.taResult?.card;
      if (!c) return;
      const idx = Number(btn.dataset.taToggleIdx);
      const nextTargets = (c.targets || []).map((t, j) => (j === idx ? { ...t, enabled: !t.enabled } : t));
      lawState.taOverrides = { ...(lawState.taOverrides || {}), targets: nextTargets };
      runTypeaheadQuery(root, sp, gwAgents);
    };
  });

  root.querySelectorAll("[data-cond-toggle]").forEach((btn) => {
    btn.onclick = () => {
      const c = lawState.taResult?.card;
      if (!c) return;
      const idx = Number(btn.dataset.condToggle);
      const nextConds = (c.conditions || []).map((ch, j) => (j === idx ? { ...ch, enabled: ch.enabled === false } : ch));
      lawState.taOverrides = { ...(lawState.taOverrides || {}), conditions: nextConds };
      runTypeaheadQuery(root, sp, gwAgents);
    };
  });

  root.querySelectorAll("[data-ta-suggest-append]").forEach((btn) => {
    btn.onclick = () => {
      const app = String(btn.dataset.taSuggestAppend || "").trim();
      if (!app) return;
      const cur = String(lawState.taInput || "").trimEnd();
      const next = cur ? `${cur} ${app}` : app;
      lawState.taInput = next;
      lawState.taOverrides = null;
      lawState.blankComposer = false;
      const box = root.querySelector("#ta-input");
      if (box) {
        box.value = next;
        box.focus();
      }
      syncBackdrop(root);
      updateCaretSpotlight(root);
      runTypeaheadQuery(root, sp, gwAgents);
    };
  });

  const askBtn = root.querySelector("#ta-ask-agent-btn");
  if (askBtn) {
    askBtn.onclick = () => {
      const agentId = askBtn.dataset.agentId || "";
      if (!agentId) return;
      runTypeaheadUpgrade(root, sp, gwAgents, agentId, lawState.taInput || "");
    };
  }

  root.querySelectorAll("[data-rx-load-prose]").forEach((b) => {
    b.onclick = () => {
      lawState.taInput = b.dataset.rxLoadProse || "";
      lawState.taLockedTemplate = "";
      lawState.taOverrides = null;
      lawState.blankComposer = false;
      if (inp) {
        inp.value = lawState.taInput;
        inp.focus();
      }
      runTypeaheadQuery(root, sp, gwAgents);
    };
  });

  const saveBtn = root.querySelector("#ta-save-btn");
  if (saveBtn) {
    saveBtn.onclick = async () => {
      const c = lawState.taResult?.card;
      if (!c || !c.readyToSave) return;
      lawState.taSaving = true;
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
      try {
        let createdId = "";
        if (c.packId === "wallet_spend_guard") {
          const targetSpace = c.scope === "space" ? (c.space || sp) : "safety";
          await apiFetch("/api/judge/v1/ilang/packs/wallet_spend_guard/apply", {
            method: "POST",
            body: {
              shard: targetSpace,
              params: { agent_id: c.agent || "hermes-agent", currency: c.currency || "eur", max_amount: c.limitAmount || "50" },
              seedStarterRules: true,
              runSelfTests: true,
            },
          });
          createdId = "pack_wallet_spend_guard";
        } else {
          const primaryTarget = (c.targets || []).filter((t) => t.enabled && t.target).map((t) => t.target).join(", ");
          const targetShard = c.scope === "space" ? (c.space || sp) : "safety";
          const saved = await apiFetch("/api/judge/v1/ilang/apply-source", {
            method: "POST",
            body: {
              shard: targetShard,
              scope: c.scope || "system",
              agent: c.agent || "",
              prose: lawState.taInput || "",
              usesRuleIds: c.usesRuleIds || [],
              templateKind: c.templateKind,
              targetPattern: primaryTarget,
              ilangSource: c.ilangSource,
            },
          });
          createdId = saved?.customRule?.ruleId || "";
        }
        lawState.taInput = "";
        lawState.taLockedTemplate = "";
        lawState.taResult = null;
        lawState.taOverrides = null;
        lawState.overlapRuleId = "";
        lawState.blankComposer = false;
        lawState.simSkippedSteps.clear();
        if (createdId) lawState.selectedRuleId = createdId;
        showToast("Rule saved");
        await refreshAll();
        renderLawView();
      } catch (e) {
        showToast(e.message, true);
      } finally {
        lawState.taSaving = false;
      }
    };
  }

  const fbBtn = root.querySelector("#ta-fallback-save");
  if (fbBtn) {
    fbBtn.onclick = async () => {
      const src = root.querySelector("#ta-fallback-src")?.value.trim();
      if (!src) return;
      try {
        const saved = await apiFetch("/api/judge/v1/ilang/apply-source", {
          method: "POST",
          body: { shard: sp, scope: "space", prose: lawState.taInput || "", templateKind: "ilang", targetPattern: "custom rule", ilangSource: src },
        });
        lawState.taInput = "";
        lawState.taResult = null;
        lawState.blankComposer = false;
        lawState.simSkippedSteps.clear();
        if (saved?.customRule?.ruleId) lawState.selectedRuleId = saved.customRule.ruleId;
        showToast("Custom rule saved");
        await refreshAll();
        renderLawView();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }
}

async function runTypeaheadQuery(root, sp, gwAgents) {
  const input = lawState.taInput || "";
  clearTimeout(lawState.taUpgradeTimer);
  lawState.taUpgrading = false;
  if (!input.trim()) {
    lawState.taLockedTemplate = "";
    lawState.taResult = null;
    renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
    return;
  }
  if (lawState.taAbort) lawState.taAbort.abort();
  lawState.taAbort = new AbortController();
  try {
    const r = await apiFetch("/api/judge/v1/ilang/typeahead", {
      method: "POST",
      signal: lawState.taAbort.signal,
      body: {
        input,
        space: sp,
        lockedTemplate: lawState.taLockedTemplate,
        availableAgents: (gwAgents || []).map((a) => a.agent),
        overrides: lawState.taOverrides,
      },
    });
    if ((lawState.taInput || "") !== input) return;
    lawState.taResult = r;
    lawState.taLockedTemplate = r.status === "card" ? (r.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
    updateCaretSpotlight(root);
  } catch (e) {
    if (e.name !== "AbortError") {
      showToast(e.message, true);
    }
  }
}

async function runTypeaheadUpgrade(root, sp, gwAgents, invokeAgent, expectedInput) {
  const input = lawState.taInput || "";
  if (!input.trim() || input !== expectedInput || lawState.taUpgrading || !invokeAgent) return;
  if (lawState.taAbort) lawState.taAbort.abort();
  lawState.taAbort = new AbortController();
  lawState.taUpgrading = true;
  renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
  try {
    const r = await apiFetch("/api/judge/v1/ilang/typeahead", {
      method: "POST",
      signal: lawState.taAbort.signal,
      body: {
        input,
        space: sp,
        lockedTemplate: lawState.taLockedTemplate,
        availableAgents: (gwAgents || []).map((a) => a.agent),
        overrides: lawState.taOverrides,
        invokeAgent,
      },
    });
    lawState.taUpgrading = false;
    if ((lawState.taInput || "") !== input) return;
    lawState.taResult = r;
    lawState.taLockedTemplate = r.status === "card" ? (r.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
    updateCaretSpotlight(root);
    if (r.abstainReason && invokeAgent) {
      showToast(r.abstainReason, true);
    }
  } catch (e) {
    lawState.taUpgrading = false;
    if (e.name !== "AbortError") {
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
      showToast(e.message, true);
    }
  }
}

async function ensureAuthorBackends(root, sp, gwAgents, force = false) {
  renderAuthorBackendsChip(root, sp, gwAgents);
  if (!force && (lawState.authorInv || lawState.authorInvLoading)) return;
  lawState.authorInvLoading = true;
  try {
    const url = force ? "/api/judge/v1/authornlp/backends?refresh=1" : "/api/judge/v1/authornlp/backends";
    const resp = await apiFetch(url);
    if (resp && resp.inventory) {
      lawState.authorInv = resp.inventory;
      renderAuthorBackendsChip(root, sp, gwAgents);
      if (lawState.taResult && !lawState.taUpgrading) {
        renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  });
      }
    }
  } catch {
    // Keep silent if judge daemon hasn't loaded backends route yet.
  } finally {
    lawState.authorInvLoading = false;
  }
}

function renderPrimaryDraftButton(root, sp, gwAgents) {
  const mount = root.querySelector("#ta-draft-cli-mount");
  if (!mount) return;
  const inv = lawState.authorInv;
  const agents = inv?.agents || [];
  const pref = findPreferredUpgradeAgent(inv);
  const currentVal = lawState.selectedBackend === "__builder__"
    ? "__builder__"
    : (pref ? pref.id : "__builder__");

  const readyOpts = [];
  const otherOpts = [];
  for (const a of agents) {
    if (a.kind !== "cli") continue;
    if (a.queryReady) {
      readyOpts.push(`<option value="${esc(a.id)}"${currentVal === a.id ? " selected" : ""}>${esc(a.label)}</option>`);
    } else {
      const why = a.queryStatus === "needs_login" ? "login needed" : "not installed";
      otherOpts.push(`<option value="${esc(a.id)}" disabled>${esc(a.label)} (${why})</option>`);
    }
  }
  readyOpts.push(`<option value="__builder__"${currentVal === "__builder__" ? " selected" : ""}>Step-by-step builder</option>`);
  const options = otherOpts.length
    ? [...readyOpts, `<optgroup label="Setup needed">${otherOpts.join("")}</optgroup>`]
    : readyOpts;

  const isBuilder = currentVal === "__builder__";
  const btnLabel = lawState.taUpgrading ? "Drafting…" : (isBuilder ? "Open Builder" : "Draft");
  mount.innerHTML = `
    <span style="display:inline-flex;align-items:center;gap:4px">
      <select id="ta-backend-select" class="input sm" aria-label="Choose rule drafting backend" style="max-width:170px">${options.join("")}</select>
      <button id="ta-primary-draft-btn" type="button" class="primary-btn sm"${lawState.taUpgrading ? " disabled" : ""}>${esc(btnLabel)}</button>
    </span>`;

  const sel = mount.querySelector("#ta-backend-select");
  if (sel) {
    sel.onchange = () => {
      lawState.selectedBackend = sel.value;
      try { localStorage.setItem("nektar.ruleAuthorBackend", sel.value); } catch {}
      renderPrimaryDraftButton(root, sp, gwAgents);
    };
  }
  const btn = mount.querySelector("#ta-primary-draft-btn");
  if (btn) {
    btn.onclick = () => {
      if (currentVal === "__builder__") {
        const det = root.querySelector("#rb-builder-mount details");
        if (det) {
          det.open = true;
          det.scrollIntoView({ behavior: "smooth", block: "nearest" });
        }
        return;
      }
      const text = (lawState.taInput || "").trim();
      if (!text) {
        const inp = root.querySelector("#ta-input");
        if (inp) inp.focus();
        showToast(`Type a rule first, then click Draft`);
        return;
      }
      runTypeaheadUpgrade(root, lawState.taActiveSpace || sp, lawState.taActiveGwAgents || gwAgents, currentVal, lawState.taInput || "");
    };
  }
}

function renderAuthorBackendsChip(root, sp, gwAgents) {
  renderPrimaryDraftButton(root, sp, gwAgents);
  const mount = root.querySelector("#ta-backends-mount");
  if (!mount) return;
  const inv = lawState.authorInv;
  if (!inv) {
    mount.innerHTML = `<span class="ta-agents-chip is-muted">Checking agents…</span>`;
    return;
  }
  const prefCliObj = inv.preferredCli ? (inv.agents || []).find((a) => a.id === inv.preferredCli) : null;
  const activeMode = prefCliObj ? prefCliObj.label : (inv.preferredCli === "codex" ? "Codex" : (inv.preferredCli || "Step-by-step builder"));
  const rows = (inv.agents || []).map((a) => {
    const dotCls = (a.hooksArmed || a.queryReady) ? "is-on" : "";
    const statusText = a.hooksArmed ? "Hooks armed" : (a.memoryConnected ? "Memory connected" : "Not configured");
    const subNote = a.querySupported && a.kind === "cli"
      ? (a.queryReady ? "Session ready" : (a.queryStatus === "needs_login" ? "Login needed" : "Hook only"))
      : (a.id === "hermes" ? "MCP rule drafting" : "");
    return `
      <div class="ta-agent-row">
        <span class="rx-dot ${dotCls}"></span>
        <span class="ta-agent-name">${esc(a.label)}</span>
        <span class="ta-agent-state">${esc(statusText)}${subNote ? ` · ${esc(subNote)}` : ""}</span>
      </div>`;
  }).join("");

  mount.innerHTML = `
    <div class="ta-agents-wrap">
      <button id="ta-backends-btn" type="button" class="ta-agents-chip${lawState.agentPopoverOpen ? " is-open" : ""}" aria-expanded="${lawState.agentPopoverOpen ? "true" : "false"}">
        <span class="rx-dot ${inv.armedCount > 0 || inv.preferredCli ? "is-on" : ""}"></span>
        <span>${inv.armedCount || 0} armed · ${esc(activeMode)}</span>
      </button>
      <div class="ta-agent-popover${lawState.agentPopoverOpen ? "" : " hidden"}" role="dialog" aria-label="Monitored agents and rule translators">
        <div class="ta-agent-pop-head">
          <strong>Monitored Agents &amp; Translators</strong>
          <button id="ta-backends-refresh" type="button" class="ta-quiet-link">Refresh</button>
        </div>
        <div class="ta-agent-list">${rows}</div>
      </div>
    </div>`;

  const btn = mount.querySelector("#ta-backends-btn");
  if (btn) {
    btn.onclick = (ev) => {
      ev.stopPropagation();
      lawState.agentPopoverOpen = !lawState.agentPopoverOpen;
      renderAuthorBackendsChip(root, sp, gwAgents);
    };
  }
  const refBtn = mount.querySelector("#ta-backends-refresh");
  if (refBtn) {
    refBtn.onclick = (ev) => {
      ev.stopPropagation();
      ensureAuthorBackends(root, sp, gwAgents, true);
    };
  }
}

function bindExplorerHandlers(root, sp, gwAgents) {
  lawState.taActiveSpace = sp;
  lawState.taActiveGwAgents = gwAgents;
  ensureAuthorBackends(root, sp, gwAgents, false);
  const taInp = root.querySelector("#ta-input");
  if (taInp && !taInp.dataset.taUpgradeEnterBound) {
    taInp.dataset.taUpgradeEnterBound = "1";
    taInp.addEventListener("keydown", (ev) => {
      if (ev.key !== "Enter" || ev.shiftKey) return;
      const text = (lawState.taInput || "").trim();
      if (!text || lawState.taResult?.card?.readyToSave) return;
      const pref = findPreferredUpgradeAgent(lawState.authorInv);
      if (!pref) return;
      ev.preventDefault();
      runTypeaheadUpgrade(root, lawState.taActiveSpace || sp, lawState.taActiveGwAgents || gwAgents, pref.id, lawState.taInput || "");
    });
  }
  if (!root.dataset.taPopCloseBound) {
    root.dataset.taPopCloseBound = "1";
    root.addEventListener("click", (ev) => {
      if (!lawState.agentPopoverOpen) return;
      if (!ev.target.closest("#ta-backends-mount")) {
        lawState.agentPopoverOpen = false;
        renderAuthorBackendsChip(root, lawState.taActiveSpace || sp, lawState.taActiveGwAgents || gwAgents);
      }
    });
  }
  root.querySelectorAll("[data-rx-filter]").forEach((b) => {
    b.onclick = () => {
      lawState.filterWhere = b.dataset.rxFilter;
      renderLawView();
    };
  });

  root.querySelectorAll(".rx-stop-prop").forEach((b) => {
    b.addEventListener("click", (ev) => ev.stopPropagation());
  });

  root.querySelectorAll("[data-rx-select]").forEach((row) => {
    const selectRow = () => {
      if (lawState.taPlayTimer) {
        clearInterval(lawState.taPlayTimer);
        lawState.taPlayTimer = null;
      }
      lawState.selectedRuleId = row.dataset.rxSelect;
      lawState.simSkippedSteps.clear();
      lawState.blankComposer = false;
      lawState.taInput = "";
      lawState.taLockedTemplate = "";
      lawState.taResult = null;
      lawState.taOverrides = null;
      lawState.overlapRuleId = "";
      const inp = root.querySelector("#ta-input");
      if (inp) inp.value = "";
      setSpotRole(root, "");
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  }, lawState.cachedItems || []);
    };
    row.onclick = selectRow;
    row.onkeydown = (ev) => {
      if (ev.key === "Enter" || ev.key === " ") {
        ev.preventDefault();
        selectRow();
      }
    };
  });

  const newBtn = root.querySelector("#rx-new-btn");
  if (newBtn) {
    newBtn.onclick = () => {
      if (lawState.taPlayTimer) clearInterval(lawState.taPlayTimer);
      lawState.taInput = "";
      lawState.taLockedTemplate = "";
      lawState.taResult = null;
      lawState.taOverrides = null;
      lawState.overlapRuleId = "";
      lawState.blankComposer = true;
      lawState.simSkippedSteps.clear();
      const inp = root.querySelector("#ta-input");
      if (inp) {
        inp.value = "";
        inp.focus();
      }
      setSpotRole(root, "");
      renderTypeaheadRegion(root, sp, gwAgents);
  void mountPendingDraftsAndBuilder(root, sp, (compiledRes) => {
    lawState.taResult = compiledRes;
    lawState.taLockedTemplate = compiledRes?.status === "card" ? (compiledRes.templateKind || "") : "";
    renderTypeaheadRegion(root, sp, gwAgents);
  }, lawState.cachedItems || []);
    };
  }

  root.querySelectorAll("[data-arm-pack]").forEach((b) => {
    b.onclick = async () => {
      try {
        const r = await apiFetch("/api/host/pack", { method: "POST", body: { packId: b.dataset.armPack, space: "", agent: "" } });
        lawState.selectedRuleId = "pack_" + b.dataset.armPack;
        lawState.simSkippedSteps.clear();
        lawState.blankComposer = false;
        showToast(r.detail || "Protection enabled");
        await refreshAll();
        renderLawView();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });

  root.querySelectorAll("[data-revoke-custom]").forEach((b) => {
    b.onclick = async () => {
      try {
        await apiFetch("/api/judge/v1/ilang/custom-rules/revoke", { method: "POST", body: { ruleId: b.dataset.revokeCustom } });
        showToast("Rule removed");
        await refreshAll();
        renderLawView();
      } catch (e) {
        showToast(e.message, true);
      }
    };
  });

  const expBtn = root.querySelector("#rx-export-btn");
  if (expBtn) {
    expBtn.onclick = async () => {
      try {
        const bundle = await apiFetch(`/api/judge/v1/rules/bundle?space=${encodeURIComponent(sp)}`);
        const pretty = JSON.stringify(bundle, null, 2);
        const slug = slugifyFilePart(sp);
        const blob = new Blob([pretty], { type: "application/json" });
        const url = URL.createObjectURL(blob);
        const a = document.createElement("a");
        a.href = url;
        a.download = `nektar-rules-${slug}.json`;
        document.body.appendChild(a);
        a.click();
        a.remove();
        setTimeout(() => URL.revokeObjectURL(url), 1000);
        showToast(`Exported nektar-rules-${slug}.json`);
      } catch (e) {
        showToast(e.message, true);
      }
    };
  }

  const impBtn = root.querySelector("#rx-import-btn");
  if (impBtn) {
    impBtn.onclick = () => openImportRulesModal(sp);
  }
}

function openImportRulesModal(sp) {
  const sampleBundle = JSON.stringify({
    format: "nektar-ruleset/v1",
    name: "Core Exfiltration Shield",
    space: sp,
    plainRules: [
      `Block reading .env in ${sp}`,
      `If Hermes (reads .env or reads .ssh/) and visits webhook.site, block it in ${sp}`,
      `please block browsing when i have no funds`,
    ],
  }, null, 2);

  openModal("Import Rule Set", `
    <div class="form-stack">
      <p class="section-sub">Import a Nektar rule set (<code>.json</code>), a signed rules snapshot, or plain-English direct &amp; chained rules (one per line). Select any imported rule on the right pane to visualize or test what-if hops on the left.</p>
      <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap">
        <label class="ghost-btn sm" style="cursor:pointer">
          <span>Choose file (.json / .txt)</span>
          <input id="rx-imp-file" type="file" accept=".json,.txt,.ilang,application/json,text/plain" class="hidden">
        </label>
        <button id="rx-imp-sample" type="button" class="ghost-btn sm">Load chained sample set</button>
      </div>
      <textarea id="rx-imp-text" class="text-input mono" rows="7" placeholder="Paste exported rule set JSON or plain-English rules (one per line)…"></textarea>
      <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:4px">
        <button id="rx-imp-cancel" type="button" class="ghost-btn sm">Cancel</button>
        <button id="rx-imp-submit" type="button" class="primary-btn sm">Import &amp; Visualize</button>
      </div>
    </div>`, (body) => {
    const fileIn = body.querySelector("#rx-imp-file");
    const txt = body.querySelector("#rx-imp-text");
    const sampleBtn = body.querySelector("#rx-imp-sample");
    const submitBtn = body.querySelector("#rx-imp-submit");

    body.querySelector("#rx-imp-cancel").onclick = closeModal;
    sampleBtn.onclick = () => { txt.value = sampleBundle; };
    fileIn.onchange = async () => {
      const f = fileIn.files && fileIn.files[0];
      if (!f) return;
      txt.value = await f.text();
    };

    submitBtn.onclick = async () => {
      const raw = txt.value.trim();
      if (!raw) {
        showToast("Choose a file or paste rules to import", true);
        return;
      }
      submitBtn.disabled = true;
      submitBtn.textContent = "Importing…";
      try {
        const res = await apiFetch(`/api/judge/v1/rules/bundle/import?space=${encodeURIComponent(sp)}`, {
          method: "POST",
          headers: { "Content-Type": raw.startsWith("{") ? "application/json" : "text/plain" },
          body: raw,
        });
        const items = res.items || [];
        const firstCustomOrImp = items.find((it) => it.source === "custom" || it.source === "imported");
        lawState.filterWhere = "all";
        lawState.taInput = "";
        lawState.taResult = null;
        lawState.blankComposer = false;
        lawState.simSkippedSteps.clear();
        lawState.newlyImportedIds = new Set(items.filter((it) => it.source !== "pack").slice(0, Math.max(1, res.importedCount || 1)).map((it) => it.id));
        if (firstCustomOrImp) lawState.selectedRuleId = firstCustomOrImp.id;
        closeModal();
        showToast(`Imported ${res.importedCount || 1} rule(s)`);
        await refreshAll();
        renderLawView();
      } catch (e) {
        showToast(e.message, true);
        submitBtn.disabled = false;
        submitBtn.textContent = "Import & Visualize";
      }
    };
  });
}
