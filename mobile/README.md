# TwoPlacePaste — Android app

The Android client (ROADMAP P7, SPEC §3.2, §5.2, §6, §7.1, §7.3). React Native
and TypeScript, structured so that iOS is files added rather than an app
restructured.

```
src/core/         crypto and protocol. No React, no React Native.
  crypto/         spec/crypto.md byte for byte, validated against /spec/vectors
  protocol/       the WebSocket client and one method per flow of SPEC §3, §6
src/platform/     every OS capability, behind per-OS files (SPEC §7.3)
src/app/          the five screens and the session that wires them together
src/interop/      the scripted test that pairs this client with the Go one
android/          the Android project: the tile service and two native modules
scripts/gopeer/   the Go half of the interop test (a standalone module)
```

`src/core` is the load-bearing boundary. It imports nothing from React Native,
which is what lets the same code run in three places — the app on Hermes, the
quick-settings tile's sync, and Node, where the vector tests and the interop
test exercise it against the real server.

## Working on it

```sh
npm ci
npm test        # the crypto vectors and the protocol client
npm run lint
npm run typecheck
npm run interop # pairs this client with the Go client against a real relay
```

`npm run interop` needs `go` and `redis-server` on the machine and skips with a
reason when they are missing. It builds `/server` and runs it, so it is the only
test here that exercises the actual relay.

To build the app you also need the Android SDK and a JDK:

```sh
cd android && gradle wrapper --gradle-version 9.4.1   # once: the JAR is not committed
./gradlew assembleDebug                               # needs Metro: npm start
./gradlew assembleDebug -PbundleInDebug=true          # standalone, starts on its own
```

The difference matters. React Native leaves the JavaScript bundle out of a
debug build — that is what fast refresh is — so a plain `assembleDebug` APK
shows "Unable to load script" unless `npm start` is running and reachable.
`-PbundleInDebug=true` empties React Native's `debuggableVariants`, so the APK
carries its own bundle and starts with no dev server. CI builds with it and
asserts the bundle is inside the APK, because that is the artefact a reviewer
installs to run the manual matrix below.

The Gradle wrapper JAR is deliberately absent — this repository contains no
binary blobs, and the same rule keeps the launcher icon and the tile icon as
vector drawables and the debug keystore as the one Gradle generates on the
machine that builds.

## Texts

Everything a user reads is in `src/locales/<language>.json`, `en.json` being the source, and is shown
by its key. The `android` group holds the texts of the tile and the notifications, which
`android/app/locales.gradle` turns into string resources at build time. `npm run lint` refuses a text
written in a screen, and `npm run typecheck` a key that does not exist. See
[`localization.md`](../docs/internal/plans/localization.md).

## Keeping the app responsive with large entries

The phone's JavaScript engine has no JIT, so byte work on a 50 MB entry takes
seconds, and the JavaScript thread is also the one that answers taps. Three
rules keep the app usable:

- **Ask before downloading.** An entry's sealed header says whether it is a
  file the clipboard cannot hold, so the save-or-open question comes first,
  names the file (type, size, time), and the download runs after the answer.
  On History each such row is its own job: several can run, and the screen
  stays usable meanwhile.
- **Decrypt in slices.** Entries over 1 MiB are authenticated and then
  decrypted 256 KiB at a time with the event loop let run in between
  (`openEntrySliced`, checked byte for byte against `openEntry` and the
  shared vectors).
- **Cross the bridge in slices, and off the critical path.** Base64 for the
  native modules is encoded and decoded a few hundred KiB at a time, and the
  cache copy of a download is written after the caller has its entry.

## Downloads: one at a time, read once

- **One large download at a time.** The relay answers one device's requests
  in order, so two chunked downloads at once only make each chunk wait behind
  the other's. They take turns; one that is queued shows "Waiting to download
  …" on its own bar. A small entry (one range) never queues.
- **The same entry is never downloaded twice at once.** A preview and a copy
  of the same row, or a sync and a copy, join the read already running.
- **Chunks get time for their size.** Each chunk request gets the usual 20 s
  plus its bytes at 128 KiB/s (an 8 MiB chunk: 84 s), the same floor the Go
  client uses, so a slow link is slow rather than failed.
- **Large entries are cached for an hour.** A chunked download is kept in the
  app's cache directory (`CacheModule.kt`, rules in
  `src/core/protocol/entryCache.ts`): still encrypted, for at most an hour and
  never past the relay's expiry, 200 MiB in all, oldest out first. Reading it
  back goes through the same decryption and epoch checks as a download, and a
  copy that does not open is dropped and read from the relay again. An evicted
  entry leaves the cache, and leaving the group clears it. The last small
  entry read is kept in memory the same way, so preview-then-copy is one read.

## Leaving the app mid-transfer

The socket follows the foreground (SPEC §5.2), with one exception: a chunked
upload or download the user started is let finish. Going to the background
during one keeps the socket open until the transfer ends, then closes it. If
the OS drops the socket anyway, a download asks again for the range it lost
once the app is back, and carries on from there. An upload cannot resume that
way (the relay rejects a chunk index it has already taken), so it relies on the
socket staying up.

## The quick-settings tile

Android 10 blocked clipboard reads from apps that are not focused and are not
the default IME. That single rule shapes this client: there is no background
watcher, no accessibility service and no auto-sync, and there will not be one —
SPEC §7.1 says the feature is dropped rather than worked around.

The tile is what replaces it. Tapping it:

1. records the request and starts `SyncOverlayActivity` (`SyncTileService.onClick`),
2. which brings a window of this app forward — the legal moment to read the
   clipboard — as a **transparent panel** over whatever the user was doing,
   rather than as the app,
3. and JavaScript then performs exactly one sync and calls `TppTile.report`,
4. which renders the outcome on the tile and shows a toast,
5. then `TppTile.closeOverlay` dismisses the panel.

The window is a panel and not the app because focus is all the platform rule
asks for. Taking the whole screen to get it made a one-second sync cost the user
their place in another app; `AppTheme.Overlay` is translucent with a transparent
background, so what is behind stays on show and the app's own scrim dims it.

The panel is a second React surface — `TwoPlacePasteSync`, registered in
`index.js` beside the app itself — on the **same** JavaScript context. There is
one session, not two: `src/app/sessionStore.ts` opens the client, holds the
socket and answers the tile, and it is initialised by the bundle rather than by
a screen. That is what lets a tap be answered without the app being mounted, and
it is why the tile handler is not an effect inside a component.

A tap reaches the app in one of three states, and all three end in one sync: the
client is open and it runs now; the client is still opening and the tap is held
until it is; or the tap started this process, in which case the native side has
it recorded and hands it over exactly once. So a tap can never produce two syncs
and a launcher tap never produces one.

**A direction the sync cannot work out is asked, not reported.** Where
`ClipDescription.getTimestamp()` gives nothing, SPEC §6's comparison cannot be
made — and the panel is already on screen, so the two directions go on it as a
choice. The old behaviour spent the one moment the clipboard was readable on a
toast saying the choice was the user's to make, on a surface with no way to make
it.

### Behaviour by Android version

| Version | What the tile does | Why |
|---|---|---|
| 12 (API 31) | `startActivityAndCollapse(Intent)` collapses the shade and starts the panel; the sync runs with the app focused. | The Intent overload is the only one that exists. |
| 13 (API 33) | Same. The system may show a "TwoPlacePaste pasted from…" notice on a clipboard read; that is the OS, not the app. | Android 13 added the paste notification. |
| 14+ (API 34) | `startActivityAndCollapse(PendingIntent)`; the Intent overload throws `UnsupportedOperationException` on 14 and is used only below it. | Behaviour change in Android 14 for tiles. |

On every version the app must be unlocked to reach the clipboard: from a locked
device the tap opens the shade's tile, the system asks for the lock screen, and
the sync runs once the device is unlocked. **This table is written from the
platform contracts, not from a device run — see "What could not be executed".**

## Images on the Android clipboard

`@react-native-clipboard/clipboard` is a text clipboard on Android. Its image
methods — `hasImage`, `getImagePNG` and `setImage` — are iOS-only and reject
with "not supported on Android", so **both** directions go through this app's
own `TppClipboard` native module instead. Reading through `hasImage` was what
broke every sync: the rejection took the ordinary text case down with it, since
the image check ran first.

Android carries an image as a `content://` URI with a read grant attached to the
clip, never as bytes. `readImagePNG` reads through the resolver, and only for a
clip that describes itself as `image/*` — a URI to anything else is a file
reference this client does not carry. Bytes that are already PNG are passed
through untouched; anything else is re-encoded, because PNG is the one image
type every client in this system round-trips without a colour-space argument.
The read is bounded at the relay's per-entry cap, so a clipboard this app did
not fill cannot decide how much memory it takes.

`setImagePNG` is the other half: it stages the PNG in the app's cache and puts a
FileProvider URI on the clipboard with a read grant attached to the clip. The
provider is not exported, so without that grant nothing can read the file.

## Received files

The Android clipboard cannot hold a file, so a received entry with a filename
(or a type the clipboard cannot carry, like a PDF) is not copied. The app asks
instead — on the tile's panel, the Sync screen or the History screen — whether
to **save it to Downloads** or **open it**. Both go through `FileModule`
(`TppFiles`):

- `saveToDownloads` writes into `Downloads/TwoPlacePaste`, through MediaStore on Android 10+, which needs no
  permission. On 9 and older it is a plain file write, and the app asks for
  `WRITE_EXTERNAL_STORAGE` (declared with `maxSdkVersion="28"`) at that moment.
  It returns the saved file's URI (MediaStore on 10+, the FileProvider's
  `downloads` path on 9 and older), so the green "Saved" notice can carry an
  **Open** button that opens that saved file through `openSaved`.
- `open` does not touch Downloads. The file is staged in the app's cache under
  its own name and handed to the opening app as a FileProvider URI with a
  one-off read grant. Each open replaces the last staged file. If no installed
  app opens the type, the user is told and can save it instead.

## Sharing to the app

The app is a share target: **Share → TwoPlacePaste** from any app takes one
file, one image or a piece of text. `ShareActivity` registers for
`ACTION_SEND` with `*/*` (which covers `text/plain`); `ACTION_SEND_MULTIPLE` is
deliberately not registered, so a multi-item share does not list the app.

It is the tile's panel again: a transparent activity with its own task, out of
recents, mounting a third React surface — `TwoPlacePasteShare`, registered in
`index.js` — on the same JavaScript context. Nothing is uploaded on arrival.
The panel (`src/app/ShareOverlay.tsx`) asks whether to **send it to the group**
(it becomes the latest entry, as a sync up would) or **save it to the store**
(through the Store's own sheet), and dismissing it sends nothing. It always
goes to the group in use.

The share reaches JavaScript the way a tile tap does: `ShareModule` (`TppShare`)
records it before the React surface mounts, a running app gets an event, and a
cold start claims it once at startup (`src/app/shareState.ts`). The file's URI
stays native; JavaScript sees its name, type and size.

**The upload runs in the background.** Once the user picks a destination, the
panel only gets the upload ready and closes:

1. it checks the destination's limit — the relay's entry cap or the store's
   room — refusing a file over it before it is read when the sender gives a
   size, and at the limit otherwise;
2. it copies the file, streaming, into the app's cache (`ShareModule.stage`,
   `ContentReader.stage`), hashing it on the way for the store's duplicate
   check. The copy is needed because the read grant ends with the panel; it
   is named by a random token and deleted once read (or at the next start);
3. for the store, it asks for the name, description and tags, and checks for a
   duplicate while "Save anyway" can still be answered;
4. it queues the upload (`src/app/backgroundJobs.ts`, `jobs.ts`) and starts
   `TransferService`.

`TransferService` is a `dataSync` foreground service running React Native's
headless JS task, which drains the queue one upload at a time. Both halves are
needed: without the service Android freezes or kills the process once no
window is up, and without the headless task React Native pauses JavaScript
timers, which the hashing and the chunked reads yield through. Its notification
moves through Preparing (reading the copy back), Encrypting and Uploading
(the relay's chunk progress), then a separate notification says how it ended.
Notification text is a status, never the file's name: it shows on the lock
screen. `POST_NOTIFICATIONS` is asked for when the user first sends from the
panel; an upload runs without it, just without the notification. The copy
crosses to JavaScript in 4 MB base64 chunks into one buffer: as one string it
cost the Java heap several times the file's size and crashed the app.

A background job runs under `Client.hold`, which keeps the socket the way a
chunked transfer does: leaving the app no longer closes it under an upload
that is still encrypting. It is closed when the job ends if the app is still
not on screen, as SPEC §5.2 would have it.

Every window of the app shares one JavaScript thread, so the job must not hold
it. Entries over 1 MB are sealed with `sealEntrySliced`, the encrypting half of
`openEntrySliced`: the same XChaCha20-Poly1305, byte for byte, done in 256 KB
slices with the event loop let run in between. Sealed in one call, an 80 MB
upload froze the app and left a window opened meanwhile blank until it was done.

Hashing is the other slow step — in pure JavaScript with no JIT it is slower
than the encryption — so a shared file is hashed once, natively, while it is
copied, and `putEntry` / `saveToStore` take that hash (`sha256`) instead of
hashing the body again. A wrong hash would only make the entry fail its check
where it is read, as a corrupted body would.

**A shared file is sealed natively.** The core's crypto is `@noble/*`
(docs/internal/conventions.md), and in pure JavaScript with no JIT it ran at a
few MB/s: most of an upload's time. A staged file is sealed by
`XChaCha20Poly1305Sealer.java` instead (`ShareModule.sealStaged`), streaming
into a second staged copy, and never enters JavaScript to be encrypted. The
core still draws the nonce, derives the key, builds the associated data and the
frame's head, and checks the container's length and head (`ExternalBody` in
`src/core/protocol/client.ts`).

It is a deliberate exception to the `@noble` rule, fenced three ways:

- before the first native seal in a run, `src/app/nativeSeal.ts` seals random
  inputs of many sizes both natively and with `@noble/ciphers`, and uses the
  native one only when every byte agrees; otherwise the upload is sealed in
  JavaScript as before;
- `npm run sealer-check` (needs a JDK) holds the Java sealer to
  `spec/vectors/entry.json` and to hundreds of `@noble` cases, each fed in
  uneven pieces;
- only sealing is native. Opening, and everything else, stays in `@noble`.

The platform's own ChaCha20-Poly1305 is not used: it exists only on Android 9+
and buffers the whole input on the Java heap before it encrypts.

**A large sealed file is sent without entering JavaScript.** React Native's
bridge carries bytes only as base64: reading the sealed copy into JavaScript,
and React Native's WebSocket sending it back out, each meant a base64 pass in
an engine with no JIT — slower than the network. The sealed copy is handed to
the client as a `StagedContainer`, and each upload chunk is spliced:
JavaScript encodes the frame up to the chunk request's last field, `data`
(`fieldHead`, `Connection.callSpliced`), and `ShareModule.sendSpliced`
appends that slice of the file and sends the frame on the same socket through
React Native's WebSocket module, which takes okio bytes natively. The reply
comes back through JavaScript as usual.

That needs the socket's id in the native module, which React Native keeps on
the WebSocket as the undocumented `_socketId` (`src/platform/socket.android.ts`).
Without it, chunks are read in one at a time (`readSlice`) — slower, but never
the whole file. An upload that fits in one frame (10 MB) is read in whole. The
interop test sends a spliced 20 MB upload through the real relay to the Go
client.

The notification counts the run — "45% · 2 of 3" — when more than one upload is
queued, and each upload's outcome gets a notification of its own.

Only `content://` URIs from another app are read. A `file://` URI, or a
`content://` URI served by this app's own providers (including a
`<user>@authority` form), is refused, because either would let the sending app
make this one read — and upload — its own private files.

## Large transfers in the background

**The store's "Add file" goes the same way as a share.** The picked file is
staged — copied and hashed natively (`FileModule.pickToStage`, which uses the
same `ShareModule.stageUri`) — never read into JavaScript, and the save runs
as a background job: sealed natively, sent from the staged copy, with the
upload notification. The duplicate check is made in the save sheet first,
while "Save anyway" can still be answered.

**One transfer queue, shown in the app.** Every large transfer — a shared
file or a store "Add file" uploading, a received file saved, opened or shared,
a store item, a large latest entry, a History copy, preview or save to the
store — runs as a transfer in one queue (`src/app/transferQueue.ts`, wired in
`transfers.ts`): one at a time, uploads and downloads alike, in the order the
user asked. A download that fits in one frame (1 MiB) is not queued, so
copying a line of text never waits behind an 80 MB upload.

Each transfer says what it is — which way, to or from the group or the store,
its name and size — and where it is: waiting, its step and progress while it
runs ("Encrypting…", "Uploading… 40%", "Downloading…", "Decrypting…"), and
how it ended. The **Transfers** panel (`TransferPanel.tsx`) shows them on the
Sync, History and Store screens and on the tile's panel: the running one, the
ones waiting, and the last few finished until the user clears them.

The queue also keeps the app running when the user switches apps. Android
freezes an app's process soon after it leaves the screen, and React Native
pauses JavaScript timers, which the crypto yields through; so as soon as the
queue has something in it — which happens while the app is on screen, as
Android requires — it starts `TransferService`, whose headless task lasts
until the queue is empty. The notification follows the running transfer:
its step, its progress and "2 of 3". Each upload's outcome gets a
notification of its own, and a download's does when the user is elsewhere as
it ends. Notification text never names the file: it shows on the lock screen.

**A large download never enters JavaScript either.** Saving, opening or
sharing a received file or a store item downloads it with
`Client.getEntryStaged` / `fetchStoreItemStaged` into a `DownloadSink`:

1. each range reply is captured on the way in. Before the request is sent,
   JavaScript arms a capture for its envelope id (`Connection.callCapturing`,
   `ShareModule.armCapture`); `CaptureHandler.kt`, a content handler on the
   socket — the hook React Native's own Blob support uses — writes the reply's
   `data` field to a staged file and hands JavaScript the frame without it
   (`RangeCapture.java`). Every frame not armed for goes through exactly as
   React Native would hand it over, and anything unexpected arrives whole;
2. the container is opened natively by `XChaCha20Poly1305Opener.java`: the
   whole ciphertext is authenticated first, and nothing is decrypted unless
   the tag verifies. The client reads the nonce, derives the key, builds the
   associated data and applies the epoch rules; only the frame's head comes
   back to it, and a store item's hash is checked natively too;
3. `FileModule` saves, opens or shares the body straight from the staged file.

**One download per file per hour.** The sealed container of a native
download is kept, still sealed, for up to an hour (never past the entry's own
expiry), at most 200 MB in all (`SealedCache.kt`, behind `DownloadSink.cached`
/ `keep`). Every action reads through it: a preview or a copy goes the native
way too and then reads the opened body into JavaScript (`entryBody`,
`storeBody` in `src/app/downloads.ts`), and a save, an open or a share opens
the kept container again natively. So previewing a file and then saving it,
or saving it and then opening it, downloads it once. A kept container is
used only once it has opened; one that later does not is dropped and the file
read again. Nothing decrypted is kept beyond the action that needed it. The
cache is cleared when the device leaves or switches group.

Asking again for a file already in the transfer queue joins it rather than
queueing it twice: a transfer carries the key of what it reads (`entry:<id>`,
`store:<id>`), and work asked for under a key that is waiting or running runs
on the same row right after the first — even with other transfers queued in
between. "Save report.pdf, open photo.jpg, open report.pdf" is two rows, and
report.pdf is opened, from the kept container, as soon as it is saved.

The opener is fenced like the sealer: the same self-test (round trips, and a
refusal of a flipped ciphertext or tag byte, other associated data and
another nonce) gates both, `npm run sealer-check` covers it and the frame
splitting, and the interop test downloads a 20 MB entry from the real relay
through the capture. `src/app/__tests__/reactNativeInternals.test.ts` fails
if a React Native upgrade changes the content-handler hook or `_socketId`.

## Sync direction

SPEC §6 says upload if the local clipboard is newer, otherwise download.
Android is the one platform in this system where that comparison is possible:
`ClipDescription.getTimestamp()` (API 26+) records when the clipboard was last
set, which neither macOS nor Windows exposes. `sync()` uses it, against the
newest entry's *metadata* rather than the entry — deciding a direction should
not cost a 50 MB download.

Where the platform will not say (it answers 0), the app does not guess: it says
so and leaves the choice to the two directional buttons, because guessing here
silently destroys whichever side it overwrites.

## The two states of this app

There is no third one, and the shell enforces it (`src/app/App.tsx`).

**Not in a group.** The setup screen is the whole app: no tab bar, because
every other screen needs a group key to do anything and a tab that leads
nowhere is worse than no tab. It offers the three ways in (SPEC §3,
[`docs/internal/plans/joiner-emitted-pairing.md`](../docs/internal/plans/joiner-emitted-pairing.md))
— read a code a member is showing, show a code of this phone's own for a
member to accept, or create the first group from a relay's creation link — and
one scanner that takes any of them and works out which it is from the code
itself (`classifyCode`).

**In a group.** The five tabs. Pairing both shows a code and reads one, because
pairing runs in both directions: a member can mint a pairing token for a device
that has none, and a device that has none can register an *offer* the relay
holds for a member to accept. Which way round the code travels is a question of
which device has the screen the user is looking at, not of the protocol. A phone
scans the QR; a desktop, which has no camera by design (SPEC §7.2), takes the
string under it, or shows one of its own.

Every transport is symmetric — QR or copied text, desktop↔phone or
phone↔phone — and so now is the direction. What is *not* symmetric is the risk,
and the UI says so. A hostile code a joiner reads costs it a failed pairing: it
holds no group key to lose. A hostile code a **member** reads costs the group
its key, because accepting admits a device. So reading a code on the Pairing tab
never admits anything by itself: `prepareAcceptOffer` returns the offering
device's name and a fingerprint of its public key, and only `confirm` wraps a
key. The gate is in `src/core`, not in the screen, so a screen cannot skip it.

A device holds one group key, so it belongs to one group. Moving it elsewhere
is **Settings → delete this device's keys**, which returns the app to the
setup screen with no restart — and is a local operation: the relay still lists
the device until another device revokes it, which is what re-keys the group
(SPEC §3.3).

## What this client refuses to do

- **It never pulls history in the background.** The History tab lists the
  group's entries when it is opened — opening it *is* the request — and nothing
  lists them on connect, on a rekey, or while the tab is closed. What a listing
  carries is metadata the relay already holds — not even the content type,
  which is inside the ciphertext; an entry's body is fetched and decrypted only
  when the user opens that entry, and an entry from an older epoch cannot be
  opened at all (SPEC §6).
- **A new device starts empty.** It cannot read what predates it and does not
  ask for it (SPEC §3.2).
- **It keeps exactly one (epoch, group key) pair.** An entry from an older
  epoch is skipped and reported as "nothing to copy", never decrypted with a
  retained key (spec/crypto.md §7).
- **A revocation is prepared, not performed.** `prepareRevoke` returns a plan
  carrying the roster the user must be shown; the only way to revoke anything
  is to confirm that plan (SPEC §3.3 step 2).
- **Nothing in `src/core` can touch the clipboard.** That is what structurally
  guarantees that a rekey never does (SPEC §3.3).

## Keys at rest

The device private key and the group key live in one blob in
Keystore-backed encrypted storage: `react-native-keychain` with
`STORAGE_TYPE.AES_GCM_NO_AUTH`, which encrypts under a key the Android Keystore
holds and this process can use but not extract. No biometric prompt is attached
— the tile's one-tap promise cannot survive a dialog, and the device lock is
the boundary this relies on. Neither key is ever rendered, logged or exported;
the Settings screen shows the public half only.

## What Hermes does not have

Node is not the runtime this ships on, and the gaps are not the ones a
typecheck or `npm test` finds. Three have already cost a release:

| Missing on Hermes | What reached for it | What it looked like |
| --- | --- | --- |
| `crypto.getRandomValues` | every key and nonce | `index.js` imports `react-native-get-random-values` first, on its own line |
| WHATWG `URL` setters | `websocketURL` | the phone dialled the relay's admin page instead of `/ws` |
| `TextDecoder` | `@bufbuild/protobuf`, for every `string` field | "undefined cannot be used as a constructor" on every encode and decode |

The last one took both ways into a group with it — creating one surfaced the
TypeError, and scanning a desktop's code reported that it was not a code,
because `decodePairingCode` reads a throwing `decode` as "not this kind". The
fix is `src/core/protocol/textEncoding.ts`: the codec is pointed at the UTF-8 in
`src/core/bytes.ts`, which was written for this exact reason and is pinned
against the Go client by the crypto vectors. The three modules that encode or
decode a message import it above their generated-message imports.

The lesson each time is the same: a global that Node supplies and Hermes does
not will pass every test here. `src/core/bytes.ts` implements hex, UTF-8 and
base64url by hand rather than through `Buffer`, `TextEncoder` or `atob` for that
reason, and a dependency that reaches for one of them needs the same treatment.
`textEncoding.test.ts` is the shape of the test that catches it: take the global
away, then run the flow.

## What could not be executed

The third acceptance criterion — "tile sync works from a locked-then-unlocked
device and from another app; behaviour documented on Android 12/13/14" — needs
a phone or an emulator. This phase was built in a Linux container with no
Android SDK and no device, so the table above is the platform's documented
behaviour rather than an observed one, and the box stays unticked.

What a reviewer should run, against a P4 relay, on an Android 12, 13 and 14
device or emulator:

1. Pair the phone from a desktop's QR code, then from a pasted code. Both are
   the same string; both must work. Then check the other three directions: pair
   a second device *from* the phone's Pairing tab; show a code from an unpaired
   phone's setup screen and accept it on a paired desktop; and scan a code an
   unpaired desktop is showing from a paired phone's Pairing tab. The last two
   must each show the offering device's name and fingerprint and refuse to add
   anything until that dialog is confirmed.
2. On a fresh install, confirm the setup screen has no tab bar, and that
   scanning the creation link on the relay's admin page creates the group.
3. Add the **Paste sync** tile to the quick-settings panel. Copy text in another
   app, pull down the shade, tap the tile: the other app should stay on screen,
   dimmed, with a small panel over the middle of it; a toast should report what
   happened, the panel should close itself, and the tile's subtitle should keep
   saying it. Check that the app you were in is still what you return to.
   Then repeat with a clipboard the app cannot date — one set before it was
   installed — and confirm the panel asks which way to sync and carries out the
   answer.
4. Repeat with the screen locked: the tap should ask for the lock screen, and
   the sync should complete after unlocking.
5. Copy a screenshot and repeat, in both directions. An image arriving from a
   desktop is staged in the app's cache and put on the clipboard as a
   FileProvider URI.
6. Kill the app from recents and tap the tile: the cold-start path claims the
   pending request exactly once, so exactly one sync should happen — and the
   app itself should never appear, only the panel. Check that the panel is not
   in the recents list afterwards.
7. Revoke the phone from the desktop while the phone is in the background. Bring
   it forward: it should report that the relay is refusing it.
8. Check the window's edges, in portrait and in landscape, with gesture
   navigation and with three-button navigation: the app is edge-to-edge, so its
   background should reach both bars while no title, button or tab label sits
   under the status bar, under the navigation bar, or under a display cutout.
9. Walk the tab bar: exactly one tab should be lit at any moment, the screen on
   show should be that tab's, and a tap anywhere in a tab's column — including
   its edges — should register.
