# nektar-tui

**Interactive terminal workspace for [Nektar](https://github.com/kryptokrates/nektar)** — one **Brain** for all your AI agents, protected by **Rules**, proven by **Receipts**.

Built with pure Go (`CGO_ENABLED=0`), [Bubble Tea v2](https://charm.land/bubbletea/v2), and [Lipgloss v2](https://charm.land/lipgloss/v2). Zero Go imports of `nektar` or `nektar-core` — talks strictly over authenticated loopback HTTP (`127.0.0.1:18420` Rules & `127.0.0.1:18422` Brain) plus live SSE (`/events`).

---

## Highlights

- **Animated Honey-Droplet Intro** — half-block terminal mascot animation while local Brain & Rules daemons load in parallel (press any key to skip, or `--no-anim` / `NEKTAR_NO_ANIM=1`).
- **Seven Single-Word Views** — `Pulse` · `Brain` · `Rules` · `Receipts` · `History` · `Agents` · `Settings` (`Tab` or `Alt+1..7`).
- **Prompt-First Dock (`❯`)** — always-live bottom input:
  - Type anything to search **Brain** (`Public`, `Working Memory`, `Locked Vault`).
  - Type `remember <note>` to save directly to encrypted local Brain.
  - Paste any `nektarr1.*` token to verify offline immediately.
  - Press `/` for the fuzzy slash-command palette (`/undo`, `/proof`, `/handoff`, `/protect`, `/freeze`, `/sync`, `/doctor`, `/backup`, `/tui`, `/kill`).
- **Fast Operator Gestures** — `Shift+Tab` cycles rule mode (`Guardrail` ↔ `Strict` ↔ `Freeze` ↔ `Offline`), `Esc Esc` undoes inside the 5-minute pre-anchor window, `1`/`2` approves or denies pending escalations inline, `Ctrl+Y` copies full untruncated receipts/notes, and `/tui` toggles fullscreen alt-screen vs. inline scrollback (native terminal text selection always stays intact).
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
# Open interactive workspace (fullscreen alt-screen by default)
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
| `Type anything` + `Enter` | Search Brain · `remember …` saves note · paste `nektarr1…` to verify |
| `/` | Open fuzzy Slash-Command palette (`Tab` autocompletes) |
| `Tab` / `Alt+1..7` | Switch views (`Pulse`, `Brain`, `Rules`, `Receipts`, `History`, `Agents`, `Settings`) |
| `Shift+Tab` | Cycle rule mode (`Guardrail` → `Strict` → `Freeze` → `Offline`) |
| `Esc Esc` | Instant undo inside 5-minute window |
| `↑` `↓` / `Ctrl+P` `Ctrl+N` | Navigate list · browse prompt history |
| `Ctrl+O` / `Enter` | Expand or collapse details, raw Mangle clauses, Merkle & trace hashes |
| `Ctrl+V` / `Ctrl+Y` | Cycle sub-view · copy full selected receipt / note / hash |
| `1` / `2` | Approve / deny pending escalation inline (when prompt is empty) |
| `Ctrl+R` / `Ctrl+L` | Refresh live data · redraw terminal |
| `Ctrl+C` / `Ctrl+D` | Clear prompt (press again when empty to quit) |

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
