import { apiFetch, esc, showToast, refreshAll } from "./app.js";

let cachedSchema = null;

const defaultBuilderSpec = () => ({
  effect: "deny",
  isRule: true,
  zone: "context",
  space: "",
  title: "",
  subjectScope: "all_agents",
  agents: [],
  actionScope: "all_agent_tools",
  classes: [],
  targets: [],
  limitAmount: 0,
  currency: "",
  conditionGroups: [
    { all: [{ kind: "agent_age", negated: false, op: "ge", field: "", value: "", seconds: 600 }] },
  ],
});

let builderSpec = defaultBuilderSpec();

export async function fetchRuleSchema() {
  if (cachedSchema) return cachedSchema;
  try {
    cachedSchema = await apiFetch("/api/judge/v1/rules/schema");
  } catch {
    cachedSchema = {
      effects: ["deny", "allow", "require_approval"],
      zones: ["context", "public"],
      subjectScopes: ["all_agents", "agent", "untrusted_channels"],
      actionScopes: ["all_agent_tools", "tool_classes", "memory_ops", "doors", "spend"],
      toolClasses: ["shell", "file_read", "file_write", "file_delete", "network", "mcp"],
      memoryOps: ["memory_read", "memory_write", "memory_export", "memory_unseal", "memory_forget"],
      matchModes: ["wildcard", "contains", "prefix", "exact"],
      conditionKinds: ["agent_age", "time_window", "consensus_window", "fragment_attr", "runtime_state", "sub_rule"],
      compareOps: ["ge", "gt", "le", "lt", "eq", "neq"],
      timeZones: ["local", "utc"],
      fragmentFields: ["space", "zone", "domain", "source", "tainted", "tag", "created_age_sec"],
      runtimeStates: ["untrusted_channel", "quorum_signed", "no_funds", "unattended", "git_branch", "prior_call"],
    };
  }
  return cachedSchema;
}

export async function mountPendingDraftsAndBuilder(root, sp, onCompiledCard, existingRules = []) {
  const draftsMount = root.querySelector("#rb-drafts-mount");
  const builderMount = root.querySelector("#rb-builder-mount");
  const [schema, draftsRes] = await Promise.all([
    fetchRuleSchema(),
    draftsMount ? apiFetch("/api/judge/v1/rules/drafts?status=pending").catch(() => ({ drafts: [] })) : Promise.resolve({ drafts: [] }),
  ]);

  if (draftsMount) {
    const drafts = draftsRes?.drafts || [];
    if (!drafts.length) {
      draftsMount.innerHTML = "";
    } else {
      draftsMount.innerHTML = `
        <div class="card" style="padding:10px 12px;margin-bottom:10px;border-color:rgba(245,158,11,0.4)">
          <div style="font-size:12px;font-weight:600;margin-bottom:6px">Pending rule drafts from Memory (${drafts.length})</div>
          ${drafts.map((d) => `
            <div style="display:flex;align-items:center;justify-content:space-between;gap:8px;padding:6px 0;border-top:1px solid rgba(255,255,255,0.06)">
              <div style="font-size:12px;min-width:0;overflow:hidden;text-overflow:ellipsis">${esc(d.prose || d.ilangSource || d.id)}</div>
              <div style="display:flex;gap:6px;flex-shrink:0">
                <button type="button" class="primary-btn sm" data-rb-draft-approve="${esc(d.id)}">Confirm</button>
                <button type="button" class="ghost-btn sm" data-rb-draft-dismiss="${esc(d.id)}">Dismiss</button>
              </div>
            </div>
          `).join("")}
        </div>`;
      draftsMount.querySelectorAll("[data-rb-draft-approve]").forEach((btn) => {
        btn.addEventListener("click", async () => {
          const id = btn.getAttribute("data-rb-draft-approve");
          try {
            await apiFetch(`/api/judge/v1/rules/drafts/${encodeURIComponent(id)}/decide`, { method: "POST", body: { approve: true } });
            showToast("Rule draft confirmed & active");
            await refreshAll();
          } catch (e) { showToast(e.message, true); }
        });
      });
      draftsMount.querySelectorAll("[data-rb-draft-dismiss]").forEach((btn) => {
        btn.addEventListener("click", async () => {
          const id = btn.getAttribute("data-rb-draft-dismiss");
          try {
            await apiFetch(`/api/judge/v1/rules/drafts/${encodeURIComponent(id)}/decide`, { method: "POST", body: { approve: false } });
            showToast("Draft dismissed");
            await refreshAll();
          } catch (e) { showToast(e.message, true); }
        });
      });
    }
  }

  if (!builderMount) return;
  const opt = (vals, cur, labels) => (vals || []).map((v) => `<option value="${esc(v)}"${v === cur ? " selected" : ""}>${esc(labels?.[v] || v)}</option>`).join("");
  const effectLabels = {
    deny: "Block action",
    allow: "Allow (exception)",
    require_approval: "Ask me first",
  };
  const zoneLabels = {
    context: "Normal guard (exceptions allowed)",
    public: "Hard lock (always wins, no exceptions)",
  };
  const subjectLabels = {
    all_agents: "Every AI bot",
    agent: "Specific bot(s)",
    untrusted_channels: "Untrusted web/chat",
  };
  const actionLabels = {
    all_agent_tools: "All AI actions (files, tools, web, vault)",
    tool_classes: "Specific tool types",
    memory_ops: "Memory read/write",
    doors: "Secret Vault keys",
    spend: "Spending cap",
  };
  const kindLabels = {
    agent_age: "Bot registered age",
    time_window: "Daily hours (e.g. 10:00-14:00)",
    consensus_window: "Consensus clock window",
    fragment_attr: "Note property",
    runtime_state: "Live situation",
    sub_rule: "Builds on existing rule",
  };
  const opLabels = {
    ge: "at least (>=)",
    gt: "more than (>)",
    le: "at most (<=)",
    lt: "less than (<)",
    eq: "is",
    neq: "is not",
  };
  const timeOpLabels = { eq: "during", neq: "outside" };
  const tzLabels = { local: "Local time", utc: "UTC time" };
  const runtimeLabels = {
    untrusted_channel: "From untrusted web/chat",
    quorum_signed: "You approved it",
    no_funds: "Balance is empty",
    unattended: "Running unattended",
    git_branch: "Git branch is",
    prior_call: "Right after running",
  };
  const subRuleOpts = (existingRules || []).filter((it) => it.enabled).map((it) => {
    const slug = String(it.title || it.what || it.id || "").toLowerCase().replace(/[^a-z0-9]+/g, "_").replace(/^_+|_+$/g, "");
    return { slug: it.customRuleId || slug || it.id, label: it.title || it.what };
  });

  builderMount.innerHTML = `
    <details style="margin:8px 0 10px 0;padding:8px 10px;border:1px solid rgba(255,255,255,0.08);border-radius:8px;font-size:12px">
      <summary style="cursor:pointer;font-weight:600">Step-by-step builder (no AI needed)</summary>
      <div style="display:flex;flex-wrap:wrap;gap:6px;margin-top:8px;align-items:center">
        <select id="rb-effect" class="input sm">${opt(schema.effects, builderSpec.effect, effectLabels)}</select>
        <select id="rb-zone" class="input sm">${opt(schema.zones, builderSpec.zone, zoneLabels)}</select>
        <select id="rb-subject" class="input sm">${opt(schema.subjectScopes, builderSpec.subjectScope, subjectLabels)}</select>
        <input id="rb-agents" class="input sm" style="width:120px;${builderSpec.subjectScope === "agent" ? "" : "display:none"}" placeholder="claude, hermes" value="${esc((builderSpec.agents || []).join(", "))}">
        <select id="rb-action" class="input sm">${opt(schema.actionScopes, builderSpec.actionScope, actionLabels)}</select>
      </div>
      <div id="rb-groups" style="margin-top:8px;display:flex;flex-direction:column;gap:6px">
        ${builderSpec.conditionGroups.map((g, gi) => `
          <div style="padding:6px 8px;border:1px dashed rgba(255,255,255,0.14);border-radius:6px">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:4px">
              <span style="opacity:.8">${gi === 0 ? "Only when all of these match" : "OR when all of these match"}</span>
              <div style="display:flex;gap:4px">
                <button type="button" class="ghost-btn sm" data-rb-add-cond="${gi}">+ Also require</button>
                ${builderSpec.conditionGroups.length > 1 ? `<button type="button" class="ghost-btn sm" data-rb-del-grp="${gi}">×</button>` : ""}
              </div>
            </div>
            ${g.all.map((c, ci) => `
              <div style="display:flex;flex-wrap:wrap;gap:4px;margin-top:4px;align-items:center">
                <label style="display:flex;align-items:center;gap:2px"><input type="checkbox" data-rb-neg="${gi}:${ci}"${c.negated ? " checked" : ""}>Not</label>
                <select class="input sm" data-rb-kind="${gi}:${ci}">${opt(schema.conditionKinds, c.kind, kindLabels)}</select>
                ${c.kind === "time_window"
                  ? `<select class="input sm" data-rb-op="${gi}:${ci}">${opt(["eq", "neq"], c.op === "neq" ? "neq" : "eq", timeOpLabels)}</select>`
                  : `<select class="input sm" data-rb-op="${gi}:${ci}">${opt(schema.compareOps, c.op, opLabels)}</select>`}
                ${c.kind === "time_window" ? `<select class="input sm" data-rb-field="${gi}:${ci}">${opt(schema.timeZones || ["local", "utc"], c.field || "local", tzLabels)}</select>` : ""}
                ${c.kind === "fragment_attr" ? `<select class="input sm" data-rb-field="${gi}:${ci}">${opt(schema.fragmentFields, c.field || "tag")}</select>` : ""}
                ${c.kind === "runtime_state" ? `<select class="input sm" data-rb-field="${gi}:${ci}">${opt(schema.runtimeStates, c.field || "untrusted_channel", runtimeLabels)}</select>` : ""}
                ${c.kind === "sub_rule" && subRuleOpts.length
                  ? `<select class="input sm" data-rb-val="${gi}:${ci}">${(() => { if (!c.value) c.value = subRuleOpts[0].slug; return subRuleOpts.map((sr) => `<option value="${esc(sr.slug)}"${sr.slug === c.value ? " selected" : ""}>${esc(sr.label)}</option>`).join(""); })()}</select>`
                  : (c.kind === "agent_age" || c.kind === "consensus_window" || (c.kind === "fragment_attr" && c.field === "created_age_sec")
                    ? `<input type="number" min="1" class="input sm" style="width:90px" data-rb-sec="${gi}:${ci}" value="${esc(c.seconds || 600)}" placeholder="seconds">`
                    : `<input type="text" class="input sm" style="width:130px" data-rb-val="${gi}:${ci}" value="${esc(c.value)}" placeholder="${c.kind === "time_window" ? "10:00-14:00" : (c.kind === "sub_rule" ? "existing_rule" : "medical / main / true")}">`)}
                <button type="button" class="ghost-btn sm" data-rb-del-cond="${gi}:${ci}">×</button>
              </div>
            `).join("")}
          </div>
        `).join("")}
      </div>
      <div style="display:flex;gap:6px;margin-top:8px">
        <button type="button" class="ghost-btn sm" id="rb-add-group">+ Or another case</button>
        <button type="button" class="primary-btn sm" id="rb-compile-btn">Preview Rule</button>
      </div>
    </details>`;

  const redraw = () => mountPendingDraftsAndBuilder(root, sp, onCompiledCard, existingRules);
  builderMount.querySelector("#rb-effect")?.addEventListener("change", (e) => { builderSpec.effect = e.target.value; });
  builderMount.querySelector("#rb-zone")?.addEventListener("change", (e) => { builderSpec.zone = e.target.value; });
  builderMount.querySelector("#rb-subject")?.addEventListener("change", (e) => { builderSpec.subjectScope = e.target.value; redraw(); });
  builderMount.querySelector("#rb-agents")?.addEventListener("input", (e) => {
    builderSpec.agents = e.target.value.split(",").map((s) => s.trim().toLowerCase()).filter(Boolean);
  });
  builderMount.querySelector("#rb-action")?.addEventListener("change", (e) => { builderSpec.actionScope = e.target.value; });
  builderMount.querySelector("#rb-add-group")?.addEventListener("click", () => {
    builderSpec.conditionGroups.push({ all: [{ kind: "fragment_attr", negated: false, op: "eq", field: "tag", value: "medical", seconds: 0 }] });
    redraw();
  });
  builderMount.querySelectorAll("[data-rb-del-grp]").forEach((b) => b.addEventListener("click", () => {
    builderSpec.conditionGroups.splice(Number(b.getAttribute("data-rb-del-grp")), 1);
    redraw();
  }));
  builderMount.querySelectorAll("[data-rb-add-cond]").forEach((b) => b.addEventListener("click", () => {
    builderSpec.conditionGroups[Number(b.getAttribute("data-rb-add-cond"))].all.push({ kind: "runtime_state", negated: false, op: "eq", field: "untrusted_channel", value: "true", seconds: 0 });
    redraw();
  }));
  builderMount.querySelectorAll("[data-rb-del-cond]").forEach((b) => b.addEventListener("click", () => {
    const [gi, ci] = b.getAttribute("data-rb-del-cond").split(":").map(Number);
    builderSpec.conditionGroups[gi].all.splice(ci, 1);
    redraw();
  }));
  builderMount.querySelectorAll("[data-rb-neg]").forEach((el) => el.addEventListener("change", () => {
    const [gi, ci] = el.getAttribute("data-rb-neg").split(":").map(Number);
    builderSpec.conditionGroups[gi].all[ci].negated = el.checked;
  }));
  builderMount.querySelectorAll("[data-rb-kind]").forEach((el) => el.addEventListener("change", () => {
    const [gi, ci] = el.getAttribute("data-rb-kind").split(":").map(Number);
    const c = builderSpec.conditionGroups[gi].all[ci];
    c.kind = el.value;
    c.field = el.value === "time_window" ? "local" : (el.value === "fragment_attr" ? "tag" : (el.value === "runtime_state" ? "untrusted_channel" : ""));
    c.op = el.value === "time_window" || el.value === "runtime_state" || el.value === "sub_rule" ? "eq" : "ge";
    c.seconds = (el.value === "agent_age" || el.value === "consensus_window") ? 600 : 0;
    c.value = el.value === "time_window" ? "10:00-14:00" : (el.value === "runtime_state" ? "true" : "");
    redraw();
  }));
  builderMount.querySelectorAll("[data-rb-op]").forEach((el) => el.addEventListener("change", () => {
    const [gi, ci] = el.getAttribute("data-rb-op").split(":").map(Number);
    builderSpec.conditionGroups[gi].all[ci].op = el.value;
  }));
  builderMount.querySelectorAll("[data-rb-field]").forEach((el) => el.addEventListener("change", () => {
    const [gi, ci] = el.getAttribute("data-rb-field").split(":").map(Number);
    builderSpec.conditionGroups[gi].all[ci].field = el.value;
    redraw();
  }));
  builderMount.querySelectorAll("[data-rb-sec]").forEach((el) => el.addEventListener("input", () => {
    const [gi, ci] = el.getAttribute("data-rb-sec").split(":").map(Number);
    builderSpec.conditionGroups[gi].all[ci].seconds = Number(el.value) || 0;
  }));
  builderMount.querySelectorAll("[data-rb-val]").forEach((el) => el.addEventListener("input", () => {
    const [gi, ci] = el.getAttribute("data-rb-val").split(":").map(Number);
    builderSpec.conditionGroups[gi].all[ci].value = el.value;
  }));
  builderMount.querySelector("#rb-compile-btn")?.addEventListener("click", async () => {
    try {
      const res = await apiFetch("/api/judge/v1/ilang/typeahead", {
        method: "POST",
        body: { input: "", space: sp, spec: builderSpec },
      });
      if (onCompiledCard) onCompiledCard(res);
      if (res.status !== "card" && res.fixHint) showToast(res.fixHint, true);
    } catch (e) { showToast(e.message, true); }
  });
}
