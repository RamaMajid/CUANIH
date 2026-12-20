# Optional Self-Hosted Fonts

CUANIH uses `Plus Jakarta Sans` (headings), `Inter` (UI/body), and `JetBrains Mono` (numeric/tabular metrics) with clean system fallbacks so offline and air-gapped local builds always succeed without external CDN requests.

To bundle self-hosted fonts locally:
1. Place `PlusJakartaSans-SemiBold.woff2`, `PlusJakartaSans-Bold.woff2`, `Inter-Regular.woff2`, `Inter-Medium.woff2`, `JetBrainsMono-Medium.woff2`, and `JetBrainsMono-SemiBold.woff2` in this directory.
2. Add `@font-face` declarations at the top of `frontend/src/app/globals.css` referencing `/fonts/<filename>.woff2` with `font-display: swap`.

