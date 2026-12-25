# Plan — keep a hostile relay out of pairing and rekeys

**Status:** Phase 1 done (#54, #55), shipped in `v1.5.0`. Phase 2 not started; its design
was checked against `master` and revised on 2026-12-23, and it lands in the two PRs of
§4.8.
**Raised by:** a security review of what a modified relay can do. The threat model
(SPEC §2.1) says the design does not require trusting the server for confidentiality;
four paths broke that. §1 describes them as they were before Phase 1.
**Touches:** Phase 1 — `/pkg/tppclient/**`, `/mobile/**`, `/desktop/**`, one rule in
`/server/internal/ws`, `docs/site`. Phase 2 — `/spec/**`, `/proto/**`, `/server/**`,
`/pkg/tppclient/**`, `/desktop/**`, `/mobile/**`, `docs/site`. Phase 2 also carries one small usability change to
pairing (§4.7).

---

## 1. The holes

Each of these needs nothing from the user: a relay running modified code can do it while
the clients behave exactly as written.

| # | Hole | Where | What the relay gets |
|---|---|---|---|
| H1 | An inviter wraps the group key to whatever public key a `PairingJoinNotice` carries. It does not check that the token belongs to an invitation it opened, asks nobody, and never uses the inviter ephemeral key the QR code carries. | `pkg/tppclient/pairing.go` `completePairing`; `mobile/src/core/protocol/client.ts` `completePairing` | The current group key, at any moment any member is connected. It can then leave its device out of `DeviceListResponse`. |
| H2 | A device installs any wrapped key for a higher epoch that the relay pushes. Nothing ties the new key to the old one or to a member. | `pkg/tppclient/client.go` `installWrappedKey`; the same path in `client.ts` | Every device switched onto a key the relay chose. Everything written after that is readable by the relay. |
| H3 | A joining device cannot tell who wrapped the key it receives, in either pairing direction. Its public key is public, so the relay can wrap a key of its own to it. | `JoinPairing`, `Offer.Wait` and their TypeScript twins | The new device placed in a group the relay controls, possibly relaying between it and the real group. |
| H4 | A rekey wraps to the public keys in the roster the relay returns, and the confirmation shows names only. | `group.go` `Revoke`/`Confirm`; `DevicesPanel.tsx`, `DevicesScreen.tsx` | The new epoch's key, by swapping a real device's public key for its own under the same name, or by adding a row with a plausible name. `spec/crypto.md` §11.4 lists this, but nothing in the UI lets the user catch it. |

What is already sound, and stays as it is: group creation (the key is made on the device
and wrapped only to itself), the wrap construction (recipient and epoch bound,
`spec/crypto.md` §4.2), entry encryption, and the member's side of joiner-emitted
pairing (the key comes from the scanned code and the user confirms a fingerprint).

## 2. Approach

Two phases, because they cost very different amounts.

- **Phase 1** is mostly client-side and ships in an ordinary release, with one small,
  compatible wire addition (§3.1: `PairingJoinReject`). It
  closes H1 and H2 against a relay acting alone, and makes H4 catchable by a person.
- **Phase 2** is a crypto and wire change. It closes H3, makes H4 a cryptographic check
  instead of a visual one, and closes what Phase 1 leaves: a relay working with a
  revoked device.

Phase 1 is worth shipping on its own and first: it removes the silent, zero-interaction
attacks within a single release.

**No fallback, in either phase.** A client never takes a weaker path because of
something the relay says: its version, the features it claims, or what the other device
appears to support. A relay controls all of those, so a hostile one would simply claim
whatever unlocks the weaker path. Where the hardened path cannot run — an old relay, an
old app on the other side — the operation fails and the user is told what to update. A
version check on the relay is therefore never part of the trust path; at most it makes a
failure easier to explain.

## 3. Phase 1 — client-side hardening

### 3.1 Confirm every join (H1)

The member-emitted flow gets the same gate joiner-emitted pairing already has
(`docs/internal/plans/joiner-emitted-pairing.md` §5).

- A `PairingJoinNotice` is acted on only if its token is an invitation **this** client
  started, still open and not yet used. Anything else is dropped and logged by device id.
- The notice no longer triggers a wrap. It produces a pending join — the device's name
  and the fingerprint of its public key — and the wrap happens only in `Confirm`, the
  same split as `PrepareAcceptOffer` → `Confirm`, so the type system enforces it. The
  TypeScript client mirrors it.
- The joining device shows its own fingerprint while it waits (desktop `PairingPanel`,
  mobile `SetupScreen` join view — the offer view already does this).
- Desktop and mobile show the "Device X wants to join — check the fingerprint" dialog on
  the inviter, with Add and Reject.

Reject is a message, `PairingJoinReject`: without one the relay knew nothing of it, kept
the device record it made at join time (`handlePairingJoin`) as a keyless row in Devices,
and left the joiner waiting until its own timeout. The relay now deletes that record and
the pairing, and sends the joiner `ERROR_CODE_JOIN_REJECTED`, so it stops at once and
says why. It is a compatible addition: an older relay answers it as unsupported, and the
inviter then simply sends nothing, as before; an older joiner sees an error code it does
not know and fails the join, which is the right outcome.

Only the device that showed the code answers its join, and it forgets the codes it
showed when it switches, adds or leaves a group: a join for one of them then waits out
its timeout. Letting any of the group's devices answer needs an invite the relay cannot
forge, which is Phase 2 (§4.6).

### 3.2 Check a new epoch's key before installing it (H2)

A new epoch is only accepted if it chains back to the key this device already holds.
The store link (`spec/crypto.md` §7a.2) is exactly that proof: `link[E]` opens with the
store key of epoch `E` and must yield the store key of `E-1`.

- Before installing a key for epoch `E > current`, the client fetches the store links
  (`StoreLinksRequest`, already on the wire), opens `link[E]`, `link[E-1]`, … down to
  `current + 1`, and checks the last one yields its own current store key. On any
  failure, or a missing link, it refuses the key and tells the user the relay offered
  a key it could not verify.
- Server: require `store_link` on **every** rekey. Today it is required only while the
  group holds store items (SPEC §3.3). Every client since the store already sends one,
  so this refuses only pre-store clients, which are already told to update.
- `spec/crypto.md` §7 gains the rule; SPEC §3.3 gains the server requirement. No byte
  layout changes, so this is a revision note, not a new profile.

Two cases have no link to check, and both are refused rather than waved through, because
a hostile relay can fake either one:

- **A relay that does not hand the links over.** One older than v1.2.0 has no
  `StoreLinksRequest`, and v1.2 refuses it with `STORE_DISABLED` while the group's store
  is off — which is the default. The relay is changed to serve links whatever the store
  switch says; against an older one the client refuses every new epoch and says the relay
  needs updating. Everything else keeps working.
- **An epoch made by a client older than v1.2.0** carries no link. Once the relay
  requires one, such a rekey cannot happen; on a relay that does not yet require one, a
  new device refuses that epoch. Its way back is to leave and pair again, which loses
  nothing: it starts empty either way, and it reads the store again from the new epoch.

What it does not stop: a revoked device holds the old key, so a relay working with one
can still forge a link. Phase 2 closes that.

### 3.3 Show fingerprints (H4)

- Devices list (desktop `DevicesPanel`, mobile `DevicesScreen`): each device's
  fingerprint, and this device's own in Settings → About, so the two can be compared.
- The revoke confirmation lists every device that will get the new key, with its
  fingerprint, and tells the user to check them against each device's own screen.

### 3.4 After upgrading

Docs tell users, once every device runs the new version: open Devices, compare the
fingerprints, revoke anything unknown. A relay that already took a key under H1 keeps it
until the next rekey. Phase 1 has no rekey without a revocation; Phase 2 adds one (§4.5).

### 3.5 Phase 1 compatibility

"Old" is a released client or relay without Phase 1. v1.2.0 is the first release whose
relay serves store links and whose clients send one with every rekey.

| Pairing | Result |
|---|---|
| New member invites, old device joins | Works. The member gets the confirmation; an old joiner does not show its fingerprint on the join screen, so the user compares the name only — or opens that device's "show a code" view, which shows the same key's fingerprint. |
| Old member invites, new device joins | Works, unprotected: the old member still wraps without asking. |
| Either direction with an offer | Unchanged; it already confirms. |

| Rekey | Result |
|---|---|
| Rekey by a v1.2+ client, new devices receive it | Works and is checked. |
| Rekey by any client, old devices receive it | Works, unchecked, as today. |
| Rekey by a pre-1.2 client, new relay | Refused with "update this app", as pre-store clients are already told when the store holds items. |
| Rekey by a pre-1.2 client, v1.2 relay | Goes through without a link; new devices refuse that epoch and have to pair again. |
| New clients on a relay without Phase 1 | Pairing, sync and history work. Every new epoch is refused until the relay is updated — on v1.2 only while the group's store is off, which is the default. |

Fingerprints in Devices and in the revoke dialog need both devices updated, since an old
client cannot show them. The Go and TypeScript `Fingerprint` already agree, because the
offer flow compares them across clients.

### 3.6 Phase 1 work, in landing order

Two PRs: the contract change on its own (CLAUDE.md, "Shared contracts"), then everything
else together. Landing the server, both clients and both apps in one PR means `master`
never holds a client whose library asks for a confirmation its app does not show yet.

1. **Spec and proto** — `spec/crypto.md` §7 (a new epoch must chain back through its
   store link, with a revision note), SPEC §3.2 (every join is confirmed, a turned-down
   join is rejected, a join for an offline inviter is held) and §3.3 (every rekey carries
   a link); `PairingJoinReject` and `ERROR_CODE_JOIN_REJECTED` in the schema, with
   `make proto`. No byte layout or vector changes.
2. **Implementation** — after 1 is merged:
   - Server: `store_link` required on every rekey, with a test of the refusal; store
     links served whether or not the group's store is on; `PairingJoinReject`; a join
     for an offline inviter held until it connects.
   - Go and TypeScript clients: `completePairing` split into notice → pending join →
     `Confirm`; invitation matching; epoch verification against store links; fingerprints
     on roster devices. Tests: a notice for an unknown, expired or used token wraps
     nothing; a key for a new epoch with a missing, wrong or forged link is refused; a
     real rekey across one and across two epochs is accepted; the interop test pairs in
     both directions through the new confirmation.
   - Desktop and Android: the join dialog, the joiner's own fingerprint, fingerprints in
     Devices, the revoke dialog and Settings, the refused-key message.
   - Docs site: pairing and devices pages, upgrade notes, a short section on what the
     relay can and cannot do; desktop screenshots retaken.

A release follows 2.

## 4. Phase 2 — authenticated pairing and membership

### 4.1 Crypto additions (`spec/crypto.md` 1.6, additions only)

Following the 1.3 precedent: new strings name new purposes and every container carries
its own version byte, so this stays `tpp-crypto-v1` and every existing vector stays
byte-identical. Below, `lp(x) = u32be(len(x)) || x`, the length prefix `spec/crypto.md`
§2.3 requires for every variable-length value and §5.3 already uses.

- **Authenticated wrap, container version `0x02`.** The RFC 9180 auth-mode shape: the
  wrap key also mixes in a DH between the **sender's device key** and the recipient.
  ```
  shared_e  = X25519(ephemeral_private, recipient_public)
  shared_s  = X25519(sender_private,    recipient_public)
  wrap_info = "tpp/v1/wrap-auth" || ephemeral_public || recipient_public || sender_public
  wrap_key  = HKDF-SHA256(shared_e || shared_s, <empty>, wrap_info, 32)
  wrap_aad  = "tpp/v1/wrap-auth-aad" || u8(0x02) || u64be(E)
  ```
  Still 81 bytes. Only someone holding `sender_private` (or the recipient itself) can
  make a wrap that opens against `sender_public`, so a recipient that learned
  `sender_public` from a trusted place knows who sent the key.
- **Pairing secret.** 16 random bytes generated by the device that shows the code, carried
  in the code and never sent to the relay in the clear. The code already travels out of
  band (QR, or the `#fragment` of a `/pair` link — SPEC §6a), which is the channel the
  relay cannot see. Each side proves it knows the secret, in both pairing directions;
  `code_id` is the pairing token or the offer code:
  ```
  join_proof   = HMAC-SHA256(HKDF(secret, "tpp/v1/pair-join"),
                             lp(code_id) || joiner_public || lp(name))
  accept_proof = HMAC-SHA256(HKDF(secret, "tpp/v1/pair-accept"),
                             lp(code_id) || member_public || wrapped_key)
  ```
  `join_proof` is only needed for an invite: an offer carries the joiner's key itself.
  `accept_proof` is needed in both, because any member may answer an invite (§4.6), so
  the joiner cannot know in advance whose key the wrap will come from.
- **Device certificates.** Proof that a member admitted a device, which the relay cannot
  make without the group key:
  ```
  cert_key[E] = HKDF-SHA256(group_key[E], <empty>, "tpp/v1/device-cert" || u64be(E), 32)
  cert        = HMAC-SHA256(cert_key[E], u64be(E) || device_public || lp(name))
  ```
  It does not cover the device id: the relay assigns that while it handles the very
  request that carries the cert (`CreateGroupRequest`, `PairingOfferAcceptRequest`). The
  public key is what identifies a device; the id is only the relay's handle for it.

  A cert is a symmetric proof, so anyone who held the key of epoch `E` can make one for
  any name and key, a since-revoked device included. That is why a cert alone never
  decides who may send a new epoch's key; the trusted list (§4.3) does.
- **Invite note** (§4.6). What lets any of the group's devices answer a join: the
  inviting device seals the invite, pairing secret included, under a key only members
  hold.
  ```
  note_key[E] = HKDF-SHA256(group_key[E], <empty>, "tpp/v1/invite-note" || u64be(E), 32)
  note_aad    = "tpp/v1/invite-note-aad" || u8(0x01) || u64be(E)
  invite_note = u8(0x01) || nonce[24]
             || XChaCha20-Poly1305(note_key[E], nonce, note_aad,
                                   pair_secret[16] || u64be(expires_unix_ms) || inviter_public[32])
  ```
  Sealed rather than only authenticated, because it carries the pairing secret, which
  the relay must never learn. It does not name the pairing token, which does not exist
  until the relay answers the request carrying the note. The binding comes from
  `join_proof`, made over the token with the secret inside the note: a note moved to
  another pairing fails that check.
- Vectors for all of these, and failure vectors: wrong sender, wrong secret, wrong epoch,
  a proof for another code, a cert with another name, a note paired with another token's
  join.

### 4.2 Wire additions (`/proto`, its own PR)

| Message | Added |
|---|---|
| `PairingCode` | two new members: `invite_v2` (`PairingInviteV2`: server URL, pairing token, `pair_secret`) and `offer_v2` (`PairingOfferV2`: the fields of `PairingOffer` plus `offer_secret`) |
| `PairingStartRequest` | `invite_note` (§4.6), stored with the pairing |
| `PairingJoinRequest`, `PairingJoinNotice` | `join_proof` |
| `PairingJoinNotice` | `invite_note`, so the device that receives the join can check the invite came from one of the group's devices |
| `PairingWrappedKeyUpload`, `PairingOfferAcceptRequest` | `accept_proof`; `device_cert` for the device being admitted; `epoch`, the one the wrap and the cert were made at |
| `PairingComplete` | `sender_device_public_key`, which the relay fills in from its record of the answering device, and `accept_proof` |
| `CreateGroupRequest` | `device_cert` for the first device, at epoch 1 |
| `Device` (roster row) | `cert` |
| `WrappedKey` (in `RekeyRequest`) | `device_cert` for that device at the new epoch |
| `RekeyRequest`, `EpochChanged` | `revoked_device_ids`, a list that may be empty (§4.5). It replaces the single `revoked_device_id`, which stays in the schema, unused at level 2, so that the contract PR builds without touching code. `DeviceRevoked` is still sent once per device. |
| `WrappedKeyAvailable` | `sender_device_public_key`, stored with the waiting key, so a device that was offline learns it too |
| new `PairingJoinSettled` (event) | `pairing_token`: the join was answered or abandoned; the others close their dialog |
| `Capability` | `CAPABILITY_PAIRING_V2 = 1`, advertised in `HelloResponse` by a relay that speaks this phase |

The codes are new members of `PairingCode`, always emitted wrapped, rather than new
fields on `PairingPayload` and `PairingOffer`: that is the rule of SPEC §5.3, and it is
what makes an old app say *this code was made by a newer version* instead of reading the
code and failing later. A Phase 2 app that reads one of the old kinds says the app on the
other device needs updating.

The relay stores certs, proofs and notes as opaque bytes, bounds their size, and hands
them back. It checks nothing about their contents — its checks are not part of the trust
path. It does compare `epoch` with the group's and answers `ERROR_CODE_EPOCH_CONFLICT`
when a rekey came in between, so the member wraps again instead of the joiner getting a
key it cannot open.

Phase 2 is **protocol level 2** (`docs/internal/plans/protocol-compatibility.md`, SPEC
§5.3): it is the "pairing change at level 2" that plan was written for. The relay's
`ProtocolMin` and `ProtocolMax` become 2 and Phase 2 apps send `proto=2`. §4.4 says what
each side does with that.

`POST /<token>`, which creates a group over plain HTTP (`handleTokenPost` in
`server/internal/admin`), is **removed**. It bypasses the protocol level, and no client
uses it: both create groups with `CreateGroupRequest`. `GET /<token>` keeps answering
404. SPEC §3.1 and the docs site's reverse-proxy page are corrected to match.

### 4.3 Client rules

**The trusted list.** Each device keeps, per group, the public key and name of every
device it trusts. It is stored in the keystore next to the group key (`State` in Go,
its twin in TypeScript) and is never taken from the relay. A device gets on it by:

- pairing directly with this one: the member whose `accept_proof` the joiner checked, or
  the joiner a member admitted;
- being ticked in **Verify devices** (§4.5) on this device, or confirmed by fingerprint
  as the sender of a new key (below);
- having a valid cert in the roster at this device's current epoch. This one shows a
  **"New device added: *Tablet*"** notice, with its fingerprint, except for the roster a
  device meets when it first joins.

Installing a new epoch replaces the list with the roster rows whose certs are valid at
that epoch, so a revoked device drops off it. Rows that are new to the list get the
notice.

**Verified groups.** A device also remembers whether its group has been verified: true
when this device created or joined it with a Phase 2 app, carried out **Verify devices**,
or accepted a Phase 2 rekey; false for a group carried over from an older app. The flag
only ever restricts. In an unverified group certs count for nothing, because the relay
may hold the group key (§4.5), and pairing is refused until the group is verified.

- **Member, invite:** shows a dialog and wraps only when the note opens and `join_proof`
  verifies (§4.6), using the authenticated wrap. **The fingerprint stays in the dialog**:
  the proof rules out the relay, and the fingerprint still catches someone else who saw
  the code.
- **Member, offer:** as today, with the name and fingerprint from the code, and the
  authenticated wrap.
- **Joiner, both directions:** checks `accept_proof` against the secret in its code, which
  proves `sender_device_public_key`, then opens the wrap against that key.
- **Roster:** every row's cert is checked under the current epoch's key. A row without
  a valid cert is shown as "not added by any of your devices" with a warning, and is
  **never** wrapped to.
- **Rekey:** wraps only to verified rows, with the authenticated wrap, and issues fresh
  certs at the new epoch (the old ones were made with a key the revoked device holds).
  The relay requires a key for every device that remains, so rows without a valid cert
  are removed in the same rekey, and the confirmation lists them as being removed.
- **New epoch:** the wrap must open against `sender_device_public_key`, the link chain of
  §3.2 must hold, and the relay's roster must hold a row for the sender with a valid cert
  under the new key. Any failure refuses the key, as in Phase 1. Then:

  | Sender | What happens |
  |---|---|
  | On the trusted list | The key is installed, and the device shows "Re-keyed by *Laptop*, removing *Old phone*". Both names come from its own list, not from the relay. |
  | Not on the list | The key is held, not installed, and the device asks: "*Laptop* changed the group key. Does this fingerprint match the one on its screen?" Yes installs it; no keeps the old key. |

  Until the question is answered this device cannot read or write new entries, and says
  so. A key the user declined is not asked about again by itself; it stays available
  under Devices. The question comes up once per device when an existing group is verified
  (§4.5), and afterwards only when the sender joined while this device was away.

  One check covers a device that missed several rekeys. It cannot check certs of the
  epochs in between, whose group keys it never held, and does not need to: the links prove
  the chain, and the list or the user vouches for the sender.
- **No weaker path:** a Phase 2 client never produces or accepts a version-`0x01` wrap, a
  join without a proof, an accept without a proof, or a key for a device without a valid
  cert, whatever the relay reports; the one step that starts without certs is
  **Verify devices**, where the user's ticks stand in for them. Nothing here is for a
  relay to switch off, so there is no "pretend to be old" attack.

### 4.4 Rollout and compatibility

A wire change lands in the server and both clients together (CLAUDE.md, "Shared
contracts"). Every addition is a new protobuf field or message, so nothing crashes on
contact. What decides who may do what is the protocol level of SPEC §5.3: level 1 is
every app before this phase, level 2 is a Phase 2 app.

**The relay, at level 2** — a full break, released with both apps
(`protocol-compatibility.md` §4):
- `ProtocolMin` and `ProtocolMax` both become 2, and `HelloResponse` advertises
  `CAPABILITY_PAIRING_V2`.
- Every level-1 app is refused at the connection with 426 and the `client_outdated`
  body of SPEC §5.3. It cannot pair, and it cannot change keys either: a level-1
  rekey would wrap version-`0x01` keys with no certs, which Phase 2 devices refuse
  (§4.3), and a level-2 rekey wraps keys a level-1 app cannot open. No mix of old and
  new devices keeps working, so everything is updated together, and the 426 makes the
  old apps say so: *the relay needs a newer version of this app*, with
  **Check for updates** on the desktop.

**A Phase 2 app**
- Sends `proto=2` and `HelloRequest` on every socket, as SPEC §5.3 already has it do.
- Pairs and rekeys only when the relay advertises `CAPABILITY_PAIRING_V2`. Without it —
  an old relay, which answers `HelloRequest` as unsupported, or any relay that leaves
  the capability out — both are refused on the device with *the relay needs updating
  to add or remove devices*, naming the operator's website when there is one (SPEC
  §5.3). Sync, history and the store keep working.
- Never falls back (§2). The capability check only makes the failure early and
  readable: a relay that advertises the capability and then misbehaves still fails
  every proof and cert check of §4.3, and a relay that hides it gains nothing but a
  refusal.

| Situation | Result |
|---|---|
| Phase 2 relay, Phase 2 apps | Works, fully checked. |
| Old app, Phase 2 relay | Refused at the connection: *update this app*. Its group and keys are untouched, so once updated it connects as before and picks up a key change it missed the way an offline device does: the wrapped key waits for it, if the device that verified the group ticked it (§4.5), and it asks its user to confirm the sender (§4.3). Apps from before protocol levels cannot read the 426 and show a generic error (Android: *probably revoked*); updating fixes them the same way. |
| Phase 2 app, old relay (or one claiming to be) | No capability: pairing and rekeys are refused on the device with *the relay needs updating*. Sync, history and the store keep working. |
| Phase 2 app and an old app pairing through an old relay | Refused by the Phase 2 side: no capability, and the old app sends no proof anyway. |
| Old code read by a Phase 2 app | Refused: the app on the device showing the code needs updating. |
| New code read by an old app | The old app cannot read the new kind of code (protocol-compatibility §3.6) and says to update; one that predates that says the code is invalid. |

Order for an operator: update the relay and every app together. Protocol levels shipped
in v1.4.0 (2026-11-13); the Phase 2 release should come a while after it, so that few
apps from before them are still in use. Phase 1 shipped on its own in `v1.5.0`.

None of the relay's refusals protect against a hostile relay, which can simply not make
them. They keep an honest deployment consistent and tell people what to update. The
protection is §4.3: the apps have no weaker path to fall back to.

### 4.5 Bringing an existing group in

A group made before Phase 2 has no certs, and — under H1 — the relay may already hold its
key. Certifying the current roster as-is would accept whatever the relay added, so the
first Phase 2 rekey of such a group is also the step that certifies it:

1. On one device, **Devices → Verify devices** (or any revocation) lists every device
   with its fingerprint. All of them are marked as not yet verified.
2. The user compares each one with that device's own screen and ticks it. Rows left
   unticked are removed, and the confirmation says so.
3. The client rekeys with authenticated wraps and certs for the ticked devices only. All
   the unticked ones go in one request, in `revoked_device_ids`; the list is empty when
   every row was ticked. The relay takes exactly one revocation today.
4. Every other device receives the new key from a sender that is not on its trusted list
   yet, because that list starts empty. It asks its user to confirm the sender's
   fingerprint once (§4.3), and is verified from then on.

**Pairing waits for this step.** A cert made in an unverified group proves nothing while
the relay may hold its key, and a device that joined one would start out trusting it. So
adding a device to such a group first opens Verify devices; in a group with one device
that is a single confirmation.

Until then the Devices screen shows a "not verified" banner, and any key the relay took
before is still good. After it, that key is useless.

### 4.6 Any of the group's devices can answer a join

In Phase 1 only the device that showed the code can confirm the join. A phone that
showed it and was then put away holds the join up until it is opened again, even with
the user's desktop online. Phase 2 lets any member answer.

The Phase 1 rule — act only on a join for a code this device showed — exists because a
relay can send a join notice whenever it likes, and an unexpected "X wants to join" is
exactly the dialog people confirm without reading. Any member answering keeps that
property by making the invite itself something the relay cannot forge:

1. **Showing a code.** The inviting device sends `invite_note` (§4.1) with
   `PairingStartRequest`. The relay stores it with the pairing; it cannot open it.
2. **Joining.** The relay sends the join notice, with the note, to **every** device of
   the group that is online. Phase 1's `HoldJoin`, which is per inviting device and is
   emptied when read, becomes a set per group that stays until the pairing is answered or
   expires, so each member that connects meanwhile gets the notice too.
3. **Showing the dialog.** A device shows it only if the note opens under its group key,
   its inviter is on the trusted list (after fetching the roster, if it is not there
   yet), it has not expired, and the joiner's `join_proof` verifies with the pairing secret from the note. A notice
   the relay made up has no note it could seal, so nothing appears.
4. **Answering.** The first `PairingWrappedKeyUpload` or `PairingJoinReject` wins. Both
   are inviter-only today and are opened to every member of the group. The relay settles
   the join in one atomic store operation — check the pairing, its joiner and the epoch;
   store the key, sender and cert, or delete the device record; delete the pairing —
   because today's separate read, write and delete would let two answers both succeed.
   It then pushes `PairingJoinSettled` to the other members, whose dialogs close. A late answer is told the code is gone ("already handled"), as an
   answer to an expired code is today.
5. **Abandoned or expired.** A joiner that gives up (Phase 1's abandon) also causes a
   `PairingJoinSettled`. Expiry does not: a pairing simply times out in Redis and nothing
   runs at that moment, so each dialog closes on its own timer.

What the user sees: they show a code on the phone and put it away; the new device
joins; the "wants to join" dialog appears on their desktop at once, or on whichever
device they open next. The fingerprint check is unchanged, on whichever device answers.

Notes:
- The expiry in a note is on the inviting device's clock and is read on another's. A
  reader allows five minutes of difference, and times its dialog on its own clock from
  the moment the notice arrives, as Phase 1 does. The relay's own token lifetime stays
  the working limit. A device remembers the tokens it has seen answered until their notes
  are past that allowance, so a replayed notice does not bring a dialog back.
- A note is sealed at the epoch the code was shown in. A rekey before the join is
  answered makes it unopenable, so that join is dropped and a new code is needed; the
  same holds for a code shown before the rekey today.
- Only members hold the group key, so only members can answer. The joiner accepts any of
  them, because `accept_proof` shows the answer came from someone who opened the note. A
  revoked device's note key is from an epoch the group has left.
- Group switching on one device does not matter: the join waits for whichever device of
  that group is in front, as with the held joins of Phase 1.

### 4.7 Show the relay address where a code is read

A usability fix, not a security one; it rides along because Phase 2 reworks these screens
anyway. It has no wire or crypto part and could ship earlier on its own.

When the device *without* a group shows the code, its user has to type the relay's
address first: that device does not know it yet. The device that does know it is the one
already in the group, about to scan or paste the code, and it does not say so. The user is
left to remember the address or dig for it. It happens with a phone that scans, and with
a desktop where the code is pasted, such as when pairing two desktops.

On the Android Pairing screen (`PairingScreen.tsx`), under **Or read a code the other
device is showing**:

- The card shows this group's relay address (`client.serverUrl`), selectable and with a
  copy button, above **Scan its code**, introduced by what it is for: *On the other
  device, choose "Show a code" and enter this relay address:*.
- The scanner shows the same address under the viewfinder, because that is where the user
  is when they find that the other device wants one.
- On the desktop, the **Accept a code from a device with no group** card
  (`AcceptOfferPanel` in `PairingPanel.tsx`) shows the same line, address and copy button
  above the field the code is pasted into. The local UI gets the address from the service.
- The text on the joining side (`SetupScreen.tsx` on the phone, `PairingPanel.tsx` on the
  desktop) says where to find it: *It is shown under Pairing on a device that is
  already in the group.*
- In the demo, where no real device can join, the address is left out.

It is the full base URL, scheme included, exactly as the other device's field takes it.

### 4.8 Phase 2 work, in landing order

Two PRs. The first is everything the clients and the relay have to agree on, and changes
no behaviour. The second is everything else in one go, so no build on `master` speaks
only half of the new protocol. The numbered steps are commits, in order.

**PR 1 — contracts and crypto.** Additive: nothing calls it yet, the protocol level stays
1, and `master` keeps working and can be released.

1. **Spec text.** `spec/crypto.md` 1.6: §4.1 here, the trusted list and new-epoch rule of
   §4.3, the roster, joining-device and revoked-device rows of §11.4, and the header,
   which still says 1.4. SPEC §2.1, §3.1 (no `POST /<token>`), §3.2–§3.3 and §5.3 (level
   2, `CAPABILITY_PAIRING_V2`, and the one exception to "a newer app always works with an
   older relay": no pairing or key change without the capability).
2. **Vectors.** The reference generator in `spec/vectors/gen`, the new suites and
   `verify.mjs`. The existing suites stay byte-identical.
3. **Proto.** The messages of §4.2, additions only, with `make proto` and both generated
   trees. `CAPABILITY_PAIRING_V2` exists but no relay advertises it.
4. **Crypto primitives** in `pkg/tppclient/tppcrypto` and `mobile/src/core/crypto`: the
   authenticated wrap, both proofs, certs and the invite note, run against the vectors.
   They belong here rather than in PR 2 because the Go tests fail on a vector suite no
   test runs (`TestVectorCorpusIsFullyCovered`), and because two implementations agreeing
   is the best check on the spec before anything depends on it.

**PR 2 — implementation.** After PR 1 is merged. The commits are for review; the branch
is only expected to work end to end from step 5 on.

1. **Relay storage** (Redis and memory): certs, proofs, notes and the sender of a waiting
   key; a rekey that revokes any number of devices, or none; joins held per group; one
   atomic operation that settles a join (§4.6).
2. **Relay protocol:** the new fields through the handlers, join notices to every member,
   `PairingJoinSettled`, epoch checks on an answer, `ProtocolMin` and `ProtocolMax` 2 and
   the capability (§4.4), `POST /<token>` removed. Tests against Redis, including a
   level-1 connection refused with the 426 body, two members answering one join at once,
   and a join answered on one member while the others are told it is settled.
3. **Go client:** `proto=2`; the trusted list and verified flag in the stored state, where
   state from an older app loads as an empty list and an unverified group; the V2 codes;
   the rules of §4.3 and the capability check, with the version-`0x01` wrap path deleted.
4. **TypeScript client:** the same, plus the Android demo relay
   (`mobile/src/core/demo/relay.ts`) and its simulated device, or the demo stops pairing.
5. **Hostile-relay and interop tests,** for both clients. An old relay, one that leaves
   the capability out, one that advertises it and then forges, and an old peer each make
   pairing and rekeys fail rather than fall back; a key from an unlisted sender is held
   until confirmed; a revoked device with a forged cert under another name is asked about,
   not installed; a device that missed several rekeys catches up; `npm run interop` pairs
   in both directions and rekeys.
6. **Desktop:** Verify devices and the "not verified" banner (§4.5), unverified rows, the
   rekey and "new device added" notices, the sender confirmation, the "relay needs
   updating" message, join dialogs that close when another device answers (§4.6), and the
   relay address (§4.7). A pairing link that opens the app (`internal/applink`) sorts the
   V2 codes into invite and offer like the old ones.
7. **Android:** the same screens, and the relay address in the scanner too.
8. **Docs site:** pairing, devices, security, troubleshooting and upgrade pages, the
   reverse-proxy table, retaken screenshots; the roadmap row.

A Stable release follows PR 2, with the relay and both apps together (§4.4). From the
merge of PR 2 until then, Beta apps cannot pair or change keys on a released relay, and
released apps cannot connect to a `beta` relay, so the release should not wait long. PR 2
is most of the estimate in §6 and is reviewed commit by commit.

## 5. What stays out of scope

- **Withholding.** The relay can still drop entries, keys or pairing messages. It can
  stop the service; it cannot read it.
- **Forks.** A relay working with a revoked device can still give different devices
  different epochs. Phase 2 makes that visible but does not prevent it. A device that has
  not yet received the rekey that removed the revoked one still trusts it: a key sent
  under its own identity installs, with a notice naming it as the sender, and a cert it
  forges for an invented device puts that device on the list, with an unexpected "new
  device added" notice. Asking for a fingerprint on every device whenever one is added
  would close the second; it was judged too much friction for what it buys.
- **A malicious client build.** All of this assumes the apps are the published ones;
  desktop updates are already signature-checked (`internal/update`).
- **A pairing code seen by someone else.** The code is the out-of-band secret; anyone who
  sees it before it is used can race the real device. Codes stay short-lived and
  single-use, as today.

## 6. Size

Estimates from the files involved and from the past plans of similar shape; lines include
tests.

| Phase | PRs | Rough size | Comparable to |
|---|---|---|---|
| 1 | 2 | ~2.5–3k lines, one small wire addition and a few spec rules | Smaller than joiner-emitted pairing |
| 2 | 2 | ~7–10k lines, a crypto spec revision, new vectors, a proto change across server and both clients, and any device answering a join | Joiner-emitted pairing plus most of the persistent store's client work |

Phase 1 was the urgent part: it closes the two holes a relay can use with no user action.
Phase 2 is the full fix, and it means every device must update before a group can be
verified.
