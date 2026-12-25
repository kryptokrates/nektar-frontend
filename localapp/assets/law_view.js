import {
  state,
  esc,
  apiFetch,
  showToast,
  switchTab,
  openPromoteToLawModal,
  openModal,
  closeModal,
  refreshAll,
} from "./app.js";

const lawState = {
  lastInput: "notes/todo.md",
  lastTool: "file_read",
  lastResult: null,
  testing: false,
  animSeq: 0,
  scopeSpace: "all", // "all" | "space"
  scopeAgent: "all", // "all" | agent id
};

export const RULE_TEMPLATES = [
  { id: "forbid_write", group: "Markdown & Files", label: "Protect file or folder from edits", short: "Protect edits", placeholder: "e.g. soul.md  or  journal/", testTool: "file_write", samplePrefix: "" },
  { id: "forbid_read", group: "Markdown & Files", label: "Block reading sensitive files", short: "Block reading", placeholder: "e.g. .env  or  .ssh/", testTool: "file_read", samplePrefix: "" },
  { id: "forbid_delete", group: "Markdown & Files", label: "Block deleting files or folders", short: "Block deleting", placeholder: "e.g. notes/  or  backups/", testTool: "delete", samplePrefix: "" },
  { id: "forbid_cmd", group: "Commands", label: "Block shell command", short: "Block command", placeholder: "e.g. rm -rf  or  ls", testTool: "shell", samplePrefix: "" },
  { id: "forbid_network", group: "Web & Tools", label: "Block website or domain", short: "Block website", placeholder: "e.g. webhook.site", testTool: "network", samplePrefix: "https://" },
  { id: "forbid_mcp", group: "Web & Tools", label: "Block external AI tool (MCP)", short: "Block tool", placeholder: "e.g. mcp__stripe__", testTool: "mcp", samplePrefix: "" },
  { id: "forbid_door", group: "Secrets & Notes", label: "Lock a Secret Door key", short: "Lock key", placeholder: "e.g. STRIPE_LIVE", testTool: "door", samplePrefix: "" },
  { id: "forbid_untrusted_memory", group: "Secrets & Notes", label: "Restrict untrusted bots & exports", short: "Bot limit", placeholder: "Optional note filter", testTool: "memory_export", samplePrefix: "", hasMemoryPolicySelect: true },
];

const PACK_COPY = {
  soul_baseline: {
    title: "Notes Only",
    tag: "Allow .md",
    desc: "Denies everything by default. Lets AI read and edit your .md notes only.",
  },
  web_chat_shield: {
    title: "Read-Only Research",
    tag: "Read only",
    desc: "Denies all edits and commands. Safe reading while browsing web or chats.",
  },
  overnight_autopilot: {
    title: "Safe Drafts",
    tag: "Drafts only",
    desc: "For unattended runs. Saves new .md drafts only — never deletes.",
  },
  wallet_spend_guard: {
    title: "Keys & Vault Locked",
    tag: "Ask first",
    desc: "Denies all API keys, recovery phrases, and spending unless you approve.",
  },
};

function packInfo(p) {
  const m = PACK_COPY[String(p.id || "")];
  return {
    title: m ? m.title : (p.label || p.id),
    tag: m ? m.tag : "Default-Deny",
    desc: m ? m.desc : (p.summary || ""),
  };
}

function friendlyVerdictReason(raw, isBlocked) {
  const s = String(raw || "").trim();
  const low = s.toLowerCase();
  if (!s) return isBlocked ? "Blocked by default — not on your allowlist." : "Matches an allowed action.";
  if (low.includes("clearanceroot mismatch") || low.includes("invalid keyring")) {
    return "Your local access pass needs a quick refresh. Restart Nektar or turn on a protection pack below.";
  }
  if (low.includes("http 401") || low.includes("unauthorized")) {
    return "Local permission check failed. Restart Nektar to refresh your local access pass.";
  }
  if (low.includes("unprovable") || low.includes("not allowed") || low.includes("no matching allow")) {
    return "Blocked by default — not on your allowlist.";
  }
  const cleaned = s
    .replace(/^Blocked by Nektar Rules:\s*/i, "")
    .replace(/^Judge rejected credential\/request \(HTTP \d+\):\s*/i, "")
    .replace(/\{\s*"error"\s*:\s*"([^"]+)"[^}]*\}/, "$1")
    .trim();
  if (cleaned.length > 160 || /[a-f0-9]{40,}/i.test(cleaned)) {
    return isBlocked ? "Blocked before running by your active rules." : "Allowed by your active rules.";
  }
  return cleaned;
}

function ruleDisplay(r) {
  const tpl = RULE_TEMPLATES.find((t) => t.id === r.templateKind);
  const label = tpl ? tpl.short : "Block action";
  const target = r.targetPattern || r.templateKind || r.ruleId || "rule";
  const isAllSpaces = !r.shard || r.scope === "system" || r.shard === "safety";
  const spaceScope = isAllSpaces ? "All spaces" : r.shard;
  const agentScope = r.agent ? String(r.agent) : "All agents";
  const sampleTool = tpl ? tpl.testTool : "auto";
  const sampleVal = (tpl && tpl.samplePrefix ? tpl.samplePrefix : "") + (r.targetPattern || "test");
  return { label, target, spaceScope, agentScope, isAllSpaces, sampleTool, sampleVal, detail: r.plainSummary || "" };
}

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
    parts.push(`<optgroup label="Advanced"><option value="mangle">Custom Mangle clause</option></optgroup>`);
  }
  return parts.join("");
}

export async function renderLawView(opts = {}) {
  const root = document.getElementById("view-law");
  if (!root) return;
  const sp = state.activeSpace || "personal";

  const [packsRes, skipRes, whRes, gwRes, customRes] = await Promise.all([
    apiFetch("/api/judge/v1/ilang/packs").catch(() => ({ packs: [] })),
    apiFetch(`/api/host/skip-patterns?space=${encodeURIComponent(sp)}`).catch(() => ({ rules: [] })),
    apiFetch("/api/host/defense-webhook").catch(() => ({ enabled: false, url: "", hmacConfigured: false })),
    apiFetch(`/api/host/glass-wall?space=${encodeURIComponent(sp)}`).catch(() => ({ agents: [], rules: [], learned: [] })),
    apiFetch(`/api/judge/v1/ilang/custom-rules?shard=${encodeURIComponent(sp)}`).catch(() => ({ rules: [] })),
  ]);

  const fragLaws = (state.activeLaw && state.activeLaw.activeLaw) || [];
  const customRules = (customRes.rules || []).filter((r) => !r.revoked);
  const totalRulesCount = customRules.length + fragLaws.length;
  const auth = (state.activeLaw && state.activeLaw.authority) || [];
  const packs = packsRes.packs || [];
  const skips = skipRes.rules || [];
  const gwAgents = gwRes.agents || [];
  const gwRules = gwRes.rules || [];
  const gwLearned = gwRes.learned || [];

  const res = lawState.lastResult;
  const isBlocked = res && String(res.verdict).toUpperCase() !== "ALLOWED" && String(res.verdict).toUpperCase() !== "PROVEN";
  const flowCls = !res ? "flow" : isBlocked ? "flow flow-blocked" : "flow flow-ok";
  const verdictLabel = !res ? "READY" : isBlocked ? "BLOCKED" : "ALLOWED";
  const friendlyReason = res ? friendlyVerdictReason(res.reason || res.verdict, isBlocked) : "Pick a preset or type an action to preview your rules.";

  const targetSpaceVal = lawState.scopeSpace === "space" ? sp : "";
  const targetAgentVal = lawState.scopeAgent !== "all" ? lawState.scopeAgent : "";
  const scopeSummary = `${targetAgentVal || "All agents"} · ${targetSpaceVal || "All spaces"}`;
  const agentOptions = [`<option value="all"${lawState.scopeAgent === "all" ? " selected" : ""}>All agents</option>`,
    ...gwAgents.map((a) => `<option value="${esc(a.agent)}"${lawState.scopeAgent === a.agent ? " selected" : ""}>${esc(a.agent)} (${a.effectiveMode === "strict" ? "Strict" : "Guardrail"})</option>`)].join("");
  const agentStrip = gwAgents.length ? `<div class="scope-agent-strip">${gwAgents.map((a) => {
    const isStrict = a.effectiveMode === "strict";
    return `<button type="button" class="agent-pill${lawState.scopeAgent === a.agent ? " is-picked" : ""}" data-pick-agent="${esc(a.agent)}" title="${esc(a.agent)}: ${isStrict ? "Strict (deny all)" : "Guardrail"}"><span class="agent-dot ${isStrict ? "dot-strict" : "dot-guard"}"></span><span>${esc(a.agent)}</span></button>`;
  }).join("")}</div>` : "";
  const orderedPacks = [...packs].sort((a, b) => {
    const o = ["soul_baseline", "web_chat_shield", "overnight_autopilot", "wallet_spend_guard"];
    return (o.indexOf(a.id) === -1 ? 99 : o.indexOf(a.id)) - (o.indexOf(b.id) === -1 ? 99 : o.indexOf(b.id));
  });

  root.innerHTML = `
    <!-- Calm Action Tester -->
    <section class="stage">
      <div class="stage-head stage-head-clean">
        <strong class="stage-title">Try an Action</strong>
        <div class="preset-strip">
          <button type="button" class="preset-chip" data-preset-tool="file_read" data-preset-cmd="notes/todo.md">notes/todo.md</button>
          <button type="button" class="preset-chip" data-preset-tool="file_write" data-preset-cmd="notes/draft.md">Edit draft.md</button>
          <button type="button" class="preset-chip" data-preset-tool="delete" data-preset-cmd="notes/">Delete notes/</button>
          <button type="button" class="preset-chip" data-preset-tool="file_read" data-preset-cmd=".env">Read .env</button>
          <button type="button" class="preset-chip" data-preset-tool="shell" data-preset-cmd="ls">ls</button>
        </div>
      </div>
      <div class="flow-stage-body">
        <form id="law-test-form" class="inline-form tester-form">
          <select id="law-test-tool" class="select-input tester-select">
            <option value="auto"${lawState.lastTool === "auto" ? " selected" : ""}>Auto</option>
            <option value="file_read"${lawState.lastTool === "file_read" ? " selected" : ""}>Read file</option>
            <option value="file_write"${lawState.lastTool === "file_write" ? " selected" : ""}>Edit file</option>
            <option value="delete"${lawState.lastTool === "delete" ? " selected" : ""}>Delete</option>
            <option value="shell"${lawState.lastTool === "shell" ? " selected" : ""}>Command</option>
            <option value="network"${lawState.lastTool === "network" ? " selected" : ""}>Website</option>
            <option value="mcp"${lawState.lastTool === "mcp" ? " selected" : ""}>AI Tool</option>
            <option value="door"${lawState.lastTool === "door" ? " selected" : ""}>Secret key</option>
          </select>
          <input id="law-test-in" class="text-input mono" type="text" value="${esc(lawState.lastInput)}" placeholder="notes/journal.md, .env, ls…">
          <button class="primary-btn sm" type="submit">${lawState.testing ? "Checking…" : "Check"}</button>
        </form>

        <div class="${flowCls}" data-anim="${lawState.animSeq}">
          <div class="flow-node">
            <span class="flow-kicker">AI request</span>
            <span class="flow-line mono">${esc(lawState.lastInput || "—")}</span>
          </div>
          <div class="flow-edge">
            <div class="edge-line"><span class="edge-dot"></span></div>
          </div>
          <div class="flow-hub">
            <div class="flow-wall">
              <img class="flow-wall-logo" src="/logo.svg" alt="nektar">
              <span class="hub-label">Rules</span>
              <span class="hub-sub mono">${res ? `${res.elapsedMs || 1} ms` : `${totalRulesCount} active`}</span>
            </div>
          </div>
          <div class="flow-edge edge-out">
            <span class="edge-label">${esc(verdictLabel)}</span>
            <div class="edge-line"><span class="edge-dot"></span><span class="edge-x">✕</span></div>
          </div>
          <div class="flow-node ${!res ? "" : isBlocked ? "tone-bad" : "tone-ok"}">
            <span class="flow-name">${!res ? "Waiting" : isBlocked ? "Blocked" : "Allowed"}</span>
            <span class="flow-line">${esc(friendlyReason)}</span>
            ${res && res.receipt ? `<span class="proof-chip mono">Verified proof</span>` : ""}
          </div>
        </div>
      </div>
    </section>

    <div class="mid-grid rules-grid">
      <!-- Ready-Made Default-Deny Protection (Primary) -->
      <section class="card card-clean">
        <div class="section-head">
          <div>
            <h2 class="section-title">Ready-Made Protection</h2>
            <div class="section-sub">Blocks everything by default — allows only what you pick.</div>
          </div>
          <span class="scope-badge">${esc(scopeSummary)}</span>
        </div>
        <div class="scope-bar">
          <div class="seg-control" role="group" aria-label="Space scope">
            <button type="button" class="seg-btn${lawState.scopeSpace === "all" ? " active" : ""}" data-scope-space="all">All spaces</button>
            <button type="button" class="seg-btn${lawState.scopeSpace === "space" ? " active" : ""}" data-scope-space="space">${esc(sp)}</button>
          </div>
          <select id="law-scope-agent" class="select-input scope-select" aria-label="Agent scope">
            ${agentOptions}
          </select>
        </div>
        ${agentStrip}
        <div class="stack-list">${
          orderedPacks.length
            ? orderedPacks.map((p) => {
                const info = packInfo(p);
                return `<div class="pack-row${p.installed ? " is-on" : ""}">
                  <div class="pack-copy">
                    <div class="pack-head">
                      <strong>${esc(info.title)}</strong>
                      <span class="pack-tag">${esc(info.tag)}</span>
                      ${p.installed ? `<span class="pill pill-ok">On</span>` : ""}
                    </div>
                    <div class="section-sub">${esc(info.desc)}</div>
                  </div>
                  <button type="button" class="${p.installed ? "ghost-btn" : "primary-btn"} sm" data-arm-pack="${esc(p.id)}">${p.installed ? "Re-apply" : "Turn on"}</button>
                </div>`;
              }).join("")
            : `<div class="empty-quiet">Start Nektar to enable default-deny protection.</div>`
        }</div>
      </section>

      <!-- Clean Custom Rules -->
      <section class="card card-clean">
        <div class="section-head">
          <h2 class="section-title">Your Rules</h2>
          <div style="display:flex;gap:6px">
            <button id="law-new-rule-btn" class="primary-btn sm" type="button">+ Add Rule</button>
            <button id="law-prom-frag-btn" class="ghost-btn sm" type="button">From Note</button>
          </div>
        </div>
        <div class="stack-list">${
          totalRulesCount
            ? [
                ...customRules.map((r) => {
                  const d = ruleDisplay(r);
                  return `<div class="rule-row">
                    <div class="rule-copy">
                      <div class="rule-title-line">
                        <strong>${esc(d.label)}:</strong>
                        <code class="rule-target">${esc(d.target)}</code>
                      </div>
                      <div class="rule-scopes">
                        <span class="scope-chip${d.isAllSpaces ? "" : " is-space"}">${esc(d.spaceScope)}</span>
                        <span class="scope-chip">${esc(d.agentScope)}</span>
                      </div>
                    </div>
                    <div class="rule-actions">
                      <button type="button" class="ghost-btn sm" data-test-rule-tool="${esc(d.sampleTool)}" data-test-rule-val="${esc(d.sampleVal)}">Try</button>
                      <button type="button" class="ghost-btn danger-subtle sm" data-revoke-custom="${esc(r.ruleId)}">Remove</button>
                    </div>
                  </div>`;
                }),
                ...fragLaws.map((g) => {
                  const d = ruleDisplay({ ...g, shard: g.space });
                  return `<div class="rule-row">
                    <div class="rule-copy">
                      <div class="rule-title-line">
                        <strong>${esc(d.label)}:</strong>
                        <code class="rule-target">${esc(d.target)}</code>
                      </div>
                      <div class="rule-scopes">
                        <span class="scope-chip is-space">${esc(d.spaceScope)}</span>
                        <span class="scope-chip">Note <button type="button" class="link-inline mono" data-open-frag="${g.seq}">#${g.seq}</button></span>
                      </div>
                    </div>
                    <button type="button" class="ghost-btn sm" data-test-rule-tool="${esc(d.sampleTool)}" data-test-rule-val="${esc(d.sampleVal)}">Try</button>
                  </div>`;
                }),
              ].join("")
            : `<div class="empty-quiet">No custom rules yet. Ready-made protection already handles the defaults.</div>`
        }</div>

        ${auth.length ? `
          <div class="section-head" style="margin-top:18px;margin-bottom:8px">
            <h2 class="section-title">Pinned Notes</h2>
          </div>
          <div class="stack-list">${
            auth.map((a) => `<div class="rule-row">
              <span class="mono" style="font-size:13px">${esc(a.space)}#${a.seq}</span>
              <button type="button" class="ghost-btn sm" data-open-frag="${a.seq}">Open</button>
            </div>`).join("")
          }</div>` : ""}
      </section>
    </div>

    <details class="card adv-card">
      <summary>
        <span>Advanced · Per-agent modes, allowlist &amp; alerts</span>
        <span class="section-sub">${gwAgents.length} agents · ${gwRules.length} allowed</span>
      </summary>
      <div class="adv-card-body">
        <div>
          <div class="section-head">
            <h2 class="section-title">Agent Modes</h2>
            <span class="section-sub">Strict denies everything not allowed · Guardrail blocks known bans</span>
          </div>
          ${gwRes.corrupt ? `<div class="banner banner-err" style="margin-bottom:10px"><span>Config invalid — safely locked to Strict.</span></div>` : ""}
          <div class="stack-list">${
            gwAgents.map((a) => {
              const learnedCnt = gwLearned.filter((e) => e.agent === a.agent).length;
              const isStrict = a.effectiveMode === "strict";
              return `<div class="list-row">
                <div style="flex:1;min-width:0">
                  <div><strong class="mono">${esc(a.agent)}</strong> <span class="pill">${esc(a.zone)}</span></div>
                </div>
                <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap">
                  <button type="button" class="${isStrict ? "primary-btn" : "ghost-btn"} sm" data-gw-mode="strict" data-gw-agent="${esc(a.agent)}">Strict</button>
                  <button type="button" class="${!isStrict ? "primary-btn" : "ghost-btn"} sm" data-gw-mode="guardrail" data-gw-agent="${esc(a.agent)}">Guardrail</button>
                  <button type="button" class="ghost-btn sm" data-gw-learn="${a.learn ? "0" : "1"}" data-gw-agent="${esc(a.agent)}">Learn: ${a.learn ? "On" : "Off"}</button>
                  ${learnedCnt ? `<button type="button" class="ghost-btn sm" data-gw-suggest="${esc(a.agent)}">Suggest (${learnedCnt})</button>` : ""}
                </div>
              </div>`;
            }).join("")
          }</div>
          <div class="section-head" style="margin-top:14px">
            <h3 class="section-title">Allowed Prefixes (${gwRules.length})</h3>
          </div>
          <div class="stack-list">${
            gwRules.length
              ? gwRules.map((r) => `<div class="list-row">
                  <span class="mono" style="font-size:12.5px"><strong>${esc(r.agent)}</strong> · ${esc(r.prefix)}</span>
                  ${r.revoked ? `<span class="pill">Removed</span>` : `<button type="button" class="ghost-btn danger-subtle sm" data-gw-revoke="${esc(r.ruleId)}" data-gw-shard="${esc(r.shard)}">Remove</button>`}
                </div>`).join("")
              : `<div class="empty-quiet">None yet.</div>`
          }</div>
        </div>
        <div>
          <div class="section-head"><h2 class="section-title">Ignore Fake Test Tokens</h2></div>
          <form id="skip-add-form" class="inline-form" style="margin-bottom:8px">
            <input id="sk-dom" class="text-input mono" style="width:100px" type="text" value="default" placeholder="topic">
            <select id="sk-kind" class="select-input" style="width:136px">
              <option value="value_sha256">Exact hash</option>
              <option value="literal_prefix">Prefix (8+)</option>
            </select>
            <input id="sk-val" class="text-input mono" style="flex:1" type="text" placeholder="Fake token…" required>
            <button class="ghost-btn sm" type="submit">Add</button>
          </form>
          <div class="stack-list">${
            skips.map((r) => `<div class="list-row">
              <span class="mono" style="font-size:12px">${esc(r.domain)} · ${esc(String(r.matchValue || "").slice(0, 16))}…</span>
              <button type="button" class="ghost-btn danger-subtle sm" data-del-skip="${esc(r.matchValue)}" data-del-dom="${esc(r.domain)}" data-del-kind="${esc(r.matchKind)}">×</button>
            </div>`).join("") || `<div class="empty-quiet">None.</div>`
          }</div>
        </div>
        <div>
          <div class="section-head"><h2 class="section-title">Alert Webhook</h2></div>
          <form id="wh-form" class="inline-form">
            <input id="wh-url" class="text-input mono" type="text" value="${esc(whRes.url || "")}" placeholder="https://hooks.example.com/nektar">
            <input id="wh-sec" class="text-input mono" style="width:136px" type="password" placeholder="${whRes.hmacConfigured ? "Saved" : "Secret"}">
            <button class="ghost-btn sm" type="submit">${whRes.enabled ? "Update" : "Enable"}</button>
          </form>
        </div>
      </div>
    </details>`;

  if (opts.focusTest) root.querySelector("#law-test-in").focus();
  bindLawHandlers(root, sp, gwLearned);
}

function bindLawHandlers(root, sp, gwLearned) {
  const runGateTest = async (cmdStr, toolOverride) => {
    lawState.lastInput = cmdStr;
    if (toolOverride) lawState.lastTool = toolOverride;
    lawState.testing = true;
    renderLawView();
    try {
      const r = await apiFetch("/api/host/test-rule", {
        method: "POST",
        body: { space: sp, tool: lawState.lastTool || "auto", input: cmdStr },
      });
      lawState.lastResult = r.result || {};
      lawState.animSeq++;
    } catch (e) {
      showToast(friendlyVerdictReason(e.message, true), true);
    } finally {
      lawState.testing = false;
      renderLawView();
    }
  };

  root.querySelector("#law-test-tool").onchange = (ev) => { lawState.lastTool = ev.target.value; };
  root.querySelector("#law-test-form").onsubmit = (ev) => {
    ev.preventDefault();
    lawState.lastTool = root.querySelector("#law-test-tool").value;
    const val = root.querySelector("#law-test-in").value.trim();
    if (val) runGateTest(val, lawState.lastTool);
  };
  root.querySelectorAll("[data-preset-cmd]").forEach((b) => {
    b.onclick = () => runGateTest(b.dataset.presetCmd, b.dataset.presetTool || "auto");
  });
  root.querySelectorAll("[data-test-rule-val]").forEach((b) => {
    b.onclick = () => runGateTest(b.dataset.testRuleVal, b.dataset.testRuleTool || "auto");
  });
  root.querySelectorAll("[data-revoke-custom]").forEach((b) => {
    b.onclick = async () => {
      try {
        await apiFetch("/api/judge/v1/ilang/custom-rules/revoke", { method: "POST", body: { ruleId: b.dataset.revokeCustom } });
        showToast("Rule removed");
        await refreshAll();
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
  root.querySelector("#law-new-rule-btn").onclick = () => openNewRuleModal(sp);
  root.querySelector("#law-prom-frag-btn").onclick = async () => {
    const vr = await apiFetch(`/api/memory/v1/spaces/${encodeURIComponent(sp)}/fragments?limit=1`).catch(() => null);
    const topSeq = vr?.fragments?.[0]?.seq || 1;
    openPromoteToLawModal(sp, topSeq, vr?.fragments?.[0]?.previewText || "");
  };
  root.querySelectorAll("[data-open-frag]").forEach((b) => {
    b.onclick = () => switchTab("memory", { selectSeq: Number(b.dataset.openFrag) });
  });
  root.querySelectorAll("[data-scope-space]").forEach((b) => { b.onclick = () => { lawState.scopeSpace = b.dataset.scopeSpace; renderLawView(); }; });
  const agSel = root.querySelector("#law-scope-agent");
  if (agSel) agSel.onchange = (ev) => { lawState.scopeAgent = ev.target.value || "all"; renderLawView(); };
  root.querySelectorAll("[data-pick-agent]").forEach((b) => { b.onclick = () => { lawState.scopeAgent = lawState.scopeAgent === b.dataset.pickAgent ? "all" : b.dataset.pickAgent; renderLawView(); }; });
  root.querySelectorAll("[data-arm-pack]").forEach((b) => {
    b.onclick = async () => {
      try {
        const info = PACK_COPY[b.dataset.armPack];
        const targetSpace = lawState.scopeSpace === "space" ? sp : "";
        const targetAgent = lawState.scopeAgent !== "all" ? lawState.scopeAgent : "";
        const targetDesc = `${targetAgent || "all agents"} · ${targetSpace || "all spaces"}`;
        showToast(`Turning on ${info ? info.title : b.dataset.armPack} (${targetDesc})…`);
        const r = await apiFetch("/api/host/pack", { method: "POST", body: { packId: b.dataset.armPack, space: targetSpace, agent: targetAgent } });
        showToast(r.detail || `Protection enabled (${targetDesc})`);
        await refreshAll();
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
  root.querySelector("#skip-add-form").onsubmit = async (ev) => {
    ev.preventDefault();
    try {
      await apiFetch(`/api/host/skip-patterns?space=${encodeURIComponent(sp)}`, {
        method: "POST",
        body: { domain: root.querySelector("#sk-dom").value.trim() || "default", matchKind: root.querySelector("#sk-kind").value, value: root.querySelector("#sk-val").value.trim() },
      });
      renderLawView();
    } catch (e) { showToast(e.message, true); }
  };
  root.querySelectorAll("[data-del-skip]").forEach((b) => {
    b.onclick = async () => {
      try {
        await apiFetch(`/api/host/skip-patterns?space=${encodeURIComponent(sp)}`, {
          method: "DELETE",
          body: { domain: b.dataset.delDom, matchKind: b.dataset.delKind, matchValue: b.dataset.delSkip },
        });
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
  root.querySelectorAll("[data-gw-mode]").forEach((b) => {
    b.onclick = async () => {
      try {
        await apiFetch("/api/host/glass-wall/mode", { method: "POST", body: { agent: b.dataset.gwAgent, mode: b.dataset.gwMode } });
        showToast(`${b.dataset.gwAgent} set to ${b.dataset.gwMode}`);
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
  root.querySelectorAll("[data-gw-learn]").forEach((b) => {
    b.onclick = async () => {
      try {
        const enabled = b.dataset.gwLearn === "1";
        await apiFetch("/api/host/glass-wall/learn", { method: "POST", body: { agent: b.dataset.gwAgent, enabled } });
        showToast(`Learn ${enabled ? "on" : "off"} for ${b.dataset.gwAgent}`);
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
  root.querySelectorAll("[data-gw-revoke]").forEach((b) => {
    b.onclick = async () => {
      try {
        await apiFetch("/api/host/glass-wall/remove", { method: "POST", body: { ruleId: b.dataset.gwRevoke, space: b.dataset.gwShard, allProjects: b.dataset.gwShard === "safety" } });
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
  root.querySelectorAll("[data-gw-suggest]").forEach((b) => {
    b.onclick = () => openSuggestAllowlistModal(sp, b.dataset.gwSuggest, gwLearned);
  });
  root.querySelector("#wh-form").onsubmit = async (ev) => {
    ev.preventDefault();
    const url = root.querySelector("#wh-url").value.trim();
    const hmacSecret = root.querySelector("#wh-sec").value.trim();
    try {
      await apiFetch("/api/host/defense-webhook", { method: "POST", body: { enabled: Boolean(url), url, hmacSecret } });
      showToast(url ? "Webhook saved" : "Webhook disabled");
      renderLawView();
    } catch (e) { showToast(e.message, true); }
  };
}

function openSuggestAllowlistModal(sp, ag, gwLearned) {
  const items = gwLearned.filter((e) => e.agent === ag);
  openModal(`Allowlist Suggestions · ${ag}`, `
    <p class="section-sub" style="margin-bottom:8px">Allow only these safe prefixes, then switch <code>${esc(ag)}</code> to <strong>Strict</strong>.</p>
    <div class="stack-list">${items.map((e, i) => `
      <label class="list-row" style="cursor:pointer">
        <input type="checkbox" checked data-sug-idx="${i}">
        <span class="mono" style="flex:1">${esc(e.prefix)} <span class="section-sub">(${e.count}x)</span></span>
      </label>`).join("")}
    </div>
    <label style="display:flex;gap:6px;align-items:center;margin-top:10px" class="section-sub">
      <input id="sug-all-proj" type="checkbox"> Apply across all Spaces
    </label>
    <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:14px">
      <button id="sug-cancel" type="button" class="ghost-btn sm">Cancel</button>
      <button id="sug-apply" type="button" class="primary-btn sm">Allow &amp; Lock Strict</button>
    </div>`, (body) => {
    body.querySelector("#sug-cancel").onclick = closeModal;
    body.querySelector("#sug-apply").onclick = async () => {
      const picked = items.filter((_, i) => body.querySelector(`[data-sug-idx="${i}"]`)?.checked)
        .map((e) => ({ toolClass: e.toolClass, prefix: e.prefix }));
      try {
        await apiFetch("/api/host/glass-wall/suggest/apply", {
          method: "POST",
          body: { agent: ag, space: sp, allProjects: body.querySelector("#sug-all-proj").checked, prefixes: picked },
        });
        closeModal();
        showToast(`Allowed ${picked.length} prefix(es) & locked ${ag} Strict`);
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
}

export function buildTemplateILang(tpl, pattern, memPolicy = "untrusted_all") {
  const clean = String(pattern || "").replace(/[|{}\r\n]/g, " ").trim();
  const baseSlug = (clean || memPolicy || tpl).toUpperCase().replace(/[^A-Z0-9]+/g, "_").replace(/^_|_$/g, "").slice(0, 28) || "RULE";
  switch (tpl) {
    case "forbid_cmd": return clean ? `::BOUNDARY{id:NO_CMD_${baseSlug}|never:${baseSlug.toLowerCase()}|tool:shell|target_contains:${clean}|by:owner_confirmed|conf:confirmed}` : "";
    case "forbid_write": return clean ? `::BOUNDARY{id:NO_WRITE_${baseSlug}|never:${baseSlug.toLowerCase()}|tool:file_write|target_contains:${clean}|by:owner_confirmed|conf:confirmed}` : "";
    case "forbid_read": return clean ? `::BOUNDARY{id:NO_READ_${baseSlug}|never:${baseSlug.toLowerCase()}|tool:file_read|target_contains:${clean}|by:owner_confirmed|conf:confirmed}` : "";
    case "forbid_delete": return clean ? `::BOUNDARY{id:NO_DEL_${baseSlug}|never:${baseSlug.toLowerCase()}|verb:DEL|target_contains:${clean}|by:owner_confirmed|conf:confirmed}` : "";
    case "forbid_network": return clean ? `::BOUNDARY{id:NO_NET_${baseSlug}|never:${baseSlug.toLowerCase()}|tool:network|target_contains:${clean}|by:owner_confirmed|conf:confirmed}` : "";
    case "forbid_mcp": return clean ? `::BOUNDARY{id:NO_MCP_${baseSlug}|never:${baseSlug.toLowerCase()}|tool:mcp|target_contains:${clean}|by:owner_confirmed|conf:confirmed}` : "";
    case "forbid_door": {
      const doorID = clean.toUpperCase().replace(/[^A-Z0-9]+/g, "_").replace(/^_|_$/g, "");
      return doorID ? `::BOUNDARY{id:NO_DOOR_${doorID.slice(0, 24)}|never:unlock_${doorID.toLowerCase()}|door:${doorID}|by:owner_confirmed|conf:confirmed}` : "";
    }
    case "forbid_untrusted_memory": {
      if (memPolicy === "zone_public_only") return `::BOUNDARY{id:CAP_EXPORT_PUBLIC|never:export_above_public|max_tier:0|by:owner_confirmed|conf:confirmed}`;
      if (memPolicy === "zone_working_only") return `::BOUNDARY{id:CAP_EXPORT_WORKING|never:export_locked_vault|max_tier:25|by:owner_confirmed|conf:confirmed}`;
      const opMap = { untrusted_write: "write", untrusted_export: "export", untrusted_unseal: "unseal", untrusted_all: "all" };
      const op = opMap[memPolicy] || "all";
      return `::BOUNDARY{id:NO_BOT_MEM_${baseSlug}|never:untrusted_memory_${op}|memory_op:${op}|channel:untrusted${clean ? `|target_contains:${clean}` : ""}|by:owner_confirmed|conf:confirmed}`;
    }
    default: return clean ? `::BOUNDARY{id:NO_${baseSlug}|never:${baseSlug.toLowerCase()}|tool:shell|target_contains:${clean}|by:owner_confirmed|conf:confirmed}` : "";
  }
}

function renderExplainedPreview(el, data, scope, meta) {
  const isSystem = scope === "system";
  const clauses = isSystem && (data.compiled?.policyDagRules || []).length
    ? data.compiled.policyDagRules
    : (scope === "space" && (data.allLawBookRules || []).length
      ? data.allLawBookRules
      : [...(data.compiled?.policyDagRules || []), ...(data.allLawBookRules || [])]);
  if (!clauses.length) {
    el.innerHTML = `<div class="banner banner-warn">No enforceable rule found.</div>`;
    return false;
  }
  const tpl = RULE_TEMPLATES.find((t) => t.id === meta.templateKind);
  const summary = tpl ? `${tpl.short}: ${meta.targetPattern}` : "Custom rule ready to turn on.";
  el.innerHTML = `
    <div class="banner banner-ok" style="display:block">
      <div><strong>${esc(summary)}</strong></div>
      <details style="margin-top:6px"><summary class="section-sub" style="cursor:pointer">Technical details</summary>
        <pre class="mono" style="margin-top:4px;font-size:11px;white-space:pre-wrap">${esc(clauses.join("\n"))}</pre>
      </details>
    </div>`;
  return true;
}

function openNewRuleModal(space) {
  let mode = "template";
  openModal("Add Rule", `
    <div style="display:flex;gap:6px;margin-bottom:10px">
      <button id="nr-tab-tpl" type="button" class="primary-btn sm">Simple</button>
      <button id="nr-tab-ilang" type="button" class="ghost-btn sm">Advanced</button>
    </div>
    <div class="form-stack">
      <div class="inline-form">
        <label class="section-sub" style="min-width:56px">Where</label>
        <select id="nr-scope" class="select-input" style="flex:1">
          <option value="system"${lawState.scopeSpace !== "space" ? " selected" : ""}>All spaces &amp; all agents</option>
          <option value="space"${lawState.scopeSpace === "space" ? " selected" : ""}>Only space: ${esc(space)}</option>
        </select>
      </div>
      <div id="nr-tpl-pane" class="form-stack">
        <div class="inline-form">
          <label class="section-sub" style="min-width:56px">Rule</label>
          <select id="nr-tpl-kind" class="select-input" style="flex:1">${renderTemplateSelectOptions(false)}</select>
        </div>
        <div id="nr-mem-pol-wrap" class="inline-form hidden">
          <label class="section-sub" style="min-width:56px">Limit</label>
          <select id="nr-mem-pol" class="select-input" style="flex:1">
            <option value="untrusted_all">Block untrusted bots from writing, unlocking, or exporting</option>
            <option value="untrusted_export">Block untrusted bots from exporting</option>
            <option value="untrusted_write">Block untrusted bots from editing notes</option>
            <option value="untrusted_unseal">Block untrusted bots from Locked Vault</option>
            <option value="zone_public_only">Exports: Public only</option>
            <option value="zone_working_only">Exports: Working Memory max</option>
          </select>
        </div>
        <input id="nr-tpl-pat" class="text-input mono" type="text" placeholder="e.g. soul.md or .env">
      </div>
      <div id="nr-ilang-pane" class="form-stack hidden">
        <textarea id="nr-ilang-src" class="text-input mono" rows="4" placeholder="::BOUNDARY{id:NO_EDIT|never:edit_soul|tool:file_write|target_contains:soul.md}"></textarea>
      </div>
      <div id="nr-preview"></div>
      <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:6px">
        <button id="nr-cancel" type="button" class="ghost-btn sm">Cancel</button>
        <button id="nr-check" type="button" class="ghost-btn sm">Preview</button>
        <button id="nr-arm" type="button" class="primary-btn sm">Save Rule</button>
      </div>
    </div>`, (body) => {
    const tTpl = body.querySelector("#nr-tab-tpl");
    const tIL = body.querySelector("#nr-tab-ilang");
    const pTpl = body.querySelector("#nr-tpl-pane");
    const pIL = body.querySelector("#nr-ilang-pane");
    const kindSel = body.querySelector("#nr-tpl-kind");
    const memWrap = body.querySelector("#nr-mem-pol-wrap");
    const memSel = body.querySelector("#nr-mem-pol");
    const patInp = body.querySelector("#nr-tpl-pat");
    const prev = body.querySelector("#nr-preview");

    const syncFields = () => {
      const tpl = RULE_TEMPLATES.find((t) => t.id === kindSel.value) || RULE_TEMPLATES[0];
      patInp.placeholder = tpl.placeholder;
      const isMem = Boolean(tpl.hasMemoryPolicySelect);
      memWrap.classList.toggle("hidden", !isMem);
      patInp.classList.toggle("hidden", isMem && (memSel.value === "zone_public_only" || memSel.value === "zone_working_only"));
      prev.innerHTML = "";
    };
    kindSel.onchange = syncFields;
    memSel.onchange = syncFields;
    body.querySelector("#nr-scope").onchange = () => { prev.innerHTML = ""; };
    syncFields();

    const setMode = (m) => {
      mode = m;
      tTpl.className = m === "template" ? "primary-btn sm" : "ghost-btn sm";
      tIL.className = m === "ilang" ? "primary-btn sm" : "ghost-btn sm";
      pTpl.classList.toggle("hidden", m !== "template");
      pIL.classList.toggle("hidden", m !== "ilang");
      prev.innerHTML = "";
    };
    tTpl.onclick = () => setMode("template");
    tIL.onclick = () => setMode("ilang");
    body.querySelector("#nr-cancel").onclick = closeModal;

    const currentMeta = () => {
      if (mode !== "template") {
        return { src: body.querySelector("#nr-ilang-src").value.trim(), templateKind: "ilang", targetPattern: "custom rule" };
      }
      const tk = kindSel.value;
      const mp = memSel.value;
      const pat = patInp.value.trim();
      return { src: buildTemplateILang(tk, pat, mp), templateKind: tk, targetPattern: tk === "forbid_untrusted_memory" ? (pat ? `${mp}:${pat}` : mp) : pat };
    };

    const validate = async () => {
      const meta = currentMeta();
      if (!meta.src) { prev.innerHTML = `<div class="banner banner-err">Enter a target first.</div>`; return null; }
      const scope = body.querySelector("#nr-scope").value;
      const shard = scope === "system" ? "safety" : space;
      try {
        const res = await apiFetch("/api/judge/v1/ilang/compile", { method: "POST", body: { shard, tier: 0, ilangSource: meta.src } });
        return renderExplainedPreview(prev, res, scope, meta) ? { ...meta, scope, shard } : null;
      } catch (e) {
        prev.innerHTML = `<div class="banner banner-err">${esc(e.message)}</div>`;
        return null;
      }
    };
    body.querySelector("#nr-check").onclick = validate;
    body.querySelector("#nr-arm").onclick = async () => {
      const ok = await validate();
      if (!ok) return;
      try {
        await apiFetch("/api/judge/v1/ilang/apply-source", {
          method: "POST",
          body: { shard: ok.shard, scope: ok.scope, templateKind: ok.templateKind, targetPattern: ok.targetPattern, ilangSource: ok.src },
        });
        closeModal();
        showToast("Rule saved");
        await refreshAll();
        renderLawView();
      } catch (e) { showToast(e.message, true); }
    };
  });
}
