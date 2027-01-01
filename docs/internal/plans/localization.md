# Plan — Localization of the desktop and Android apps

**Status:** agreed in review; phase 0 (#86, §4.0), phase 1 (desktop #88,
mobile #89, §4.1), phase 2 (#90, §4.2), phase 3 (#91, §4.3), phase 4 (#92,
§4.4) and the translation check (#87, §4.6) are done; phase 5 is open. §7 records the review
answers, and no questions remain open.
**Touches:** `/desktop/**` (config, service, localui, tray, a new `internal/i18n`, UI),
`/mobile/**` (app, core error handling, platform, Android resources), `/scripts/**`
(a translation check), `.github/workflows/` (a new `i18n.yml`, in its own PR),
`/docs/site/**`. No change to `/proto`, `/spec`, `/api`, the server or the admin UI.

---

## 1. Goals and non-goals

1. Every sentence a person reads in the desktop app (UI, tray, OS notifications)
   and the Android app (screens, notifications, quick-settings tile) comes from a
   **translation catalog in the app**, never from the relay.
2. **English (`en.json`) is the source of truth.** Every other language is a file
   next to it. A key missing from that file falls back to English, key by key.
3. **Adding a language is adding a file.** No code lists the languages: the apps
   discover the catalogs that are there, and the language picker names each one
   from the file itself.
4. **First-run language choice.** A new install's setup starts with "Choose a
   language", preselected from the OS language when a catalog for it exists.
   **Existing installs stay on English** until the user changes it in Settings.
5. **Hungarian** is the first translation.
6. A CI check on `master` reports, per language, the keys `en.json` has and the
   translation lacks. It fails its own job but **does not block the Beta
   publish** (review answer 1a). On pull requests it is informational, and on
   release tags it warns without blocking (§7, A2 and A3).

Not in scope: the relay's pairing page and the admin UI (a later, separate
plan); right-to-left layout; translating logs, CLI output, `TPP_*` settings
or the settings file's keys; translating user data such as device names, group
names (the admin's display text) or the relay operator's URL; a hosted
translation tool (the file format below is one Weblate and Crowdin read, so
one can be connected later without changing the apps).

## 2. What exists today

### 2.1 Text that comes from the relay

The relay's `Error.message` (`proto/tpp/v1/error.proto`) is meant for logs,
and both clients are supposed to branch on `code`. Mostly they do. These paths
still let relay wording reach the screen (as found when this was planned;
phase 0 closed them, §4.0):

| Where | What leaks | Path to the screen |
|---|---|---|
| `desktop/internal/service/service.go` `Status` (`st.LastError = err.Error()`) | `latest()` returns a `StatusError`; its `Error()` appends the wrapped error, so the user sees `…: tppclient: server error ERROR_CODE_X: <relay text>` | `status.last_error` → `SyncPanel.tsx` |
| `service.go` `OnDisconnected` (`msg = err.Error()`) | The WebSocket close reason the relay sent ("device revoked", "write queue overflow", …) or a dial error | `s.lastError` → `status.last_error` → `SyncPanel.tsx` |
| `service.go` `awaitOffer` (`Message: err.Error()`) | A pairing offer's failure, relay code and message included | `EventOffer.message` (the UI does not render it today, but it is one change away from doing so) |
| `mobile/src/core/protocol/errors.ts` `describe()` | Only five relay codes get their own sentence. Every other code (`TOKEN_EXPIRED`, `TOKEN_CONSUMED`, `RATE_LIMITED`, `NOT_FOUND`, `EPOCH_CONFLICT`, `UNAUTHENTICATED`, `PERMISSION_DENIED`, `INTERNAL`, …) falls through to `relay error ERROR_CODE_X: <relay text>` | `failureMessage` (37 call sites) |
| `mobile/src/core/protocol/connection.ts` | `TppError('disconnected', 'the relay closed the connection: ${reason}')` quotes the relay's close reason | `describe()` → `err.message` |

Device names and the group name also come from the relay, but they are data
the user or admin typed, shown as-is, and stay untranslated.

### 2.2 Where the English lives

| Area | Today | Size (rough) |
|---|---|---|
| Desktop UI (`desktop/ui/src`) | Literals in JSX, about 7,300 lines over 30 files. About 40 places show `err.message` / `res.message` composed by the Go service | Most of the work |
| Desktop service (`desktop/internal/service`, `localui`) | About 88 `localui.Errorf(...)` sentences, sync results (`"uploaded " + describe(c)`), `fmt.Sprintf` notices ("A %s entry arrived while auto-sync was paused…"), event messages, `writeError` strings, `filterMessage` (validation text from `internal/sensitive`), updater states | Medium |
| Tray (`desktop/internal/tray`) | Menu labels, tooltips, OS notifications, the "could not start" menu | Small |
| Mobile app (`mobile/src/app`) | Literals in screens; `toLocaleString()` with no locale; sizes and plurals built by hand | Large |
| Mobile core (`mobile/src/core`) | `describe()` sentences and 76 `new TppError(kind, '…')` messages, some shown to the user through `describe()` | Medium |
| Android native | `strings.xml` holds two strings; `TransferService.kt` hard-codes the channel description and "Upload finished" / "Upload failed" | Small |

Dates go through `toLocaleString()` without a locale (about 15 places), so they
follow the OS rather than the app's language.

### 2.3 First-run detection

- **Desktop:** `config.Settings.SetupDone` (`setup_done`) records that the
  setup wizard (`desktop/ui/src/components/SetupWizard.tsx`) was finished. The
  wizard saves every answer in one request at the end.
- **Mobile:** there is no wizard. `App.tsx` shows `SetupScreen` (pair, accept
  a code, create a group, demo) until the device is in a group. Small flags
  (`MULTI_GROUP_NAME`, `HIDE_SPACE_BANNERS_NAME`) live in `secureStore`.

## 3. Decisions

| # | Decision | Why |
|---|---|---|
| D1 | **i18next + react-i18next** in both apps, current versions pinned `~`. Both are MIT. | One library and one file format for web React and React Native. Per-key fallback to `en` is built in (`fallbackLng: 'en'`). Plurals use `Intl.PluralRules`, which Hermes has. Its JSON v4 format is read by Weblate, Crowdin and most other tools. FormatJS (ICU MessageFormat) was the alternative: more expressive, but heavier, and it needs `Intl` polyfills on Hermes. |
| D2 | **One catalog per app** (review answer 4): `desktop/internal/i18n/locales/<lang>.json` and `mobile/src/locales/<lang>.json`. File names are BCP 47 tags (`en`, `hu`, later `pt-BR`). | The two apps share almost no sentences, and per app keeps each catalog next to the only code that reads it. |
| D3 | **Keys are nested by area**, written dotted in code: `sync.uploadButton`, `errors.relay.tokenExpired`, `tray.menu.quit`. Interpolation is i18next's `{{name}}`. Plurals use i18next's suffixes (`_one`, `_other`, plus `_few` / `_many` where a language needs them). | Reviewers can find a screen's strings; translators get context from the path. |
| D4 | **Each file names itself**: a top-level `"_meta": { "name": "Magyar", "englishName": "Hungarian" }`. The picker lists the files it finds, each in its own name. | Adding a language needs no code and no list to edit. |
| D5 | **Language detection and default.** The best match is: the OS's preferred languages, in order, first by exact tag, then by base language (`hu-HU` → `hu`); else `en`. That match is only a **preselection** in the first-run picker. A saved choice always wins. | As requested: a new user starts in their language, and one tap confirms or changes it. |
| D6 | **Existing installs stay on English.** Desktop: `Settings.Language` (`"language"`, `omitempty`). When it is empty, the language is `en` if `setup_done` is true, and the OS match while setup is still unfinished. Mobile: the language is the app's Android locale (D13). At startup, if none is set and the device counts as an existing install, `en` is set once. Otherwise the picker is shown. **Existing install** means the `everJoined` entry `DemoGate` already writes (this device has been in a real group at some point), or the device being in a group or holding parked groups now (§7, A5). | Matches review answer 3 without a migration step anyone has to run. |
| D7 | **Desktop: the Go service sends codes and parameters, never sentences.** Every message the service produces for a person becomes `{ "code": "sync.autoPaused", "params": { "kind": "image", "bytes": 1048576 } }`, in error bodies, sync results, notices and events. The UI renders it with `t(code, params)`. Parameters are raw values (byte counts, ISO times, `kind` codes); the UI formats them in the chosen language. | Preferred in review. The service and UI ship in one binary, so the local API can change shape in one step with no compatibility period. Sentences built in Go could never be translated well (word order, plurals, Hungarian suffixes on numbers). |
| D8 | **Desktop catalogs live in Go and are served to the UI.** `desktop/internal/i18n` embeds `locales/*.json` (`go:embed`), renders tray and notification text itself, and serves `GET /api/i18n` (the list: tag + `_meta`) and `GET /api/i18n/{lang}` (one catalog) behind the usual token and Origin checks. The UI loads `en` plus the chosen language at startup and when the language changes. | One copy of the desktop catalog, used by both the tray and the UI. The UI build needs no list of languages, so a new file is picked up with no code change, as asked. |
| D9 | **Desktop Go renderer is deliberately small**: `{{name}}` interpolation and plural suffixes, with the plural category from `golang.org/x/text/feature/plural` (BSD, `x/text`). It is used only for tray and OS notifications, whose keys stay simple; the UI uses full i18next. A Go test keeps tray keys inside that subset. | No second full i18n library in the binary. |
| D10 | **Desktop OS language** comes from the Go side, a new `desktop/internal/oslocale`. On Windows, `GetUserPreferredUILanguages` via the existing `golang.org/x/sys/windows`. On macOS, `CFLocaleCopyPreferredLanguages` through cgo, which the darwin build already uses. It is exposed as `os_languages` in the settings view. `navigator.languages` is the fallback. | The UI runs in a browser whose language may differ from the OS, and the tray needs the answer before any browser opens. |
| D11 | **Mobile: `src/core` stays free of text a person reads.** `describe()` moves out of core into `src/app/i18n/errors.ts`, which maps a `TppError.kind` or a relay `ErrorCode` to a key. `TppError.message` stays as English developer text for logs. Where one kind covers several situations a user must tell apart (`'invalid'`: "not a pairing code" vs "not a URL"), `TppError` gains an optional `reason` code next to `kind`. | Keeps the core / app boundary of the conventions: core has no React Native, and now no UI language either. |
| D12 | **Mobile catalogs are discovered by the bundler**: `require.context('../../locales', false, /\.json$/)` in `src/app/i18n/catalogs.ts`, with Metro's `unstable_allowRequireContext` turned on in `metro.config.js`. Jest maps that one module to a Node `fs`-based twin. | Dropping `xx.json` into the folder is the whole change. (Fallback if `require.context` proves fragile: a generated, committed `index.ts`, with a CI check that it is current, like `make proto-check`.) |
| D13 | **Android native text follows the app's language.** JS calls a new `setAppLanguage(tag)` in `AppInfoModule`, which calls `AppCompatDelegate.setApplicationLocales` (`MainActivity` is already an `AppCompatActivity` through `ReactActivity`). Native strings (channel name and description, "Upload finished" / "Upload failed", the tile label) move to `res/values/strings.xml`. A Gradle task generates `res/values-<lang>/strings.xml` and `res/xml/locales_config.xml` from the mobile catalogs' `android.*` keys, the same way `notices.gradle` generates the notices. | Notifications appear when the JS bundle may not be running (the share flow). As a side effect, Android 13's per-app language setting lists the app's languages, generated from the same folder. |
| D13a | **The Android app locale is the single source of truth** (review answer 4). JS reads it with `getAppLanguage()` (`AppCompatDelegate.getApplicationLocales()`) at start and whenever the app returns to the foreground. The in-app picker writes it with `setAppLanguage`. A change made in Android's system settings (*Apps → TwoPlacePaste → Language*) is therefore adopted with no extra code path. Before Android 13, AppCompat keeps the choice itself (`AppLocalesMetadataHolderService` with `autoStoreLocales` in the manifest). No `language` entry in `secureStore`. | One place holds the answer, so the app and the system setting can never disagree. `locale` is not in the activities' `configChanges`, so Android recreates the activity on a change. The React host survives that, which is why JS re-reads on foreground rather than relying on a reload. |
| D14 | **Dates, times and sizes go through `Intl`** with the app's language: `Intl.DateTimeFormat(lang)`, `Intl.NumberFormat(lang)` and an i18next formatter for bytes (`{{size, bytes}}`). The unit names (`kB`, `MB`) are catalog keys. | `toLocaleString()` follows the OS, not the app. |
| D15 | **Unexpected errors** keep a translated frame around untranslated detail: `errors.unexpected` = "Something went wrong: {{detail}}". `detail` is only ever a **local** error's text (an OS clipboard error, a file system error), never a relay's. | Review answer: unknown or unexpected errors may stay as they are. The frame is still in the user's language. |
| D16 | **Two kinds of check, with different weight.** (a) *English is complete*, which **blocks PRs**. Desktop UI and mobile get typed keys (react-i18next's `CustomTypeOptions` with `resources` typed from `en.json`), so `t('typo')` fails `npm run typecheck`. A Go test checks that every code the service and tray use is a key in `en.json`. (b) *Translations are complete*, which is **reported**: the new `i18n.yml` (§4.6) fails its own job on `master`, and nothing else waits for it. | A missing English key is a bug (the user sees a raw key). A missing Hungarian key is a gap, and English fills it until it is translated. |

## 4. Work items

### 4.0 Phase 0 — stop relay text reaching the screen (built)

Independent of localization, and worth having first (review answer 7). As built:

- Desktop: `failureText(err, fallback)` returns a `StatusError`'s own
  `Message` (without the wrapped error), then the sentence `knownRelayError`
  has for the error, then the caller's fallback. `Status` (`LastError`),
  `OnDisconnected` and `awaitOffer` use it instead of `err.Error()`. The full
  error goes to the log.
- Mobile: master had meanwhile given `describe()` a sentence for every known
  `ErrorCode` (`relaySentences`). Phase 0 added the two cases left: a code
  newer than the build, and the `'disconnected'` kind, whose message quotes
  the relay's close reason.
- Tests: for every code, plus one no build knows, neither client's text
  contains the relay's message or an `ERROR_CODE` name. The desktop's
  `Status().LastError` is checked after a relay error and after a disconnect.

### 4.1 Phase 1 — foundations and the language choice

**Desktop**
- `desktop/internal/i18n`: embedded catalogs, `Languages()`, `Match(osTags)`,
  the small renderer (D9), and the `/api/i18n` handlers in `localui`.
- `desktop/internal/oslocale` (D10).
- `config.Settings.Language`, plus the effective-language rule (D6) in one
  function the tray and the settings view share.
- UI: `i18n.ts` (init, backend that fetches `/api/i18n/{lang}`, `bytes`
  formatter), a `useT` hook, typed keys from `en.json`.
- Setup wizard: a new first step, `"language"`, listing the catalogs and
  preselecting the match. Choosing one switches the UI at once. It is saved
  with the other answers and `setup_done` at the end, as the wizard already
  does.
- Settings panel: a "Language" picker. Saving re-renders the UI and the tray
  menu (the tray updates its status and pause items live, but sets the fixed
  items such as "Sync now" and "Quit" once at start, so those gain a relabel
  step for a language change).

As built, desktop:

- The rule for the language (D6) is `i18n.Catalogs.Resolve`. A device that is
  in a group also counts as an existing install, not only one with
  `setup_done`: one paired before there was a setup never finishes it, and
  would otherwise have changed language on its own.
- English is built into the UI as well as served by the service, so the page
  has texts even when the service does not answer. Other languages are
  fetched.
- The settings view carries `language`, the effective one. It has no
  `os_languages`: the service matches them itself, and `navigator.languages`
  is not used. When the system gives no languages, the preselection is English.
- The wizard's language page and the Settings picker are hidden while there is
  only one catalog. They appear by themselves with the second.
- Moved to the phase that first uses them: the Go renderer (D9) and the tray's
  relabel step to phase 3, the `bytes` formatter (D14) to phase 2.
- `useTranslation` of react-i18next is used directly, without a `useT` hook.
- The UI has unit tests now (`npm test`, vitest).

**Mobile**
- `src/locales/en.json`, `src/app/i18n/` (the catalogs of D12, init,
  formatter, typed keys, the startup rule of D6).
- `platform/appInfo.*`: `preferredLanguages()` (from `LocaleList.getDefault()`),
  `getAppLanguage()` and `setAppLanguage(tag)` (D13, D13a), and the
  `AppLocalesMetadataHolderService` entry in the manifest.
- A `LanguageScreen` shown before `SetupScreen` when no app language is set and
  the device is not an existing install (D6). Settings gains a "Language" row.

As built, mobile:

- `languageSet` in `secureStore` records that a language was set once (not
  which one). Without it, "System default" picked in Android's settings could
  not be told from a language never set, and an existing install would have
  been put back into English.
- From Android 13 on, the module asks `LocaleManager` directly:
  `AppCompatDelegate` answers "none" while no activity exists. Before that the
  answer is only there once a window is, so JS reads it when the shell mounts,
  not when the process starts.
- `locale` and `layoutDirection` **are** in the activities' `configChanges`
  (D13a said otherwise). React switches its own text, and recreating the
  activity would lose the tab the user is on and the share panel's grant to
  read the shared file.
- The first-run screen and the Settings section are hidden while there is only
  one catalog, and no language is set until there is a second.
- `locales_config.xml` is generated already (`locales.gradle`); `strings.xml`
  came with phase 4, and so did the formatter (D14).

**Checks**
- `scripts/i18n/check.mjs` and `scripts/i18n_test.sh` (§4.6).
- `i18n.yml`, as its own PR (CI workflows are a shared contract).

At the end of phase 1 only the language screens themselves are translated.
Everything else is still English, and nothing looks different to an existing
user.

### 4.2 Phase 2 — desktop UI strings

Move every literal in `desktop/ui/src` into `en.json` under its panel's
namespace. Replace `toLocale*` calls (D14) and hand-built plurals and
concatenations. Retake the docs screenshots only where layout changed.

**Lint rule: no text in the UI code.** An ESLint rule fails on text a person
reads that is written in the code instead of coming from `t()`: text between
tags, and the attributes that are shown or read out (`title`, `placeholder`,
`alt`, `aria-label`, `label`, …). The few texts that are the same in every
language, such as the product's name, are listed as exceptions. It blocks PRs,
like the rest of D16a: no translator can fix a text that is not in a catalog.

- `desktop/ui` has no ESLint yet, so this phase adds it with an `npm run lint`
  script, which `node.yml` already runs where there is one. It is switched on
  once the last panel has moved.
- It cannot see a text built up in a variable. Review has to catch those.

**CLAUDE.md** gets a "Localization" section in this phase, since from here on
the rule holds for a whole app:

- New text goes into the app's `en.json` and is shown by its key, never written
  in the code.
- No sentences built from pieces, and never the relay's own message.
- No translations into other languages unless asked: Hungarian is translated by
  hand (A1).
- How to run the checks (`scripts/i18n/check.mjs`, lint, typecheck).

Phase 3 adds the service's keys to it, and phase 4 Android's native texts.

As built:

- Texts the Go service writes (results, refusals, reasons, detector names) were
  still English inside a translated page until phase 3 replaced them. The page shown without a launch token stays English for
  good: with no token there is no catalog to fetch.
- Dates and numbers use the app's language in the regional form the browser
  asks for, if it has one (`en-GB` for English), so that English does not mean
  American dates for everyone. "In 5 days" is `Intl.RelativeTimeFormat`.
- `<Trans>` reads tags out of a text after its values are filled in. Names that
  a user or another device chose are therefore passed as a component
  (`<name/>` in the text), never as a value, and a test holds that.
- The lint rule is `eslint-plugin-i18next`'s `no-literal-string`. Its
  exceptions are the product's name, examples of what goes into a field, and
  anything without a letter.
- English reads as before, except in five places that were glued from pieces:
  the GitHub token's line, an offered build's line, "a fork", and a filter
  kind's name in the export dialog and in the name it suggests.

### 4.3 Phase 3 — desktop service and tray to codes and parameters

- `localui`: `StatusError` gains `Key string` and `Params map[string]any`.
  `Errorf(status, err, format, …)` is replaced by
  `localui.Fail(status, err, key, params)`. Error bodies become
  `{ "error": { "key": "...", "params": { … } } }`. `SyncResult.Message`,
  `SkippedView.Message`, `Event.Message`, update states and the rest become the
  same `{key, params}` shape (`localui.Text`).
- `relayError` maps each `tppclient` sentinel to an `errors.relay.*` key.
- `internal/sensitive` validation errors become typed errors carrying a key
  and parameters, instead of English prefixed with `"sensitive: invalid filter: "`.
- Tray labels, tooltips and notifications render through `internal/i18n` in
  the effective language.
- A Go test walks the service's keys (the constants live in one file,
  `internal/service/keys.go`, so the test can list them) and the tray's keys,
  and checks each against `en.json`.
- `api.ts`: one `renderText(t, text)` used everywhere `err.message` /
  `res.message` is shown today.

As built:

- The shape is `i18n.Text{Key, Params}`, in `internal/i18n` rather than
  `localui`, so that the updater, the filters and the tray use it too. It is
  built with `i18n.T("skipped.upload").With("size", n)`. A value can itself be
  a text, or a list of them: "The update check failed: {{reason}}" quotes a
  reason that is translated on its own.
- `localui.Fail(status, err, text)` answers with a text. An error made deeper
  down carries one through `i18n.Errorf(text, format, …)`, which is
  `fmt.Errorf` plus the text; `i18n.TextOf(err)` reads it back, and puts D15's
  frame around an error that has none. The log keeps the English message, and
  a `StatusError` there is its key and cause, without the values.
- Every service text is a whole sentence. The exceptions are the reasons a copy
  is protected (`sensitive.*`), which are only ever quoted inside one, and
  short labels: formats, tray statuses.
- What a request gets for a mistake only a developer can make, such as a
  missing field, is still English, inside `errors.badRequest`.
- There is no `keys.go`. The test parses the module's source, for every
  platform at once, and checks each key where it is used: that it is in
  `en.json`, and that it is given exactly the values its text has places for.
  It also reports service texts that nothing uses any more.
- The renderer needs `golang.org/x/text` (BSD-3-Clause), already in the build
  through `x/crypto`, for plural forms and numbers.
- The tray's menu, tooltip and notification buttons change with the language
  while they are shown.

### 4.4 Phase 4 — mobile strings, core errors and native text

- Screens and components to `t()`. `toLocale*` replaced.
- The lint rule of phase 2 (§4.2), added to `mobile/eslint.config.mjs` for
  `src/app`, with React Native's names for the attributes
  (`accessibilityLabel`, …) and `Alert.alert`.
- `describe()` to `src/app/i18n/errors.ts` (D11). Audit the 76 `TppError`
  sites: add a `reason` code only where the UI needs to tell cases apart.
- Native strings (D13): `strings.xml`, the Gradle generator, and
  `TransferService.kt` reading resources. JS-supplied notification text
  (`TransferModule`) is translated before it crosses the bridge.

As built:

- `describeError()` in `src/app/i18n/errors.ts` words an error from its
  `reason`, its kind or the relay's code. The tables are typed against the
  core's own lists, so a new kind or reason without a text does not compile.
  A `TppError` of kind `invalid` with no reason is an answer that broke the
  protocol, and gets D15's frame around its English message.
- A refusal the app itself makes is a `UserError`, whose message already comes
  from the catalog. The few platform failures a user can act on (no app opens
  this type, storage access denied) have codes of their own, `PlatformError` in
  TypeScript and the same code in a native module's rejection.
- The core holds no text a person reads. An item of the store that does not
  open carries `newer-key` or `not-decrypted`, a transfer's phase is a name, and
  the demo is given its texts (`src/app/i18n/demoTexts.ts`) when it starts.
- Sizes, dates and times are formatted by `src/app/i18n/format.ts`, in the
  phone's regional form of the app's language if it has one. `{{size, bytes}}`
  works as on the desktop.
- The tile's panel and the share panel can be all there is of the app, so each
  reads the language itself, and a tile sync reads it before it starts.
- `locales.gradle` writes the catalogs' `android` group to
  `values-<lang>/tpp_texts.xml` for every language. A text a language lacks is
  written there in English: Android Lint fails a release build over a resource
  that is missing in one language, and a translation must never block a release
  (§4.6).
- Native code reads them with `ContextCompat.getString`. Before Android 13,
  AppCompat applies the app's language to activities only, not to the tile's
  service or the one that shows the notifications.
- The lint rule also covers `Alert.alert` and `UserError`.

### 4.5 Phase 5 — Hungarian

`desktop/internal/i18n/locales/hu.json` and `mobile/src/locales/hu.json`,
translated by hand by the maintainer (review answer 1). The code PRs add no
`hu.json` and no machine-drafted text. Until the files exist, the check has
nothing to compare and passes.

### 4.6 The translation check (built)

`scripts/i18n/check.mjs [NAME=DIR…]` (Node, no dependencies; without
arguments it checks both apps). For each
`<lang>.json` other than `en.json`, it compares against `en.json`:

| Check | Severity |
|---|---|
| Key in `en`, missing from `<lang>` | error |
| Key in `<lang>`, gone from `en` (stale) | error |
| `{{placeholder}}` set differs from `en`'s for the same key | error |
| A plural category `Intl.PluralRules(lang)` needs (`one`, `few`, …) is missing for a plural key | error |
| `_meta.name` missing, or invalid JSON | error |
| Empty string where English has text | error: it counts as missing |
| Text identical to English (possibly untranslated) | listed only |

A folder that does not exist yet is skipped with a line in the log.

Output: one GitHub annotation per incomplete file, naming its problems (GitHub
shows only the first ten annotations of a step, so one per key would hide
most), plus a job summary with a table of each language's completeness and
the full list.
It exits non-zero if any error was found, unless it is given `--warn-only`:
then every problem is reported as a warning annotation and it always exits 0.
`scripts/i18n_test.sh` runs it against throwaway catalogs, like the other
script tests.

Where it runs:

| Trigger | Mode | Effect |
|---|---|---|
| `push` to `master` (path filter on both locale folders and `scripts/i18n/**`), plus `workflow_dispatch` | strict | `i18n.yml` fails its own job. The Beta jobs in `desktop.yml` and `android.yml` do not depend on it (review answer 1a). |
| `pull_request` (same path filter) | `--warn-only` | Informational (review answer 2): warnings and the summary table, never a red check. |
| Release tag `v*` | `--warn-only`, as a step in `release.yml`'s publish job, before `gh release create --generate-notes`, whose notes it extends through `--notes-file` | Never blocks a release (review answer 3). Warning annotations and the summary table on the release run, plus a "Translations" section at the top of the GitHub Release notes, listing each incomplete language with its percentage ("Hungarian: desktop 97%, android 100%"). Missing keys fall back to English in the shipped apps, as everywhere. |

`scripts.yml` also runs `i18n_test.sh`, like the other script tests. Adding
`i18n.yml` and the `release.yml` step is one shared-contract PR.

### 4.7 Docs

- `docs/site`: a "Language" section in the desktop and Android settings
  pages, the first-run step in the getting-started pages, and a contributor
  page, "Translating TwoPlacePaste": copy `en.json`, translate, run the check,
  open a PR. Screenshots of the setup wizard and settings are retaken.
- `desktop/README.md`: the new `language` key of the settings file.
- `docs/internal/conventions.md`: "user-facing text goes through the catalog;
  the service sends keys, not sentences; never show a relay's message".
- `docs/internal/ROADMAP.md`: a localization entry, with its status kept up to date.

## 5. Tests

- Go: `internal/i18n` (match, fallback, plurals, interpolation),
  `internal/oslocale` (per-OS, behind build tags), config's effective-language
  rule (empty + `setup_done` → `en`; empty + not done → OS match; unknown tag →
  `en`), the key-coverage test (§4.3), and `localui` error bodies.
- UI and mobile: typecheck for keys (D16a), unit tests of the startup language
  rule and of `describe()` / `renderText`, and a test that a missing `hu` key
  renders the English text.
- The check script's own fixtures (§4.6).

## 6. Order of work

1. Phase 0, its own PR.
2. `i18n.yml` plus `scripts/i18n`, its own PR (shared contract).
3. Phase 1, one PR per app.
4. Phases 2 and 3 (desktop), then phase 4 (mobile). Each is one or more PRs
   by area; each leaves the app fully working in English.
5. Phase 5, Hungarian, translated by hand once the keys have settled.

## 7. Review

### 7.1 Answers

- **A1 — Hungarian.** Translated by hand by the maintainer. No drafted
  `hu.json` comes with the code (§4.5).
- **A2 — Pull requests.** The check runs on PRs in informational mode (§4.6).
- **A3 — Release tags.** Never blocks a release. It warns in the release run
  and in the release notes, and missing keys fall back to English (§4.6).
- **A4 — Android system language setting.** Adopted: the Android app locale
  is the single source of truth (D13a).
- **A5 — Mobile "existing install".** The phone has no `setup_done` flag like
  the desktop's, so D6 needs another sign that a person has already used the
  app. Chosen: **(b)**.

  | Signal | Picker shown after the update to… |
  |---|---|
  | (a) In a group or holding parked groups now | Never paired; **and** used the app but are out of a group right now (left it, revoked, group deleted by the admin) |
  | **(b) (a), or the `everJoined` entry — chosen** | Never paired only. `everJoined` is written the first time a device is in a real group (demo groups don't count), and is never removed |
  | (c) A stored device identity | Nobody who opened any earlier build, because the keypair is generated on first launch, before any pairing |

  A person who installed but never got past the setup screen hasn't really
  set the app up, so asking them is consistent with "new users choose".
- **A6 — Local catalog overrides.** Not now. Building to test a translation is
  fine. Recorded as a follow-up in §8.

## 8. Follow-ups (not in this plan)

- Desktop catalog overrides from `<config dir>/locales/*.json`, to test a
  translation without a build (A6). The file format already allows it.
- Localizing the relay's pairing page and the admin UI: a separate plan.
- A hosted or self-written translation tool. It reads and writes the same
  JSON files, so the apps need no change.
