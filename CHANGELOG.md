# TokenWeave changes for new-api

## 20261222.1 · 2026-12-22

- Convert legacy `max_tokens` limits to `max_completion_tokens` for GPT-6.3 Astra in channel tests and Chat Completions requests.

## 20261216.3 · 2026-12-16

- Let root users confirm the recipient and complete a security check to create the first API key for an enabled account. Send the key and the OpenAI and Anthropic base URLs only to the account's saved email address.
- Roll back issuance when email delivery fails. Keep secrets out of the administrator response and audit record.

## 20261216.2 · 2026-12-16

- Allow root users signed in to the dashboard to assign an unused redemption code to an active account. Confirmation credits the wallet and consumes the code in one transaction, with a top-up entry and an operator audit record.
- Prevent stale edits from reopening redeemed codes.
- Show the number of non-deleted API keys for each account in the administrator user list and search results, including on mobile.

## 20261216.1 · 2026-12-16

- Add an interactive Vanta GLOBE background to the default homepage. It follows the light and dark themes and keeps the static gradient when reduced motion is enabled or WebGL is unavailable.

## 20261215.2 · 2026-12-15

- Super administrators can adjust eight Redis registration thresholds in System Settings → Security & Limits → Registration limits. Saving updates the policy without restarting the service or clearing existing counters.
- By default, allow 2 public password registration attempts per IPv4 /24 or IPv6 /64 in a rolling 24 hours and 2 site-wide in a rolling minute. Failed submissions that reach the limiter also count.

## 20261215.1 · 2026-12-15

- Limit public password registration across replicas using Redis rolling windows. Each IP gets 3 attempts per 10 minutes and 5 per day. Each IPv4 /24 or IPv6 /64 gets 10 per day. A verified-email flow allows 3 attempts per normalized address per hour. The site allows 10 attempts per minute.
- Reserve up to 2 created accounts per IP and per browser cookie and 20 site-wide per rolling day. Failed inserts release reservations. Registration consumes the verification code once and uses a generic account creation error.
- REGISTRATION_RATE_LIMIT_ENABLED defaults to the Redis activation state. When enabled, Redis failures stop registration. Replicas must share Redis and the same CRYPTO_SECRET (or SESSION_SECRET fallback) and configure TRUSTED_PROXIES for their ingress. A cleared browser cookie loses its association. The limits do not apply to administrator or OAuth creation.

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
