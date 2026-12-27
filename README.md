# nektar-frontend

Pure-Go embedded Desktop Control Panel (`localapp`, WebView2 / WebKit native window + loopback browser UI) for **[Nektar](https://github.com/kryptokrates/nektar)**.

> **Looking to run Nektar?** Install from **[github.com/kryptokrates/nektar](https://github.com/kryptokrates/nektar)** (`curl -fsSL https://nektar.run/install.sh | sh`, then `nektar --open`).

---

## Surface Overview (`Live` · `Memory` · `Rules` · `Proofs`)

- **`Live` & `AI Connections / Hubs`:** Airy activity view showing evolved fragment history and rule checks across connected agents (`Claude Code`, `Cursor`, `Codex`, `Devin`, `Antigravity`, `Gemini`, `Hermes`, `OpenClaw`, `OpenBot`), plus real end-to-end MCP tool + BRC-104 pre-tool hook connection tests and Overlay Hub health probes (zero config-only false positives).
- **`Memory` (with separated `Vault`):** Browse, edit, pin, and inspect `Refines` evolution chains across one-word Access Levels (**Context** · **Public** · **Vault**) and canonical `arXiv:2506.13246v1` Epistemic Strata (**All** · **Primary** · **Verified** · **Unverified**).
- **`Rules`:** Plain-English guided `When / And / Then` rule composer, 1-click Confirm Drafts from `Primary` policy notes, and protected base `Public`-level safety packs.
- **`Proofs`:** Local drag-and-drop and token offline verifier for `.receipt.json` Reconstructive Certificates (including 100%-complete **`SweepCoverageProof`** audits), signed **`MemoryPacket`** Delegated Graph Instances, and `nektar-lawbook/json` snapshots — zero cloud upload required.

---

## Build & Test

```sh
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test ./...
```

---

## License

MIT
