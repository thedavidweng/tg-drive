# tg-drive

Go CLI (`td`) and desktop app (`td-gui`) that turn Telegram channels into recoverable, scriptable file trees.

- Run `mise run gate` before every push (`hk.pkl` enforces this on `pre-push`).
- Keep this single root `AGENTS.md`; never add `CLAUDE.md`, `GEMINI.md`, `.cursorrules`, `.windsurfrules`, or `.clinerules`.
- Standards baseline: `thedavidweng/home` (`docs/standards.md`).
- Frozen public contracts in `docs/contracts/` take precedence over other prose; source code defines implementation details.
- Work on new scope through GitHub Issues; completed V1 behavior remains the baseline.
- Skills (reference only; install project-level via `npx skills add <pkg> -a codex`): `mattpocock/skills` (engineering/review), `emilkowalski/skills` (design/UI/motion), `thedavidweng/skills` (maintenance).

Read as needed:
- [Contract changes](docs/agents/contracts.md) — CLI, JSON, storage, config.
- [Go/Telegram invariants](docs/agents/engineering.md) — metadata, safety and formatting.
- [Testing](docs/testing.md) — offline and binary E2E checks.
- [Documentation and ADRs](docs/agents/documentation.md) — current-state docs and design decisions.
- [Architecture](docs/architecture.md), [domain glossary](GLOSSARY.md), [CI/release](docs/release-and-ci.md).
