# Foundation status · 2026-11-30

## Delivered scope

- Public repository owned by zxy920319, [MIT + No Capture 1.1](../LICENSE), preserved specification package, current design sources, ADRs, draft tickets, prototypes and asset attribution.
- npm workspaces for the TypeScript Fastify API, existing web design prototype and infrastructure contract types.
- Process liveness and PostgreSQL connectivity readiness, validated environment configuration, loopback defaults and graceful shutdown.
- Local PostgreSQL Compose configuration, lockfile, development instructions and CI on Node 24/26.
- Rebuilt the document reading copy and manifest to include ADR-0006/0007 and current glossary. Source package line endings normalized to LF so manifest hashes remain stable in Git checkouts.

## Verification

- `npm run check`: passed on Node 26.13.1; 8 HTTP/configuration tests, TypeScript checking, API/contracts compilation, preserved prototype build and documentation validation.
- Documentation validator: 53 Markdown files, 71 requirements, 67 acceptance cases, 20 draft tickets and 50 historical API operations; no structural errors. This is documentation validation, not acceptance evidence for the product.
- Dependency installation audit: zero known vulnerabilities at installation time.
- `docker compose config --quiet`: passed with a temporary local validation password.
- Compiled API smoke test over real loopback HTTP: liveness 200; readiness 503 without database configuration; readiness 200 against a temporary PostgreSQL 17 container. The test container was stopped after verification.
- Built prototype HTML, JavaScript, CSS, fonts, icons and background assets matched original source bytes.
- Staged file inventory excludes local hooks, browser profiles, caches, session events, build outputs and credentials. Common credential-pattern scan found no matches. Third-party license text is preserved verbatim, including existing whitespace.

## Next implementation gates

**2026-12-01 update:** the statements below describe the earlier foundation handoff. The current [0.14 specification](../AI-Collaboration-Board-Docs/README.md) and [development readiness review](2026-12-01-development-readiness-review.md) supersede its hosted-service, PostgreSQL and draft-contract assumptions for product development. Double-click local installation and embedded Codex are confirmed targets; SQLite is the local engineering default. None of the historical connectivity checks validates this migration or the planned features.

DEV-19/20 remain draft and incomplete: current instruction authority, retrospective sources, tenant identity/isolation, agent/session authorization, claims, nested cards and revised API must be reconciled before business implementation.

No production business API, authentication, user registration, persistent task schema/migrations, React frontend or hosted service is claimed. The web prototype remains an in-memory design demo, separate from the health-only API. PostgreSQL readiness proves connectivity, not schema compatibility. Production image digest pinning, backups and deployment are future work.

## Current local implementation · 2026-12-01

The historical health-only/PostgreSQL statements above describe the original handoff. The current app uses a private native launcher, SQLite, authenticated project and hierarchy APIs, actual Projects/nested-board UI and owner readiness transitions. See the [current evidence ledger](2026-12-01-dev21-dev23-evidence.md) and real browser results linked there. External session execution, planning grants and production packaging are still pending.
