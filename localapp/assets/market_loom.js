import { esc, formatSats } from "./app.js";

const activeParticles = [];
const activeSnaps = [];
let rafHandle = 0;

function cleanHubHost(rawUrl) {
  const s = String(rawUrl || "").trim();
  if (!s) return "local store";
  return s.replace(/^https?:\/\//i, "").replace(/\/+$/, "");
}

function shortPeerLabel(rawHandle, rawPub) {
  const h = String(rawHandle || "").trim();
  if (h) return h.startsWith("@") ? h : `@${h}`;
  const p = String(rawPub || "").trim();
  if (p.length > 12) return `${p.slice(0, 8)}..${p.slice(-4)}`;
  return p || "@peer";
}

function cubicPoint(p0, p1, p2, p3, t) {
  const mt = 1 - t;
  const mt2 = mt * mt;
  const t2 = t * t;
  return {
    x: mt2 * mt * p0.x + 3 * mt2 * t * p1.x + 3 * mt * t2 * p2.x + t2 * t * p3.x,
    y: mt2 * mt * p0.y + 3 * mt2 * t * p1.y + 3 * mt * t2 * p2.y + t2 * t * p3.y,
  };
}

function buildCurvePath(x1, y1, x2, y2) {
  const dx = Math.max(44, Math.abs(x2 - x1) * 0.48);
  return `M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`;
}

function computeRowY(index, total, topY = 58, bottomY = 236) {
  if (total <= 1) return Math.round((topY + bottomY) / 2);
  const span = bottomY - topY;
  const step = span / (total - 1);
  return Math.round(topY + index * step);
}

let cachedGeometry = {
  fragments: [],
  hubs: [],
  peers: [],
  threads: [],
};

export function triggerHoneyLoomPulse(eventKind, payload = {}) {
  const kind = String(eventKind || "").toLowerCase();
  const now = performance.now();
  const g = cachedGeometry;

  if (kind === "retracted") {
    for (const th of g.threads) {
      activeSnaps.push({
        path: th.path,
        startedAt: now,
        durationMs: 950,
      });
    }
    ensureAnimationLoop();
    return;
  }

  const isInboundMoney = kind === "bought" || kind === "bounty_fulfilled" || kind === "sale";
  const sats = Number(payload.priceSats || payload.sats || payload.grossSats || payload.rewardSats || 0);
  const color = kind === "reclaimed" ? "var(--cond)" : isInboundMoney ? "var(--ok)" : "var(--amber-hi)";

  const candidateThreads = g.threads.length
    ? g.threads
    : [
        {
          p0: { x: 266, y: 146 },
          p1: { x: 320, y: 146 },
          p2: { x: 320, y: 146 },
          p3: { x: 374, y: 146 },
        },
      ];

  candidateThreads.slice(0, 6).forEach((th, idx) => {
    const reverse = isInboundMoney && th.stage === "right";
    for (let k = 0; k < 3; k++) {
      activeParticles.push({
        p0: reverse ? th.p3 : th.p0,
        p1: reverse ? th.p2 : th.p1,
        p2: reverse ? th.p1 : th.p2,
        p3: reverse ? th.p0 : th.p3,
        color,
        radius: k === 0 ? 4.4 : 3.0,
        startedAt: now + idx * 70 + k * 120,
        durationMs: 1050,
        label: k === 0 && idx === 0 && sats > 0 ? `+${sats} sats` : "",
      });
    }
  });

  ensureAnimationLoop();
}

function ensureAnimationLoop() {
  if (rafHandle) return;
  const tick = (now) => {
    const layer = document.getElementById("loom-particles-layer");
    for (let i = activeParticles.length - 1; i >= 0; i--) {
      if (now - activeParticles[i].startedAt > activeParticles[i].durationMs) {
        activeParticles.splice(i, 1);
      }
    }
    for (let i = activeSnaps.length - 1; i >= 0; i--) {
      if (now - activeSnaps[i].startedAt > activeSnaps[i].durationMs) {
        activeSnaps.splice(i, 1);
      }
    }
    if (layer) {
      const parts = [];
      for (const sn of activeSnaps) {
        const prog = Math.max(0, Math.min(1, (now - sn.startedAt) / sn.durationMs));
        const op = (1 - prog).toFixed(2);
        const dash = Math.round(6 + prog * 26);
        parts.push(
          `<path d="${sn.path}" fill="none" stroke="var(--bad)" stroke-width="2.4" stroke-dasharray="6 ${dash}" opacity="${op}"/>`
        );
      }
      for (const pt of activeParticles) {
        if (now < pt.startedAt) continue;
        const t = Math.max(0, Math.min(1, (now - pt.startedAt) / pt.durationMs));
        const pos = cubicPoint(pt.p0, pt.p1, pt.p2, pt.p3, t);
        const alpha = (t < 0.15 ? t / 0.15 : t > 0.85 ? (1 - t) / 0.15 : 1).toFixed(2);
        parts.push(
          `<circle cx="${pos.x.toFixed(1)}" cy="${pos.y.toFixed(1)}" r="${(pt.radius * 2.2).toFixed(1)}" fill="${pt.color}" opacity="${(Number(alpha) * 0.22).toFixed(2)}"/>`,
          `<circle cx="${pos.x.toFixed(1)}" cy="${pos.y.toFixed(1)}" r="${pt.radius}" fill="${pt.color}" opacity="${alpha}"/>`
        );
        if (pt.label) {
          parts.push(
            `<text x="${pos.x.toFixed(1)}" y="${(pos.y - 10 - t * 8).toFixed(1)}" text-anchor="middle" class="loom-float-tag" opacity="${alpha}">${esc(pt.label)}</text>`
          );
        }
      }
      layer.innerHTML = parts.join("");
    }
    if (activeParticles.length > 0 || activeSnaps.length > 0) {
      rafHandle = window.requestAnimationFrame(tick);
    } else {
      rafHandle = 0;
    }
  };
  rafHandle = window.requestAnimationFrame(tick);
}

export function renderHoneyLoomHTML(loom = {}, metrics = {}, activeFilter = null) {
  const rawFrags = Array.isArray(loom.fragments) ? loom.fragments.slice(0, 5) : [];
  const rawHubs = Array.isArray(loom.hubs) ? loom.hubs.slice(0, 4) : [];
  const rawPeers = Array.isArray(loom.peers) ? loom.peers.slice(0, 5) : [];
  const rawThreads = Array.isArray(loom.threads) ? loom.threads : [];

  const frags = rawFrags.length
    ? rawFrags
    : [
        {
          id: "__placeholder_frag__",
          ref: "space#seq",
          title: "Publish a fragment or post a bounty",
          kind: "placeholder",
          priceSats: 0,
          status: "idle",
        },
      ];

  const hubs = rawHubs.length
    ? rawHubs
    : [
        {
          id: "local",
          url: "local",
          label: "Local Carrier Store",
          reachable: true,
          latencyMs: 0,
          allAgree: true,
          replicaCount: rawFrags.length,
        },
      ];

  const selfHandle = metrics.selfHandle ? shortPeerLabel(metrics.selfHandle, "") : "@you@nektar.run";
  const peers = rawPeers.length
    ? rawPeers
    : [
        {
          id: "__placeholder_peer__",
          handle: selfHandle,
          role: "ready",
          totalSats: 0,
        },
      ];

  const fragCoords = new Map();
  const hubCoords = new Map();
  const peerCoords = new Map();

  const fragNodes = frags.map((f, idx) => {
    const cy = computeRowY(idx, frags.length);
    const node = Object.assign({}, f, { x: 18, y: cy - 21, w: 248, h: 42, portX: 266, portY: cy });
    fragCoords.set(f.id, node);
    if (f.ref) fragCoords.set(f.ref, node);
    return node;
  });

  const hubNodes = hubs.map((h, idx) => {
    const cy = computeRowY(idx, hubs.length);
    const key = h.url || h.id || h.label;
    const node = Object.assign({}, h, {
      key,
      x: 374,
      y: cy - 24,
      w: 232,
      h: 48,
      leftX: 374,
      rightX: 606,
      portY: cy,
    });
    hubCoords.set(key, node);
    if (h.id) hubCoords.set(h.id, node);
    if (h.label) hubCoords.set(h.label, node);
    return node;
  });

  const peerNodes = peers.map((p, idx) => {
    const cy = computeRowY(idx, peers.length);
    const key = p.handle || p.id;
    const node = Object.assign({}, p, { key, x: 714, y: cy - 21, w: 248, h: 42, portX: 714, portY: cy });
    peerCoords.set(key, node);
    if (p.id) peerCoords.set(p.id, node);
    return node;
  });

  const builtThreads = [];
  const pushBezier = (x1, y1, x2, y2, meta) => {
    const dx = Math.max(44, Math.abs(x2 - x1) * 0.48);
    builtThreads.push(
      Object.assign({}, meta, {
        path: buildCurvePath(x1, y1, x2, y2),
        p0: { x: x1, y: y1 },
        p1: { x: x1 + dx, y: y1 },
        p2: { x: x2 - dx, y: y2 },
        p3: { x: x2, y: y2 },
      })
    );
  };

  if (rawThreads.length > 0) {
    for (const t of rawThreads) {
      const fNode = fragCoords.get(t.from) || fragNodes[0];
      const hNode = hubCoords.get(t.viaHub) || hubNodes[0];
      if (fNode && hNode) {
        pushBezier(fNode.portX, fNode.portY, hNode.leftX, hNode.portY, {
          stage: "left",
          fromKey: fNode.ref || fNode.id,
          hubKey: hNode.key,
          peerKey: t.to || "",
          agreed: t.agreed !== false,
          active: t.active !== false,
          kind: t.kind || "replica",
        });
      }
      if (t.to) {
        const pNode = peerCoords.get(t.to) || peerCoords.get(shortPeerLabel(t.to, "")) || peerNodes[0];
        if (hNode && pNode) {
          pushBezier(hNode.rightX, hNode.portY, pNode.portX, pNode.portY, {
            stage: "right",
            fromKey: fNode ? fNode.ref || fNode.id : "",
            hubKey: hNode.key,
            peerKey: pNode.key,
            agreed: true,
            active: true,
            kind: t.kind || "sale",
          });
        }
      }
    }
  } else {
    // Gentle resting silk threads connecting active/placeholder nodes so the 3-stage Loom reads at a glance.
    for (const fNode of fragNodes) {
      for (const hNode of hubNodes) {
        pushBezier(fNode.portX, fNode.portY, hNode.leftX, hNode.portY, {
          stage: "left",
          fromKey: fNode.ref || fNode.id,
          hubKey: hNode.key,
          peerKey: "",
          agreed: hNode.allAgree !== false,
          active: fNode.kind !== "placeholder",
          kind: "resting",
        });
      }
    }
    for (const hNode of hubNodes) {
      for (const pNode of peerNodes) {
        pushBezier(hNode.rightX, hNode.portY, pNode.portX, pNode.portY, {
          stage: "right",
          fromKey: "",
          hubKey: hNode.key,
          peerKey: pNode.key,
          agreed: true,
          active: rawPeers.length > 0,
          kind: "resting",
        });
      }
    }
  }

  cachedGeometry = {
    fragments: fragNodes,
    hubs: hubNodes,
    peers: peerNodes,
    threads: builtThreads,
  };

  const fKind = activeFilter?.kind || "";
  const fVal = String(activeFilter?.value || "").toLowerCase();

  const matchesThread = (th) => {
    if (!fKind || !fVal) return true;
    if (fKind === "fragment") return String(th.fromKey || "").toLowerCase() === fVal;
    if (fKind === "hub") return String(th.hubKey || "").toLowerCase() === fVal;
    if (fKind === "peer") return String(th.peerKey || "").toLowerCase().includes(fVal.replace(/^@/, ""));
    return true;
  };

  const threadsSVG = builtThreads
    .map((th) => {
      const hit = matchesThread(th);
      const cls = [
        "loom-thread",
        th.agreed ? "is-agreed" : "is-pending",
        th.active ? "is-live" : "is-idle",
        fVal ? (hit ? "is-highlighted" : "is-dimmed") : "",
      ]
        .filter(Boolean)
        .join(" ");
      return `<path d="${th.path}" class="${cls}"/>`;
    })
    .join("");

  const fragsSVG = fragNodes
    .map((n) => {
      const isPlaceholder = n.kind === "placeholder";
      const refLabel = n.kind === "bounty" ? "WANTED" : (n.ref || n.space || "bundle");
      const filterVal = n.ref || n.id;
      const isSel = fKind === "fragment" && String(filterVal).toLowerCase() === fVal;
      const priceTag = isPlaceholder
        ? "0 sats free or paid"
        : n.priceSats > 0
          ? formatSats(n.priceSats)
          : "Free · 0 sats";
      const rawTitle = String(n.title || refLabel);
      const cleanTitle = rawTitle.length > 26 ? `${rawTitle.slice(0, 25)}…` : rawTitle;
      const toneCls = n.kind === "bounty" ? "is-bounty" : isPlaceholder ? "is-placeholder" : "is-frag";
      const attrs = isPlaceholder
        ? ""
        : ` data-loom-filter-kind="fragment" data-loom-filter-val="${esc(filterVal)}" role="button" tabindex="0"`;
      return `<g class="loom-node ${toneCls}${isSel ? " is-selected" : ""}" transform="translate(${n.x}, ${n.y})"${attrs}>
        <rect width="${n.w}" height="${n.h}" rx="11" class="loom-node-box"/>
        <text x="12" y="17" class="loom-chip-text mono">${esc(refLabel.slice(0, 18))}</text>
        <text x="${n.w - 12}" y="17" text-anchor="end" class="loom-price-text mono">${esc(priceTag)}</text>
        <text x="12" y="33" class="loom-title-text">${esc(cleanTitle)}</text>
        <circle cx="${n.w}" cy="21" r="3.5" class="loom-port"/>
      </g>`;
    })
    .join("");

  const hubsSVG = hubNodes
    .map((h) => {
      const host = cleanHubHost(h.label || h.url);
      const shortHost = host.length > 24 ? `${host.slice(0, 23)}…` : host;
      const isSel = fKind === "hub" && String(h.key).toLowerCase() === fVal;
      const healthy = h.reachable !== false && h.allAgree !== false;
      const sub =
        h.url === "local"
          ? `${Number(h.replicaCount || 0)} local carrier(s) ready`
          : healthy
            ? `All replicas agree${h.latencyMs > 0 ? ` · ${h.latencyMs}ms` : ""}`
            : h.reachable === false
              ? "Offline · cached state"
              : "Replica sync pending";
      const attrs =
        h.url === "local" && rawHubs.length === 0
          ? ""
          : ` data-loom-filter-kind="hub" data-loom-filter-val="${esc(h.key)}" role="button" tabindex="0"`;
      return `<g class="loom-hub ${healthy ? "is-healthy" : "is-drift"}${isSel ? " is-selected" : ""}" transform="translate(${h.x}, ${h.y})"${attrs}>
        <rect x="-3" y="-3" width="${h.w + 6}" height="${h.h + 6}" rx="15" class="loom-hub-halo"/>
        <rect width="${h.w}" height="${h.h}" rx="12" class="loom-hub-box"/>
        <circle cx="15" cy="18" r="4" class="loom-hub-dot"/>
        <text x="26" y="21" class="loom-hub-title mono">${esc(shortHost)}</text>
        <text x="${h.w - 12}" y="21" text-anchor="end" class="loom-hub-count mono">${Number(h.replicaCount || 0)}</text>
        <text x="15" y="37" class="loom-hub-sub">${esc(sub)}</text>
        <circle cx="0" cy="24" r="3.5" class="loom-port"/>
        <circle cx="${h.w}" cy="24" r="3.5" class="loom-port"/>
      </g>`;
    })
    .join("");

  const peersSVG = peerNodes
    .map((p) => {
      const isPlaceholder = p.id === "__placeholder_peer__";
      const handle = shortPeerLabel(p.handle, p.pubHex);
      const shortH = handle.length > 25 ? `${handle.slice(0, 24)}…` : handle;
      const isSel = fKind === "peer" && String(p.key).toLowerCase() === fVal;
      const roleLabel =
        p.role === "buyer"
          ? "Buyer"
          : p.role === "seller"
            ? "Publisher"
            : p.role === "hunter"
              ? "Bounty hunter"
              : "Identity ready";
      const satsLabel = p.totalSats > 0 ? formatSats(p.totalSats) : "0-sat & paid ready";
      const attrs = isPlaceholder
        ? ""
        : ` data-loom-filter-kind="peer" data-loom-filter-val="${esc(p.key)}" role="button" tabindex="0"`;
      return `<g class="loom-node is-peer${isPlaceholder ? " is-placeholder" : ""}${isSel ? " is-selected" : ""}" transform="translate(${p.x}, ${p.y})"${attrs}>
        <rect width="${p.w}" height="${p.h}" rx="11" class="loom-node-box"/>
        <circle cx="0" cy="21" r="3.5" class="loom-port"/>
        <text x="12" y="18" class="loom-title-text mono">${esc(shortH)}</text>
        <text x="12" y="33" class="loom-peer-sub">${esc(roleLabel)} · ${esc(satsLabel)}</text>
      </g>`;
    })
    .join("");

  return `<div class="loom-wrap">
    <svg class="loom-svg" viewBox="0 0 980 264" role="img" aria-label="The Honey Loom live fragment, Hub replica, and counterparty flow">
      <defs>
        <linearGradient id="loom-thread-gold" x1="0%" y1="0%" x2="100%" y2="0%">
          <stop offset="0%" stop-color="var(--amber)" stop-opacity="0.72"/>
          <stop offset="50%" stop-color="var(--amber-hi)" stop-opacity="0.95"/>
          <stop offset="100%" stop-color="var(--ok)" stop-opacity="0.75"/>
        </linearGradient>
      </defs>
      <text x="20" y="22" class="loom-col-head">FRAGMENTS &amp; WANTED</text>
      <text x="490" y="22" text-anchor="middle" class="loom-col-head">1BSV OVERLAY HUBS</text>
      <text x="960" y="22" text-anchor="end" class="loom-col-head">COUNTERPARTIES</text>
      <g class="loom-threads-layer">${threadsSVG}</g>
      <g class="loom-nodes-layer">${fragsSVG}${hubsSVG}${peersSVG}</g>
      <g id="loom-particles-layer"></g>
    </svg>
  </div>`;
}

export function bindHoneyLoomEvents(root, onToggleFilter) {
  if (!root || typeof onToggleFilter !== "function") return;
  root.querySelectorAll("[data-loom-filter-kind]").forEach((el) => {
    const activate = () => {
      const kind = el.getAttribute("data-loom-filter-kind") || "";
      const value = el.getAttribute("data-loom-filter-val") || "";
      if (kind && value) onToggleFilter(kind, value);
    };
    el.onclick = activate;
    el.onkeydown = (ev) => {
      if (ev.key === "Enter" || ev.key === " ") {
        ev.preventDefault();
        activate();
      }
    };
  });
  if (activeParticles.length > 0 || activeSnaps.length > 0) {
    ensureAnimationLoop();
  }
}
