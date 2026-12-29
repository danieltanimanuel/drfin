# drfin Design System

The single source of truth for UI work. Every color, size, radius and shadow in CSS must come from a token below. Direction was chosen with the ui-ux-pro-max skill (query: "personal finance tracker dashboard", density 8, variance 3, motion 2):

- **Pattern:** App shell — sidebar, toolbar (month picker + actions), KPI strip, primary data list, side panels.
- **Style:** Minimalism / Swiss. Neutral surfaces, crisp 1px borders, semantic color only where it carries meaning (income, expense, status).
- **Mood:** calm, precise, trustworthy. Numbers are the hero; chrome stays quiet.
- **Chosen direction (2026-12-14):** "A · Ledger" in light mode, switching automatically to "B · Night desk" colors in dark mode. Dark mode changes colors only: same font, spacing and layout.

## 1. Color tokens

Light is the default. Dark applies under `@media (prefers-color-scheme: dark)`. Contrast ratios are measured (WCAG 2.x) against the surface each token is used on.

### Neutrals and brand

| Token | Light | Dark | Use | Contrast |
|---|---|---|---|---|
| `--color-bg` | `#F8FAFC` | `#0F172A` | Page background (never pure white) | — |
| `--color-surface` | `#FFFFFF` | `#1E293B` | Cards, modal, sidebar | — |
| `--color-surface-2` | `#F1F5F9` | `#273449` | Hover rows, table header, inset areas | — |
| `--color-text` | `#0F172A` | `#F1F5F9` | Body text, amounts | 17.9 / 16.3 |
| `--color-text-muted` | `#475569` | `#94A3B8` | Secondary text, labels | 7.6 / 5.7 |
| `--color-text-subtle` | `#64748B` | `#94A3B8` | Captions, timestamps, placeholders (min 12px) | 4.8 / 5.7 |
| `--color-border` | `#E2E8F0` | `rgba(255,255,255,.08)` | Card and row dividers (decorative) | — |
| `--color-border-strong` | `#64748B` | `#64748B` | Input, select, checkbox borders (needs 3:1) | 4.8 / 3.1 |
| `--color-primary` | `#1E40AF` | `#60A5FA` | Primary buttons, links, active nav | 8.7 / 5.8 |
| `--color-primary-hover` | `#1E3A8A` | `#93C5FD` | Primary hover | — |
| `--color-on-primary` | `#FFFFFF` | `#0F172A` | Text on primary | 8.7 / 7.0 |
| `--color-primary-soft` | `#EFF6FF` | `rgba(96,165,250,.14)` | Active nav background, info alert | — |
| `--color-focus` | `#2563EB` | `#93C5FD` | Focus ring | 4.9 / 9.9 |

### Semantic

| Token | Light | Dark | Use |
|---|---|---|---|
| `--color-income` | `#047857` | `#34D399` | Income amounts (+), positive net |
| `--color-income-soft` | `#ECFDF5` | `rgba(52,211,153,.12)` | Income badge / alert background |
| `--color-expense` | `#B91C1C` | `#F87171` | Expense amounts (−), negative net, destructive |
| `--color-expense-soft` | `#FEF2F2` | `rgba(248,113,113,.12)` | Expense badge / error alert background |
| `--color-warning` | `#92400E` | `#FBBF24` | Warning text (e.g. over budget, Waiting status) |
| `--color-warning-soft` | `#FFFBEB` | `rgba(251,191,36,.12)` | Warning background |
| `--color-neutral` | `#475569` | `#94A3B8` | Transfer, Adjustment, Lend, Borrow amounts |

Income/expense must never rely on color alone: amounts keep their `+` / `−` sign, and badges keep a text label.

### Account group accents (decorative only, never text)

Kept from the current UI so groups stay recognisable. Used as a 3–4px left bar or a dot.

`--group-cash #5B7C99` · `--group-debit #2F5BEA` · `--group-credit #8A5CC2` · `--group-emoney #0E8A8A` · `--group-ewallet #D17A22` · `--group-debt #9A4D6E` · `--group-loan #7A6A2F` · `--group-saving #3D6B8C` · `--group-other #6B7280`

### Charts

Donut slices use `--chart-1` … `--chart-7` and `--chart-other` (in `tokens.css`, light and dark), checked for color-blind separation in that order. A color belongs to one class or currency and never changes with rank or filter. Every slice has its name, amount and percentage in the list beside the chart.

Income series `--color-income`, expense series `--color-expense`, everything else `--color-primary` then the group accents in order. Every chart has a legend or direct labels and shows the value in text somewhere (tooltip alone is not enough).

## 2. Typography

- **Font:** Fira Sans (body and headings), Fira Code only for technical strings (Gmail IDs, sync run IDs). Pairing from the skill's "Dashboard Data" profile. Self-hosted `woff2` under `app/static/fonts/` (OFL), so the app works offline over Tailscale.
- **Fallback stack:** `"Fira Sans", system-ui, -apple-system, "Segoe UI", Roboto, sans-serif`.
- **Numbers:** every amount, total, percentage and date column uses `font-variant-numeric: tabular-nums;` and is right-aligned in tables.

| Token | Size / line-height | Weight | Use |
|---|---|---|---|
| `--text-xs` | 12px / 16px | 500 | Badges, captions, sidebar group labels (uppercase, `letter-spacing: .04em`) |
| `--text-sm` | 14px / 20px | 400 | Table cells, secondary text, form help |
| `--text-base` | 16px / 24px | 400 | Body, inputs (16px stops iOS zoom) |
| `--text-lg` | 18px / 28px | 600 | Card titles (`h2`) |
| `--text-xl` | 20px / 28px | 600 | Modal titles |
| `--text-2xl` | 24px / 32px | 700 | Page title (`h1`), KPI values |
| `--text-3xl` | 30px / 36px | 700 | Hero KPI on desktop only |

Weights: 400 regular, 500 medium (labels, buttons), 600 semibold (headings), 700 bold (KPI values). No other weights.

## 3. Spacing

4px base, dense dashboard scale. Use only these.

| Token | Value | Typical use |
|---|---|---|
| `--space-1` | 4px | Icon-to-text gap, badge padding-y |
| `--space-2` | 8px | Gap between buttons, form label → input |
| `--space-3` | 12px | Table cell padding, input padding-x |
| `--space-4` | 16px | Card padding (mobile), grid gap |
| `--space-5` | 20px | Card padding (desktop) |
| `--space-6` | 24px | Section gap, modal padding |
| `--space-8` | 32px | Page padding (desktop) |

## 4. Radius, shadow, motion, layers

| Token | Value | Use |
|---|---|---|
| `--radius-sm` | 6px | Inputs, buttons, badges |
| `--radius-md` | 10px | Cards, dropdowns |
| `--radius-lg` | 14px | Modal |
| `--radius-full` | 9999px | Pills, day chips, avatars |
| `--shadow-sm` | `0 1px 2px rgba(15,23,42,.06)` | Cards (with border) |
| `--shadow-md` | `0 4px 12px rgba(15,23,42,.10)` | Dropdowns, sticky header on scroll |
| `--shadow-lg` | `0 16px 40px rgba(15,23,42,.18)` | Modal |
| `--duration-fast` | 120ms | Hover, press |
| `--duration-base` | 200ms | Modal open, expand/collapse |
| `--ease` | `cubic-bezier(.2,0,0,1)` | All transitions |
| `--z-sticky` / `--z-overlay` / `--z-modal` / `--z-toast` | 10 / 40 / 50 / 60 | Layering |

In dark mode, shadows are replaced by the border plus a slightly lighter surface. Under `prefers-reduced-motion: reduce`, all durations become 0ms and spinners become a static "Loading…" label.

## 5. Layout and breakpoints

Mobile first. Breakpoints: `--bp-sm 640px`, `--bp-md 768px`, `--bp-lg 1024px`, `--bp-xl 1280px`. Test at 375, 768, 1024 and 1440px. No horizontal page scroll at 375px.

- **≥1440px:** fixed sidebar 232px; content max-width 1440px; dashboard body is 3 columns (accounts 280px · transactions 1fr · side panels 320px).
- **1024–1439px:** accounts 260px beside the transactions; breakdown and cash flow sit under the transactions in 2 columns (keeps the transaction table wide enough for its actions).
- **768–1023px:** single content column: transactions, then accounts, then the side panels in 2 columns. Sidebar stays at the side.
- **<768px:** phone layout (`mobile.css`, §6 "Phone layout"): the sidebar is replaced by a bottom bar, and the dashboard page is split into tabs. The transaction table switches to stacked rows instead of scrolling sideways.

## 6. Components

All components use the existing class names where the JavaScript depends on them (see §8). States are listed for each; a state missing here must not be invented ad hoc.

### Buttons (`.btn`)

| Variant | Class | Default | Hover | Active |
|---|---|---|---|---|
| Secondary (default) | `.btn` | surface bg, `--color-border-strong` border, text color | `--color-surface-2` bg | bg one step darker |
| Primary | `.btn .btn-primary` | `--color-primary` bg, `--color-on-primary` text | `--color-primary-hover` | — |
| Ghost | `.btn .btn-ghost` | transparent, muted text | `--color-surface-2` bg | — |
| Danger | `.btn .btn-danger` | `--color-expense` text and border, surface bg | `--color-expense-soft` bg | — |

- Size: height 40px (44px on touch, `@media (pointer: coarse)`), padding `0 var(--space-4)`, `--text-sm` weight 500, `--radius-sm`. Small variant `.btn-sm`: 32px high, used only in dense table rows on desktop.
- **Focus:** `:focus-visible` → `outline: 2px solid var(--color-focus); outline-offset: 2px`. Never remove the outline.
- **Disabled / `[aria-disabled=true]`:** opacity .5, `cursor: not-allowed`, no hover change.
- **Loading:** add `aria-busy="true"` and `disabled`; label text stays, a 14px spinner appears before it. Width must not change.
- Icon-only buttons (‹ ›, ×) need `aria-label` and the same 40/44px hit area.

### Inputs, selects, checkboxes

- Label always visible and associated (`<label for>` or wrapping `<label>`). No placeholder-only labels.
- Height 40px (44px on touch), `--text-base`, padding `0 var(--space-3)`, border 1px `--color-border-strong`, `--radius-sm`, surface bg.
- **Hover:** border `--color-text-muted`. **Focus:** border `--color-focus` + `box-shadow: 0 0 0 3px` focus at 25% opacity.
- **Disabled:** `--color-surface-2` bg, subtle text.
- **Error:** `aria-invalid="true"`, border `--color-expense`, message below the field in `--text-sm` `--color-expense` linked with `aria-describedby`.
- Help text: `--text-sm`, `--color-text-subtle`, below the field.
- Amount inputs: `inputmode="decimal"`, right-aligned, tabular numbers.
- Forms stack label-over-field on mobile; two columns allowed ≥768px.

### Cards (`.card`)

Surface bg, 1px `--color-border`, `--radius-md`, `--shadow-sm`, padding `--space-4` (mobile) / `--space-5` (≥768px). Title is an `h2` in `--text-lg`. Optional header row: title left, actions right.

### KPI tiles (overview, asset totals)

Card style, label in `--text-xs` uppercase muted, value in `--text-2xl` bold tabular with the decimal part (`,00`) at 60% size and weight 500 so large amounts fit the tile (display only: the value is unchanged), optional delta line in `--text-sm` with sign and semantic color. Grid: 1 column <640px, 2 columns <1024px, 4 columns ≥1024px.

### Tables and transaction lists

- Header: `--text-xs` uppercase, muted, `--color-surface-2` bg, sticky inside scroll containers.
- Rows: `--text-sm`, padding `--space-3`, divider `--color-border`; hover `--color-surface-2`.
- Amount column right-aligned, tabular, signed, semantic color (§1).
- Row actions (edit, split, to-asset, cancel) are `.btn-sm`/ghost buttons, visible always (not hover-only), grouped at the row end; on mobile they go into the stacked row footer.
- Cancelled rows: strike-through amount, `--color-text-subtle`, badge "Cancelled".
- Day groups: day header row with the day total on the right.

### Transactions calendar (`.cal`)

- 7 equal columns, Monday first, `--text-xs`, 1px `--color-border` dividers. Days with transactions are buttons (`.cal-cell`, `data-day`, `aria-pressed`, exact amounts in `aria-label`); other days are plain cells in subtle text.
- Amounts are right-aligned, signed, tabular, income above expense. Short form (`−4,5 jt`) below a 640px column, whole rupiah above.
- Selected: `--color-primary-soft` bg + 2px primary inset. Today: the word "Today" in primary.
- View switch (`.view-toggle`, `data-txn-view`): segmented pair, pressed = primary soft bg + primary text.

### Badges and chips

- Badge: `--text-xs` 500, padding `2px var(--space-2)`, `--radius-full`, soft bg + matching text (income, expense, warning, neutral). Always has text.
- Day chip (`.day-chip`): pill, `--color-surface` bg + border; selected = `--color-primary-soft` bg, `--color-primary` text and border, `aria-pressed="true"`.

### Modal (`#modal-overlay` / `.modal` / `#modal-content`)

- Overlay: `rgba(15,23,42,.5)`, `--z-overlay`. Modal: surface bg, `--radius-lg`, `--shadow-lg`, padding `--space-6`, max-height 90vh with inner scroll.
- Widths: 480px default; wide variants keep the existing `:has()` rules (uncat 820, rules 760, config 560, synclog 900, accounts 1000). Below 640px the modal is full width and docks to the bottom (sheet).
- `role="dialog"`, `aria-modal="true"`, `aria-labelledby` pointing at the modal title.
- Behaviour (needs approval, JS change): Escape and backdrop click close it; focus moves to the first field on open, stays inside while open, and returns to the button that opened it.
- Footer: actions right-aligned, primary last; on mobile full-width stacked, primary first.

### Alerts and messages

| Variant | Background | Text / icon | Role |
|---|---|---|---|
| Info | `--color-primary-soft` | `--color-primary` | `role="status"` |
| Success | `--color-income-soft` | `--color-income` | `role="status"` |
| Warning | `--color-warning-soft` | `--color-warning` | `role="status"` |
| Error | `--color-expense-soft` | `--color-expense` | `role="alert"` |

Inline alert: `--radius-sm`, padding `--space-3`, 3px left border in the text color, text-first message plus an optional action ("Retry"). Toast (replaces most `alert()` calls, needs approval): bottom-right on desktop, bottom full-width on mobile, auto-dismiss after 5s except errors, `--z-toast`.

### Navigation (sidebar)

- Background surface, right border `--color-border`. Group labels `--text-xs` uppercase subtle.
- Link: 40px high, padding `0 var(--space-3)`, `--radius-sm`, `--text-sm` 500, muted text. Hover `--color-surface-2`. Active (`.is-active` + `aria-current="page"`): `--color-primary-soft` bg, `--color-primary` text, weight 600.
- Buttons styled as links (`button.sidebar-link`) keep native button semantics.

### Phone layout (`mobile.css`, <768px)

- `.m-only` shows on phones only, `.m-hide` everywhere else. Fixed edges add `env(safe-area-inset-*)` to their padding.
- **Bottom bar (`.m-bar`):** 64px, surface bg, top border. Tabs are icon + `--text-xs` label, active = primary text + `aria-current`. Sync is the one primary button, in the centre, with the last sync time.
- **Sync panel (`.m-sync-panel`):** directly above the tabs. Progress text + 6px bar while running, then a success or error alert. The page stays usable.
- **Sorting card (`.sort-card`):** `--radius-lg`, `--shadow-md`, one expense at a time, category buttons 48px high in 2 columns, most used first.
- **Transaction row:** name and amount on the first line, time/account and category badge on the second. The whole row opens a sheet with the categories and the row's own actions.
- **Undo:** a category save shows a success toast with an "Undo" button.

### Month picker

‹ month ›: two icon buttons with `aria-label` and a labelled `<input type="month">` (visually hidden label "Month"). Grouped in one bordered control, 40px high.

## 7. States

| State | How it looks | How it is triggered |
|---|---|---|
| **Loading (section)** | Skeleton: 3–5 `--color-surface-2` bars with the final layout's height, pulse 1.2s (static under reduced motion). Container gets `aria-busy="true"`. | Set on the fragment container before `fetch`, cleared after `innerHTML`. |
| **Loading (action)** | Button loading state (§6). | Set on the clicked button during the request. |
| **Loading (sync)** | Progress bar `--color-primary` on `--color-surface-2`, 6px, `--radius-full`, with text "Owner x of y" next to it. | Existing sync polling. |
| **Empty** | Centered in the card: muted `--text-sm` sentence that says what is missing and, when there is one, a single secondary button for the next step (e.g. "No transactions this month." + "New transaction"). No illustrations. | Template `{{else}}` of each `range`. |
| **Error (section)** | Inline error alert inside the card: "Could not load <section>." + "Retry" button. | `loadFragment` failure. |
| **Error (form)** | Field-level messages (§6 inputs) plus an error alert at the top of the modal for server errors. | Failed submit. |
| **Disabled** | Opacity .5, `not-allowed` cursor. | `disabled` / `aria-disabled`. |
| **Selected / active** | Primary soft bg + primary text + `aria-pressed` / `aria-current`. | Day chips, nav, toggles. |

HTMX classes (`htmx-request`, `hx-indicator`) are not used: the app does not use htmx attributes. Loading is expressed with `aria-busy` and the classes above.

## 8. JavaScript contracts (must not break)

The JavaScript in `dashboard.html` finds elements by ID, class and `data-*` attribute. A restyle may add classes and wrappers but must keep these exactly:

- **IDs:** `overview-grid`, `accounts-grid`, `receivables-grid`, `transactions-grid`, `categories-grid`, `cashflow-grid`, `savings-grid`, `all-transactions`, `modal-overlay`, `modal-content`, `month-prev`, `month-next`, `month-input`, `sync-gmail-btn`, `categorize-btn`, `add-account-btn`, `new-transaction-btn`, `last-sync`, `sync-owner-data`, `sort-card`, `m-owner`, `m-title`, `m-sync-btn`, `m-sync-last`, `m-sync-panel`, `m-more-btn`, `m-more`, `category-config-btn`, `category-rules-btn`, `sync-log-btn`, `asset-kpis`, `goals-grid`, `goal-form`, `asset-trend`, `asset-types`, `asset-allocation`, `asset-health`, `networth-alerts`, `networth-liquid`, `networth-debt`, `fx-rates`, `fx-sync-btn`, `asset-filters`, `asset-sort`, `asset-form`, `assets-grid`, `bond-schedule`, `bond-calendar-btn`, `bucket-kpis`, `bucket-filters`, `bucket-soon`, `bucket-saving`, `bucket-waiting`, `bucket-closed`, `bucket-closed-count`, `bucket-add-btn`, `bucket-form`, and every ID created inside popups (`txn-type`, `split-keep`, `to-asset-name`, `rules-preview-btn`, `rules-apply-btn`, `sync-cancel`, `synclog-close`, …).
- **Hook classes:** `edit-btn`, `cancel-transaction-btn`, `split-btn`, `to-asset-btn`, `adjust-balance-btn`, `sell-asset-btn`, `coupon-btn`, `coupon-unlink-btn`, `bond-link-btn`, `goal-unlink-btn`, `goal-delete-btn`, `asset-undo-btn`, `receivable-repay-btn`, `receivable-entries-btn`, `entry-undo-btn`, `budget-btn`, `budget-select`, `category-tile`, `category-row`, `rule-row`, `rules-match`, `day-chip`, `uncat-status`, `sync-owner`, `bond-field`, `sidebar-link`, `is-active`.
- **Data attributes:** `data-owner-id`, `data-month`, `data-view` on `<body>`; `data-id`, `data-day`, `data-key`, `data-account-owner`, `data-account-filter`, `data-goal-id`, `data-asset-id`, `data-split-id`, `data-sell-id`, `data-repay-id`, `data-coupon-id`, `data-to-asset-id`, `data-bucket-id`, `data-bucket-edit`, `data-bucket-stage`, `data-bucket-filter`, `data-bucket-item`, `data-bucket-retry`, `data-owner`, `data-name`.
- **Form field names** in every template and JS-built form.
- Fragments stay fragments (no `<html>`, `<head>` or layout inside them).
- A hook class must stay on the element the JS reads (`e.target.classList.contains("edit-btn")` needs the class on the button itself, so no inner `<span>` around its label without updating the handler).

## 9. Don't

- No color, size, radius, shadow or font outside these tokens. No raw hex in component CSS or inline `style=""`.
- No gradients, glassmorphism, blur, neon or glow.
- No emoji as icons. Icons, when needed, are inline SVG (Lucide set, 16/20px, `stroke: currentColor`, `aria-hidden="true"` when next to text).
- No color-only meaning: income/expense keep their sign, status keeps a text label.
- No hover-only actions; every action is visible and reachable by keyboard.
- No removed focus outlines (`outline: none` without a replacement).
- No placeholder-only labels; no text under 12px; no body text in `--color-text-subtle`.
- No `toISOString()` or browser-timezone conversion in UI date code (see `CLAUDE.md`, wall-clock trade dates).
- No horizontal page scroll at 375px; tables stack instead.
- No animation longer than 300ms, no scroll-reveal or decorative motion; respect `prefers-reduced-motion`.
- No new CSS frameworks, CDN fonts or JS libraries without approval.
- Don't rename or remove any ID, hook class or `data-*` attribute in §8.
