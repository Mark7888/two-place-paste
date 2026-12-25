import { useEffect, useRef, useState } from "react";
import QRCode from "qrcode";
import { api, type Invite, type Offer, type OfferPlan, type Status } from "../api";
import { useExpiry, when } from "../format";
import type { LinkedCode } from "../link";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";

// Pairing on the desktop shows a QR and the same string as copyable text
// (SPEC §7.2: no scanner here). Both QR codes are rendered locally by a bundled
// library — a code carrying a pairing token or an offer must not travel to a
// remote QR service to be drawn.
//
// The panel has two halves because pairing runs in two directions, and which
// one is on screen depends only on whether this device is in a group yet.
//
// Paired, it can invite (show a code a joining device consumes) and it can
// accept (read a code an unpaired device is showing). Accepting is the one that
// needs a dialog: it admits a device to the group and hands it the group key,
// so the service will not do it without a plan, and a plan only exists once
// this component has rendered the name and the fingerprint.
//
// Unpaired, it can show an offer of its own — which is how a desktop with no
// camera pairs from a phone that is already in a group — or take a code from a
// device that is.
export function PairingPanel({
  status,
  onChanged,
  linked,
  onLinkedDone,
}: {
  status: Status | null;
  onChanged: () => void;
  /** The code of the pairing link that opened the app, if one did. */
  linked: LinkedCode | null;
  /** onLinkedDone forgets it: it was used, or the user dismissed it. */
  onLinkedDone: () => void;
}) {
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");

  const guard = async (fn: () => Promise<void>) => {
    setError("");
    setNotice("");
    try {
      await fn();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const inGroup = status?.in_group ?? false;
  // A code of the other kind has no field to go in here; the notice says so.
  const forJoin = linked && linked.kind !== "offer" ? linked.code : "";
  const forAccept = linked && linked.kind !== "invite" ? linked.code : "";

  return (
    <>
      <h1>Pairing</h1>
      <p className="lede">
        {inGroup
          ? "Add another device to this group, in whichever direction has the screen you can read."
          : "This device is not in a group yet. Join one, or create one with a link from the relay’s admin page."}
      </p>

      {error ? (
        <div className="notice error">
          <Icon name="alert" />
          <span>{error}</span>
        </div>
      ) : null}
      {notice ? (
        <div className="notice ok" role="status">
          <Icon name="check" />
          <span>{notice}</span>
        </div>
      ) : null}

      {linked && status ? (
        <LinkedNotice
          usable={(inGroup ? forAccept : forJoin) !== ""}
          inGroup={inGroup}
          multiGroup={status.multi_group ?? false}
          onDismiss={onLinkedDone}
        />
      ) : null}

      {inGroup ? (
        <>
          <InvitePanel guard={guard} setNotice={setNotice} />
          <AcceptOfferPanel
            guard={guard}
            setNotice={setNotice}
            onChanged={onChanged}
            linkedCode={forAccept}
            onAccepted={onLinkedDone}
          />
        </>
      ) : (
        <>
          <ShowOfferPanel guard={guard} setNotice={setNotice} onChanged={onChanged} />
          <JoinPanel
            guard={guard}
            setNotice={setNotice}
            onChanged={onChanged}
            fingerprint={status?.fingerprint ?? ""}
            linkedCode={forJoin}
            onJoined={onLinkedDone}
          />
          <CreateGroupPanel guard={guard} setNotice={setNotice} onChanged={onChanged} />
        </>
      )}
    </>
  );
}

/** LinkedNotice says what the pairing link that opened the app is for, and
 *  what to do when this device cannot use it as it is. */
function LinkedNotice({
  usable,
  inGroup,
  multiGroup,
  onDismiss,
}: {
  usable: boolean;
  inGroup: boolean;
  multiGroup: boolean;
  onDismiss: () => void;
}) {
  const text = usable
    ? inGroup
      ? "The code from the pairing link is filled in below. Press Connect if you opened that link to add a device of yours."
      : "The code from the pairing link is filled in below. Press Join if the link came from a device of yours."
    : inGroup
      ? "That pairing link is for joining a group, and this device is already in one. " +
        (multiGroup
          ? "To join the other group as well, use “Add a group…” in the Groups tab."
          : "To move it to the other group, first use “Leave the group…” in Settings.")
      : "That pairing link is from a device that is not in a group either. Open it on a device that is already in the group.";

  return (
    <div className={`notice ${usable ? "info" : "warn"}`} role="status">
      <Icon name={usable ? "link" : "alert"} />
      <span className="grow">{text}</span>
      <button
        type="button"
        className="icon-button"
        aria-label="Dismiss"
        title="Dismiss"
        onClick={onDismiss}
      >
        <Icon name="close" size={16} />
      </button>
    </div>
  );
}

/** useLinkedCode is a code field's text. A link's code fills it, and scrolls
 *  the field into view: it is halfway down the tab. */
function useLinkedCode(linkedCode: string) {
  const [value, setValue] = useState(linkedCode);
  const field = useRef<HTMLTextAreaElement | null>(null);
  useEffect(() => {
    if (linkedCode) field.current?.scrollIntoView({ block: "center" });
  }, [linkedCode]);
  return { value, setValue, field };
}

type Guard = (fn: () => Promise<void>) => Promise<void>;
type SetNotice = (message: string) => void;

/** copy puts a string on the clipboard, falling back to a hidden selection
 *  where the async API is unavailable. The desktop UI is served over plain
 *  http on 127.0.0.1, which is a secure context — but a packaged build served
 *  any other way would not be, and a copy button that silently does nothing is
 *  worse than none. */
async function copyToClipboard(text: string): Promise<void> {
  if (navigator.clipboard && window.isSecureContext) {
    await navigator.clipboard.writeText(text);
    return;
  }
  const area = document.createElement("textarea");
  area.value = text;
  area.style.position = "fixed";
  area.style.top = "-1000px";
  document.body.appendChild(area);
  area.select();
  const ok = document.execCommand("copy");
  document.body.removeChild(area);
  if (!ok) throw new Error("this browser would not copy");
}

function CopyButton({ value }: { value: string }) {
  const [state, setState] = useState<"idle" | "done" | "failed">("idle");

  useEffect(() => {
    if (state === "idle") return;
    const id = window.setTimeout(() => setState("idle"), 1800);
    return () => window.clearTimeout(id);
  }, [state]);

  return (
    <button
      className="action"
      onClick={() => void copyToClipboard(value).then(() => setState("done"), () => setState("failed"))}
    >
      <Icon name={state === "done" ? "check" : "copy"} size={15} />
      {state === "done" ? "Copied" : state === "failed" ? "Select it" : "Copy"}
    </button>
  );
}

// A QR code rendered on this machine, with the same string underneath it.
// Whichever form the other device can read, it is reading one code.
//
// What it carries is the code wrapped in a link to this group's own relay
// (SPEC §6a), not the bare code: a general-purpose scanner shows a base64url
// string as text and offers nothing to open. The code is in the link's
// fragment, so the relay never receives it.
function Code({ value, expiresAt }: { value: string; expiresAt: string }) {
  const canvas = useRef<HTMLCanvasElement | null>(null);
  const expired = useExpiry(expiresAt);

  useEffect(() => {
    if (canvas.current) {
      void QRCode.toCanvas(canvas.current, value, { width: 220, margin: 1 });
    }
  }, [value]);

  return (
    <div className="stack" style={{ marginTop: "0.9rem", gap: "0.6rem" }}>
      {/*
        An expired code is dimmed rather than removed. Taking it off screen
        would leave the user wondering whether they had ever shown one; leaving
        it live would let them keep presenting a code that can only fail on the
        device that reads it.
      */}
      <div className={`qr-holder${expired ? " expired" : ""}`}>
        <canvas ref={canvas} />
        {expired ? (
          <span className="tag-expired">Expired — show a new code</span>
        ) : (
          <span className="muted small">Expires {when(expiresAt)}.</span>
        )}
      </div>
      <div className="copy-row">
        <code className="value mono">{value}</code>
        <CopyButton value={value} />
      </div>
    </div>
  );
}

// Inviting: this device holds the group key and mints a token for one that does
// not (SPEC §3.2).
function InvitePanel({ guard, setNotice }: { guard: Guard; setNotice: SetNotice }) {
  const [invite, setInvite] = useState<Invite | null>(null);

  return (
    <section className="group">
      <h2>Add a device</h2>
      <div className="card">
        <p className="muted">
          Show this to the joining device. The token is short-lived and pairs exactly one device.
          When the device uses it, this window asks you to check its fingerprint before it gets
          anything.
        </p>
        <button
          className="action primary"
          onClick={() =>
            void guard(async () => {
              setInvite(await api.startPairing());
              setNotice("");
            })
          }
        >
          <Icon name="link" size={16} />
          {invite ? "New invitation" : "Show pairing code"}
        </button>
        {invite ? <Code value={invite.link} expiresAt={invite.expires_at} /> : null}
      </div>
    </section>
  );
}

// Accepting an offer: the other device is showing the code, and this one admits
// it (docs/internal/plans/joiner-emitted-pairing.md).
//
// The confirmation is not a formality here. An invitation a joiner reads wrongly
// costs it a failed pairing; a code this device reads wrongly costs the group its
// key. So the button that admits anything is not rendered at all until the
// service has returned a plan, and the plan carries what the user has to check.
function AcceptOfferPanel({
  guard,
  setNotice,
  onChanged,
  linkedCode,
  onAccepted,
}: {
  guard: Guard;
  setNotice: SetNotice;
  onChanged: () => void;
  linkedCode: string;
  onAccepted: () => void;
}) {
  const { value: code, setValue: setCode, field } = useLinkedCode(linkedCode);
  const [plan, setPlan] = useState<OfferPlan | null>(null);
  const [busy, setBusy] = useState(false);

  return (
    <section className="group">
      <h2>Accept a code from a device with no group</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">
          For a device that cannot read this screen. It shows a code; paste it below.
        </p>
        <textarea
          ref={field}
          className="mono"
          value={code}
          onChange={(e) => {
            setCode(e.target.value);
            setPlan(null);
          }}
          placeholder="tpp pairing code"
        />
        <div className="row">
          {/* Primary once there is something to act on: this is the panel's
              next step, not a secondary alternative to it. */}
          <button
            className={`action${code.trim() ? " primary" : ""}`}
            disabled={!code.trim() || busy}
            onClick={() =>
              void guard(async () => {
                setPlan(await api.prepareAcceptOffer(code.trim()));
              })
            }
          >
            Connect
          </button>
        </div>
      </div>

      <Modal
        open={plan !== null}
        title={plan ? `Add ${plan.device_name} to this group?` : "Add a device"}
        onClose={() => (busy ? undefined : setPlan(null))}
        footer={
          <>
            <button className="action" disabled={busy} onClick={() => setPlan(null)}>
              Cancel
            </button>
            <button
              className="action primary"
              disabled={busy}
              onClick={() =>
                void guard(async () => {
                  if (!plan) return;
                  setBusy(true);
                  try {
                    const device = await api.confirmAcceptOffer(plan.id);
                    setPlan(null);
                    setCode("");
                    onAccepted();
                    setNotice(`${device.name} was added to the group.`);
                    onChanged();
                  } finally {
                    setBusy(false);
                  }
                })
              }
            >
              {busy ? <span className="spinner" /> : null}
              Add {plan?.device_name ?? ""}
            </button>
          </>
        }
      >
        {plan ? (
          <>
            <p>
              Adding it gives it the group key and everything this group copies from now on.
            </p>
            <p className="muted">Check that this fingerprint is the one that device is showing:</p>
            <div className="copy-row">
              <code className="value mono">{plan.fingerprint}</code>
            </div>
          </>
        ) : null}
      </Modal>
    </section>
  );
}

// Showing an offer: this device has no group key, so it cannot mint a pairing
// token — the relay holds an offer for it instead, and a member accepts it.
//
// The relay URL is the one thing the user has to supply in this direction: a
// device with no group has no relay URL either, and the code has to say where
// the offer is held.
function ShowOfferPanel({
  guard,
  setNotice,
  onChanged,
}: {
  guard: Guard;
  setNotice: SetNotice;
  onChanged: () => void;
}) {
  const [serverUrl, setServerUrl] = useState("");
  const [offer, setOffer] = useState<Offer | null>(null);

  return (
    <section className="group">
      <h2>Show a code instead</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">
          If the other device is the one that can scan, this one can show the code. Type the
          relay&apos;s address — this device does not know it yet — and the code will carry it.
        </p>
        <div className="inline-form">
          <label className="field">
            <span className="label">Relay address</span>
            <input
              type="text"
              className="mono"
              value={serverUrl}
              onChange={(e) => setServerUrl(e.target.value)}
              placeholder="https://tpp.example.com"
            />
          </label>
          <button
            className="action primary"
            disabled={!serverUrl.trim()}
            onClick={() =>
              void guard(async () => {
                setOffer(await api.startOffer(serverUrl.trim()));
                setNotice("Scan this from a device that is already in the group, or send it the text.");
              })
            }
          >
            {offer ? "New code" : "Show a code"}
          </button>
          {offer ? (
            <button
              className="action"
              onClick={() =>
                void guard(async () => {
                  await api.cancelOffer();
                  setOffer(null);
                  setNotice("The code was withdrawn.");
                  onChanged();
                })
              }
            >
              Withdraw
            </button>
          ) : null}
        </div>
        {offer ? <Code value={offer.link} expiresAt={offer.expires_at} /> : null}
        {offer ? (
          <p className="muted small">
            The other device will show this device&apos;s name and a fingerprint before it adds
            anything. Check that the fingerprint it shows is the one here — this window updates once
            the pairing goes through.
          </p>
        ) : null}
      </div>
    </section>
  );
}

// Joining with a code a member is showing (SPEC §3.2, the original direction).
//
// The member's user has to confirm this device's fingerprint before it hands
// the key over, so joining waits on a person, not only on the network: the
// fingerprint is shown here for them to compare, and the button says what it
// is waiting for.
function JoinPanel({
  guard,
  setNotice,
  onChanged,
  fingerprint,
  linkedCode,
  onJoined,
}: {
  guard: Guard;
  setNotice: SetNotice;
  onChanged: () => void;
  fingerprint: string;
  linkedCode: string;
  onJoined: () => void;
}) {
  const { value: payload, setValue: setPayload, field } = useLinkedCode(linkedCode);
  const [waiting, setWaiting] = useState(false);
  // The join in flight, so Cancel (or leaving this tab) can give it up: the
  // request is aborted, the service closes its socket to the relay, and the
  // relay forgets the join, so the other device has nothing left to add.
  const inFlight = useRef<AbortController | null>(null);

  useEffect(() => () => inFlight.current?.abort(), []);

  const join = () =>
    void guard(async () => {
      const controller = new AbortController();
      inFlight.current = controller;
      setWaiting(true);
      try {
        await api.joinPairing(payload.trim(), controller.signal);
      } catch (err) {
        if (controller.signal.aborted) {
          setNotice("Joining was cancelled.");
          return;
        }
        throw err;
      } finally {
        inFlight.current = null;
        setWaiting(false);
      }
      setPayload("");
      onJoined();
      setNotice("Paired. This device now holds the group key.");
      onChanged();
    });

  return (
    <section className="group">
      <h2>Join a group</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">Paste the payload shown by a device that is already in the group.</p>
        <textarea
          ref={field}
          className="mono"
          value={payload}
          onChange={(e) => setPayload(e.target.value)}
          placeholder="tpp pairing payload"
          disabled={waiting}
        />
        <div className="row">
          <button className="action primary" disabled={!payload.trim() || waiting} onClick={join}>
            {waiting ? <span className="spinner" /> : null}
            {waiting ? "Waiting for the other device…" : "Join"}
          </button>
          {waiting ? (
            <button className="action" onClick={() => inFlight.current?.abort()}>
              Cancel
            </button>
          ) : null}
        </div>
        {fingerprint ? (
          <>
            <p className="muted small">
              The other device will ask its user to check this device&apos;s fingerprint before it
              hands anything over. This device&apos;s fingerprint is:
            </p>
            <div className="copy-row">
              <code className="value mono">{fingerprint}</code>
            </div>
          </>
        ) : null}
      </div>
    </section>
  );
}

function CreateGroupPanel({
  guard,
  setNotice,
  onChanged,
}: {
  guard: Guard;
  setNotice: SetNotice;
  onChanged: () => void;
}) {
  const [creationUrl, setCreationUrl] = useState("");

  return (
    <section className="group">
      <h2>Create a group</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">
          Paste the creation link from the relay&apos;s admin page. It creates one group and is then
          spent.
        </p>
        <div className="inline-form">
          <label className="field">
            <span className="label">Creation link</span>
            <input
              type="text"
              className="mono"
              value={creationUrl}
              onChange={(e) => setCreationUrl(e.target.value)}
              placeholder="https://relay.example/AbCdEf"
            />
          </label>
          <button
            className="action"
            disabled={!creationUrl.trim()}
            onClick={() =>
              void guard(async () => {
                await api.createGroup(creationUrl.trim());
                setCreationUrl("");
                setNotice("Group created. This device holds the first group key.");
                onChanged();
              })
            }
          >
            Create
          </button>
        </div>
      </div>
    </section>
  );
}
