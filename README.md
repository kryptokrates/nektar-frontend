# nektar-frontend

**Standalone local desktop Control Panel for [Nektar](https://github.com/kryptokrates/nektar)** — pure Go (`CGO_ENABLED=0`), **zero imports** of `nektar`, `nektar-core`, or `nektar-memory`. Talks strictly over authenticated loopback HTTP (`127.0.0.1:18420` Rules & `127.0.0.1:18422` Memory) plus live SSE (`/events`).

## Package

- **`github.com/kryptokrates/nektar-frontend/localapp`** — Native zero-browser desktop Control Panel (WebView2 + Windows System Tray on Windows; chromeless `--app` launcher on macOS/Linux; offline-bundled SIL-OFL WOFF2 fonts; `Live · Memory · Rules · Proofs`). Imported as a Go module by `nektar` so `nektar` stays a single self-contained binary.

*(The former Bubble Tea terminal UI under `tui/` and `cmd/nektar-tui/` has been removed.)*

## Development

```bash
CGO_ENABLED=0 go vet ./...
CGO_ENABLED=0 go test -count=1 ./...
CGO_ENABLED=0 go build ./localapp
```

## License

[MIT](LICENSE)
