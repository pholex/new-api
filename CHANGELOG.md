# TokenWeave changes for new-api

## 20261214.6 · 2026-12-14

- Apply the configured model order to Playground and API key model selectors after filtering by group and visibility.

## 20261214.5 · 2026-12-14

- Open source IP analytics and model IP filtering to signed-in users for their own usage. Keep cross-user analytics restricted to administrators.

## 20261214.4 · 2026-12-14

- Add administrator source IP analytics and IP filters for models and usage logs. Set GEOIP_CITY_DB to a local GeoIP City MMDB file for optional offline location lookup.
- Require IP logging for usage and error logs by default. Administrators can restore personal preferences in log settings. The privacy card shows when recording is mandatory.

## 20261214.3 · 2026-12-14

- Exclude GitHub event data from Docker builds and disable build record uploads. Keep the image digest in the workflow summary.

## 20261214.2 · 2026-12-14

- Apply the model square's recommended order to visible models in `/v1/models`. Unranked models follow in name order.
- Show a configurable IP address column in common logs. Copy visible addresses from the table, mobile cards or log details.

## 20261214.1 · 2026-12-14

- Build Linux ARM64 images for TokenWeave branches with version, branch and commit tags.
- Configure non-admin model discovery by name or prefix. The default hides `gpt-image-*` from listings without changing relay permissions.
- Support per-model protocol preferences and optional Chat to Responses conversion.
- Add configurable Redis spending limits, video concurrency limits, alerts and a usage dashboard. Set `SPEND_GUARD_DEFAULTS` to a JSON configuration to preserve deployment limits across upgrades. Settings saved in the dashboard take precedence.
- Support CNY expression prices and USD settlement. Preserve saved tool pricing overrides.
- Support key rotation and tighten chat and Playground defaults.
- Open external About links in a new tab and omit unsupported penalties for Grok 4 and later.
