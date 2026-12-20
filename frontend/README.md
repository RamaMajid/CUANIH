<p align="left">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="public/brand/cuanih-logo-dark.svg" />
    <source media="(prefers-color-scheme: light)" srcset="public/brand/cuanih-logo-light.svg" />
    <img alt="CUANIH logo" src="public/brand/cuanih-logo-light.svg" width="200" />
  </picture>
</p>

# CUANIH Frontend

Next.js 16 (App Router) + TypeScript web application for **CUANIH (Commerce, Unified Analytics & Intelligence Hub)**. Hosts Better Auth authentication (email/password + EdDSA `Ed25519` JWT & JWKS) and the Warm Glass Bento operational dashboard.

---

## Brand Identity: Logo, Colors & Design System

### CUANIH Concept A Logo Assets

All brand marks live in `public/brand/` alongside the app icon at `src/app/icon.svg`:

- `public/brand/cuanih-logo-light.svg` — Horizontal Concept A logo for light backgrounds
- `public/brand/cuanih-logo-dark.svg` — Horizontal Concept A logo for dark backgrounds
- `public/brand/cuanih-icon-light.svg` — Standalone Concept A icon mark (light)
- `public/brand/cuanih-icon-dark.svg` — Standalone Concept A icon mark (dark)

The mark combines a warm terracotta open C-arc with unified data nodes, reinforcing CUANIH's tagline: *"Business clarity, made human."*

### Warm Terracotta & Warm Glass Bento Palette

Light and dark themes are implemented via CSS custom properties in `src/app/globals.css` (`:root[data-theme="light"]` and `:root[data-theme="dark"]`) and meet **WCAG 2.2 AA** contrast (`>= 4.5:1` for text, `>= 3.0:1` for control borders):

| Token | Light Mode | Dark Mode | Role |
| :--- | :--- | :--- | :--- |
| `--background` | `#F2E8D9` (Warm Sand) | `#242D2B` (Deep Charcoal) | Ambient radial-washed canvas |
| `--brand-primary` | `#A74735` (Terracotta) | `#EA9E84` (Soft Terracotta) | Brand accent, focus rings, chart actuals |
| `--btn-primary-bg` | `#A74735` (`#FFFFFF` text) | `#A74735` (`#FFFFFF` text) | Primary CTA & active nav pill (`5.84:1`) |
| `--brand-secondary` | `#D27B55` (Burnt Clay) | `#D27B55` (Burnt Clay) | Warm borders & ambient highlight tint |
| `--surface-dock` | `#293A3A` (Earth Charcoal) | `rgba(26, 33, 31, 0.94)` | Sculpted center header navigation dock |
| `--text-primary` | `#293A3A` | `#F5EDE3` | Primary headings & data figures |
| `--text-secondary` | `#594E43` | `#CFC7BC` | Supporting labels & helper text |
| `--surface-popover` | `#FFFDF9` | `#28312E` | Solid, opaque profile & settings popover |

Semantic colors (`--success`, `--warning`, `--danger`, `--info`, `--neutral`) remain separate from brand tokens and are always paired with explicit text labels.

### Typography & Motion

- **Fonts:** `Plus Jakarta Sans` (headings), `Inter` (body/UI), and `JetBrains Mono` (tabular monetary figures & metrics) with offline-safe system fallbacks (see `public/fonts/README.md` for optional self-hosted `.woff2` bundling).
- **Animations (Reduced-Motion Safe):**
  - **Cascade Wipe Reveal** (`cascade-wipe-reveal` in `globals.css`) — smooth staggered section entrance capped at `385ms`, releasing `clip-path: none` on completion.
  - **Counting KPI Numbers** (`src/components/ui/animated-number.tsx`) — cubic ease-out `requestAnimationFrame` counter that always settles on the exact backend decimal string.
  - **Auth Scramble Reveal** (`src/components/ui/scramble-text.tsx`) — subtle left-to-right glyph reveal on authentication headings.
  - All animations automatically disable under `@media (prefers-reduced-motion: reduce)`.

---

## Application Views & Key Components

- **Minimal Authentication (`/` when signed out & `/reset-password`):** Centered warm-glass card with Concept A logo, segmented Sign In / Create Account tabs (clearing credentials when switching modes), Forgot Password request flow & `/reset-password` page, optional email verification, inline password visibility toggle (`src/components/ui/password-field.tsx`), and light/dark switch.
- **Sculpted 3-Zone Header (`src/components/dashboard/dashboard-shell.tsx`):** Concept A logo on the left, dark rounded navigation dock in the center (`Overview`, `Commerce`, `Finance`, `Imports`, `ML Insights`, `Scenarios`, `AI Analyst`) with full keyboard arrow/Home/End navigation, and a right-hand Profile & Settings trigger opening an airy dropdown (user identity, role badge, business switcher, theme toggle, New Business workspace creation, owner-only Team & Role Access and Backup & Recovery panels, session diagnostics link, sign out).
- **Dashboard Sections (`src/components/dashboard/`):**
  - `overview-section.tsx` — 12-column KPI Bento grid, live SVG `TrendChart`, quick actions, and 2x2 plain-language metric explanations with collapsed technical formula disclosures.
  - `commerce-section.tsx` — Catalog & Sales (with search, filter, pagination, inline edit, archive/restore, and safe CSV export), Customers & Suppliers (with inline edit & archive/restore), Purchases, and optional Inventory Tracking toggle.
  - `finance-section.tsx` — KPI summary strip, reconciled account balances (with inline account edit & archive/restore), searchable/paginated transaction ledger with immutable reversal & CSV export, and account/category setup.
  - `imports-section.tsx` — Duplicate-safe CSV uploader, row-level error inspector, and saved dataset viewer.
  - `ml-insights-section.tsx` — 7-day demand forecast, stockout risk, 14-day cash-flow forecast, unusual transaction review, and business pattern shift monitoring.
  - `scenarios-section.tsx` — What-if scenario creation, feasibility indicators, and owner approval controls.
  - `analyst-section.tsx` — Two-pane local AI Business Analyst with quick prompts and collapsible citation/freshness metadata.
- **Custom 404 Page (`src/app/not-found.tsx`):** Warm Glass Bento not-found screen with session-aware **Back to Dashboard** / **Go Home** and **Go Back** navigation.
- **Auth Diagnostics (`src/app/auth-check/page.tsx`):** Developer utility for verifying Better Auth sessions, EdDSA JWT claims, JWKS keys, and Go Core API tenant context handoff.

---

## Local Setup & Commands

1. Copy `.env.example` to `.env.local` and verify your local PostgreSQL connection and `NEXT_PUBLIC_API_URL=http://localhost:8080`.
2. Install dependencies and start the development server:

```bash
npm install
npm run dev
```

### Verification Commands

```bash
npx tsc --noEmit   # Strict TypeScript check
npm run lint       # ESLint check
npm run build      # Production Next.js build
```

> You can pass `NEXT_DIST_DIR=.next-custom` when running isolated production builds alongside an active `npm run dev` server.
