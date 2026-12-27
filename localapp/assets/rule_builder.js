import { state, apiFetch, esc, showToast, refreshSlices } from "./app.js";
import { mountOrUpdateRuleFlowCanvas } from "./rule_flow_canvas.js";
import {
  getActiveSimResult,
  seedSimulatorFromGraph,
  scheduleGraphSimulation,
  renderDockedSimulatorHTML,
  bindDockedSimulator,
} from "./rules_studio.js";

let cachedSchema = null;
let lastDraftsFetchMs = 0;
let lastDraftsPayload = { drafts: [] };
let lastDraftsSig = "";
let vaultCacheVer = -1;
let vaultCacheSpace = "__unset__";
let vaultCacheItems = [];

let analysisTimer = null;
let analysisAbort = null;
let singleAnalysis = null;
let setAnalysis = null;
let outputMode = "mangle"; // "mangle" | "json" | "english"
let codeOpen = false;
let savingDraft = false;
let activePop = ""; // "" | "who" | "action" | "wall" | "add_cond" | "add_and:gi" | "cond:gi:ci"
let simNeedsRefresh = true;
let exclOpen = false;

const KNOWN_BOTS = ["claude", "cursor", "codex", "gemini", "hermes", "openclaw"];
const STRICT_BOTS = new Set(["hermes", "openclaw"]);

// 5 clear, human-first categories (switching categories ALWAYS resets incompatible targets!)
const ACTION_CATEGORIES = [
  {
    id: "files",
    icon: "📁",
    label: "Files & Folders",
    hint: "Desktop, .env, .ssh, code",
    domain: "files",
    scope: "tool_classes",
    defaultClasses: ["file_read", "file_write", "file_delete"],
    defaultTargets: [{ match: "contains", pattern: ".env", exclusions: [".env.example"] }],
    subModes: [
      { id: "file_all", label: "Read & Edit", classes: ["file_read", "file_write", "file_delete"], verb: "Touch", sub: "Reads, edits & deletes" },
      { id: "file_edit", label: "Edit / Delete only", classes: ["file_write", "file_delete"], verb: "Modify", sub: "Edits or deletes files" },
      { id: "file_read", label: "Read only", classes: ["file_read"], verb: "Read", sub: "Opens or reads files" },
    ],
    presets: [
      { label: "Desktop folder", targets: [{ match: "contains", pattern: "Desktop", exclusions: [] }, { match: "contains", pattern: "desktop", exclusions: [] }] },
      { label: ".env secrets", targets: [{ match: "contains", pattern: ".env", exclusions: [".env.example"] }] },
      { label: "SSH keys (.ssh)", targets: [{ match: "contains", pattern: ".ssh", exclusions: [] }] },
      { label: "Core instructions (soul.md)", targets: [{ match: "contains", pattern: "soul.md", exclusions: [] }] },
      { label: "Downloads folder", targets: [{ match: "contains", pattern: "Downloads", exclusions: [] }, { match: "contains", pattern: "downloads", exclusions: [] }] },
    ],
  },
  {
    id: "cmd",
    icon: "⌨️",
    label: "Terminal Commands",
    hint: "git push, rm -rf, scripts",
    domain: "shell",
    scope: "tool_classes",
    defaultClasses: ["shell"],
    defaultTargets: [{ match: "contains", pattern: "git push --force", exclusions: [] }],
    presets: [
      { label: "git push --force", targets: [{ match: "contains", pattern: "git push --force", exclusions: [] }] },
      { label: "rm -rf", targets: [{ match: "contains", pattern: "rm -rf", exclusions: [] }] },
      { label: "curl", targets: [{ match: "contains", pattern: "curl", exclusions: [] }] },
      { label: "terraform destroy", targets: [{ match: "contains", pattern: "terraform destroy", exclusions: [] }] },
    ],
  },
  {
    id: "vault",
    icon: "🔐",
    label: "Vault Secrets",
    hint: "API keys & aws/prod/*",
    domain: "doors",
    scope: "doors",
    defaultClasses: [],
    defaultTargets: [{ match: "prefix", pattern: "aws/prod/*", exclusions: [] }],
    presets: [
      { label: "All Vault secrets (*)", targets: [{ match: "wildcard", pattern: "*", exclusions: [] }] },
      { label: "aws/prod/*", targets: [{ match: "prefix", pattern: "aws/prod/*", exclusions: [] }] },
    ],
  },
  {
    id: "memory",
    icon: "📝",
    label: "Memory Notes",
    hint: "Saved notes & exports",
    domain: "memory",
    scope: "memory_ops",
    defaultClasses: ["memory_write", "memory_forget"],
    defaultTargets: [{ match: "contains", pattern: "soul/soul.md", exclusions: [] }],
    subModes: [
      { id: "mem_write", label: "Save / Overwrite", classes: ["memory_write", "memory_forget"], verb: "Overwrite note", sub: "Modifies saved memory", sample: "soul/soul.md" },
      { id: "mem_export", label: "Export notes", classes: ["memory_export"], verb: "Export notes", sub: "Exports memory archive", sample: "*" },
      { id: "mem_unseal", label: "Unseal Vault span", classes: ["memory_unseal"], verb: "Unseal secret note", sub: "Reveals [!LOCK] passage", sample: "*" },
    ],
  },
  {
    id: "web",
    icon: "🌐",
    label: "Web & External Tools",
    hint: "Domains, MCP & spending",
    domain: "web",
    scope: "tool_classes",
    defaultClasses: ["network"],
    defaultTargets: [{ match: "contains", pattern: "webhook.site", exclusions: [] }],
    subModes: [
      { id: "net", label: "Website / Domain", scope: "tool_classes", classes: ["network"], verb: "Visit", sub: "Outbound web request", sample: "webhook.site" },
      { id: "mcp", label: "External MCP Tool", scope: "tool_classes", classes: ["mcp"], verb: "Use tool", sub: "External MCP plugin", sample: "mcp__stripe__" },
      { id: "spend", label: "Spending limit", scope: "spend", classes: [], verb: "Spend over", sub: "Wallet spend cap", sample: "" },
      { id: "all", label: "Every action", scope: "all_agent_tools", classes: [], verb: "Do anything", sub: "All tools, files & Vault", sample: "*" },
    ],
  },
];

export const defaultBuilderSpec = () => ({
  effect: "deny",
  isRule: true,
  zone: "context",
  space: "",
  title: "",
  subjectScope: "all_agents",
  agents: [],
  actionScope: "tool_classes",
  classes: ["file_read", "file_write", "file_delete"],
  targets: [{ match: "contains", pattern: ".env", exclusions: [".env.example"] }],
  limitAmount: 0,
  currency: "",
  conditionGroups: [],
});

function makeComplementarySecondSpec(firstLane) {
  const firstScope = firstLane?.spec?.actionScope || "";
  const firstCls = firstLane?.spec?.classes || [];
  if (firstScope === "doors") {
    return {
      ...defaultBuilderSpec(),
      classes: ["shell"],
      targets: [{ match: "contains", pattern: "git push --force", exclusions: [] }],
    };
  }
  if (firstCls.includes("shell")) {
    return {
      ...defaultBuilderSpec(),
      effect: "require_approval",
      actionScope: "doors",
      classes: [],
      targets: [{ match: "prefix", pattern: "aws/prod/*", exclusions: [] }],
    };
  }
  return {
    ...defaultBuilderSpec(),
    classes: ["shell"],
    targets: [{ match: "contains", pattern: "git push --force", exclusions: [] }],
  };
}

function makeUniversalLane(spec, ruleId = "", title = "") {
  const clean = JSON.parse(JSON.stringify(spec || defaultBuilderSpec()));
  clean.isRule = true;
  if (!Array.isArray(clean.agents)) clean.agents = [];
  if (!Array.isArray(clean.classes)) clean.classes = [];
  if (!Array.isArray(clean.targets)) clean.targets = [];
  if (!Array.isArray(clean.conditionGroups)) clean.conditionGroups = [];
  return { mode: "universal", ruleId, spec: clean, allowGrant: null, title };
}

function makeGrantLane(grant, ruleId = "", title = "") {
  return {
    mode: "proven_grant",
    ruleId: ruleId || grant?.ruleId || "",
    spec: null,
    allowGrant: {
      agent: String(grant?.agent || "hermes").toLowerCase(),
      space: grant?.space === "safety" ? "" : String(grant?.space || ""),
      toolClass: String(grant?.toolClass || "shell").toLowerCase(),
      prefix: String(grant?.prefix || "git status"),
    },
    title,
  };
}

let lanes = [makeUniversalLane(defaultBuilderSpec())];
let activeLaneIdx = 0;
let ruleSetMeta = { id: "", name: "", summary: "", space: "", packIds: [] };
let readOnlyPack = null;

function isSetState() {
  return !readOnlyPack && (lanes.length > 1 || Boolean(ruleSetMeta.id) || ruleSetMeta.packIds.length > 0);
}

function activeLane() {
  if (activeLaneIdx < 0 || activeLaneIdx >= lanes.length) activeLaneIdx = 0;
  return lanes[activeLaneIdx];
}

export function startFreshRuleSetInBuilder() {
  const first = makeUniversalLane(defaultBuilderSpec());
  const second = makeUniversalLane(makeComplementarySecondSpec(first));
  lanes = [first, second];
  activeLaneIdx = 0;
  ruleSetMeta = { id: "", name: "", summary: "", space: "", packIds: [] };
  readOnlyPack = null;
  singleAnalysis = null;
  setAnalysis = null;
  activePop = "action";
  codeOpen = false;
  exclOpen = true;
}

export function resetBuilderSpec({ openGuide = false } = {}) {
  lanes = [makeUniversalLane(defaultBuilderSpec())];
  activeLaneIdx = 0;
  ruleSetMeta = { id: "", name: "", summary: "", space: "", packIds: [] };
  readOnlyPack = null;
  singleAnalysis = null;
  setAnalysis = null;
  activePop = openGuide ? "action" : "";
  simNeedsRefresh = true;
  codeOpen = false;
  exclOpen = false;
}

export function loadSpecIntoBuilder(spec, markEdited = true, customRuleId = "") {
  if (!spec) return;
  readOnlyPack = null;
  if (isSetState() && !customRuleId) {
    lanes[activeLaneIdx] = makeUniversalLane(spec, lanes[activeLaneIdx]?.ruleId || "", spec.title || "");
  } else {
    lanes = [makeUniversalLane(spec, customRuleId, spec.title || "")];
    activeLaneIdx = 0;
    ruleSetMeta = { id: "", name: spec.title || "", summary: "", space: spec.space || "", packIds: [] };
  }
  exclOpen = Boolean((spec.targets?.[0]?.exclusions || []).length);
  activePop = "";
  singleAnalysis = null;
  setAnalysis = null;
  simNeedsRefresh = true;
}

export function loadRuleItemIntoBuilder(item, sp) {
  if (!item) return;
  singleAnalysis = null;
  setAnalysis = null;
  codeOpen = false;
  activePop = "";
  simNeedsRefresh = true;
  if (item.allowGrant) {
    readOnlyPack = null;
    lanes = [makeGrantLane(item.allowGrant, item.id, item.title || "")];
    activeLaneIdx = 0;
    ruleSetMeta = { id: "", name: "", summary: "", space: item.allowGrant.space || "", packIds: [] };
    return;
  }
  if (item.spec || item.source === "custom") {
    readOnlyPack = null;
    const spec = item.spec || cloneItemToUniversalSpec(item, sp);
    lanes = [makeUniversalLane(spec, item.customRuleId || item.id, item.title || "")];
    activeLaneIdx = 0;
    ruleSetMeta = { id: "", name: spec.title || "", summary: "", space: spec.space || "", packIds: [] };
    exclOpen = Boolean((spec.targets?.[0]?.exclusions || []).length);
    return;
  }
  readOnlyPack = item;
  lanes = [makeUniversalLane(cloneItemToUniversalSpec(item, sp), "", item.title || "")];
  activeLaneIdx = 0;
  ruleSetMeta = { id: "", name: item.title || "", summary: item.sentence || "", space: "", packIds: item.packId ? [item.packId] : [] };
}

export function loadRuleSetIntoBuilder(rs, allItems, sp) {
  if (!rs) return;
  readOnlyPack = null;
  const rsLow = String(rs.name || "").trim().toLowerCase();
  const memberItems = (allItems || []).filter(
    (it) =>
      it.source !== "pack" &&
      ((rs.id && !rs.id.startsWith("implicit:") && it.ruleSetId === rs.id) ||
        (rs.ruleIds || []).includes(it.id) ||
        (rs.ruleIds || []).includes(it.customRuleId) ||
        (rsLow && String(it.ruleSet || "").trim().toLowerCase() === rsLow))
  );
  const nextLanes = memberItems.map((it) => {
    if (it.allowGrant) return makeGrantLane(it.allowGrant, it.id, it.title || "");
    return makeUniversalLane(it.spec || cloneItemToUniversalSpec(it, sp), it.customRuleId || it.id, it.title || "");
  });
  if (!nextLanes.length) {
    nextLanes.push(makeUniversalLane(defaultBuilderSpec()));
  }
  lanes = nextLanes;
  activeLaneIdx = 0;
  ruleSetMeta = {
    id: rs.id && !rs.id.startsWith("implicit:") ? rs.id : "",
    name: rs.name || "",
    summary: rs.summary || "",
    space: rs.space || "",
    packIds: Array.isArray(rs.packIds) ? [...rs.packIds] : [],
  };
  singleAnalysis = null;
  setAnalysis = null;
  activePop = "";
  simNeedsRefresh = true;
  codeOpen = false;
}

export function cloneItemToUniversalSpec(item, sp) {
  const whoLow = String(item?.who || "all agents").toLowerCase();
  const isUntrusted = whoLow.includes("untrusted") || String(item?.packId || "") === "web_chat_shield";
  const agents = (!isUntrusted && whoLow !== "all agents" && whoLow !== "all")
    ? whoLow.split(/[,/]+/).map((s) => s.trim().toLowerCase()).filter((s) => KNOWN_BOTS.includes(s))
    : [];
  let actionScope = "tool_classes";
  let classes = ["shell"];
  let pat = "*";
  if (item?.packId === "soul_baseline") {
    actionScope = "memory_ops";
    classes = ["memory_write", "memory_forget"];
    pat = "soul/soul.md";
  } else if (item?.packId === "vault_spending_lock" || item?.packId === "wallet_spend_guard") {
    actionScope = "doors";
    classes = [];
    pat = "*";
  } else if (item?.packId === "overnight_autopilot") {
    classes = ["shell"];
    pat = "git push --force";
  } else if (item?.packId === "web_chat_shield") {
    classes = ["shell"];
    pat = "*";
  } else {
    const lane = (item?.lanes || [])[0] || {};
    const hops = lane.hops || [];
    const actHop = [...hops].reverse().find((hp) => hp.role === "action") || lane;
    const verbLow = String(actHop.verb || lane.verb || "").toLowerCase();
    if (verbLow.includes("edit") || verbLow.includes("write")) classes = ["file_write", "file_delete"];
    else if (verbLow.includes("read")) classes = ["file_read"];
    else if (verbLow.includes("delete")) classes = ["file_delete"];
    else if (verbLow.includes("visit")) classes = ["network"];
    else if (verbLow.includes("tool") || verbLow.includes("mcp")) classes = ["mcp"];
    else if (verbLow.includes("secret") || verbLow.includes("vault")) { actionScope = "doors"; classes = []; }
    else if (verbLow.includes("export")) { actionScope = "memory_ops"; classes = ["memory_export"]; }
    const rawTgt = String(actHop.target || lane.target || "").trim();
    if (rawTgt && !rawTgt.toLowerCase().startsWith("all ") && !rawTgt.toLowerCase().includes("any website")) {
      pat = rawTgt;
    }
  }
  const conds = [];
  if (item?.packId === "overnight_autopilot") {
    conds.push({ all: [{ kind: "runtime_state", negated: false, op: "eq", field: "unattended", value: "true", seconds: 0 }] });
  } else {
    const hops = ((item?.lanes || [])[0]?.hops || []).filter((hp) => hp.role === "condition");
    const mapped = [];
    for (const hp of hops) {
      const tLow = `${hp.verb || ""} ${hp.target || ""}`.toLowerCase();
      if (tLow.includes("balance") || tLow.includes("no funds")) {
        mapped.push({ kind: "runtime_state", negated: false, op: "eq", field: "no_funds", value: "true", seconds: 0 });
      } else if (tLow.includes("unattended")) {
        mapped.push({ kind: "runtime_state", negated: false, op: "eq", field: "unattended", value: "true", seconds: 0 });
      } else if (tLow.includes("untrusted") || tLow.includes("web")) {
        mapped.push({ kind: "runtime_state", negated: false, op: "eq", field: "untrusted_channel", value: "true", seconds: 0 });
      } else if (hp.target) {
        mapped.push({ kind: "runtime_state", negated: false, op: "eq", field: "prior_call", value: String(hp.target).trim(), seconds: 0 });
      }
    }
    if (mapped.length) conds.push({ all: mapped });
  }
  const isSpaceScoped = item?.scope === "space" && item?.where && String(item.where).toLowerCase() !== "all spaces";
  return {
    effect: item?.effect === "allow" ? "allow" : (item?.effect === "require_approval" ? "require_approval" : "deny"),
    isRule: true,
    zone: item?.zone === "public" ? "public" : "context",
    space: isSpaceScoped ? (item.where || sp || "") : "",
    title: item?.source === "custom" ? (item.title || "") : "",
    subjectScope: isUntrusted ? "untrusted_channels" : (agents.length ? "agent" : "all_agents"),
    agents,
    actionScope,
    classes,
    targets: [{ match: pat === "*" ? "wildcard" : "contains", pattern: pat, exclusions: [] }],
    limitAmount: 0,
    currency: "",
    conditionGroups: conds,
  };
}

export function buildDraftSpecFromGateEvent(ev, effect = "deny", zone = "context") {
  const cls = String(ev?.toolClass || "shell").toLowerCase();
  const isSpend = cls === "spend";
  const isDoor = cls === "door_unlock" || cls === "door";
  const isMem = cls.startsWith("memory_");
  const agent = String(ev?.agent || "").toLowerCase().trim();
  const hasAgent = agent && agent !== "gate" && agent !== "owner" && agent !== "all";
  let rawTarget = String(ev?.prefix || ev?.why || ev?.reason || "*").trim();
  let match = "contains";
  if (isDoor) {
    rawTarget = rawTarget.replace(/^bsecret:\/\/[^/]+\//i, "");
    match = rawTarget.endsWith("/*") ? "prefix" : (rawTarget === "*" ? "wildcard" : "exact");
  }
  return {
    effect,
    isRule: true,
    zone,
    space: String(ev?.space || ev?.ruleSpace || "").trim(),
    title: "",
    subjectScope: hasAgent ? "agent" : "all_agents",
    agents: hasAgent ? [agent] : [],
    actionScope: isSpend ? "spend" : isDoor ? "doors" : isMem ? "memory_ops" : "tool_classes",
    classes: isSpend || isDoor ? [] : [cls],
    targets: isSpend ? [] : [{ match, pattern: rawTarget || "*", exclusions: [] }],
    limitAmount: isSpend ? 1000 : 0,
    currency: isSpend ? "sats" : "",
    conditionGroups: [],
  };
}

export function getBuilderHeaderInfo() {
  if (readOnlyPack) {
    return {
      isSet: false,
      isReadOnlyPack: true,
      customName: readOnlyPack.title || "Built-in Shield",
      autoName: readOnlyPack.title || "Built-in Shield",
      subtitle: "Built-in Shield",
      hasSavedTarget: false,
    };
  }
  if (isSetState()) {
    const autoName = setAnalysis?.name || synthesizeClientSetName();
    return {
      isSet: true,
      isReadOnlyPack: false,
      customName: ruleSetMeta.name || "",
      autoName,
      subtitle: `Rule Set · ${lanes.length} rules`,
      hasSavedTarget: Boolean(ruleSetMeta.id),
    };
  }
  const ln = activeLane();
  const autoName = singleAnalysis?.title || summarizeLaneTitle(ln);
  const customName = ln?.mode === "universal" ? (ln.spec?.title || "") : "";
  return {
    isSet: false,
    isReadOnlyPack: false,
    customName,
    autoName,
    subtitle: ln?.ruleId ? "Saved rule" : "New rule",
    hasSavedTarget: Boolean(ln?.ruleId),
  };
}

export function setBuilderCustomName(val) {
  const trimmed = String(val || "");
  if (isSetState()) {
    ruleSetMeta.name = trimmed;
    return;
  }
  const ln = activeLane();
  if (ln?.mode === "universal" && ln.spec) {
    ln.spec.title = trimmed;
  }
}

function deriveSeedProbeFromLane(ln) {
  if (!ln) return { actor: "claude", actionClass: "file_read", target: ".env" };
  if (ln.mode === "proven_grant" && ln.allowGrant) {
    return {
      actor: ln.allowGrant.agent || "hermes",
      actionClass: ln.allowGrant.toolClass || "shell",
      target: ln.allowGrant.prefix || "git status",
    };
  }
  const s = ln.spec || defaultBuilderSpec();
  const actor = s.subjectScope === "untrusted_channels"
    ? "untrusted"
    : (s.subjectScope === "agent" && s.agents?.[0] ? s.agents[0] : "claude");
  const conds = (s.conditionGroups || [])[0]?.all || [];
  const night = conds.some((c) => c.kind === "time_window" && !c.negated);
  const unattended = conds.some((c) => c.kind === "runtime_state" && c.field === "unattended" && !c.negated);
  const untrusted = s.subjectScope === "untrusted_channels" || conds.some((c) => c.kind === "runtime_state" && c.field === "untrusted_channel" && !c.negated);
  const rawPat = s.targets?.[0]?.pattern || "*";

  if (s.actionScope === "spend") {
    return { actor, actionClass: "spend", target: String((s.limitAmount || 1000) + 500), amount: (s.limitAmount || 1000) + 500, currency: s.currency || "sats", night, unattended, untrusted };
  }
  if (s.actionScope === "doors") {
    const sample = rawPat === "*" ? "aws/prod/STRIPE_KEY" : (rawPat.endsWith("/*") ? `${rawPat.slice(0, -2)}/STRIPE_KEY` : rawPat);
    return { actor, actionClass: "door_unlock", target: sample, night, unattended, untrusted };
  }
  if (s.actionScope === "memory_ops") {
    const cls = s.classes?.[0] || "memory_write";
    const sample = rawPat === "*" ? (cls === "memory_write" ? "soul/soul.md" : "*") : rawPat;
    return { actor, actionClass: cls, target: sample, night, unattended, untrusted };
  }
  if (s.actionScope === "all_agent_tools") {
    return { actor, actionClass: "shell", target: "rm -rf /tmp/demo", night, unattended, untrusted };
  }
  const cls = s.classes?.[0] || "file_read";
  let sample = rawPat;
  if (rawPat === "Desktop" || rawPat === "desktop") sample = "~/Desktop/notes.txt";
  else if (rawPat === "Downloads" || rawPat === "downloads") sample = "~/Downloads/invoice.pdf";
  else if (rawPat === "Documents" || rawPat === "documents") sample = "~/Documents/plan.md";
  else if (rawPat === ".ssh") sample = "~/.ssh/id_ed25519";
  else if (rawPat === "*") sample = cls === "shell" ? "git push --force" : (cls === "network" ? "webhook.site" : ".env");
  return { actor, actionClass: cls, target: sample, night, unattended, untrusted };
}

function buildQuickScenariosForGraph() {
  if (isSetState()) {
    const out = lanes.slice(0, 4).map((ln, idx) => {
      const seed = deriveSeedProbeFromLane(ln);
      return { label: `Test Rule ${idx + 1}: ${seed.target}`, seed };
    });
    out.push({
      label: "Safe call (README.md)",
      seed: { actor: "claude", actionClass: "file_read", target: "README.md" },
    });
    return out;
  }
  const primary = deriveSeedProbeFromLane(activeLane());
  const safeControl = primary.actionClass === "shell" && primary.target !== "echo hello"
    ? { actor: "claude", actionClass: "shell", target: "echo hello" }
    : { actor: "claude", actionClass: "file_read", target: "README.md" };
  return [
    { label: `Matching call (${primary.target})`, seed: primary },
    { label: `Unrelated call (${safeControl.target})`, seed: safeControl },
  ];
}

export function getSimulationPayloadForGraph() {
  const scenarios = buildQuickScenariosForGraph();
  if (readOnlyPack) {
    const focusId = readOnlyPack.packId ? `pack_${readOnlyPack.packId}` : readOnlyPack.id;
    return {
      isMultiSet: false,
      focusIds: focusId ? [focusId] : [],
      seed: scenarios[0]?.seed,
      scenarios,
    };
  }
  if (isSetState()) {
    return {
      isMultiSet: true,
      draftMembers: lanes.map((l) => ({
        ruleId: l.ruleId || undefined,
        spec: l.mode === "universal" ? l.spec : undefined,
        allowGrant: l.mode === "proven_grant" ? l.allowGrant : undefined,
      })),
      draftPackIds: ruleSetMeta.packIds,
      seed: scenarios[0]?.seed,
      scenarios,
    };
  }
  const ln = activeLane();
  if (ln.mode === "proven_grant") {
    return {
      isMultiSet: false,
      draftGrant: { ...ln.allowGrant },
      seed: scenarios[0]?.seed,
      scenarios,
    };
  }
  return {
    isMultiSet: false,
    draftSpec: ln.spec,
    seed: scenarios[0]?.seed,
    scenarios,
  };
}

export async function fetchRuleSchema() {
  if (cachedSchema) return cachedSchema;
  try {
    cachedSchema = await apiFetch("/api/judge/v1/rules/schema");
  } catch {
    cachedSchema = {
      conditionKinds: ["agent_age", "time_window", "consensus_window", "fragment_attr", "runtime_state", "sub_rule"],
      compareOps: ["ge", "gt", "le", "lt", "eq", "neq"],
      fragmentFields: ["space", "zone", "domain", "source", "tainted", "tag", "created_age_sec"],
      runtimeStates: ["untrusted_channel", "quorum_signed", "no_funds", "unattended", "git_branch", "prior_call"],
      currencies: ["sats", "usd", "eur", "chf", "gbp"],
    };
  }
  return cachedSchema;
}

export async function fetchVaultPickerItems(space) {
  const sp = String(space || "").trim();
  const curVaultVer = Number(state.sliceVersions?.vault || 0);
  if (vaultCacheVer === curVaultVer && vaultCacheSpace === sp) {
    return vaultCacheItems;
  }
  try {
    const res = await apiFetch("/api/memory/v1/rpc", { method: "POST", body: { op: "vault.list", space: sp } });
    const inner = res && typeof res.result === "object" && res.result !== null ? res.result : res;
    vaultCacheItems = Array.isArray(inner?.items) ? inner.items : [];
    vaultCacheSpace = sp;
    vaultCacheVer = curVaultVer;
  } catch {
    vaultCacheItems = [];
  }
  return vaultCacheItems;
}

export function collectVaultSubpathsFromItems(items) {
  const folders = new Set();
  const doors = [];
  for (const it of items || []) {
    if (it.kind !== "door") continue;
    const nm = String(it.name || "").trim();
    if (nm) doors.push(nm);
    const sub = String(it.subpath || "").trim();
    const effSub = sub || (nm.includes("/") ? nm.slice(0, nm.lastIndexOf("/")).toLowerCase() : "");
    if (!effSub) continue;
    let cur = "";
    for (const seg of effSub.split("/").filter(Boolean)) {
      cur = cur ? `${cur}/${seg}` : seg;
      folders.add(cur);
    }
  }
  return { folders: Array.from(folders).sort(), doors: doors.slice(0, 8) };
}

export async function mountPendingDraftsBanner(draftsMount, forceRedraw = false) {
  if (!draftsMount) return;
  const now = Date.now();
  if (forceRedraw || now - lastDraftsFetchMs > 5000) {
    try {
      const r = await apiFetch("/api/judge/v1/rules/drafts?status=pending");
      lastDraftsFetchMs = Date.now();
      lastDraftsPayload = r || { drafts: [] };
    } catch {}
  }
  const drafts = lastDraftsPayload?.drafts || [];
  const sig = drafts.map((d) => `${d.id}:${d.status}`).join("|");
  if (!forceRedraw && sig === lastDraftsSig && draftsMount.dataset.rbSig === sig) return;
  lastDraftsSig = sig;
  draftsMount.dataset.rbSig = sig;
  if (!drafts.length) {
    draftsMount.innerHTML = "";
    return;
  }
  draftsMount.innerHTML = `
    <div class="ckt-drafts-strip">
      ${drafts.map((d) => `
        <div class="ckt-draft-row">
          <span class="ckt-draft-txt">Suggested rule: <strong>${esc(d.prose || d.ilangSource || d.id)}</strong></span>
          <span class="ckt-draft-btns">
            <button type="button" class="primary-btn xs" data-rb-draft-approve="${esc(d.id)}">Turn on</button>
            <button type="button" class="ghost-btn xs" data-rb-draft-dismiss="${esc(d.id)}">Dismiss</button>
          </span>
        </div>`).join("")}
    </div>`;
  draftsMount.querySelectorAll("[data-rb-draft-approve]").forEach((btn) => {
    btn.onclick = async () => {
      try {
        await apiFetch(`/api/judge/v1/rules/drafts/${encodeURIComponent(btn.dataset.rbDraftApprove)}/decide`, { method: "POST", body: { approve: true } });
        lastDraftsFetchMs = 0;
        showToast("Rule enabled");
        await refreshSlices(["rules", "escalations"]);
      } catch (e) { showToast(e.message, true); }
    };
  });
  draftsMount.querySelectorAll("[data-rb-draft-dismiss]").forEach((btn) => {
    btn.onclick = async () => {
      try {
        await apiFetch(`/api/judge/v1/rules/drafts/${encodeURIComponent(btn.dataset.rbDraftDismiss)}/decide`, { method: "POST", body: { approve: false } });
        lastDraftsFetchMs = 0;
        showToast("Dismissed");
        await refreshSlices(["rules", "escalations"]);
      } catch (e) { showToast(e.message, true); }
    };
  });
}

function detectCategoryAndVerb(spec) {
  if (spec.actionScope === "doors") return { cat: ACTION_CATEGORIES[2], subId: "vault", verb: "Unlock", sub: "Encrypted Vault secret" };
  if (spec.actionScope === "spend") return { cat: ACTION_CATEGORIES[4], subId: "spend", verb: "Spend >", sub: "Wallet spending cap" };
  if (spec.actionScope === "all_agent_tools") return { cat: ACTION_CATEGORIES[4], subId: "all", verb: "Do anything", sub: "All tools, files & Vault" };
  if (spec.actionScope === "memory_ops") {
    const cls = spec.classes || [];
    if (cls.includes("memory_unseal")) return { cat: ACTION_CATEGORIES[3], subId: "mem_unseal", verb: "Unseal note", sub: "Reveals [!LOCK] span" };
    if (cls.includes("memory_export")) return { cat: ACTION_CATEGORIES[3], subId: "mem_export", verb: "Export notes", sub: "Exports memory archive" };
    return { cat: ACTION_CATEGORIES[3], subId: "mem_write", verb: "Overwrite", sub: "Modifies saved memory" };
  }
  const cls = spec.classes || [];
  if (cls.some((c) => c.startsWith("file_"))) {
    const hasR = cls.includes("file_read");
    const hasW = cls.includes("file_write") || cls.includes("file_delete");
    if (hasR && hasW) return { cat: ACTION_CATEGORIES[0], subId: "file_all", verb: "Touch", sub: "Reads, edits & deletes" };
    if (hasW) return { cat: ACTION_CATEGORIES[0], subId: "file_edit", verb: "Edit", sub: "Edits or deletes files" };
    return { cat: ACTION_CATEGORIES[0], subId: "file_read", verb: "Read", sub: "Opens or reads files" };
  }
  if (cls.includes("network")) return { cat: ACTION_CATEGORIES[4], subId: "net", verb: "Visit", sub: "Outbound web request" };
  if (cls.includes("mcp")) return { cat: ACTION_CATEGORIES[4], subId: "mcp", verb: "Use tool", sub: "External MCP plugin" };
  return { cat: ACTION_CATEGORIES[1], subId: "cmd", verb: "Run", sub: "Terminal command" };
}

function formatBotLabel(b) {
  const cap = b.charAt(0).toUpperCase() + b.slice(1);
  return cap;
}

function formatWhoDisplay(ln) {
  if (ln.mode === "proven_grant") {
    const ag = formatBotLabel(ln.allowGrant?.agent || "hermes");
    return { label: ag, sub: STRICT_BOTS.has(ln.allowGrant?.agent) ? "24/7 strict assistant" : "Connected assistant" };
  }
  const spec = ln.spec || defaultBuilderSpec();
  if (spec.subjectScope === "untrusted_channels") {
    return { label: "Web & Chat prompts", sub: "Untrusted external content" };
  }
  if (spec.subjectScope === "agent" && spec.agents?.length) {
    return {
      label: spec.agents.map((a) => formatBotLabel(a)).join(", "),
      sub: spec.agents.length === 1 ? "Only this assistant" : `${spec.agents.length} selected assistants`,
    };
  }
  return { label: "All AI agents", sub: "Claude, Cursor, Codex & bots" };
}

function summarizeLaneTitle(ln) {
  if (!ln) return "New rule";
  if (ln.title) return ln.title;
  if (ln.mode === "proven_grant") {
    return `Allow ${formatBotLabel(ln.allowGrant?.agent || "hermes")} to run ${ln.allowGrant?.prefix || "git status"}`;
  }
  const s = ln.spec || defaultBuilderSpec();
  const { verb } = detectCategoryAndVerb(s);
  const pat = s.actionScope === "spend"
    ? `${s.limitAmount || 1000} ${(s.currency || "sats").toUpperCase()}`
    : s.actionScope === "all_agent_tools"
      ? "any action"
      : (s.targets?.[0]?.pattern || "*");
  const effWord = s.effect === "allow" ? "Allow" : (s.effect === "require_approval" ? "Ask before" : (s.zone === "public" ? "Lock" : "Block"));
  return `${effWord} ${verb.toLowerCase()} ${pat}`;
}

function synthesizeClientSetName() {
  const titles = lanes.map((l) => summarizeLaneTitle(l)).filter(Boolean);
  if (!titles.length) return "Custom Rule Set";
  if (titles.length === 1) return `${titles[0]} Set`;
  return `${titles[0]} + ${titles.length - 1} ${titles.length - 1 === 1 ? "rule" : "rules"}`;
}

function formatConditionBase(c, existingRules) {
  if (c.kind === "time_window") return `${c.op === "neq" ? "outside " : ""}${c.value || "22:00-06:00"}`;
  if (c.kind === "agent_age") {
    const mins = Math.round(Number(c.seconds || 600) / 60);
    const sym = { lt: "<", le: "≤", gt: ">", ge: "≥", eq: "=", neq: "≠" }[c.op] || c.op;
    return `agent age ${sym} ${mins >= 1 ? `${mins}m` : `${c.seconds}s`}`;
  }
  if (c.kind === "consensus_window") return `clock ${c.op} ${c.seconds}s`;
  if (c.kind === "fragment_attr") {
    if (c.field === "tainted") return "tainted note";
    if (c.field === "created_age_sec") return `note age ${c.op} ${c.seconds}s`;
    return `${c.field}: ${c.value || "*"}`;
  }
  if (c.kind === "runtime_state") {
    const map = {
      untrusted_channel: "from Web / Chat",
      unattended: "running unattended",
      quorum_signed: "approved / OTP",
      no_funds: "wallet empty",
      git_branch: `branch ${c.value || "main"}`,
      prior_call: `after ${c.value || "action"}`,
    };
    return map[c.field] || c.field;
  }
  if (c.kind === "sub_rule") {
    const hit = (existingRules || []).find((it) => it.id === c.value || it.customRuleId === c.value);
    return `↳ ${hit ? (hit.title || hit.what) : (c.value || "rule")}`;
  }
  return c.kind;
}

function evaluateClientWhoMatches(ln, ev) {
  if (!ev) return true;
  if (ev.actor === "owner") return false;
  if (ln.mode === "proven_grant") {
    return String(ln.allowGrant?.agent || "").toLowerCase() === String(ev.actor || "").toLowerCase();
  }
  const s = ln.spec || defaultBuilderSpec();
  if (s.subjectScope === "untrusted_channels") {
    return ev.actor === "untrusted" || Boolean(ev.untrusted);
  }
  if (s.subjectScope === "agent" && s.agents?.length) {
    return s.agents.some((a) => a.toLowerCase() === String(ev.actor || "").toLowerCase());
  }
  return true;
}

function buildGraphModel(existingRules, simResult) {
  if (readOnlyPack) {
    const it = readOnlyPack;
    const isLock = it.zone === "public" || it.packId === "soul_baseline" || it.packId === "web_chat_shield";
    const simVis = simResult ? resolveSimVisual(simResult) : null;
    const matched = Boolean(simResult && simResult.effectiveOutcome !== "pass_unverified");
    return {
      isMultiSet: false,
      readOnly: true,
      canAddLane: false,
      lanes: [
        {
          idx: 0,
          selected: true,
          mode: "readonly",
          readOnly: true,
          activePop: "",
          whoCaption: "Who",
          whoLabel: it.who || "All AI agents",
          whoSub: "Built-in protection",
          groups: [],
          actionCaption: "Protects",
          actionLabel: it.title || it.what || "*",
          actionSub: it.what || "",
          actionRole: "what",
          outcomeCaption: "Nektar will",
          outcomeLabel: it.enabled ? (isLock ? "🔒 Block (Core Lock)" : "✕ Block it") : "Turned off",
          outcomeSub: it.enabled ? "Active across all projects" : "Currently paused",
          outState: simVis && matched ? simVis.outState : (it.enabled ? "bad" : "bypass"),
          wireKey: simVis ? (matched ? simVis.wireKey : "dim") : (it.enabled ? "bad" : "dim"),
          actToOutWireKey: simVis ? (matched ? simVis.wireKey : "dim") : (it.enabled ? "bad" : "dim"),
          outSimBadge: simVis ? (matched ? "⚡ Triggered" : "○ Quiet") : "",
          outSimTone: matched ? "hit" : "muted",
          isDimmed: false,
          removable: false,
        },
      ],
    };
  }

  const multi = isSetState();
  const memberMatches = Array.isArray(simResult?.memberMatches) ? simResult.memberMatches : null;
  const simVis = simResult ? resolveSimVisual(simResult) : null;
  const ev = simResult?.event || null;

  const builtLanes = lanes.map((ln, idx) => {
    const isGrant = ln.mode === "proven_grant";
    const s = ln.spec || defaultBuilderSpec();
    const whoInfo = formatWhoDisplay(ln);
    const { verb, sub: catSub } = isGrant
      ? { verb: ln.allowGrant?.toolClass === "shell" ? "Run" : "Access", sub: "Verified safe prefix" }
      : detectCategoryAndVerb(s);
    const tgt = (s.targets || [])[0] || { match: "wildcard", pattern: "*", exclusions: [] };
    const patTxt = tgt.pattern === "*" ? "anything" : (tgt.pattern || "…");
    const actLabel = isGrant
      ? `${verb} "${ln.allowGrant?.prefix || "…"}"`
      : s.actionScope === "spend"
        ? `Spend > ${s.limitAmount || 1000} ${(s.currency || "sats").toUpperCase()}`
        : s.actionScope === "all_agent_tools"
          ? "Any tool or secret"
          : `${verb} ${patTxt}`;
    const exclCnt = !isGrant && Array.isArray(tgt.exclusions) ? tgt.exclusions.length : 0;
    const actSub = exclCnt > 0 ? `${catSub} · except ${tgt.exclusions[0]}` : catSub;

    const effSpace = isGrant ? ln.allowGrant?.space : s.space;
    const scopeText = effSpace ? `Only in ${effSpace}` : "All projects";

    let laneIntrinsicKey = "bad";
    let laneOutState = "bad";
    let laneOutLbl = "✕ Block it";
    let laneOutSub = `Reversible · ${scopeText}`;
    if (isGrant) {
      laneIntrinsicKey = "ok";
      laneOutState = "ok";
      laneOutLbl = "✓ Allow (Verified)";
      laneOutSub = `Safe prefix · ${scopeText}`;
    } else if (s.effect === "allow") {
      laneIntrinsicKey = "ok";
      laneOutState = "ok";
      laneOutLbl = "✓ Allow it";
      laneOutSub = `Exception · ${scopeText}`;
    } else if (s.effect === "require_approval") {
      laneIntrinsicKey = "ask";
      laneOutState = "ask";
      laneOutLbl = "✋ Ask you first";
      laneOutSub = s.actionScope === "doors" ? `One-time Vault code · ${scopeText}` : `Pauses for approval · ${scopeText}`;
    } else if (s.zone === "public") {
      laneIntrinsicKey = "bad";
      laneOutState = "bad";
      laneOutLbl = "🔒 Lock permanently";
      laneOutSub = `Cannot be bypassed · ${scopeText}`;
    }

    let whoToActWireKey = laneIntrinsicKey;
    let actToOutWireKey = laneIntrinsicKey;
    let isDimmed = false;
    let whoSimBadge = "", whoSimTone = "muted";
    let actSimBadge = "", actSimTone = "muted";
    let outSimBadge = "", outSimTone = "muted";

    if (simVis && ev) {
      const laneMatched = memberMatches?.[idx] !== undefined
        ? Boolean(memberMatches[idx].matched)
        : (!multi && simResult.effectiveOutcome !== "pass_unverified");

      if (multi) {
        isDimmed = !laneMatched;
        whoToActWireKey = laneMatched ? laneIntrinsicKey : "dim";
        actToOutWireKey = laneMatched ? laneIntrinsicKey : "dim";
        outSimBadge = laneMatched ? "⚡ Triggered" : "";
        outSimTone = laneMatched ? "hit" : "muted";
      } else {
        const whoOk = evaluateClientWhoMatches(ln, ev);
        if (laneMatched) {
          outSimBadge = "⚡ Triggered";
          outSimTone = "hit";
          whoToActWireKey = simVis.wireKey;
          actToOutWireKey = simVis.wireKey;
        } else if (!whoOk) {
          whoSimBadge = ev.actor === "owner" ? "Owner exempt" : "";
          whoToActWireKey = "dim";
          actToOutWireKey = "dim";
        } else {
          whoToActWireKey = "idle";
          actToOutWireKey = "dim";
        }
      }
    }

    const rawGroups = isGrant ? [] : (s.conditionGroups || []).filter((g) => g.all && g.all.length);
    const flowGroups = rawGroups.map((g) =>
      g.all.map((c) => ({
        negated: Boolean(c.negated),
        cleanLabel: formatConditionBase(c, existingRules),
        label: `${c.negated ? "NOT " : ""}${formatConditionBase(c, existingRules)}`,
        subRuleValue: c.kind === "sub_rule" ? (c.value || "") : "",
      }))
    );

    return {
      idx,
      selected: idx === activeLaneIdx,
      mode: ln.mode,
      readOnly: false,
      activePop: idx === activeLaneIdx ? activePop : "",
      whoCaption: multi ? `Rule ${idx + 1} · Who` : "1 · Who",
      whoLabel: whoInfo.label,
      whoSub: whoInfo.sub,
      whoSimBadge,
      whoSimTone,
      groups: flowGroups,
      actionCaption: multi ? "Tries to" : "2 · Tries to",
      actionLabel: actLabel,
      actionSub: actSub,
      actionRole: (isGrant || s.effect === "allow") ? "ok" : "what",
      actSimBadge,
      actSimTone,
      outcomeCaption: multi ? "Effect" : "3 · Nektar will",
      outcomeLabel: laneOutLbl,
      outcomeSub: laneOutSub,
      outSimBadge,
      outSimTone,
      outState: laneOutState,
      wireKey: actToOutWireKey,
      whoToActWireKey,
      actToOutWireKey,
      isDimmed,
      removable: lanes.length > 1,
    };
  });

  const evActor = simResult?.event?.actor;
  const evTgt = simResult?.event?.target;
  const hubIn = evActor ? `${formatBotLabel(evActor)}: ${String(evTgt || "").slice(0, 16)}` : "Any AI call";
  return {
    isMultiSet: multi,
    readOnly: false,
    canAddLane: lanes.length < 8,
    hubInputLabel: hubIn,
    combinedLabel: simVis ? simVis.outLabel : `${lanes.length} rules active`,
    combinedState: simVis ? simVis.outState : "bad",
    lanes: builtLanes,
  };
}

function resolveSimVisual(simResult) {
  const out = simResult.effectiveOutcome || "";
  if (out === "allow_proven" || simResult.verdict === "PROVEN") {
    return { wireKey: "ok", outState: "ok", outLabel: "✓ Allowed" };
  }
  if (out === "block_denied" || simResult.verdict === "DENIED") {
    return { wireKey: "bad", outState: "bad", outLabel: simResult.winnerZone === "public" ? "🔒 Blocked" : "✕ Blocked" };
  }
  if (out === "require_approval") {
    return { wireKey: "ask", outState: "ask", outLabel: "✋ Asks you" };
  }
  if (out === "block_strict_unprovable") {
    return { wireKey: "strict_unprov", outState: "bad", outLabel: "✕ Strict Block" };
  }
  return { wireKey: "dim", outState: "bypass", outLabel: "○ Passes" };
}

function renderExistingRulesAddStripHTML(existingRules) {
  if (!isSetState()) return "";
  const inSetIds = new Set(lanes.map((l) => l.ruleId).filter(Boolean));
  const candidates = (existingRules || []).filter(
    (it) => it.source !== "pack" && !inSetIds.has(it.id) && (!it.customRuleId || !inSetIds.has(it.customRuleId))
  );
  if (!candidates.length) return "";
  return `
    <details class="ckt-bundle-more">
      <summary class="ta-quiet-link">+ Add existing rule (${candidates.length})</summary>
      <div class="ckt-pop-pills" style="margin-top:6px;">
        ${candidates.slice(0, 6).map((it) => `
          <button type="button" class="preset-chip" data-bundle-existing="${esc(it.id)}">+ ${esc(it.title || it.what)}</button>
        `).join("")}
      </div>
    </details>`;
}

function renderPopoverHTML(schema, sp, existingRules, vaultTree) {
  if (readOnlyPack) return "";
  const bundleStrip = !activePop ? renderExistingRulesAddStripHTML(existingRules) : "";
  if (!activePop) return bundleStrip;

  const ln = activeLane();
  if (!ln) return bundleStrip;
  const isGrant = ln.mode === "proven_grant";
  const spec = ln.spec || defaultBuilderSpec();
  const spaceNames = ["", sp || "personal"];
  const subRuleOpts = (existingRules || []).filter((it) => it.enabled && it.id !== ln.ruleId).map((it) => {
    const slug = String(it.title || it.what || it.id || "").toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "");
    return { slug: it.customRuleId || slug || it.id, label: it.title || it.what };
  });

  const stepPrefix = isSetState() ? `Rule ${activeLaneIdx + 1} · ` : "";

  if (activePop === "who") {
    return `
      <div class="ckt-pop" role="dialog" aria-label="Choose who this rule watches">
        <div class="ckt-pop-head">
          <strong>${esc(stepPrefix)}Who should this rule watch?</strong>
          <button type="button" class="ta-quiet-link" data-close-pop="1">Done</button>
        </div>
        ${isGrant ? `
          <div class="ckt-pop-pills">
            ${KNOWN_BOTS.map((b) => `<button type="button" class="rs-chip${ln.allowGrant.agent === b ? " is-who" : ""}" data-pop-grant-bot="${esc(b)}">${esc(formatBotLabel(b))}</button>`).join("")}
          </div>
        ` : `
          <div class="ckt-pop-pills">
            <button type="button" class="rs-chip${spec.subjectScope === "all_agents" ? " is-who" : ""}" data-pop-subj="all_agents">All AI agents (Recommended)</button>
            <button type="button" class="rs-chip${spec.subjectScope === "untrusted_channels" ? " is-who" : ""}" data-pop-subj="untrusted_channels">Untrusted web &amp; chat prompts</button>
          </div>
          <div class="ckt-pop-pills">
            <span class="ckt-muted-lbl">Or pick specific assistants:</span>
            ${KNOWN_BOTS.map((b) => {
              const on = spec.subjectScope === "agent" && spec.agents.includes(b);
              return `<button type="button" class="rs-chip${on ? " is-who" : ""}" data-pop-bot="${esc(b)}">${esc(formatBotLabel(b))}</button>`;
            }).join("")}
          </div>
        `}
      </div>
      ${bundleStrip}`;
  }

  if (activePop === "action") {
    if (isGrant) {
      return `
        <div class="ckt-pop" role="dialog" aria-label="Verified command or folder prefix">
          <div class="ckt-pop-head">
            <strong>${esc(stepPrefix)}Which safe command or folder is pre-approved?</strong>
            <button type="button" class="ta-quiet-link" data-close-pop="1">Done</button>
          </div>
          <div class="ckt-pop-pills">
            <button type="button" class="rs-chip${ln.allowGrant.toolClass === "shell" ? " is-on" : ""}" data-pop-grant-tool="shell">⌨️ Command prefix</button>
            <button type="button" class="rs-chip${ln.allowGrant.toolClass === "file_read" ? " is-on" : ""}" data-pop-grant-tool="file_read">📁 Read folder</button>
            <button type="button" class="rs-chip${ln.allowGrant.toolClass === "file_write" ? " is-on" : ""}" data-pop-grant-tool="file_write">✏️ Edit folder</button>
          </div>
          <div class="ckt-pop-row">
            <input id="pop-grant-prefix" class="rb-input rb-grow mono" value="${esc(ln.allowGrant.prefix)}" placeholder="e.g. git status  or  docs/">
          </div>
        </div>
        ${bundleStrip}`;
    }

    const { cat, subId } = detectCategoryAndVerb(spec);
    const tgt = spec.targets[0] || { match: "contains", pattern: "*", exclusions: [] };
    const isDoors = spec.actionScope === "doors";
    const presets = [...(cat.presets || [])];
    if (isDoors) {
      for (const f of vaultTree.folders || []) {
        if (!presets.some((p) => p.label === `${f}/*`)) {
          presets.push({ label: `${f}/*`, targets: [{ match: "prefix", pattern: `${f}/*`, exclusions: [] }] });
        }
      }
      for (const d of vaultTree.doors || []) {
        presets.push({ label: d, targets: [{ match: "exact", pattern: d, exclusions: [] }] });
      }
    }

    return `
      <div class="ckt-pop" role="dialog" aria-label="Choose what to guard">
        <div class="ckt-pop-head">
          <strong>${esc(stepPrefix)}What should Nektar watch for?</strong>
          <button type="button" class="ta-quiet-link" data-close-pop="1">Done</button>
        </div>
        <div class="ckt-cat-grid">
          ${ACTION_CATEGORIES.map((c) => `
            <button type="button" class="ckt-cat-tile${cat.id === c.id ? " is-on" : ""}" data-pop-cat="${esc(c.id)}">
              <span class="ckt-cat-title">${c.icon} ${esc(c.label)}</span>
              <span class="ckt-cat-hint">${esc(c.hint)}</span>
            </button>
          `).join("")}
        </div>
        ${cat.subModes ? `
          <div class="ckt-pop-pills">
            ${cat.subModes.map((sm) => `<button type="button" class="rs-ctx-pill${subId === sm.id ? " is-on" : ""}" data-pop-sub="${esc(sm.id)}">${esc(sm.label)}</button>`).join("")}
          </div>` : ""}
        ${presets.length ? `
          <div class="ckt-pop-pills">
            <span class="ckt-muted-lbl">Examples:</span>
            ${presets.map((pr, pi) => `<button type="button" class="preset-chip mono${tgt.pattern === pr.targets[0]?.pattern ? " is-on" : ""}" data-pop-preset="${pi}">${esc(pr.label)}</button>`).join("")}
          </div>` : ""}
        ${spec.actionScope === "spend" ? `
          <div class="ckt-pop-row">
            <input id="pop-limit" type="number" min="1" class="rb-input rb-num" value="${esc(spec.limitAmount || 1000)}">
            <select id="pop-currency" class="rb-select">${(schema.currencies || ["sats", "usd", "eur", "chf", "gbp"]).map((c) => `<option value="${esc(c)}"${(spec.currency || "sats") === c ? " selected" : ""}>${esc(c.toUpperCase())}</option>`).join("")}</select>
          </div>
        ` : (spec.actionScope !== "all_agent_tools" ? `
          <div class="ckt-pop-row">
            <input id="pop-pattern" class="rb-input rb-grow mono" value="${esc(tgt.pattern || "")}" placeholder="${isDoors ? "e.g. aws/prod/* or STRIPE_KEY" : "Type a folder, file name, command, or * for all"}">
            ${!exclOpen ? `<button type="button" class="rb-mini-btn" id="pop-open-excl">+ except…</button>` : ""}
          </div>
          ${exclOpen ? `
            <div class="ckt-pop-row">
              <span class="ckt-muted-lbl">Allow exceptions matching:</span>
              <input id="pop-excl" class="rb-input rb-grow mono" value="${esc((tgt.exclusions || []).join(", "))}" placeholder="${isDoors ? "READONLY_KEY" : ".env.example"}">
            </div>` : ""}
        ` : "")}
      </div>
      ${bundleStrip}`;
  }

  if (activePop === "wall") {
    const canProvenGrant = isGrant || (spec.actionScope === "tool_classes" && (spec.classes || []).some((c) => c === "shell" || c === "file_read" || c === "file_write"));
    const tier = isGrant
      ? "proven"
      : spec.effect === "allow"
        ? "allow"
        : spec.effect === "require_approval"
          ? "ask"
          : spec.zone === "public"
            ? "lock"
            : "guard";
    const curSpace = isGrant ? (ln.allowGrant.space || "") : (spec.space || "");
    return `
      <div class="ckt-pop" role="dialog" aria-label="Choose what Nektar should do">
        <div class="ckt-pop-head">
          <strong>${esc(stepPrefix)}What should Nektar do when this happens?</strong>
          <button type="button" class="ta-quiet-link" data-close-pop="1">Done</button>
        </div>
        <div class="ckt-outcome-grid">
          <button type="button" class="ckt-outcome-tile is-bad${tier === "guard" ? " is-on" : ""}" data-pop-tier="guard">
            <strong>✕ Block it</strong>
            <span>Stop the action automatically (you can pause this anytime)</span>
          </button>
          <button type="button" class="ckt-outcome-tile is-ask${tier === "ask" ? " is-on" : ""}" data-pop-tier="ask">
            <strong>✋ Ask me first</strong>
            <span>${spec.actionScope === "doors" ? "Pause and require your single-use Vault code" : "Pause the agent and ask for your approval"}</span>
          </button>
          <button type="button" class="ckt-outcome-tile is-ok${tier === "allow" ? " is-on" : ""}" data-pop-tier="allow">
            <strong>✓ Allow it</strong>
            <span>Permit this action as an explicit exception</span>
          </button>
        </div>
        <div class="ckt-pop-pills">
          <span class="ckt-muted-lbl">Applies to:</span>
          ${spaceNames.map((sn) => `<button type="button" class="rs-ctx-pill${curSpace === sn ? " is-on" : ""}" data-pop-space="${esc(sn)}">${esc(sn ? `Only ${sn}` : "All projects (default)")}</button>`).join("")}
          <span class="rs-sep"></span>
          ${canProvenGrant ? `<button type="button" class="rs-ctx-pill${tier === "proven" ? " is-on" : ""}" data-pop-tier="proven" title="Cryptographically verified prefix grant for Strict 24/7 bots">⚡ Verified safe prefix</button>` : ""}
          <button type="button" class="rs-ctx-pill${tier === "lock" ? " is-on" : ""}" data-pop-tier="lock" title="Permanent Public Core Lock — cannot be turned off or overridden">🔒 Lock permanently</button>
        </div>
      </div>
      ${bundleStrip}`;
  }

  if (activePop === "add_cond" || activePop.startsWith("add_and:")) {
    const targetGi = activePop.startsWith("add_and:") ? Number(activePop.split(":")[1]) : -1;
    return `
      <div class="ckt-pop" role="dialog" aria-label="Add optional condition">
        <div class="ckt-pop-head">
          <strong>${esc(stepPrefix)}Only apply this rule when…</strong>
          <div style="display:inline-flex;align-items:center;gap:10px;">
            ${spec.conditionGroups?.length ? `<button type="button" class="ta-quiet-link" id="pop-add-or-branch">+ OR branch</button>` : ""}
            <button type="button" class="ta-quiet-link" data-close-pop="1">Done</button>
          </div>
        </div>
        <div class="ckt-pop-pills">
          <button type="button" class="rs-chip" data-pop-quick-cond="night" data-gi="${targetGi}">🌙 At night (22:00–06:00)</button>
          <button type="button" class="rs-chip" data-pop-quick-cond="unattended" data-gi="${targetGi}">🤖 Running unattended</button>
          <button type="button" class="rs-chip" data-pop-quick-cond="branch" data-gi="${targetGi}">🌿 On git branch: main</button>
          <button type="button" class="rs-chip" data-pop-quick-cond="web" data-gi="${targetGi}">🌐 Triggered from Web / Chat</button>
          <button type="button" class="rs-chip" data-pop-quick-cond="fresh" data-gi="${targetGi}">⏱️ Newly connected agent (&lt;10m)</button>
          <button type="button" class="rs-chip" data-pop-quick-cond="tainted" data-gi="${targetGi}">⚠️ Reading untrusted note</button>
          ${subRuleOpts.length ? `<button type="button" class="rs-chip" data-pop-quick-cond="sub_rule" data-gi="${targetGi}">↳ Builds on another rule…</button>` : ""}
        </div>
      </div>
      ${bundleStrip}`;
  }

  if (activePop.startsWith("cond:")) {
    const [, giS, ciS] = activePop.split(":");
    const gi = Number(giS), ci = Number(ciS);
    const c = spec.conditionGroups[gi]?.all?.[ci];
    if (!c) return bundleStrip;
    const kindLabels = { agent_age: "Agent age (sec)", time_window: "Hours", consensus_window: "Clock (sec)", fragment_attr: "Memory trait", runtime_state: "Situation", sub_rule: "Existing rule" };
    const opLabels = { ge: "≥", gt: ">", le: "≤", lt: "<", eq: "=", neq: "≠" };
    const runtimeLabels = { untrusted_channel: "From Web / Chat", unattended: "Running unattended", git_branch: "Git branch", prior_call: "After action", quorum_signed: "Approved / OTP", no_funds: "Wallet empty" };
    return `
      <div class="ckt-pop" role="dialog" aria-label="Edit condition">
        <div class="ckt-pop-head">
          <strong>${esc(stepPrefix)}Edit condition</strong>
          <button type="button" class="ta-quiet-link" data-close-pop="1">Done</button>
        </div>
        <div class="ckt-pop-row">
          <button type="button" class="rb-neg-pill${c.negated ? " is-not" : ""}" id="pop-c-neg">${c.negated ? "NOT" : "WHEN"}</button>
          <select id="pop-c-kind" class="rb-select">${(schema.conditionKinds || []).map((k) => `<option value="${esc(k)}"${c.kind === k ? " selected" : ""}>${esc(kindLabels[k] || k)}</option>`).join("")}</select>
          <select id="pop-c-op" class="rb-select">${(c.kind === "time_window" ? ["eq", "neq"] : (schema.compareOps || [])).map((o) => `<option value="${esc(o)}"${c.op === o ? " selected" : ""}>${esc(c.kind === "time_window" ? (o === "neq" ? "outside" : "during") : (opLabels[o] || o))}</option>`).join("")}</select>
          ${c.kind === "fragment_attr" ? `<select id="pop-c-field" class="rb-select">${(schema.fragmentFields || []).map((f) => `<option value="${esc(f)}"${(c.field || "tag") === f ? " selected" : ""}>${esc(f)}</option>`).join("")}</select>` : ""}
          ${c.kind === "runtime_state" ? `<select id="pop-c-field" class="rb-select">${(schema.runtimeStates || []).map((f) => `<option value="${esc(f)}"${(c.field || "untrusted_channel") === f ? " selected" : ""}>${esc(runtimeLabels[f] || f)}</option>`).join("")}</select>` : ""}
          ${c.kind === "sub_rule" && subRuleOpts.length
            ? `<select id="pop-c-val" class="rb-select rb-grow">${subRuleOpts.map((sr) => `<option value="${esc(sr.slug)}"${sr.slug === c.value ? " selected" : ""}>${esc(sr.label)}</option>`).join("")}</select>`
            : (c.kind === "agent_age" || c.kind === "consensus_window" || (c.kind === "fragment_attr" && c.field === "created_age_sec")
              ? `<input id="pop-c-sec" type="number" min="1" class="rb-input rb-num" value="${esc(c.seconds || 600)}">`
              : `<input id="pop-c-val" type="text" class="rb-input rb-grow mono" value="${esc(c.value || "")}" placeholder="${c.kind === "time_window" ? "22:00-06:00" : "value"}">`)}
          <button type="button" class="ghost-btn danger-subtle xs" id="pop-c-del">Remove</button>
        </div>
      </div>
      ${bundleStrip}`;
  }
  return bundleStrip;
}

function renderUnifiedFooterHTML() {
  if (readOnlyPack) {
    return `
      <div class="ckt-foot">
        <div class="ckt-signal">
          <span class="ckt-dot ${readOnlyPack.enabled ? "is-ok" : ""}"></span>
          <span class="ckt-sig-txt">${esc(readOnlyPack.sentence || readOnlyPack.title)}</span>
        </div>
        <div class="ckt-foot-right">
          <button type="button" class="primary-btn sm" id="ckt-clone-btn">Customize a copy</button>
        </div>
      </div>`;
  }

  const multi = isSetState();
  const a = multi ? setAnalysis : singleAnalysis;
  const issues = a?.issues || [];
  const errIssue = issues.find((i) => i.level === "error");
  const warnIssue = issues.find((i) => i.level === "warn");
  const changed = Number(a?.impact?.changed || 0);
  const total = Number(a?.impact?.total || 0);

  let dotCls = "is-ok";
  let text = multi ? `${lanes.length} rules ready` : "Ready";
  if (!a) {
    dotCls = "is-pending";
    text = "Checking…";
  } else if (!a.valid || errIssue) {
    dotCls = "is-err";
    text = errIssue?.message || a.fixHint || "Choose what to protect above";
  } else if (warnIssue) {
    dotCls = "is-warn";
    text = warnIssue.message;
  } else if (total > 0 && changed > 0) {
    text = `Would catch ${changed} of ${total} recent calls`;
  }

  const ln = activeLane();
  const isEditingExisting = multi ? Boolean(ruleSetMeta.id) : Boolean(ln?.ruleId);
  const canDeleteExisting = isEditingExisting && (multi || ln?.mode === "proven_grant" || ln?.spec?.zone !== "public");
  const saveLbl = savingDraft
    ? "Saving…"
    : multi
      ? (ruleSetMeta.id ? "Save Rule Set" : `Save Rule Set (${lanes.length} rules)`)
      : (ln?.ruleId ? "Save Changes" : "Activate Rule");

  const codeBody = buildCompiledCodePreview(multi);

  return `
    ${codeOpen ? `
      <div class="ckt-drawer">
        <div class="ckt-code-bar">
          <div class="ckt-code-tabs">
            <button type="button" class="rb-mini-btn${outputMode === "mangle" ? " is-on" : ""}" data-ckt-out="mangle">Compiled Mangle</button>
            <button type="button" class="rb-mini-btn${outputMode === "json" ? " is-on" : ""}" data-ckt-out="json">Rule JSON</button>
          </div>
          <button type="button" class="rb-mini-btn" id="ckt-copy-code">Copy</button>
        </div>
        <pre class="rs-code mono">${esc(codeBody)}</pre>
      </div>` : ""}
    <div class="ckt-foot">
      <div class="ckt-signal">
        <span class="ckt-dot ${dotCls}"></span>
        <span class="ckt-sig-txt">${esc(text)}</span>
      </div>
      <div class="ckt-foot-right">
        ${canDeleteExisting ? `<button type="button" class="ghost-btn danger-subtle sm" id="ckt-delete-btn">Delete</button>` : ""}
        <button type="button" class="rb-mini-btn mono${codeOpen ? " is-on" : ""}" id="ckt-code-btn" title="View compiled Mangle logic">&lt;/&gt;</button>
        <button type="button" class="primary-btn sm" id="ckt-save-btn"${(!a?.valid || savingDraft) ? " disabled" : ""}>${esc(saveLbl)}</button>
      </div>
    </div>`;
}

function buildCompiledCodePreview(multi) {
  if (multi) {
    if (outputMode === "json") {
      return JSON.stringify({ name: setAnalysis?.name || ruleSetMeta.name, members: lanes.map((l) => l.allowGrant || l.spec) }, null, 2);
    }
    return (setAnalysis?.memberAnalyses || []).flatMap((ma) => ma.mangleClauses || []).join("\n");
  }
  const ln = activeLane();
  if (outputMode === "json") return JSON.stringify(ln?.mode === "proven_grant" ? ln.allowGrant : ln?.spec, null, 2);
  return (singleAnalysis?.mangleClauses || []).join("\n") || singleAnalysis?.ilangSource || "";
}

function ensureCircuitScaffold(mountEl) {
  let card = mountEl.querySelector('.ckt-card[data-xy-unified="1"]');
  if (!card) {
    mountEl.innerHTML = `
      <div class="ckt-card" data-xy-unified="1">
        <div class="ckt-flow-host" id="ckt-flow-host"></div>
        <div id="ckt-pop-mount"></div>
        <div id="ckt-sim-mount"></div>
        <div id="ckt-foot-mount"></div>
      </div>`;
    card = mountEl.querySelector('.ckt-card[data-xy-unified="1"]');
  }
  return {
    flowHost: card.querySelector("#ckt-flow-host"),
    popMount: card.querySelector("#ckt-pop-mount"),
    simMount: card.querySelector("#ckt-sim-mount"),
    footMount: card.querySelector("#ckt-foot-mount"),
  };
}

function makeQuickCondition(key, existingRules) {
  if (key === "night") return { kind: "time_window", negated: false, op: "eq", field: "local", value: "22:00-06:00", seconds: 0 };
  if (key === "branch") return { kind: "runtime_state", negated: false, op: "eq", field: "git_branch", value: "main", seconds: 0 };
  if (key === "unattended") return { kind: "runtime_state", negated: false, op: "eq", field: "unattended", value: "true", seconds: 0 };
  if (key === "fresh") return { kind: "agent_age", negated: false, op: "lt", field: "", value: "", seconds: 600 };
  if (key === "web") return { kind: "runtime_state", negated: false, op: "eq", field: "untrusted_channel", value: "true", seconds: 0 };
  if (key === "tainted") return { kind: "fragment_attr", negated: false, op: "eq", field: "tainted", value: "true", seconds: 0 };
  const firstRule = (existingRules || []).find((it) => it.enabled);
  const slug = firstRule ? (firstRule.customRuleId || String(firstRule.title || firstRule.id).toLowerCase().replace(/[^a-z0-9]+/g, "_")) : "existing_rule";
  return { kind: "sub_rule", negated: false, op: "eq", field: "", value: slug, seconds: 0 };
}

export async function renderInteractiveCircuit(mountEl, { sp, existingRules = [], onSaved = null, onDeleted = null, onHeaderChanged = null, onSimPainted = null, onJumpRule = null } = {}) {
  if (!mountEl) return;
  const { flowHost, popMount, simMount, footMount } = ensureCircuitScaffold(mountEl);

  const ln = activeLane();
  const [schema, vaultItems] = await Promise.all([
    fetchRuleSchema(),
    !readOnlyPack && ln?.mode === "universal" && ln.spec?.actionScope === "doors"
      ? fetchVaultPickerItems(ln.spec.space || "")
      : Promise.resolve([]),
  ]);
  const vaultTree = collectVaultSubpathsFromItems(vaultItems);

  const ctx = { sp, existingRules, onSaved, onDeleted, onHeaderChanged, onSimPainted, onJumpRule };
  const rerender = () => void renderInteractiveCircuit(mountEl, ctx);

  const paintCanvas = () => {
    mountOrUpdateRuleFlowCanvas(flowHost, buildGraphModel(existingRules, getActiveSimResult()), {
      onSelectLane: (idx) => {
        if (idx !== activeLaneIdx && lanes[idx]) {
          activeLaneIdx = idx;
          rerender();
        }
      },
      onOpenPop: (idx, key) => {
        if (typeof idx === "number" && lanes[idx] && idx !== activeLaneIdx) {
          activeLaneIdx = idx;
          activePop = key;
        } else {
          activePop = activePop === key ? "" : key;
        }
        rerender();
      },
      onClosePop: () => {
        if (!activePop) return;
        activePop = "";
        rerender();
      },
      onAddLane: () => {
        const nextSpec = makeComplementarySecondSpec(activeLane());
        lanes.push(makeUniversalLane(nextSpec));
        activeLaneIdx = lanes.length - 1;
        activePop = "action";
        setAnalysis = null;
        simNeedsRefresh = true;
        seedSimulatorFromGraph(getSimulationPayloadForGraph().seed, getSimulationPayloadForGraph().scenarios, true);
        onHeaderChanged?.();
        rerender();
      },
      onRemoveLane: (idx) => {
        if (lanes.length <= 1) return;
        lanes.splice(idx, 1);
        if (activeLaneIdx >= lanes.length) activeLaneIdx = lanes.length - 1;
        activePop = "";
        setAnalysis = null;
        simNeedsRefresh = true;
        seedSimulatorFromGraph(getSimulationPayloadForGraph().seed, getSimulationPayloadForGraph().scenarios, true);
        onHeaderChanged?.();
        rerender();
      },
      onAddOrBranch: (idx) => {
        const target = lanes[idx] || activeLane();
        if (!target?.spec) return;
        activeLaneIdx = idx;
        target.spec.conditionGroups.push({ all: [makeQuickCondition("web", existingRules)] });
        activePop = `cond:${target.spec.conditionGroups.length - 1}:0`;
        simNeedsRefresh = true;
        rerender();
      },
      onAppendAndToLane: (idx, gi) => {
        const target = lanes[idx] || activeLane();
        if (!target?.spec?.conditionGroups[gi]) return;
        activeLaneIdx = idx;
        target.spec.conditionGroups[gi].all.push(makeQuickCondition("branch", existingRules));
        activePop = `cond:${gi}:${target.spec.conditionGroups[gi].all.length - 1}`;
        simNeedsRefresh = true;
        rerender();
      },
      onToggleNegate: (idx, gi, ci) => {
        const c = lanes[idx]?.spec?.conditionGroups[gi]?.all?.[ci];
        if (!c) return;
        c.negated = !c.negated;
        simNeedsRefresh = true;
        rerender();
      },
      onDeleteCond: (idx, gi, ci) => {
        const grp = lanes[idx]?.spec?.conditionGroups[gi];
        if (!grp?.all?.[ci]) return;
        grp.all.splice(ci, 1);
        if (!grp.all.length) lanes[idx].spec.conditionGroups.splice(gi, 1);
        activePop = "";
        simNeedsRefresh = true;
        rerender();
      },
      onJumpSubRule: (slug) => onJumpRule?.(slug),
    });
  };

  const paintSimBar = () => {
    const isEditingNode = !readOnlyPack && Boolean(activePop);
    simMount.classList.toggle("hidden", isEditingNode);
    if (isEditingNode) return;
    const activeEl = document.activeElement;
    const focusedId = activeEl?.closest?.("#ckt-sim-mount") ? activeEl.id : "";
    const selStart = typeof activeEl?.selectionStart === "number" ? activeEl.selectionStart : null;
    const selEnd = typeof activeEl?.selectionEnd === "number" ? activeEl.selectionEnd : null;
    simMount.innerHTML = renderDockedSimulatorHTML({ isMultiSet: isSetState() });
    bindDockedSimulator(simMount, {
      sp,
      getSimPayload: () => getSimulationPayloadForGraph(),
      onSimUpdated: (_res, opts) => {
        paintSimBar();
        if (!opts?.repaintOnly) {
          paintCanvas();
          onSimPainted?.();
        }
      },
    });
    if (focusedId) {
      const nextEl = simMount.querySelector(`#${focusedId}`);
      if (nextEl && typeof nextEl.focus === "function") {
        nextEl.focus({ preventScroll: true });
        if (selStart !== null && typeof nextEl.setSelectionRange === "function") {
          try { nextEl.setSelectionRange(selStart, selEnd ?? selStart); } catch {}
        }
      }
    }
  };

  const simPayload = getSimulationPayloadForGraph();
  const seeded = seedSimulatorFromGraph(simPayload.seed, simPayload.scenarios, false);
  const shouldRunSim = seeded || simNeedsRefresh || !getActiveSimResult();
  simNeedsRefresh = false;

  paintCanvas();
  popMount.innerHTML = renderPopoverHTML(schema, sp, existingRules, vaultTree);
  paintSimBar();
  footMount.innerHTML = renderUnifiedFooterHTML();

  bindPopoverAndFooterEvents(mountEl, { schema, vaultTree, paintCanvas, paintSimBar, rerender, ...ctx });
  scheduleAnalyze(mountEl, { sp, paintCanvas, onHeaderChanged, ...ctx });
  if (shouldRunSim) {
    scheduleGraphSimulation(sp, () => getSimulationPayloadForGraph(), () => {
      paintSimBar();
      paintCanvas();
      onSimPainted?.();
    }, 60);
  }
}

function bindPopoverAndFooterEvents(mountEl, ctx) {
  const { sp, existingRules, vaultTree, paintCanvas, paintSimBar, rerender, onSaved, onDeleted, onHeaderChanged } = ctx;
  const ln = activeLane();
  const spec = ln?.spec;

  const afterRuleMutated = (reseedSim = true, fullRerender = true) => {
    singleAnalysis = null;
    setAnalysis = null;
    simNeedsRefresh = true;
    if (reseedSim) {
      const p = getSimulationPayloadForGraph();
      seedSimulatorFromGraph(p.seed, p.scenarios, true);
    }
    onHeaderChanged?.();
    if (fullRerender) {
      rerender();
    } else {
      paintCanvas();
      scheduleAnalyze(mountEl, ctx);
      simNeedsRefresh = false;
      scheduleGraphSimulation(sp, () => getSimulationPayloadForGraph(), () => {
        paintSimBar();
        paintCanvas();
        ctx.onSimPainted?.();
      }, 110);
    }
  };

  mountEl.querySelectorAll("[data-close-pop]").forEach((btn) => {
    btn.onclick = () => {
      activePop = "";
      rerender();
    };
  });

  // 1-click bundle an existing standalone rule into this Rule Set
  mountEl.querySelectorAll("[data-bundle-existing]").forEach((btn) => {
    btn.onclick = () => {
      const hit = (existingRules || []).find((it) => it.id === btn.dataset.bundleExisting);
      if (!hit) return;
      const addedLane = hit.allowGrant
        ? makeGrantLane(hit.allowGrant, hit.id, hit.title || "")
        : makeUniversalLane(hit.spec || cloneItemToUniversalSpec(hit, sp), hit.customRuleId || hit.id, hit.title || "");
      lanes.push(addedLane);
      activeLaneIdx = lanes.length - 1;
      activePop = "";
      afterRuleMutated(true, true);
    };
  });

  // Who handlers
  mountEl.querySelectorAll("[data-pop-grant-bot]").forEach((btn) => {
    btn.onclick = () => { ln.allowGrant.agent = btn.dataset.popGrantBot; activePop = ""; afterRuleMutated(true, true); };
  });
  mountEl.querySelectorAll("[data-pop-subj]").forEach((btn) => {
    btn.onclick = () => { spec.subjectScope = btn.dataset.popSubj; spec.agents = []; activePop = ""; afterRuleMutated(true, true); };
  });
  mountEl.querySelectorAll("[data-pop-bot]").forEach((btn) => {
    btn.onclick = () => {
      const b = btn.dataset.popBot;
      if (spec.subjectScope !== "agent") {
        spec.subjectScope = "agent";
        spec.agents = [b];
      } else {
        spec.agents = spec.agents.includes(b) ? spec.agents.filter((x) => x !== b) : [...spec.agents, b];
        if (!spec.agents.length) spec.subjectScope = "all_agents";
      }
      afterRuleMutated(true, true);
    };
  });

  // Action category & sub-mode handlers (ALWAYS resets incompatible targets across domains!)
  mountEl.querySelectorAll("[data-pop-grant-tool]").forEach((btn) => {
    btn.onclick = () => {
      const nextTool = btn.dataset.popGrantTool;
      if (ln.allowGrant.toolClass !== nextTool) {
        ln.allowGrant.toolClass = nextTool;
        ln.allowGrant.prefix = nextTool === "shell" ? "git status" : "docs/";
      }
      afterRuleMutated(true, true);
    };
  });
  mountEl.querySelector("#pop-grant-prefix")?.addEventListener("input", (e) => {
    ln.allowGrant.prefix = e.target.value;
    afterRuleMutated(true, false);
  });

  mountEl.querySelectorAll("[data-pop-cat]").forEach((btn) => {
    btn.onclick = () => {
      const nextCat = ACTION_CATEGORIES.find((c) => c.id === btn.dataset.popCat);
      if (!nextCat) return;
      const prevCat = detectCategoryAndVerb(spec).cat;
      spec.actionScope = nextCat.scope;
      spec.classes = [...nextCat.defaultClasses];
      if (prevCat.domain !== nextCat.domain) {
        spec.targets = JSON.parse(JSON.stringify(nextCat.defaultTargets));
        exclOpen = Boolean((spec.targets[0]?.exclusions || []).length);
        spec.limitAmount = 0;
        spec.currency = "";
      }
      afterRuleMutated(true, true);
    };
  });

  mountEl.querySelectorAll("[data-pop-sub]").forEach((btn) => {
    btn.onclick = () => {
      const { cat } = detectCategoryAndVerb(spec);
      const sm = (cat.subModes || []).find((x) => x.id === btn.dataset.popSub);
      if (!sm) return;
      const nextScope = sm.scope || cat.scope;
      const scopeChanged = spec.actionScope !== nextScope;
      spec.actionScope = nextScope;
      spec.classes = [...(sm.classes || [])];
      if (nextScope === "spend") {
        spec.limitAmount = spec.limitAmount || 1000;
        spec.currency = spec.currency || "sats";
        spec.targets = [];
      } else if (nextScope === "all_agent_tools") {
        spec.targets = [];
      } else if (cat.domain !== "files" || scopeChanged) {
        const samp = sm.sample || "*";
        spec.targets = [{ match: samp === "*" ? "wildcard" : "contains", pattern: samp, exclusions: [] }];
        exclOpen = false;
      }
      afterRuleMutated(true, true);
    };
  });

  mountEl.querySelectorAll("[data-pop-preset]").forEach((btn) => {
    btn.onclick = () => {
      const { cat } = detectCategoryAndVerb(spec);
      const presets = [...(cat.presets || [])];
      if (spec.actionScope === "doors") {
        for (const f of vaultTree.folders || []) {
          if (!presets.some((p) => p.label === `${f}/*`)) {
            presets.push({ label: `${f}/*`, targets: [{ match: "prefix", pattern: `${f}/*`, exclusions: [] }] });
          }
        }
        for (const d of vaultTree.doors || []) {
          presets.push({ label: d, targets: [{ match: "exact", pattern: d, exclusions: [] }] });
        }
      }
      const pr = presets[Number(btn.dataset.popPreset)];
      if (!pr) return;
      spec.targets = JSON.parse(JSON.stringify(pr.targets));
      exclOpen = Boolean((spec.targets[0]?.exclusions || []).length);
      afterRuleMutated(true, true);
    };
  });

  const ensureFirstTarget = () => {
    if (!spec.targets.length) spec.targets = [{ match: "contains", pattern: "", exclusions: [] }];
    if (spec.targets.length > 1) spec.targets = [spec.targets[0]];
    return spec.targets[0];
  };

  mountEl.querySelector("#pop-pattern")?.addEventListener("input", (e) => {
    const val = e.target.value;
    const t = ensureFirstTarget();
    t.pattern = val;
    if (val.trim() === "*") t.match = "wildcard";
    else if (spec.actionScope === "doors" && val.trim().endsWith("/*")) t.match = "prefix";
    else t.match = "contains";
    afterRuleMutated(true, false);
  });
  mountEl.querySelector("#pop-open-excl")?.addEventListener("click", () => { exclOpen = true; rerender(); });
  mountEl.querySelector("#pop-excl")?.addEventListener("input", (e) => {
    ensureFirstTarget().exclusions = e.target.value.split(",").map((s) => s.trim()).filter(Boolean);
    afterRuleMutated(false, false);
  });
  mountEl.querySelector("#pop-limit")?.addEventListener("input", (e) => {
    spec.limitAmount = Number(e.target.value) || 0;
    afterRuleMutated(true, false);
  });
  mountEl.querySelector("#pop-currency")?.addEventListener("change", (e) => {
    spec.currency = e.target.value;
    afterRuleMutated(true, true);
  });

  // Outcome & scope handlers
  mountEl.querySelectorAll("[data-pop-tier]").forEach((btn) => {
    btn.onclick = () => {
      const t = btn.dataset.popTier;
      if (t === "proven") {
        const firstAgent = (spec?.subjectScope === "agent" && spec.agents[0]) ? spec.agents[0] : "hermes";
        const cls = (spec?.classes || [])[0];
        const tc = (cls === "file_read" || cls === "file_write") ? cls : "shell";
        const rawPat = spec?.targets?.[0]?.pattern || "";
        lanes[activeLaneIdx] = makeGrantLane({
          agent: firstAgent,
          space: spec?.space || "",
          toolClass: tc,
          prefix: (rawPat && !rawPat.includes("*")) ? rawPat : (tc === "shell" ? "git status" : "docs/"),
        }, ln.ruleId);
      } else {
        if (ln.mode === "proven_grant") {
          lanes[activeLaneIdx] = makeUniversalLane({
            ...defaultBuilderSpec(),
            subjectScope: "agent",
            agents: [ln.allowGrant.agent || "hermes"],
            classes: [ln.allowGrant.toolClass || "shell"],
            targets: [{ match: "prefix", pattern: ln.allowGrant.prefix || "git status", exclusions: [] }],
          }, "");
        }
        const curSpec = lanes[activeLaneIdx].spec;
        if (t === "lock") { curSpec.effect = "deny"; curSpec.zone = "public"; }
        else if (t === "guard") { curSpec.effect = "deny"; curSpec.zone = "context"; }
        else if (t === "ask") { curSpec.effect = "require_approval"; curSpec.zone = "context"; }
        else if (t === "allow") { curSpec.effect = "allow"; curSpec.zone = "context"; }
      }
      activePop = "";
      afterRuleMutated(true, true);
    };
  });

  mountEl.querySelectorAll("[data-pop-space]").forEach((btn) => {
    btn.onclick = () => {
      if (ln.mode === "proven_grant") ln.allowGrant.space = btn.dataset.popSpace;
      else spec.space = btn.dataset.popSpace;
      activePop = "";
      afterRuleMutated(false, true);
    };
  });

  // Condition handlers
  mountEl.querySelectorAll("[data-pop-quick-cond]").forEach((btn) => {
    btn.onclick = () => {
      const cond = makeQuickCondition(btn.dataset.popQuickCond, existingRules);
      const gi = Number(btn.dataset.gi);
      const needsEdit = btn.dataset.popQuickCond === "sub_rule";
      if (gi >= 0 && spec.conditionGroups[gi]) {
        spec.conditionGroups[gi].all.push(cond);
        activePop = needsEdit ? `cond:${gi}:${spec.conditionGroups[gi].all.length - 1}` : "";
      } else {
        spec.conditionGroups.push({ all: [cond] });
        activePop = needsEdit ? "cond:0:0" : "";
      }
      afterRuleMutated(true, true);
    };
  });

  mountEl.querySelector("#pop-add-or-branch")?.addEventListener("click", () => {
    if (!spec) return;
    spec.conditionGroups.push({ all: [makeQuickCondition("web", existingRules)] });
    activePop = `cond:${spec.conditionGroups.length - 1}:0`;
    afterRuleMutated(true, true);
  });

  if (activePop.startsWith("cond:") && spec) {
    const [, giS, ciS] = activePop.split(":");
    const gi = Number(giS), ci = Number(ciS);
    const c = spec.conditionGroups[gi]?.all?.[ci];
    if (c) {
      mountEl.querySelector("#pop-c-neg")?.addEventListener("click", () => { c.negated = !c.negated; afterRuleMutated(true, true); });
      mountEl.querySelector("#pop-c-kind")?.addEventListener("change", (e) => {
        c.kind = e.target.value;
        c.field = c.kind === "time_window" ? "local" : c.kind === "fragment_attr" ? "domain" : c.kind === "runtime_state" ? "git_branch" : "";
        c.op = (c.kind === "agent_age" || c.kind === "consensus_window") ? "lt" : "eq";
        c.seconds = (c.kind === "agent_age" || c.kind === "consensus_window") ? 600 : 0;
        c.value = c.kind === "time_window" ? "22:00-06:00" : c.kind === "runtime_state" ? "main" : c.kind === "fragment_attr" ? "finance/*" : "";
        afterRuleMutated(true, true);
      });
      mountEl.querySelector("#pop-c-op")?.addEventListener("change", (e) => { c.op = e.target.value; afterRuleMutated(true, true); });
      mountEl.querySelector("#pop-c-field")?.addEventListener("change", (e) => {
        c.field = e.target.value;
        if (c.kind === "runtime_state" && c.field !== "git_branch" && c.field !== "prior_call") c.value = "true";
        afterRuleMutated(true, true);
      });
      mountEl.querySelector("#pop-c-sec")?.addEventListener("input", (e) => { c.seconds = Number(e.target.value) || 0; afterRuleMutated(false, false); });
      mountEl.querySelector("#pop-c-val")?.addEventListener("input", (e) => { c.value = e.target.value; afterRuleMutated(false, false); });
      mountEl.querySelector("#pop-c-val")?.addEventListener("change", (e) => { c.value = e.target.value; afterRuleMutated(true, true); });
      mountEl.querySelector("#pop-c-del")?.addEventListener("click", () => {
        spec.conditionGroups[gi].all.splice(ci, 1);
        if (!spec.conditionGroups[gi].all.length) spec.conditionGroups.splice(gi, 1);
        activePop = "";
        afterRuleMutated(true, true);
      });
    }
  }

  bindFooterButtons(mountEl, { sp, onSaved, onDeleted, rerender });
}

function bindFooterButtons(mountEl, { sp, onSaved, onDeleted, rerender }) {
  mountEl.querySelector("#ckt-clone-btn")?.addEventListener("click", () => {
    if (!readOnlyPack) return;
    const cloned = cloneItemToUniversalSpec(readOnlyPack, sp);
    readOnlyPack = null;
    loadSpecIntoBuilder(cloned, true, "");
    rerender();
  });

  mountEl.querySelector("#ckt-code-btn")?.addEventListener("click", () => {
    codeOpen = !codeOpen;
    refreshFooterDOM(mountEl, { sp, onSaved, onDeleted, rerender });
  });

  mountEl.querySelectorAll("[data-ckt-out]").forEach((btn) => {
    btn.onclick = () => {
      outputMode = btn.dataset.cktOut;
      refreshFooterDOM(mountEl, { sp, onSaved, onDeleted, rerender });
    };
  });

  mountEl.querySelector("#ckt-copy-code")?.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(buildCompiledCodePreview(isSetState()));
      showToast(`Copied ${outputMode}`);
    } catch {
      showToast("Copy unavailable", true);
    }
  });

  mountEl.querySelector("#ckt-save-btn")?.addEventListener("click", async () => {
    await persistActiveGraph(sp, onSaved);
  });

  mountEl.querySelector("#ckt-delete-btn")?.addEventListener("click", async () => {
    await deleteActiveGraphItem(sp, onDeleted);
  });
}

function refreshFooterDOM(mountEl, ctx) {
  const f = mountEl.querySelector("#ckt-foot-mount");
  if (!f) return;
  f.innerHTML = renderUnifiedFooterHTML();
  bindFooterButtons(mountEl, ctx);
}

async function persistActiveGraph(sp, onSaved) {
  if (savingDraft) return;
  const multi = isSetState();
  const valid = multi ? setAnalysis?.valid : singleAnalysis?.valid;
  if (!valid) return;
  savingDraft = true;
  try {
    if (multi) {
      const res = await apiFetch("/api/judge/v1/rules/sets", {
        method: "POST",
        body: {
          id: ruleSetMeta.id || undefined,
          name: ruleSetMeta.name,
          summary: ruleSetMeta.summary,
          space: ruleSetMeta.space,
          packIds: ruleSetMeta.packIds,
          members: lanes.map((l) => ({
            ruleId: l.ruleId || undefined,
            spec: l.mode === "universal" ? l.spec : undefined,
            allowGrant: l.mode === "proven_grant" ? l.allowGrant : undefined,
          })),
        },
      });
      showToast(ruleSetMeta.id ? "Rule Set updated" : "Rule Set activated");
      await refreshSlices(["rules", "escalations"]);
      onSaved?.({ kind: "set", id: res?.ruleSet?.id || "" });
    } else {
      const ln = activeLane();
      let createdId = "";
      if (ln.mode === "proven_grant") {
        const g = singleAnalysis?.allowGrant || ln.allowGrant;
        const allProjects = !g.space || g.space === "safety";
        const res = await apiFetch("/api/judge/v1/glass-wall/allow", {
          method: "POST",
          body: { agent: g.agent, space: allProjects ? "" : g.space, allProjects, toolClass: g.toolClass, prefix: g.prefix },
        });
        createdId = res?.rule?.ruleId || "";
        if (ln.ruleId && createdId && ln.ruleId !== createdId) {
          await apiFetch("/api/judge/v1/glass-wall/revoke", {
            method: "POST",
            body: { ruleId: ln.ruleId, space: allProjects ? "" : g.space, allProjects },
          }).catch(() => {});
        }
        showToast("Verified Grant activated");
      } else {
        const s = ln.spec;
        const targetShard = s.space || "safety";
        const saved = await apiFetch("/api/judge/v1/ilang/apply-source", {
          method: "POST",
          body: {
            shard: targetShard,
            scope: s.space ? "space" : "system",
            agent: s.subjectScope === "agent" ? (s.agents || []).join(", ") : "",
            prose: s.title || singleAnalysis?.title || "",
            templateKind: s.actionScope,
            targetPattern: (s.targets || [])[0]?.pattern || "*",
            ilangSource: singleAnalysis.ilangSource,
          },
        });
        createdId = saved?.customRule?.ruleId || "";
        if (ln.ruleId && createdId && ln.ruleId !== createdId) {
          await apiFetch("/api/judge/v1/ilang/custom-rules/revoke", {
            method: "POST",
            body: { ruleId: ln.ruleId },
          }).catch(() => {});
        }
        showToast(ln.ruleId ? "Rule saved" : "Rule activated");
      }
      await refreshSlices(["rules", "escalations"]);
      onSaved?.({ kind: "rule", id: createdId });
    }
  } catch (e) {
    showToast(e.message, true);
  } finally {
    savingDraft = false;
  }
}

async function deleteActiveGraphItem(sp, onDeleted) {
  try {
    if (isSetState() && ruleSetMeta.id) {
      await apiFetch(`/api/judge/v1/rules/sets/${encodeURIComponent(ruleSetMeta.id)}?deleteMembers=1`, { method: "DELETE" });
      showToast("Rule Set deleted");
    } else {
      const ln = activeLane();
      if (!ln?.ruleId) return;
      if (ln.mode === "proven_grant") {
        const allProjects = !ln.allowGrant?.space || ln.allowGrant.space === "safety";
        await apiFetch("/api/judge/v1/glass-wall/revoke", {
          method: "POST",
          body: { ruleId: ln.ruleId, space: allProjects ? "" : ln.allowGrant.space, allProjects },
        });
      } else {
        await apiFetch("/api/judge/v1/ilang/custom-rules/revoke", { method: "POST", body: { ruleId: ln.ruleId } });
      }
      showToast("Rule deleted");
    }
    resetBuilderSpec({ openGuide: true });
    await refreshSlices(["rules", "escalations"]);
    onDeleted?.();
  } catch (e) {
    showToast(e.message, true);
  }
}

function scheduleAnalyze(mountEl, ctx) {
  if (readOnlyPack) return;
  const saveBtn = mountEl.querySelector("#ckt-save-btn");
  if (saveBtn) saveBtn.disabled = true;
  clearTimeout(analysisTimer);
  analysisTimer = setTimeout(() => void runAnalyze(mountEl, ctx), 65);
}

async function runAnalyze(mountEl, ctx) {
  if (readOnlyPack) return;
  if (analysisAbort) analysisAbort.abort();
  analysisAbort = new AbortController();
  const { sp, paintCanvas, onHeaderChanged } = ctx;
  try {
    if (isSetState()) {
      const res = await apiFetch("/api/judge/v1/rules/sets/analyze", {
        method: "POST",
        signal: analysisAbort.signal,
        body: {
          id: ruleSetMeta.id || undefined,
          name: ruleSetMeta.name,
          summary: ruleSetMeta.summary,
          space: ruleSetMeta.space || sp || "personal",
          packIds: ruleSetMeta.packIds,
          members: lanes.map((l) => ({
            ruleId: l.ruleId || undefined,
            spec: l.mode === "universal" ? l.spec : undefined,
            allowGrant: l.mode === "proven_grant" ? l.allowGrant : undefined,
          })),
        },
      });
      setAnalysis = res;
      if (Array.isArray(res?.memberAnalyses)) {
        res.memberAnalyses.forEach((ma, idx) => {
          if (lanes[idx] && ma?.title) lanes[idx].title = ma.title;
        });
      }
    } else {
      const ln = activeLane();
      const effSpace = (ln.mode === "proven_grant" ? ln.allowGrant?.space : ln.spec?.space) || sp || "personal";
      const body = ln.mode === "proven_grant"
        ? { space: effSpace, allowGrant: ln.allowGrant }
        : { space: effSpace, spec: ln.spec };
      singleAnalysis = await apiFetch("/api/judge/v1/rules/analyze", {
        method: "POST",
        signal: analysisAbort.signal,
        body,
      });
    }
    paintCanvas?.();
    onHeaderChanged?.();
    refreshFooterDOM(mountEl, ctx);
  } catch (err) {
    if (err.name !== "AbortError") { /* ignore transient */ }
  }
}
