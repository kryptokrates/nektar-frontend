# nektar-tui

**Interactive keyboard cockpit for [Nektar](https://github.com/kryptokrates/nektar)** — one **Brain** for all your AI agents, protected by **Rules**, proven by **Receipts**.

Built with pure Go (`CGO_ENABLED=0`), [Bubble Tea v2](https://charm.land/bubbletea/v2), and [Lipgloss v2](https://charm.land/lipgloss/v2). Zero Go imports of `nektar` or `nektar-core` — talks strictly over authenticated loopback HTTP (`127.0.0.1:18420` Rules & `127.0.0.1:18422` Brain) plus live SSE (`/events`).

---

## Highlights

- **Animated Honey-Droplet Intro** — half-block terminal mascot animation while local Brain & Rules daemons load in parallel (press any key to skip, or `--no-anim` / `NEKTAR_NO_ANIM=1`).
- **Seven Single-Word Views** — `Pulse` · `Brain` · `Rules` · `Receipts` · `History` · `Agents` · `Settings` (`1`–`7`, `Tab`, or `←`/`→`).
- **Zero Permanent Prompt Clutter** — pure borderless cockpit (hairlines + whitespace, zero box cages). Search (`/`), command palette (`:`), and quick note save (`n`) open cleanly on-demand and vanish immediately after `Enter` or `Esc`.
- **Fast Single-Key Gestures** — `Shift+Tab` cycles rule mode (`Guardrail` ↔ `Strict` ↔ `Freeze` ↔ `Offline`), `s` starts local engines, `u` (or `Esc Esc`) undoes inside the 5-minute pre-anchor window, `a`/`x` approves or denies pending escalations inline, `y` copies full untruncated receipts/notes, and `t` toggles fullscreen alt-screen vs. inline scrollback (native terminal text selection always stays intact).
- **Scriptable Companion Modes** — `-p` one-shot print/pipe mode (`--json`), `--stream-json` live NDJSON event feed, and `--line` single-line status snippet for Claude Code `/statusline` or shell prompts.

---

## Install

```bash
go install github.com/kryptokrates/nektar-tui/cmd/nektar-tui@latest
```

Once `nektar-tui` is on your `PATH` (or installed alongside `nektar`), both `nektar-tui` and `nektar` / `nektar status -i` launch it automatically.

---

## Usage

```bash
# Open interactive cockpit (fullscreen alt-screen by default)
nektar-tui

# Jump straight to a view, skip intro, or use inline scrollback
nektar-tui --tab receipts --no-anim
nektar-tui --inline --testnet

# One-shot print / pipe mode
nektar-tui -p "oauth token refresh"
nektar-tui -p "remember: rotate signing key quarterly"
nektar-tui -p "nektarr1...." --json

# Single-line status for Claude Code /statusline or shell prompt
nektar-tui --line

# Stream live Brain SSE events as NDJSON
nektar-tui --stream-json
```

---

## Keyboard Shortcuts

| Key | Action |
|---|---|
| `1`–`7` / `Tab` / `←` `→` | Switch views (`Pulse`, `Brain`, `Rules`, `Receipts`, `History`, `Agents`, `Settings`) |
| `↑` `↓` / `j` `k` | Navigate list |
| `Enter` / `o` | Expand or collapse details, raw Mangle clauses, Merkle & trace hashes |
| `v` | Cycle sub-view inside the active tab |
| `/` | Open on-demand search / `nektarr1…` verify bar |
| `:` | Open on-demand fuzzy command palette (`:sync`, `:doctor`, `:backup`, `:protect`, `:kill`…) |
| `n` | Open on-demand quick note save into Brain |
| `s` | Start local background Brain & Rules engines (`nektar up`) |
| `u` / `Esc Esc` | Instant undo inside 5-minute window |
| `y` | Copy full selected receipt, note, rule, or hash |
| `Shift+Tab` | Cycle rule mode (`Guardrail` → `Strict` → `Freeze` → `Offline`) |
| `m` / `p` / `d` | Toggle Mangle (Rules) · Open Proof Card (Receipts) · Run Doctor (Settings) |
| `a` / `x` | Allow / deny pending escalation inline |
| `r` / `t` / `?` / `q` | Refresh · Toggle Fullscreen/Inline · Shortcuts overlay · Quit |

---

## Security & Trust Boundary

- **Loopback-Only Transport:** Refuses any non-loopback endpoint URL (`127.0.0.1`, `localhost`, `::1` only).
- **Terminal Escape Sanitization:** Every untrusted note, title, agent label, and SSE payload passes through a strict ANSI CSI/OSC, C0/C1 control-char, and Unicode bidi-override sanitizer before rendering.
- **No Fabricated Receipts:** Only displays literal `nektarr1.*` tokens returned by the local daemon.
- **Zero Custody:** Never touches private keys, wallets, or SQLite directly — reads only local loopback APIs and non-secret config metadata.

---

## Development

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build -o nektar-tui ./cmd/nektar-tui
```

## License

[MIT](LICENSE)
