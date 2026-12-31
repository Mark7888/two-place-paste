# Plan: Bug reports from the desktop and Android apps

**Status:** planned. The questions in §9 are open; the plan is written with the
recommended answer to each.
**Touches:** `/desktop/**`, `/pkg/tppclient/**` (errors and log lines), `/mobile/**`,
`docs/internal/conventions.md`, `CLAUDE.md`, `/docs/site/**`. No change to `/proto`, `/spec`,
`/api` or the server.

---

## 1. Goals

- **Report a bug** opens a form with a title, a description and images. On the desktop,
  Ctrl+V (⌘V) with an image on the clipboard attaches it, also from inside the description.
- The app makes a zip of the report, the logs and a few facts about the build.
- Nothing in a log identifies the user, their relay or their devices, or lets anyone act as
  them. The repository and its issues are public, so a log must be fit to publish.
- Nothing is sent by the app. The user gets a file and decides where it goes.

Non-goals: automatic crash reporting, a reporting server, and the relay's own logs, which
stay with its operator.

## 2. What exists today

| Piece | State |
|---|---|
| Desktop log | `tppdesktop.log`, by `newLogger` in `desktop/cmd/tppdesktop/main.go`. Go crash reports go into the same file. Cleared at start once over 2 MB, so the lines before a restart can be lost. |
| Android log | **None.** No `console.*`, no `Log.*`, no log file. Failures are shown and forgotten, and about 60 `catch`es drop the error. |
| Desktop upload endpoint | `POST /api/store/upload` reads multipart through a limit; the report endpoint can follow it. |
| Android files | `FileModule.kt` has a file picker, *Save to Downloads* and the share sheet. |
| Zip | `archive/zip` in Go and `java.util.zip` on Android. No new dependency. |

## 3. Log audit

Every logging call in `desktop/` (126) and `pkg/tppclient/` (26) was read, along with the
errors they are given. The messages and most attributes are clean: sizes, epochs, counts,
switches, random entry ids. No call logs clipboard content, a filename or a key. The
problem is mainly the roughly 65 calls that log an error, because an error's text carries
what its author, the Go library or the relay put in it.

"Default" means the line is written at the default level, `info`.

| # | What leaks | Where | Default |
|---|---|---|---|
| 1 | **The group creation token.** A mistyped creation link is quoted whole in the error, and the token in it is still unused. | `splitCreationURL` in `pkg/tppclient/state.go`, logged by `fail` in `localui/handlers.go` | yes |
| 2 | **Other devices' ids.** A device id is the connection's credential (`server/internal/ws/ws.go`): whoever has it can connect to the relay as that device. | `device_id` in `pkg/tppclient/pairing.go` (3) and `desktop/internal/service/service.go` (3) | yes |
| 3 | **This device's own id**, with the relay's address: a failed dial quotes the WebSocket URL, `?device_id=…` included. | `dialConn` in `pkg/tppclient/conn.go`, logged by `supervise` in `client.go` | debug |
| 4 | The relay's address. | `%q` in `state.go`, `offer.go`; dial and DNS errors | yes |
| 5 | The relay's address again, under the name `group_id`. | `client.go`, "connected to the relay" | debug |
| 6 | IP addresses: local, the relay's, the DNS server's. | network errors, for example "the connection to the relay ended" | yes |
| 7 | The user's account name, inside paths such as `C:\Users\<name>\…`. | errors from `config`, `update`, `autostart`, `clipboard`, `keystore`; the `path` and `settings` attributes | yes |
| 8 | Parts of the user's own filter patterns, which describe what they consider secret. | `regexp` errors through `sensitive/filter.go` | yes |
| 9 | Text the relay chose: its error messages and close reasons. | `ProtocolError.Error()` and the WebSocket close error | yes |
| 10 | The address of a website that tried to reach the local server. | the `origin` attribute in `localui/guard.go` | yes |
| 11 | Output of macOS tools (`security`, `open`, `osascript` and others), which can quote paths. | `keystore_darwin.go`, `applier_darwin.go`, `clipboard_darwin.go` | yes |
| 12 | A panic's value, in Go's crash report. It bypasses `slog`, so no log filter sees it. | `debug.SetCrashOutput` in `main.go` | yes |

1 and 3 were confirmed by running the code. The TypeScript core has the same quoted URLs in
`urls.ts`, harmless today only because nothing logs them.

**The rules caused part of this.** `CLAUDE.md` and `conventions.md` §2 say ids may be logged
freely. That is right for entry and item ids, and wrong for device and group ids. Both files
change to say so.

**The most useful line is missing.** Why the relay cannot be reached is logged only at
`debug`, so a "cannot connect" report would not say why. §4.1 fixes that too.

## 4. Making the logs safe

Three layers, because each one alone fails quietly the first time somebody adds a log line.

### 4.1 Fix the sources

- URL errors name the problem and never the URL. This covers 1, 4 and the same code in
  `urls.ts`.
- `dialConn` reduces a network error to a cause: `dns`, `refused`, `timeout`, `tls`,
  `http 502` and so on. One `info` line is written when an outage starts and one when it
  ends, not one per retry.
- `DeviceRef(id)`, next to the existing `GroupRef(id)`, gives a short hash with its own
  prefix. Lines about one device can be matched, and the hash cannot be used to connect.
- `ProtocolError` is logged by its code, a close by its number. The relay's text is dropped.
- Regex errors name the kind of mistake, not the pattern. `origin` and full paths are no
  longer logged; the mislabelled `group_id` goes.

### 4.2 A filter in front of the log file

A `slog.Handler` in `desktop/internal/safelog`, wrapping the one that writes the file:

- Only attribute names on a list are written. Any other becomes `[removed]`.
- In messages and errors it replaces URLs, IP addresses, e-mail addresses and long hex or
  base64 strings, and the values it is told: the home directory, account name, host name,
  device name, relay host and group names.

It works on what is written, so the file on disk is clean and not only the copy in the zip.

### 4.3 Tests that keep it that way

- One reads the source, as `i18n/keys_test.go` does, and fails on an attribute name that is
  not on the list or a message that is not a constant.
- One runs the service through failed pairing, failed connections, bad links and bad filters,
  with marker values for the relay, names, tokens, ids and paths, at `debug`. It fails if a
  marker appears in the log.
- `urls.ts` and the Android log get the same marker test.

### 4.4 Files

- **Logs written before this change are not clean.** The new log gets a new name,
  `desktop.log`, and the old `tppdesktop.log` is deleted on the first start.
- At start, a file over 1 MB becomes `desktop.previous.log`, so a restart no longer loses the
  lines that explain it.
- Go's crash output goes to `crash.log`. The report includes its stack and leaves out the
  panic's value, unless it is a `runtime error`, whose text is Go's own.

### 4.5 What stays

Times, sizes, counts, versions, settings switches, entry and item ids, and the short group
and device hashes. They show when somebody used the app and how much was copied, never what.
The form says so before the zip is made.

## 5. A log for Android

- `src/core/log.ts` is an interface with no React Native import. `ClientOptions` takes a
  logger; the default does nothing.
- An entry is an event name from a fixed list plus numbers, booleans and names from fixed
  lists. **There is no free-text field**, so TypeScript refuses a line that could leak.
- An error is logged as its `kind`, `reason`, relay code or platform code, or else its class
  name. Its message is never logged.
- Logged: app start and version, connect, disconnect and cause, epoch changes, uploads and
  downloads (size, time, result), pairing steps, store actions, background uploads, failed
  native calls, and errors that are caught and dropped today where they matter.
- Uncaught JavaScript errors and Kotlin crashes are logged as class and stack, without the
  message. The previous handler still runs, so Android's own crash dialog is unchanged.
- `LogModule.kt` writes to the app's private storage: two files of 512 KB at most. It keeps
  nothing in Logcat.

## 6. The report

```
two-place-paste-report-20261231-142530.zip
├── report.md             title, description, list of images
├── environment.json      see below
├── images/image-1.png …
└── logs/…
```

`environment.json`: app version, channel, commit, build stamp, OS and version, CPU type, app
language, protocol levels of the app and relay, connected or not, in a group or not, number of
groups kept, and the settings switches. On Android also the phone's model. Never the relay's
address, device or group names, ids, or filters.

**Images** are decoded and written again as PNG, under new names. A photo's metadata can hold
the place it was taken, and a filename can say as much as the picture. Limits: 5 images,
10 MB each. PNG and JPEG, and on Android whatever the system can decode.

The title is required. The form says that the title, description and images are included as
they are, and that a GitHub issue is public.

## 7. The apps

**Desktop**

- **Report a bug** is in Settings → About, and in the setup wizard, where pairing fails.
- `ReportDialog.tsx` uses the existing `Modal`. The paste handler is on the whole dialog.
  A clipboard with text *and* an image, as Word and Excel make, pastes as text when the
  cursor is in a text field. There is also a file button and drag and drop, and thumbnails
  with *Remove*.
- Thumbnails are `data:` URLs: the page's content security policy already allows those for
  images and refuses `blob:`. The policy does not change.
- `POST /api/report` takes multipart, reads every part through a limit, and answers with the
  zip, which the browser downloads. It has the token and `Origin` checks of every other
  endpoint. The zip is built in `desktop/internal/report`, and nothing is kept on disk.

**Android**

- **Report a bug** is in Settings → About **and on the setup screen**: a device that is not
  in a group has no Settings tab, and failed pairing is a likely thing to report.
- Images come from the system's picker, which needs no permission.
- `ReportModule.kt` builds the zip in the cache. The user then picks **Share** or **Save to
  Downloads**. The staged zip is replaced by the next one, as shared files are.
- iOS gets `*.ios.ts` stubs, as for the other platform files.

**Both**: once the zip exists, **Open a GitHub issue** opens a new issue with the title and
description filled in. GitHub cannot be handed the file by a link, so the dialog says to
attach it.

All texts go into both `en.json` files.

## 8. Order of work

One PR each. The first is worth having even if the rest waits.

1. **Safe logs**: §4, with the rule fixed in `CLAUDE.md` and `conventions.md`.
2. **Desktop report**: §6 and §7, with its docs page and screenshot.
3. **Android log**: §5.
4. **Android report**: §6 and §7, with docs.

The troubleshooting page, the install pages that name the log file, and `desktop/README.md`
change with PR 1. A manual check on real Windows, macOS and Android devices closes 2 and 4:
paste, picker, share sheet, and an unpaired device.

## 9. Open questions

1. **Where does the zip go?** Recommended: the user saves or shares it, with a button that
   opens a prefilled GitHub issue. The alternatives are the file alone, or an e-mail address.
2. **May the relay's address be in the report?** Recommended: no. Its protocol level and the
   cause of a failed connection usually say enough, and an address names somebody's server.
3. **May the logs keep entry ids, sizes and times?** Recommended: yes. Without them it is hard
   to follow one entry through a log. They reveal usage, never content.
4. **Delete the old desktop log on the first start?** Recommended: yes, since it may hold a
   creation token or device ids. The alternative is to leave it on disk and never include it.
