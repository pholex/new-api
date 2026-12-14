# TokenWeave changes for new-api

## 20261214.1 · 2026-12-14

- Build Linux ARM64 images for TokenWeave branches with version, branch and commit tags.
- Configure non-admin model discovery by name or prefix. The default hides `gpt-image-*` from listings without changing relay permissions.
- Support per-model protocol preferences and optional Chat to Responses conversion.
- Add configurable Redis spending limits, video concurrency limits, alerts and a usage dashboard. Existing installations should save their current limits before upgrading because the fallback limits have changed.
- Support CNY expression prices and USD settlement. Preserve saved tool pricing overrides.
- Support key rotation and tighten chat and Playground defaults.
- Open external About links in a new tab and omit unsupported penalties for Grok 4 and later.
