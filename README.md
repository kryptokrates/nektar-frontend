# nektar-tui

**Zero-toggle 3-view keyboard cockpit for [Nektar](https://github.com/kryptokrates/nektar)** — one **Memory** for all your AI agents, protected by **Rules**, with zero nested sidebars and zero crypto clutter.

Built with pure Go (`CGO_ENABLED=0`), [Bubble Tea v2](https://charm.land/bubbletea/v2), and [Lipgloss v2](https://charm.land/lipgloss/v2). Zero Go imports of `nektar` or `nektar-core` — talks strictly over authenticated loopback HTTP (`127.0.0.1:18420` Rules & `127.0.0.1:18422` Memory) plus live SSE (`/events`).

---

## Highlights

- **0ms Warm Start & Auto-Pinned Repo `Space`** — opens instantaneously when local daemons are already running (the animated honey-droplet splash runs only while cold-starting stopped daemons) and auto-pins to your current directory's `Space`.
- **Three Flat Views (`1 Now` · `2 Memory` · `3 Rules`) — Zero Nested Sidebars:**
  1. **`1 Now`:** Unified Live Stream (`Needs You` approvals, 5-minute `u` undo countdowns, `[DRIFTED]` warnings, and unrestarted agents pinned above a plain-English cross-agent & overnight feed) + Calm Glance Rail (live per-agent hook pulse, **Locked Vault** + **Secret Door** `{{NAME}}` handles, `<140 ms` / `9-tool` / `<= 1.8 KB` footprint, and 1-key Handoff & Proof preview).
  2. **`2 Memory`:** Full untruncated scrollable Markdown reader (`J`/`K`, `PgUp`/`PgDn`) + `[DRIFTED]` badges + `Secret Doors` + 1-key `Backspace` note forgetting + Space-scoped `/` search (`Tab` toggles `All Spaces`).
  3. **`3 Rules`:** 1-click local Safety Packs (auto-syncing IDE hooks) + active System & Project-Space rules in one flat list, plain-English `"Why & 10s Escape Hatch"` guidance, and live dry-run tester (`t`).
- **Narrow IDE Split-Terminal Ready (`<88` cols)** — automatically expands the selected item's detail inline below the list inside Cursor/VS Code split terminals without an expand toggle.
- **Shared-vs-Private Proof Preview & Plain-Markdown Exit** — `p` previews exact shared vs. redacted private items before exporting `.proof.html` or copying PR Markdown; `:export` dumps plain `.md` files with zero lock-in.

---

## Keyboard Shortcuts

| Key | Action |
|---|---|
| `1` · `2` · `3` / `Tab` / `[` `]` | Switch flat views (`1 Now` · `2 Memory` · `3 Rules`) |
| `↑` `↓` / `j` `k` | Navigate stream, Memory notes, or Rules |
| `J` `K` / `PgUp` `PgDn` / `Ctrl+u` `Ctrl+d` | Scroll full untruncated Markdown note in `2 Memory` |
| `S` | Switch active project `Space` |
| `/` | Search active `Space` (`Tab` toggles `All Spaces`) or paste `nektarr1…` to verify offline |
| `n` | Save a private note into active `Space` (`@space` to target another) |
| `u` / `Esc Esc` | Instant undo inside 5-minute pre-anchor grace window |
| `Backspace` / `x` | Forget selected bad/drifted note from active recall (`x` also denies approval) |
| `c` | Copy secret-safe handoff packet for active `Space` |
| `p` | Open **Shared vs. Private** preview (`Enter` open `.proof.html` · `y` copy PR Markdown) |
| `t` / `m` | Live Rule Tester · Toggle plain-English vs. raw Mangle clauses |
| `Shift+Tab` | Toggle `Guardrail ↔ Strict` (`:freeze` & `:offline` live in `:` palette) |
| `d` | Open merged Memory + Rules Doctor & Device Sync overlay |
| `:` | Fuzzy command palette (`:export`, `:offline`, `:online`, `:freeze`, `:sync`, `:backup`, `:kill`…) |
| `a` / `x` | Allow once / deny pending human approval |
| `s` / `r` / `i` / `?` / `q` | Start engines · Refresh · Toggle Fullscreen/Inline · Shortcuts · Quit |

---

## Development

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -o nektar-tui ./cmd/nektar-tui
```

## License

[MIT](LICENSE)
