# CLAUDE.md

TwoPlacePaste is a self-hosted, end-to-end encrypted shared clipboard. A Go
relay server stores and forwards ciphertext; desktop (Windows, macOS) and
Android clients do all the crypto. **The server never sees clipboard content,
content type or filenames** — that property shapes most rules below.

Default branch: `master`.

## Repository layout

| Path | What it is |
|---|---|
| `server/` | Go module: the relay (`cmd/tpp`, binary `tpp`) — WebSocket protocol (`internal/ws`), Redis registry (`internal/store`) and entries (`internal/entries`), blob storage on disk or S3 plus the sweeper (`internal/blob`), quotas, admin JSON API (`internal/admin`), pairing page (`web/pair`), config (`internal/config`). The admin UI is a React app (Vite + TS) in `ui/`, built into and embedded from `web/admin/dist`. |
| `pkg/tppclient/` | Go module: the shared client core and the only public Go API — crypto (`tppcrypto`), keystore, WebSocket client and every flow (pairing, groups, entries, chunked transfer). Generated protobuf in `protogen/` (do not edit). |
| `desktop/` | Go module: the tray service `tppdesktop`, a shell around `pkg/tppclient` — clipboard, tray, autostart, auto-updater, and a `127.0.0.1` HTTP server (`internal/localui`) that serves the React UI in `desktop/ui/` (Vite + TS, embedded from `internal/localui/dist`). |
| `mobile/` | React Native Android app (TypeScript). `src/core` = crypto + protocol, **no React Native imports**; `src/platform` = per-OS files (`*.android.ts` / `*.ios.ts`); `src/app` = screens and session; `src/locales` = the texts, one JSON file per language (`en.json` is the source); `src/protocol/gen` = generated protobuf (do not edit). |
| `proto/` | Protobuf wire schema `tpp.v1` (shared contract). |
| `api/` | OpenAPI description of the relay's public admin REST API (`/api/v1/`, shared contract, MPL-2.0); `make api` generates `server/internal/admin/apiv1` from it. Generator pinned in `api/tools/`. |
| `spec/` | `crypto.md` (crypto profile) and `vectors/` — JSON test vectors both Go and TS clients must pass. |
| `deploy/` | Dockerfile, `docker-compose.yml`, `redis.conf`, `.env.example`. |
| `scripts/` | CI shell scripts (version, manifest, beta publish, GHCR cleanup), each with a `*_test.sh`. |
| `docs/site/` | User/operator docs site (Starlight). |
| `docs/internal/` | Contributor docs: `SPECS.md`, `ROADMAP.md`, `conventions.md`, `plans/`. |
| `go.work` | Workspace for `server`, `pkg/tppclient`, `desktop`. |

`docs/internal/SPECS.md` is the source of truth for behaviour; code and comments
cite it as `SPEC §n`. Read `docs/internal/conventions.md` before changing code —
reviewers hold PRs to it.

## Build, test, lint

Go 1.26 (`GOTOOLCHAIN=auto`), Node 24+, golangci-lint v2 built with Go 1.26.

```sh
make build test lint      # every Go module (test runs with -race)
make fmt / make fmt-check # gofumpt / gofmt
make tidy                 # go mod tidy + go work sync
make proto                # regenerate Go + TS bindings (no protoc needed)
make api                  # regenerate the admin REST API code from api/openapi.yaml
make proto-check          # fail if committed generated code is stale
make run-server           # needs Redis; reads server/.env
make help
```

Run Go commands per module (`cd server && go test -race ./...`), not from the root.

- Redis-backed tests use `TPP_TEST_REDIS_ADDR` (default `127.0.0.1:6379`) and
  skip with a reason when Redis is absent. S3 tests use `TPP_TEST_S3_*` (MinIO).
- Desktop UI: `cd desktop/ui && npm ci && npm run build` — build it **before**
  `go run ./cmd/tppdesktop`, because the binary embeds it. `npm run typecheck`
  for type checks, `npm test` for unit tests, `npm run lint` for ESLint (which
  refuses text written in the code, see "Localization"). Dev loop: `npm run dev` plus
  `TPP_DESKTOP_UI_DEV=http://127.0.0.1:5173`.
- Admin UI: `cd server/ui && npm ci && npm run build` — build it **before**
  building or running the relay, which embeds it (without it the admin screens
  say the UI is missing; the Go tests do not need it). `npm test`,
  `npm run typecheck`. Dev loop: a relay on :8080 plus `npm run dev`
  (http://127.0.0.1:5174/admin/, proxies `/admin/api` to the relay;
  `TPP_ADMIN_DEV_RELAY` points it elsewhere).
  It is an installable PWA: `public/manifest.webmanifest` and a service worker
  (`sw/sw.js`, built to `/admin/sw.js`) that must never cache `/admin/api/` or
  QR images. Each build gets an id (a digest of its files, `vite.config.ts`),
  served as `/admin/version.json`; the app polls it and offers an Update bar.
- Mobile: `cd mobile && npm ci && npm test && npm run lint && npm run typecheck`.
  `npm run interop` pairs the TS client with the Go client against a real
  relay (needs `go` and `redis-server`).
- Scripts: `scripts/<name>_test.sh`.
- Docs site: see below.

CI (`.github/workflows/`) runs per area on path filters: `go.yml` (build, vet,
`-race` tests, golangci-lint), `node.yml` (lint/typecheck/test/build for each
npm project: `mobile`, `desktop/ui`, `server/ui`), `proto.yml` (`make proto-check`), `desktop.yml`, `android.yml`,
`docker.yml`, `docs.yml`, `scripts.yml`. `i18n.yml` checks
translations against English (`scripts/i18n/check.mjs`): it fails on `master`
only, and blocks nothing. Run the matching local checks before pushing.

## Code conventions (summary of `docs/internal/conventions.md`)

**Go**
- Wrap errors with one lowercase clause naming the operation and `%w`
  (`fmt.Errorf("apply rekey for group %s: %w", id, err)`). Use `errors.Is/As`;
  sentinel errors live in the owning package; aggregate with `errors.Join`.
- Logging is `log/slog` only, structured key/values, `…Context` variants in
  request paths. Only `main` configures logging.
- `ctx context.Context` is the first parameter of anything doing I/O; never in
  a struct; only `main` and tests create a background context.
- No panics in request paths. Every goroutine has an owner and a stop path;
  queues are bounded.
- All server time is UTC; time-dependent code takes a clock or `now`.
  Config durations are `time.Duration` strings.
- `internal/` for everything except `pkg/tppclient`. Define interfaces at the
  consumer. Exported identifiers get doc comments; package docs cite the SPEC.
- Prefer the standard library (`net/http` routing, no router). Call out any new
  module dependency in the PR with a reason.
- Tests: table-driven, `t.Parallel()`, standard library only (no testify),
  `got = %v, want %v` messages, `t.TempDir`/`t.Cleanup`, never `time.Sleep`
  to wait for a condition.

**TypeScript**
- `strict: true`; no `any` without a justifying comment; wrap errors with
  `{ cause }`.
- Crypto is `@noble/*` and must pass `spec/vectors`.
- Platform access only through `mobile/src/platform/`. `src/core` runs on
  Hermes: don't rely on `URL`/`URLSearchParams` setters, `Buffer`,
  `TextEncoder` or `atob` — use the hand-written helpers (`src/core/bytes.ts`,
  `src/core/protocol/urls.ts`).
- npm dependencies are pinned with `~<version>` (never `^`), and lockfiles are
  committed.

**Localization** (`docs/internal/plans/localization.md`)
- Catalogs are one JSON file per language, `en.json` being the source:
  `desktop/internal/i18n/locales/` and `mobile/src/locales/`. A text a language
  lacks is shown in English.
- New text a user reads goes into the app's `en.json` and is shown by its key
  (`t("sync.upload")`), never written in the code. Lint refuses it in
  `desktop/ui` and `mobile/src/app`, but cannot see a text put in a variable
  first.
- In the Android app, `src/core` never words anything for the user: a
  `TppError` has a kind and, where a user must tell cases apart, a `reason`;
  its message is English, for a developer. `describeError`
  (`src/app/i18n/errors.ts`) has the texts, and `new UserError(t(…))` is for a
  refusal of the app's own. Outside a component, call i18next's `t` when the
  text is needed, never in a module-level constant: the language can change.
- Texts that Kotlin shows (tile, notifications) are the `android` group of the
  mobile catalogs, which `locales.gradle` turns into string resources
  (`tileLabel` is `R.string.tile_label`). Read them with
  `ContextCompat.getString`, and don't add them to `strings.xml`.
- The desktop's Go code names a text and never writes one:
  `i18n.T("skipped.upload").With("size", n)`, raw values, whole sentences.
  Errors for the user are `localui.Fail(status, err, text)`, or
  `i18n.Errorf(text, format, …)` deeper down; the English there is for the log.
  Write the key out where `T` is called: `internal/i18n/keys_test.go` finds it
  there and checks it, and its values, against `en.json`. The UI words these
  with `renderText` (`desktop/ui/src/text.ts`).
- Never build a sentence from pieces: one key per whole sentence, `{{name}}`
  for values, `_one` / `_other` for counts. Never show the relay's own message;
  map its code to a text of ours.
- In `<Trans>`, pass a name that a user or another device chose as a component
  (`<name/>`), not in `values`: values are read for tags.
- Sizes, dates and times go through `desktop/ui/src/format.ts` and
  `mobile/src/app/i18n/format.ts`, or `{{size, bytes}}` in a text.
- Don't add or change translations into other languages unless asked. Hungarian
  is translated by hand.
- Check with `npm run lint` and `npm run typecheck` in the app's folder (the
  typecheck catches a key that is not in `en.json`) and
  `node scripts/i18n/check.mjs` (gaps in translations; never blocks a PR).

**Comments and docs** are written in plain prose that explains *why*; match
the existing tone. Line endings are LF everywhere (`.gitattributes`).

## Security rules (never weaken in a refactor)

- Never put clipboard content, content type, filenames, keys, wrapped keys,
  ciphertext, tokens, passwords or session cookies in a log or error message.
  IDs, sizes, epochs and timestamps are fine.
- Nothing in the protobuf schema may carry a content type, filename or
  plaintext length — those live inside the ciphertext.
- The desktop local server binds `127.0.0.1` only, requires the per-launch
  token on every request, and refuses a foreign `Origin` (including WebSocket
  upgrades) without demanding one.
- Admin cookies are `HttpOnly`, `Secure`, `SameSite=Strict`. Compare secrets
  with `crypto/subtle.ConstantTimeCompare`; randomness from `crypto/rand`.
- Enforce size limits at the reader (`io.LimitReader`) before buffering.
- Entry lifetimes are fixed at write time (24 h); no pin / extend-TTL
  features — the blob GC depends on it.

## Shared contracts and generated code

- `proto/**`, `api/**`, `spec/**`, `go.work`, the root `Makefile`, `.golangci.yml`,
  CI workflows and the licensing files (next section) are shared contracts: change them in a small, dedicated PR,
  not mixed into feature work.
- After editing `proto/`, run `make proto` and commit the regenerated
  `pkg/tppclient/protogen` and `mobile/src/protocol/gen`. Never hand-edit
  generated files. Enum numbers in the schema are permanent.
- After editing `api/openapi.yaml`, run `make api` and commit
  `server/internal/admin/apiv1` (`make api-check` fails on a stale copy).
  Within `/api/v1` changes only add; breaking ones wait for `/api/v2`.
- A wire change must land in the server and every client together (see
  `docs/internal/plans/` for how past cross-cutting changes were done).
- No binary blobs beyond the existing icons/screenshots (e.g. the Gradle
  wrapper JAR is deliberately not committed).

## Licensing

Copyright (C) 2026 Mark Licsauer. The repository is split between two licenses;
`LICENSING.md` is the map and must stay in sync with this section.

| Path | License |
|---|---|
| Everything by default (root `LICENSE`) | MPL-2.0 |
| `server/` (`server/LICENSE`) | AGPL-3.0-or-later |
| `pkg/tppclient/` (`pkg/tppclient/LICENSE`, a copy of the root text so pkg.go.dev detects it) | MPL-2.0 |
| `api/` (the admin API description), and its verbatim copies `server/internal/admin/apiv1/openapi.{yaml,json}` | MPL-2.0 |
| The name, logo and app icon: the artwork in `assets/icon/` and every icon generated from it | Not licensed |

- The server is AGPL to protect the hosted service; everything else is MPL so
  the apps can ship in app stores (Apple's terms conflict with the GPL family).
- New files take the license of their folder. Never move or copy code between
  `server/` and the MPL parts — that relicenses it, which only the copyright
  holder can do and never for outside contributions. Ask first.
- The `LICENSE` files are the official texts, unmodified. Explanations go in
  `LICENSING.md`, never into a `LICENSE` file (it would break GitHub's license
  detection and turn it into a custom license).
- Every `package.json` carries its folder's license (npm mirrors it into the
  lockfile): `"MPL-2.0"`, except the admin UI's (`server/ui`), which is
  `"AGPL-3.0-or-later"` like the rest of `server/`. A new npm project does the
  same.
- A new dependency that ships (in a binary, an app or the client core) must
  have a license usable under both MPL-2.0 and AGPL-3.0: MIT, BSD, ISC,
  Apache-2.0, MPL-2.0 and the like. No GPL, LGPL or AGPL dependencies outside
  `server/`, or the apps can no longer go to app stores. Build-only tools
  (such as the docs site's image pipeline) don't ship and don't count.
- Contributions are accepted under the license of the folder they change; there
  is no CLA (`CONTRIBUTING.md`). Copyright notices live in `LICENSING.md` and
  `README.md`, not in every source file.
- Shipped builds carry third-party notices generated by
  `scripts/notices/notices.mjs` (tested by `scripts/notices_test.sh`): the
  Docker build writes `/usr/share/doc/tpp/THIRD_PARTY_NOTICES.txt` (Go modules
  plus the admin UI's npm packages), the desktop
  UI's `npm run build` writes it into `internal/localui/dist` (the Go part
  needs `go` on PATH), and `mobile/android/app/notices.gradle` puts it in the
  APK's assets, read by `NoticesModule.kt`. Both apps link it from
  Settings → About. Don't hand-maintain a notices list.
- The AGPL asks a modified relay to offer its source to its users. Every page
  the relay serves to people (admin, pairing) links to `/source`, which
  redirects to `TPP_SOURCE_URL` (`internal/sourcelink`). In the admin UI that
  is the footer in `server/ui/src/components/Layout.tsx`, plus the "UI not
  built" placeholder. A new human-facing page keeps that link; don't remove it.

## Versioning and releases

Versions come from git tags; nothing is written back to the repo
(`scripts/version.sh`, `docs/internal/plans/versioning-releases-and-updates.md`).
Pushing `vX.Y.Z` (or `vX.Y.Z-rc.N`) runs `release.yml`, which builds the
desktop, Android and Docker artefacts and publishes a GitHub Release. Builds on
`master` publish the rolling Beta channel; other branches are Nightly. Desktop
update manifests are signed — don't change `internal/update` trust checks
casually.

## Commits and PRs

- Commit subjects are short, imperative, sentence case, no prefix
  (`Fix CodeQL code-scanning alerts`). The body explains what changed and why,
  wrapped at ~72 columns, with bullets per area when a commit spans several.
- Keep PRs focused, and keep `docs/internal/ROADMAP.md` current (next section).
- Behaviour or UI changes update the docs site in the same PR (see below).

## Keep the roadmap up to date

Update `docs/internal/ROADMAP.md` without being asked, in the same PR as the
work it describes:

- **Adding a plan** in `docs/internal/plans/`: add a row to the "Work beyond the
  phases" table that links the plan, with status `📝 Planned`.
- **Finishing a feature or phase**, with or without a plan: set its row to
  `✅ Done` with the PR number, add or update its short section if it has one,
  and update the plan's `**Status:**` line. Phases and larger multi-step work
  also have a row in the status board at the top.
- **Finishing only part of it**: use `🟡` and say what landed and what is open.

Write the status as it will be once the PR merges: `✅ Done`, not "In review",
which nobody comes back to correct. If the PR has no number yet, add it in a
follow-up commit once the PR is open. Small fixes need no entry.

## Keep the documentation site up to date

The user and operator documentation lives in `docs/site/` (Starlight, published
to https://mark7888.github.io/two-place-paste/). **Every change that adds a
feature or changes behaviour must update it in the same PR.** That includes:

- new or renamed settings, buttons, tabs, tray items or other UI text;
- install, update or uninstall steps on any platform;
- server configuration variables, defaults, endpoints, CLI commands or the
  Docker / compose setup;
- anything a user or operator would notice.

Pages are in `docs/site/src/content/docs/`; the sidebar is in
`docs/site/astro.config.mjs`. When the UI changes visibly, retake the affected
screenshots in `docs/site/src/assets/screenshots/`. Check the site still builds
(this also validates every internal link):

```sh
cd docs/site && npm ci && npm run build
```

Server config variables (`TPP_*`, parsed in `server/internal/config`) are
documented in `self-hosting/configuration.md` and `deploy/.env.example`; keep
all three in sync. Desktop environment variables are documented in
`desktop/README.md` and `contributing/development.md`.

Design documents for contributors (spec, roadmap, conventions, feature plans)
are separate and live in `docs/internal/`.
