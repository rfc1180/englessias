# Security & Privacy Policy

## Design Guarantees

`englessias` is designed to be **100% offline** and **privacy-preserving by default**:

- **Zero network calls:** `englessias` is a pure standard-library Go binary that performs no outbound network requests and requires no API keys.
- **No silent filesystem scanning:** `history_sources` defaults to `[]`. The binary never scans arbitrary directories in `$HOME` until you explicitly pass `--source` or configure `history_sources` in `~/.englessias/config.json`.
- **No silent lexicon mutation:** `allow_inline_memory` defaults to `false`. Ordinary chat prose cannot write to `lexicon.json` unless you opt in and use an explicit structured start-of-line prefix.
- **Strict secret & PII guard:** `internal/privacy/privacy.go` rejects secrets and PII (emails, API keys, JWTs, Bearer tokens, SSH/private keys, password assignments, formatted phone numbers, card numbers, tax IDs, URLs with credentials) before any lexicon write (`remember`, `import`, inline memory) and redacts them in audit previews.
- **Zero prompt text logging:** `metrics.jsonl` records only timestamps, stage names, latency, hint counts, token estimates, match types, and canonical term names — never raw prompt text.
- **Offline HTML & strict redaction:** `englessias audit --html` emits 100% self-contained HTML with zero external `http(s)://` URLs; `--redact` hashes session IDs and omits prompt previews completely.
- **Restrictive permissions:** State directory `~/.englessias` is created `0700`; config, lexicon, baseline, metrics, receipts, and HTML audit outputs are written atomically with `0600` permissions.

## Reporting a Vulnerability

If you discover a security issue, privacy bypass, or secret-redaction flaw:

1. **Do not** open a public issue containing real credentials or private transcripts.
2. Report the vulnerability privately via GitHub Security Advisories on the repository, or include a minimal synthetic reproduction with dummy secrets (e.g., `alice@example.com`, `sk-test...`).
3. We aim to acknowledge reports within 72 hours and publish a fix with a regression test in `internal/`.
