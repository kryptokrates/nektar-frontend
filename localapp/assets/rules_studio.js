import { apiFetch, esc, showToast } from "./app.js";

const studioState = {
  isolated: true, // true = test displayed Rule / Rule Set; false = test against all enabled rules
  moreOpen: false,
  userTouchedTarget: false,
  activeScenarioIdx: 0,
  lastSeedKey: "",
  probe: {
    actor: "claude",
    actionClass: "file_read",
    target: ".env",
    amount: 2500,
    currency: "sats",
    quorumSigned: false,
    night: false,
    unattended: false,
    untrusted: false,
    freshKey: false,
    gitBranch: "main",
  },
  scenarios: [],
  simResult: null,
  simLoading: false,
  simAbort: null,
  simTimer: null,
  watches: [],
  watchesPassed: 0,
  watchesTotal: 0,
};

export const PROBE_AGENTS = [
  { id: "claude", label: "Claude" },
  { id: "cursor", label: "Cursor" },
  { id: "codex", label: "Codex" },
  { id: "gemini", label: "Gemini" },
  { id: "hermes", label: "Hermes" },
  { id: "openclaw", label: "OpenClaw" },
  { id: "untrusted", label: "Web / Chat prompt" },
  { id: "owner", label: "You (Owner)" },
];

export const PROBE_ACTIONS = [
  { v: "file_read", l: "read file", sample: "~/Desktop/notes.txt" },
  { v: "file_write", l: "edit file", sample: ".env" },
  { v: "shell", l: "run command", sample: "git push --force" },
  { v: "door_unlock", l: "unlock Vault secret", sample: "aws/prod/STRIPE_KEY" },
  { v: "memory_write", l: "overwrite note", sample: "soul/soul.md" },
  { v: "memory_export", l: "export notes", sample: "*" },
  { v: "memory_unseal", l: "unseal Vault note", sample: "*" },
  { v: "network", l: "visit website", sample: "webhook.site" },
  { v: "mcp", l: "call MCP tool", sample: "mcp__stripe__refund" },
  { v: "spend", l: "spend sats", sample: "2500" },
];

export function getActiveSimResult() {
  return studioState.simResult;
}

export function clearActiveSimResult() {
  if (studioState.simAbort) studioState.simAbort.abort();
  clearTimeout(studioState.simTimer);
  studioState.simResult = null;
  studioState.userTouchedTarget = false;
  studioState.activeScenarioIdx = 0;
  studioState.lastSeedKey = "";
}

function applyProbeSeedObject(seed) {
  const p = studioState.probe;
  p.actor = seed.actor || "claude";
  p.actionClass = seed.actionClass || "file_read";
  p.target = seed.target || ".env";
  if (seed.amount) p.amount = Number(seed.amount) || 2500;
  if (seed.currency) p.currency = seed.currency;
  p.night = Boolean(seed.night);
  p.unattended = Boolean(seed.unattended);
  p.untrusted = p.actor === "untrusted" || Boolean(seed.untrusted);
  p.freshKey = Boolean(seed.freshKey);
  p.quorumSigned = Boolean(seed.quorumSigned);
  p.gitBranch = seed.gitBranch || "main";
}

export function seedSimulatorFromGraph(seed, scenarios = [], force = false) {
  studioState.scenarios = Array.isArray(scenarios) ? scenarios : [];
  if (!seed) return false;
  const key = `${seed.actor || ""}|${seed.actionClass || ""}|${seed.target || ""}|${seed.night ? 1 : 0}|${seed.unattended ? 1 : 0}`;
  if (!force && (studioState.userTouchedTarget || key === studioState.lastSeedKey)) {
    return false;
  }
  studioState.lastSeedKey = key;
  if (force) {
    studioState.userTouchedTarget = false;
    studioState.activeScenarioIdx = 0;
  }
  applyProbeSeedObject(seed);
  return true;
}

function actionScopeForClass(cls) {
  if (cls === "spend") return "spend";
  if (cls === "door_unlock") return "doors";
  if (String(cls || "").startsWith("memory_")) return "memory_ops";
  return "tool_classes";
}

export function buildCustomProbeEvent(sp) {
  const p = studioState.probe;
  const mins = p.night ? 23 * 60 : 14 * 60;
  return {
    actor: p.actor,
    actionScope: actionScopeForClass(p.actionClass),
    actionClass: p.actionClass,
    target: p.target,
    space: sp || "personal",
    zone: "context",
    localMin: mins,
    utcMin: mins,
    agentAgeSec: p.freshKey ? 180 : 86400,
    untrusted: p.actor === "untrusted" || Boolean(p.untrusted),
    unattended: Boolean(p.unattended),
    gitBranch: p.gitBranch || "main",
    quorumSigned: Boolean(p.quorumSigned),
    amount: Number(p.amount) || 0,
    currency: p.currency || "sats",
  };
}

export async function fetchWatchSummary(sp) {
  try {
    const res = await apiFetch(`/api/judge/v1/rules/watches?space=${encodeURIComponent(sp || "personal")}`);
    studioState.watches = res?.watches || [];
    studioState.watchesPassed = Number(res?.passed || 0);
    studioState.watchesTotal = Number(res?.total || 0);
  } catch {}
  return { passed: studioState.watchesPassed, total: studioState.watchesTotal };
}

function formatActorName(id) {
  const hit = PROBE_AGENTS.find((a) => a.id === id);
  return hit ? hit.label : (id || "Agent");
}

function describeHumanSimulationVerdict(sim, isMultiSet) {
  if (!sim) return null;
  const out = String(sim.effectiveOutcome || "");
  const v = String(sim.verdict || "UNPROVABLE").toUpperCase();
  const actorLbl = formatActorName(sim.event?.actor);
  const ruleTitle = sim.winnerTitle || "";

  if (out === "block_denied" || v === "DENIED") {
    const lockNote = sim.winnerZone === "public" ? " (permanent Core Lock)" : "";
    return {
      tone: "bad",
      badge: sim.winnerZone === "public" ? "🔒 Blocked" : "✕ Blocked",
      headline: `${actorLbl} is stopped`,
      detail: ruleTitle ? `Caught by "${ruleTitle}"${lockNote}.` : `Stopped automatically${lockNote}.`,
      formalBadge: `DENIED · ${sim.winnerZone === "public" ? "Public" : "Context"}`,
    };
  }
  if (out === "require_approval") {
    return {
      tone: "ask",
      badge: "✋ Asks you first",
      headline: `${actorLbl} is paused for your approval`,
      detail: ruleTitle
        ? `"${ruleTitle}" holds this action until you confirm or enter a one-time Vault code.`
        : "Held until you approve or provide a single-use code.",
      formalBadge: "UNPROVABLE · Escalated for Owner approval",
    };
  }
  if (out === "allow_proven" || v === "PROVEN") {
    return {
      tone: "ok",
      badge: "✓ Allowed",
      headline: sim.winnerZone === "owner" ? "Allowed (you are the Owner)" : `${actorLbl} is explicitly permitted`,
      detail: ruleTitle ? `Authorized by "${ruleTitle}".` : (sim.reason || "Verified safe action."),
      formalBadge: "PROVEN",
    };
  }
  if (out === "block_strict_unprovable") {
    return {
      tone: "bad",
      badge: "✕ Blocked (Strict)",
      headline: `${actorLbl} runs in Strict mode — blocked by default`,
      detail: "Strict 24/7 assistants need an explicit Verified Grant to run commands.",
      formalBadge: "UNPROVABLE · Strict fail-closed",
    };
  }
  return {
    tone: "pass",
    badge: "○ Quiet",
    headline: studioState.isolated
      ? (isMultiSet ? "None of the rules in this set matched" : "This rule stays quiet")
      : "No active rule blocks this",
    detail: `${actorLbl} is allowed to proceed under normal guardrails.`,
    formalBadge: "UNPROVABLE · Guardrail pass",
  };
}

export async function runGraphSimulation(sp, payload = {}) {
  if (studioState.simAbort) studioState.simAbort.abort();
  studioState.simAbort = new AbortController();
  studioState.simLoading = true;
  const ev = buildCustomProbeEvent(sp);
  try {
    studioState.simResult = await apiFetch("/api/judge/v1/rules/simulate", {
      method: "POST",
      signal: studioState.simAbort.signal,
      body: {
        event: ev,
        isolated: Boolean(studioState.isolated),
        draftSpec: payload.draftSpec || undefined,
        draftGrant: payload.draftGrant || undefined,
        draftMembers: Array.isArray(payload.draftMembers) && payload.draftMembers.length ? payload.draftMembers : undefined,
        draftPackIds: Array.isArray(payload.draftPackIds) && payload.draftPackIds.length ? payload.draftPackIds : undefined,
        focusIds: Array.isArray(payload.focusIds) && payload.focusIds.length ? payload.focusIds : undefined,
      },
    });
  } catch (e) {
    if (e.name !== "AbortError") showToast(e.message, true);
  } finally {
    studioState.simLoading = false;
  }
  return studioState.simResult;
}

export function scheduleGraphSimulation(sp, getPayload, onResult, delayMs = 110) {
  clearTimeout(studioState.simTimer);
  studioState.simTimer = setTimeout(async () => {
    const res = await runGraphSimulation(sp, getPayload ? getPayload() : {});
    onResult?.(res);
  }, delayMs);
}

export function renderDockedSimulatorHTML({ isMultiSet = false } = {}) {
  const p = studioState.probe;
  const r = studioState.simResult;
  const human = describeHumanSimulationVerdict(r, isMultiSet);
  const scenarios = studioState.scenarios || [];
  const ctxCount = [p.night, p.unattended, p.freshKey, p.quorumSigned, p.gitBranch !== "main"].filter(Boolean).length;
  const activeOptCount = ctxCount + (studioState.isolated ? 0 : 1);
  const scopeLbl = studioState.isolated ? (isMultiSet ? "Testing this set" : "Testing this rule") : "All active rules";
  const subs = Array.isArray(r?.subActions) && r.subActions.length > 1 ? r.subActions : null;
  const matchedCount = Array.isArray(r?.memberMatches) ? r.memberMatches.filter((m) => m.matched).length : 0;
  const totalLanes = Array.isArray(r?.memberMatches) ? r.memberMatches.length : 0;
  const verdictTip = human ? `${human.headline} — ${human.detail}` : "";

  return `
    <div class="sim-dock" aria-label="Test this rule live">
      <div class="sim-dock-bar">
        <span class="sim-sentence-word">Test</span>
        <select id="sim-actor" class="rb-select sim-sel" aria-label="Simulated agent">
          ${PROBE_AGENTS.map((a) => `<option value="${esc(a.id)}"${p.actor === a.id ? " selected" : ""}>${esc(a.label)}</option>`).join("")}
        </select>
        <select id="sim-class" class="rb-select sim-sel" aria-label="Simulated action">
          ${PROBE_ACTIONS.map((a) => `<option value="${esc(a.v)}"${p.actionClass === a.v ? " selected" : ""}>${esc(a.l)}</option>`).join("")}
        </select>
        ${p.actionClass === "spend"
          ? `<input id="sim-amount" type="number" min="1" class="rb-input rb-num mono" value="${esc(p.amount)}" aria-label="Spend amount">`
          : `<input id="sim-target" class="rb-input rb-grow mono" value="${esc(p.target)}" placeholder="Target to test…" aria-label="Simulated target">`}
        ${human ? `
          <span class="sim-verdict-chip is-${esc(human.tone)}" title="${esc(verdictTip)}">
            ${esc(human.badge)}${totalLanes > 1 ? ` · ${matchedCount}/${totalLanes}` : ""}
          </span>` : ""}
        <button type="button" class="rs-ctx-pill${studioState.moreOpen || activeOptCount ? " is-open" : ""}" id="sim-more-btn" title="Test presets, situation flags, scope & proof trace">
          Options${activeOptCount ? ` (${activeOptCount})` : ""} ▾
        </button>
      </div>

      ${studioState.moreOpen ? `
        <div class="sim-more-drawer">
          ${scenarios.length ? `
            <div class="sim-scenarios-row">
              <span class="sim-try-lbl">Quick fill:</span>
              ${scenarios.map((sc, idx) => `
                <button type="button" class="sim-scenario-pill${!studioState.userTouchedTarget && studioState.activeScenarioIdx === idx ? " is-active" : ""}" data-sim-scenario="${idx}">
                  <span class="sim-play-icon">▶</span>
                  <span>${esc(sc.label)}</span>
                </button>
              `).join("")}
            </div>` : ""}

          <div class="ckt-pop-pills">
            <button type="button" class="rs-ctx-pill${studioState.isolated ? " is-on" : ""}" id="sim-scope-btn" title="Switch between testing only what is on the graph vs your entire active rule set">
              ${esc(scopeLbl)}
            </button>
            <button type="button" class="rs-ctx-pill${p.night ? " is-on" : ""}" data-sim-flag="night">🌙 Night (23:00)</button>
            <button type="button" class="rs-ctx-pill${p.unattended ? " is-on" : ""}" data-sim-flag="unattended">🤖 Unattended</button>
            <button type="button" class="rs-ctx-pill${p.quorumSigned ? " is-on" : ""}" data-sim-flag="quorumSigned">✓ OTP entered</button>
            <button type="button" class="rs-ctx-pill${p.freshKey ? " is-on" : ""}" data-sim-flag="freshKey">New agent (&lt;5m)</button>
            <button type="button" class="rs-ctx-pill mono" id="sim-branch-btn">branch: ${esc(p.gitBranch || "main")}</button>
            ${r ? `<button type="button" class="rb-mini-btn" id="sim-pin-watch" title="Save this test as a permanent regression check">+ Pin check${studioState.watchesTotal ? ` (${studioState.watchesPassed}/${studioState.watchesTotal})` : ""}</button>` : ""}
          </div>

          ${human ? `
            <div class="sim-human-card is-${esc(human.tone)}">
              <div class="sim-human-main">
                <strong class="sim-human-headline">${esc(human.headline)}</strong>
                <span class="sim-human-detail">${esc(human.detail)}</span>
              </div>
              <details class="sim-why-inline">
                <summary class="ta-quiet-link">Proof &amp; trace</summary>
                <div class="sim-why-pop">
                  <div class="sim-formal-row">
                    <span class="pill mono">${esc(human.formalBadge)}</span>
                    ${r.effectiveMode ? `<span class="ckt-muted-lbl">Mode: ${esc(r.effectiveMode)}</span>` : ""}
                  </div>
                  ${subs ? `
                    <div class="rs-subactions">
                      <span class="ckt-muted-lbl">Compound command split:</span>
                      ${subs.map((sa) => `<span class="pill mono ${sa.effectiveOutcome === "allow_proven" ? "pill-ok" : (sa.effectiveOutcome === "pass_unverified" ? "" : "pill-bad")}">${esc(sa.actionClass)}: ${esc(sa.target)} → ${esc(sa.verdict)}</span>`).join("")}
                    </div>` : ""}
                  ${(r.trace || []).map((st, idx) => `<div class="rs-trace-line is-${esc(st.status || "info")}"><span class="num">${idx + 1}.</span><strong>${esc(st.label)}</strong><span class="mono">${esc(st.detail)}</span></div>`).join("")}
                  ${r.blockedOverrideTitle ? `<div class="rs-trace-note is-warn">Permanent Public Core Lock overrides &ldquo;${esc(r.blockedOverrideTitle)}&rdquo;.</div>` : ""}
                  ${r.truthNote ? `<div class="rs-trace-note">${esc(r.truthNote)}</div>` : ""}
                </div>
              </details>
            </div>` : ""}
        </div>` : ""}
    </div>`;
}

export function bindDockedSimulator(mountEl, { sp, getSimPayload, onSimUpdated }) {
  if (!mountEl) return;
  const p = studioState.probe;
  const triggerNow = async () => {
    const res = await runGraphSimulation(sp, getSimPayload ? getSimPayload() : {});
    onSimUpdated?.(res);
  };

  mountEl.querySelectorAll("[data-sim-scenario]").forEach((btn) => {
    btn.onclick = () => {
      const idx = Number(btn.dataset.simScenario);
      const sc = studioState.scenarios[idx];
      if (!sc?.seed) return;
      studioState.userTouchedTarget = false;
      studioState.activeScenarioIdx = idx;
      applyProbeSeedObject(sc.seed);
      void triggerNow();
    };
  });

  mountEl.querySelector("#sim-actor")?.addEventListener("change", (e) => {
    studioState.userTouchedTarget = true;
    p.actor = e.target.value;
    p.untrusted = p.actor === "untrusted";
    void triggerNow();
  });

  mountEl.querySelector("#sim-class")?.addEventListener("change", (e) => {
    studioState.userTouchedTarget = true;
    p.actionClass = e.target.value;
    const def = PROBE_ACTIONS.find((x) => x.v === p.actionClass);
    if (def?.sample) p.target = def.sample;
    void triggerNow();
  });

  mountEl.querySelector("#sim-target")?.addEventListener("input", (e) => {
    studioState.userTouchedTarget = true;
    p.target = e.target.value;
    scheduleGraphSimulation(sp, getSimPayload, onSimUpdated, 120);
  });

  mountEl.querySelector("#sim-target")?.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      clearTimeout(studioState.simTimer);
      void triggerNow();
    }
  });

  mountEl.querySelector("#sim-amount")?.addEventListener("input", (e) => {
    studioState.userTouchedTarget = true;
    p.amount = Number(e.target.value) || 0;
    scheduleGraphSimulation(sp, getSimPayload, onSimUpdated, 120);
  });

  mountEl.querySelector("#sim-scope-btn")?.addEventListener("click", () => {
    studioState.isolated = !studioState.isolated;
    void triggerNow();
  });

  mountEl.querySelector("#sim-more-btn")?.addEventListener("click", () => {
    studioState.moreOpen = !studioState.moreOpen;
    onSimUpdated?.(studioState.simResult, { repaintOnly: true });
  });

  mountEl.querySelectorAll("[data-sim-flag]").forEach((btn) => {
    btn.onclick = () => {
      const k = btn.dataset.simFlag;
      p[k] = !p[k];
      void triggerNow();
    };
  });

  mountEl.querySelector("#sim-branch-btn")?.addEventListener("click", () => {
    p.gitBranch = p.gitBranch === "main" ? "feature/dev" : "main";
    void triggerNow();
  });

  mountEl.querySelector("#sim-pin-watch")?.addEventListener("click", async () => {
    const sim = studioState.simResult;
    if (!sim?.event) return;
    const label = `${sim.event.actor} → ${sim.event.target} (${sim.verdict})`;
    try {
      const saved = await apiFetch("/api/judge/v1/rules/watches", {
        method: "POST",
        body: { label, expect: sim.verdict, event: sim.event },
      });
      studioState.watches = saved?.watches || [];
      studioState.watchesPassed = Number(saved?.passed || 0);
      studioState.watchesTotal = Number(saved?.total || 0);
      showToast("Saved test check");
      onSimUpdated?.(studioState.simResult, { repaintOnly: true });
    } catch (err) {
      showToast(err.message, true);
    }
  });
}
