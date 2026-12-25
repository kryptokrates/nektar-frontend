import {
  state,
  esc,
  formatAge,
  apiFetch,
  showToast,
  refreshAll,
} from "./app.js";

const vaultState = {
  spaceFilter: "", // "" = All Spaces
  search: "",
  adding: false,
  items: [],
  error: "",
  revealedId: "",
  revealedValue: "",
  revealSecondsLeft: 0,
  rotatingId: "",
};

let revealInterval = null;

export function clearVaultReveal() {
  if (revealInterval) {
    clearInterval(revealInterval);
    revealInterval = null;
  }
  vaultState.revealedId = "";
  vaultState.revealedValue = "";
  vaultState.revealSecondsLeft = 0;
}

function startRevealCountdown(root) {
  if (revealInterval) clearInterval(revealInterval);
  vaultState.revealSecondsLeft = 30;
  revealInterval = setInterval(() => {
    vaultState.revealSecondsLeft -= 1;
    if (vaultState.revealSecondsLeft <= 0 || state.activeTab !== "vault") {
      clearVaultReveal();
      if (state.activeTab === "vault" && root) paintVaultView(root);
      return;
    }
    const timerEl = root && root.querySelector("#vault-reveal-timer");
    if (timerEl) timerEl.textContent = `${vaultState.revealSecondsLeft}s`;
  }, 1000);
}

async function callVaultRPC(payload) {
  const res = await apiFetch("/api/memory/v1/rpc", {
    method: "POST",
    body: payload,
  });
  return res && typeof res.result === "object" && res.result !== null ? res.result : res;
}

export async function renderVaultView(opts = {}) {
  const root = document.getElementById("view-vault");
  if (!root) return;
  if (opts.space !== undefined) {
    vaultState.spaceFilter = opts.space;
  }
  vaultState.error = "";
  try {
    const res = await callVaultRPC({
      op: "vault.list",
      space: vaultState.spaceFilter || "",
    });
    vaultState.items = Array.isArray(res.items) ? res.items : [];
  } catch (err) {
    vaultState.error = String(err?.message || "Could not load Vault secrets.");
    vaultState.items = [];
  }
  paintVaultView(root);
}

function collectVaultSpaces() {
  const set = new Set();
  for (const s of state.spaces || []) {
    const n = String(s.repo || s.name || "").trim();
    if (n && !n.startsWith("__") && !n.startsWith("proof-")) set.add(n);
  }
  for (const it of vaultState.items || []) {
    if (it.space) set.add(it.space);
  }
  if (!set.size) set.add(state.activeSpace || "personal");
  return Array.from(set).sort();
}

function paintVaultView(root) {
  const spaces = collectVaultSpaces();
  const q = vaultState.search.trim().toLowerCase();
  const visible = (vaultState.items || []).filter((it) => {
    if (!q) return true;
    return (
      String(it.name || "").toLowerCase().includes(q) ||
      String(it.handle || "").toLowerCase().includes(q) ||
      String(it.space || "").toLowerCase().includes(q)
    );
  });

  const spacePills = [
    `<button type="button" class="pill ${vaultState.spaceFilter === "" ? "pill-amber" : ""}" style="cursor:pointer" data-vspace="">All Spaces</button>`,
    ...spaces.map(
      (sp) =>
        `<button type="button" class="pill ${vaultState.spaceFilter === sp ? "pill-amber" : ""}" style="cursor:pointer" data-vspace="${esc(sp)}">${esc(sp)}</button>`
    ),
  ].join(" ");

  const addFormHTML = vaultState.adding
    ? `<form id="vault-add-form" class="card form-stack" style="margin-bottom:12px;border-color:var(--vault-line)">
        <div class="section-head">
          <strong>Add Named Secret to Vault</strong>
          <span class="section-sub">Stored encrypted locally · AI never sees the secret value</span>
        </div>
        <div class="mid-grid">
          <div>
            <label class="field-label">Secret Name</label>
            <input id="va-name" class="text-input mono" type="text" required placeholder="e.g. STRIPE_API_KEY">
          </div>
          <div>
            <label class="field-label">Space</label>
            <select id="va-space" class="select-input">
              ${spaces.map((sp) => `<option value="${esc(sp)}"${(vaultState.spaceFilter || state.activeSpace) === sp ? " selected" : ""}>${esc(sp)}</option>`).join("")}
            </select>
          </div>
        </div>
        <div>
          <label class="field-label">Secret Value (RAM-zeroized after sealing)</label>
          <input id="va-val" class="text-input mono" type="password" required autocomplete="off" placeholder="Paste API key, token, or password…">
        </div>
        <div style="display:flex;justify-content:flex-end;gap:8px">
          <button id="va-cancel" type="button" class="ghost-btn sm">Cancel</button>
          <button type="submit" class="primary-btn sm">Seal in Vault</button>
        </div>
      </form>`
    : "";

  const rowsHTML = visible.length
    ? visible
        .map((it) => {
          const isRev = vaultState.revealedId === it.id;
          const isRot = vaultState.rotatingId === it.id;
          const kindBadge =
            it.kind === "door"
              ? `<span class="pill pill-vault mono" title="Safe handle AI can reference without seeing the value">${esc(it.handle || `bsecret://${it.name}`)}</span>`
              : `<span class="pill pill-vault">[!LOCK] #${Number(it.seq || 0)}</span>`;
          return `<div class="card" style="padding:12px 14px">
            <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap">
              <div style="display:flex;align-items:center;gap:8px;flex-wrap:wrap;min-width:0">
                <strong class="mono">${esc(it.name)}</strong>
                <span class="pill mono">${esc(it.space)}</span>
                ${kindBadge}
                ${it.stale ? `<span class="pill pill-warn">Rotate recommended</span>` : ""}
                ${it.createdAt ? `<span class="section-sub">${formatAge(it.createdAt)}</span>` : ""}
              </div>
              <div style="display:flex;gap:6px;flex-wrap:wrap">
                ${it.handle ? `<button type="button" class="ghost-btn sm" data-vcopy-handle="${esc(it.handle)}">Copy Handle</button>` : ""}
                <button type="button" class="ghost-btn sm" data-vreveal="${esc(it.id)}">${isRev ? `Hide (${vaultState.revealSecondsLeft}s)` : "Reveal 30s"}</button>
                ${it.kind === "door" ? `<button type="button" class="ghost-btn sm" data-vrotate="${esc(it.id)}">Rotate</button>` : ""}
                <button type="button" class="ghost-btn danger-subtle sm" data-vshred="${esc(it.id)}">Shred</button>
              </div>
            </div>
            ${
              isRev
                ? `<div class="banner banner-warn" style="margin-top:10px;align-items:center">
                    <div style="min-width:0;flex:1">
                      <div class="section-sub">RAM-only reveal · auto-hides in <strong id="vault-reveal-timer">${vaultState.revealSecondsLeft}s</strong></div>
                      <code class="mono" style="display:block;margin-top:4px;word-break:break-all;user-select:all">${esc(vaultState.revealedValue)}</code>
                    </div>
                    <button type="button" class="ghost-btn sm" data-vcopy-val="1">Copy Secret</button>
                  </div>`
                : ""
            }
            ${
              isRot
                ? `<form class="inline-form" data-vrot-form="${esc(it.id)}" style="margin-top:10px;display:flex;gap:8px">
                    <input class="text-input mono" type="password" required autocomplete="off" placeholder="New secret value for ${esc(it.name)}…" style="flex:1">
                    <button type="submit" class="primary-btn sm">Save Rotated Key</button>
                    <button type="button" class="ghost-btn sm" data-vrot-cancel="1">Cancel</button>
                  </form>`
                : ""
            }
          </div>`;
        })
        .join("")
    : `<div class="card mem-empty-list">
        <div><strong>Your Vault is separated from AI Memory.</strong></div>
        <div class="section-sub" style="max-width:520px;margin:6px auto 0">
          Secrets stored here — or wrapped in <code>&gt; [!LOCK]</code> inside any note — never appear in AI search, chat bots, or Memory-Pack exports. Agents only ever see safe <code>bsecret://NAME</code> handles when allowed by your Rules.
        </div>
        <div style="margin-top:12px">
          <button id="vault-empty-add" class="primary-btn sm" type="button">+ Add Secret</button>
        </div>
      </div>`;

  root.innerHTML = `
    <div class="card" style="padding:12px 14px;margin-bottom:12px">
      <div class="section-head" style="margin-bottom:8px">
        <div>
          <strong>Vault · Secrets &amp; Doors</strong>
          <span class="section-sub"> — separated from AI Context &amp; Public memory (${vaultState.items.length} sealed)</span>
        </div>
        <button id="vault-toggle-add" class="primary-btn sm" type="button">${vaultState.adding ? "Close" : "+ Secret"}</button>
      </div>
      <div style="display:flex;gap:6px;flex-wrap:wrap;align-items:center;margin-bottom:8px">${spacePills}</div>
      <input id="vault-search" class="text-input" type="text" value="${esc(vaultState.search)}" placeholder="Filter secrets by name, handle, or space…">
    </div>
    ${vaultState.error ? `<div class="banner banner-bad" style="margin-bottom:12px"><span>${esc(vaultState.error)}</span></div>` : ""}
    ${addFormHTML}
    <div class="stack-list">${rowsHTML}</div>`;

  bindVaultEvents(root);
}

function bindVaultEvents(root) {
  const tog = root.querySelector("#vault-toggle-add");
  if (tog) {
    tog.onclick = () => {
      vaultState.adding = !vaultState.adding;
      paintVaultView(root);
    };
  }
  const emp = root.querySelector("#vault-empty-add");
  if (emp) {
    emp.onclick = () => {
      vaultState.adding = true;
      paintVaultView(root);
    };
  }
  const sIn = root.querySelector("#vault-search");
  if (sIn) {
    sIn.oninput = () => {
      vaultState.search = sIn.value;
      paintVaultView(root);
      const next = root.querySelector("#vault-search");
      if (next) {
        next.focus();
        next.setSelectionRange(next.value.length, next.value.length);
      }
    };
  }
  root.querySelectorAll("[data-vspace]").forEach((btn) => {
    btn.onclick = () => {
      clearVaultReveal();
      renderVaultView({ space: btn.dataset.vspace || "" });
    };
  });

  const addForm = root.querySelector("#vault-add-form");
  if (addForm) {
    root.querySelector("#va-cancel").onclick = () => {
      vaultState.adding = false;
      paintVaultView(root);
    };
    addForm.onsubmit = async (ev) => {
      ev.preventDefault();
      const name = root.querySelector("#va-name").value.trim();
      const space = root.querySelector("#va-space").value;
      const value = root.querySelector("#va-val").value;
      if (!name || !value) return;
      try {
        await callVaultRPC({ op: "vault.add", space, name, value });
        vaultState.adding = false;
        showToast(`Sealed ${name} in Vault`);
        await refreshAll();
        await renderVaultView();
      } catch (err) {
        showToast(err.message, true);
      }
    };
  }

  root.querySelectorAll("[data-vcopy-handle]").forEach((btn) => {
    btn.onclick = async () => {
      try {
        await navigator.clipboard.writeText(btn.dataset.vcopyHandle);
        showToast(`Copied handle ${btn.dataset.vcopyHandle}`);
      } catch {
        showToast("Clipboard unavailable", true);
      }
    };
  });

  root.querySelectorAll("[data-vreveal]").forEach((btn) => {
    btn.onclick = async () => {
      const id = btn.dataset.vreveal;
      if (vaultState.revealedId === id) {
        clearVaultReveal();
        paintVaultView(root);
        return;
      }
      const it = vaultState.items.find((x) => x.id === id);
      if (!it) return;
      try {
        const res = await callVaultRPC({
          op: "vault.reveal",
          kind: it.kind,
          space: it.space,
          name: it.name,
          seq: it.seq || 0,
        });
        vaultState.revealedId = id;
        vaultState.revealedValue = String(res.value || "");
        startRevealCountdown(root);
        paintVaultView(root);
      } catch (err) {
        showToast(err.message, true);
      }
    };
  });

  const copyVal = root.querySelector("[data-vcopy-val]");
  if (copyVal) {
    copyVal.onclick = async () => {
      try {
        await navigator.clipboard.writeText(vaultState.revealedValue);
        showToast("Copied secret (RAM reveal)");
      } catch {
        showToast("Clipboard unavailable", true);
      }
    };
  }

  root.querySelectorAll("[data-vrotate]").forEach((btn) => {
    btn.onclick = () => {
      const id = btn.dataset.vrotate;
      vaultState.rotatingId = vaultState.rotatingId === id ? "" : id;
      paintVaultView(root);
    };
  });

  root.querySelectorAll("[data-vrot-cancel]").forEach((btn) => {
    btn.onclick = () => {
      vaultState.rotatingId = "";
      paintVaultView(root);
    };
  });

  root.querySelectorAll("[data-vrot-form]").forEach((form) => {
    form.onsubmit = async (ev) => {
      ev.preventDefault();
      const id = form.dataset.vrotForm;
      const it = vaultState.items.find((x) => x.id === id);
      const val = form.querySelector("input").value;
      if (!it || !val) return;
      try {
        await callVaultRPC({ op: "vault.rotate", space: it.space, name: it.name, value: val });
        vaultState.rotatingId = "";
        clearVaultReveal();
        showToast(`Rotated ${it.name}`);
        await renderVaultView();
      } catch (err) {
        showToast(err.message, true);
      }
    };
  });

  root.querySelectorAll("[data-vshred]").forEach((btn) => {
    btn.onclick = async () => {
      const it = vaultState.items.find((x) => x.id === btn.dataset.vshred);
      if (!it) return;
      try {
        await callVaultRPC({
          op: "vault.shred",
          kind: it.kind,
          space: it.space,
          name: it.name,
          seq: it.seq || 0,
        });
        if (vaultState.revealedId === it.id) clearVaultReveal();
        showToast(`Shredded ${it.name} from Vault`);
        await refreshAll();
        await renderVaultView();
      } catch (err) {
        showToast(err.message, true);
      }
    };
  });
}
