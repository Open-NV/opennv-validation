# OpenNV Console

The OpenNV Console is the React/TypeScript front end for Open Network Validation. It turns inventory, large-scale command collection, validation suites, OutputFSM emulation, run evidence, and Git-backed configuration into one operator experience.

The visual source of truth is the downloaded `OpenNV Console.dc.html` prototype and its Industry design system. The app preserves the steel-blue blueprint language, square wireframe objects, registration marks, dense operational tables, Barlow typography, and IBM Plex Mono evidence labels. Light and dark themes use separate supplied logo variants so the mark remains legible on developer-dark surfaces.

## Run locally

```bash
npm install
npm run dev
```

Open <http://localhost:4173>. With no `VITE_API_URL`, the app uses deterministic synthetic demo data across Cisco IOS, IOS XE, NX-OS, EOS, IOS XR, Junos, F5 BIG-IP TMOS, and Citrix ADC. The shell and evidence views label these records as generated examples; they are not persisted or presented as production operations.

To connect the live API:

```bash
cp .env.example .env.local
# set VITE_API_URL; fallback is fail-closed by default
npm run dev
```

`VITE_DEMO_FALLBACK` is disabled by default. Set it to `true` only when an explicitly synthetic fallback is desired; only network-level `TypeError` failures can activate it. HTTP errors, including authentication and server responses, always surface directly and never become demo data.

## Product flows

- Overview: API-reported run, inventory, and validation summaries; unavailable worker-cell telemetry is shown as unavailable.
- Devices: loaded-row filters, all eight platforms, selection, nested selector drafting, and an inventory-record drawer.
- Command Runner: immutable snapshot and selector preview → searchable/platform-filtered command catalog → real or emulated mode → resolved impact and confirmation.
- Validations: loaded suite/check metadata, server-enforced applicability, optional baseline selection, and run submission. Authoring stays Git-based.
- Runs & History: API result counts, outcome-specific totals, paginated task evidence, raw/parsed/baseline evidence, events, export, and cancellation. Demo records are explicitly non-persisted.
- OutputFSM Studio: searchable/platform-filtered read-only definitions, inventory bindings, deterministic synthetic rendering, and explicit missing-data failure. Returned bindings are not mislabeled as a parser round trip.
- Repositories: registered Git sources and sync state; administrative controls are disabled in public demo mode.
- Settings: observed API/demo state and read-only documentation of implemented limits, security boundaries, and unavailable integrations.

## API boundary

`src/api/types.ts` defines the UI contract. `src/api/client.ts` contains the HTTP adapter and fallback policy; `src/api/mock.ts` is a deterministic implementation of the same interface. Screens never import mock records directly, which keeps the demo and production paths aligned.

Expected HTTP routes are rooted at `VITE_API_URL`:

- `GET /dashboard`, `/devices`, `/inventory-snapshots`, `/runs`, `/runs/:id`, `/runs/:id/results`, `/runs/:id/events`
- `POST /devices/preview`
- `POST /runs`, `/runs/:id/cancel`
- `GET /validation-suites`, `/commands`, `/emulator/definitions`
- `POST /emulator/render`
- `GET/POST /repositories`, `POST /repositories/:id/sync`
- `GET /healthz` at the API root (outside `/v1`)

## Verification

```bash
npm run lint
npm run typecheck
npm test
npm run build
npx playwright install chromium
npm run test:e2e
npm audit
```

The Playwright suite exercises every primary route and major action on desktop and mobile, including command/definition filters, submission flows, inventory and evidence drawers, theme/logo behavior, repository protections, settings tabs, and mobile navigation. Unit tests cover route navigation, nested conditions, all-eight-platform demo coverage, exact task cardinality, deterministic render, fail-closed missing bindings, live HTTP run/result/snapshot mappings, baseline preservation, and network-only fallback behavior.

## Accessibility and responsive behavior

All navigation and forms use native controls, visible focus treatment, semantic headings, dialog roles, labeled drawers, keyboard command search, and reduced-motion handling. At tablet and mobile widths the persistent left rail becomes an explicit menu, tables scroll within their own regions, editors stack, and drawers become full-screen.
