import { useEffect, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import QRCode from "qrcode";
import { api, knownGroup, type GroupView, type Invite, type Offer, type OfferPlan, type Status } from "../api";
import { useExpiry, when } from "../format";
import type { LinkedCode } from "../link";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";
import { groupLabel } from "./GroupsPanel";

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
  const { t } = useTranslation();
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
      <h1>{t("pairing.title")}</h1>
      <p className="lede">{inGroup ? t("pairing.whyInGroup") : t("pairing.whyNoGroup")}</p>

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
  const { t } = useTranslation();
  const text = usable
    ? inGroup
      ? t("pairing.linked.accept")
      : t("pairing.linked.join")
    : inGroup
      ? multiGroup
        ? t("pairing.linked.alreadyInGroupMulti")
        : t("pairing.linked.alreadyInGroup")
      : t("pairing.linked.noGroup");

  return (
    <div className={`notice ${usable ? "info" : "warn"}`} role="status">
      <Icon name={usable ? "link" : "alert"} />
      <span className="grow">{text}</span>
      <button
        type="button"
        className="icon-button"
        aria-label={t("common.dismiss")}
        title={t("common.dismiss")}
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
  const { t } = useTranslation();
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
      {state === "done" ? t("pairing.copied") : state === "failed" ? t("pairing.selectIt") : t("common.copy")}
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
  const { t } = useTranslation();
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
          <span className="tag-expired">{t("pairing.expired")}</span>
        ) : (
          <span className="muted small">{t("pairing.expires", { when: when(expiresAt) })}</span>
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
  const { t } = useTranslation();
  const [invite, setInvite] = useState<Invite | null>(null);

  return (
    <section className="group">
      <h2>{t("pairing.invite.title")}</h2>
      <div className="card">
        <p className="muted">{t("pairing.invite.why")}</p>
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
          {invite ? t("pairing.invite.again") : t("pairing.invite.show")}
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
  const { t } = useTranslation();
  const { value: code, setValue: setCode, field } = useLinkedCode(linkedCode);
  const [plan, setPlan] = useState<OfferPlan | null>(null);
  const [busy, setBusy] = useState(false);

  return (
    <section className="group">
      <h2>{t("pairing.accept.title")}</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">{t("pairing.accept.why")}</p>
        <textarea
          ref={field}
          className="mono"
          value={code}
          onChange={(e) => {
            setCode(e.target.value);
            setPlan(null);
          }}
          placeholder={t("pairing.accept.placeholder")}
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
            {t("pairing.accept.connect")}
          </button>
        </div>
      </div>

      <Modal
        open={plan !== null}
        title={plan ? t("pairing.accept.confirmTitle", { name: plan.device_name }) : t("pairing.invite.title")}
        onClose={() => (busy ? undefined : setPlan(null))}
        footer={
          <>
            <button className="action" disabled={busy} onClick={() => setPlan(null)}>
              {t("common.cancel")}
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
                    setNotice(t("join.addedNamed", { name: device.name }));
                    onChanged();
                  } finally {
                    setBusy(false);
                  }
                })
              }
            >
              {busy ? <span className="spinner" /> : null}
              {plan ? t("common.addNamed", { name: plan.device_name }) : t("common.add")}
            </button>
          </>
        }
      >
        {plan ? (
          <>
            <p>{t("pairing.accept.confirmWhy")}</p>
            <p className="muted">{t("pairing.accept.check")}</p>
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
  const { t } = useTranslation();
  const [serverUrl, setServerUrl] = useState("");
  const [offer, setOffer] = useState<Offer | null>(null);

  return (
    <section className="group">
      <h2>{t("pairing.offer.title")}</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">{t("pairing.offer.why")}</p>
        <div className="inline-form">
          <label className="field">
            <span className="label">{t("pairing.offer.address")}</span>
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
                setNotice(t("pairing.offer.shown"));
              })
            }
          >
            {offer ? t("pairing.offer.again") : t("pairing.offer.show")}
          </button>
          {offer ? (
            <button
              className="action"
              onClick={() =>
                void guard(async () => {
                  await api.cancelOffer();
                  setOffer(null);
                  setNotice(t("pairing.offer.withdrawn"));
                  onChanged();
                })
              }
            >
              {t("pairing.offer.withdraw")}
            </button>
          ) : null}
        </div>
        {offer ? <Code value={offer.link} expiresAt={offer.expires_at} /> : null}
        {offer ? (
          <p className="muted small">{t("pairing.offer.note")}</p>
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
  const { t } = useTranslation();
  const { value: payload, setValue: setPayload, field } = useLinkedCode(linkedCode);
  const [waiting, setWaiting] = useState(false);
  // The join in flight, so Cancel (or leaving this tab) can give it up: the
  // request is aborted, the service closes its socket to the relay, and the
  // relay forgets the join, so the other device has nothing left to add.
  const inFlight = useRef<AbortController | null>(null);

  useEffect(() => () => inFlight.current?.abort(), []);

  // The group the code is for, when this device already keeps it set aside.
  // Going back to it is what is nearly always wanted; joining again is for a
  // membership that no longer works. There is no "keep both": it would be the
  // same group, with the same key and history, and this device in it twice.
  const [known, setKnown] = useState<GroupView | null>(null);

  const goBack = (group: GroupView) =>
    void guard(async () => {
      setKnown(null);
      await api.switchGroup(group.ref);
      onJoined();
      setNotice(t("pairing.known.switched", { name: groupLabel(group) }));
      onChanged();
    });

  const join = (again = false) =>
    void guard(async () => {
      setKnown(null);
      const controller = new AbortController();
      inFlight.current = controller;
      setWaiting(true);
      try {
        await api.joinPairing(payload.trim(), controller.signal, again);
      } catch (err) {
        if (controller.signal.aborted) {
          setNotice(t("pairing.join.cancelled"));
          return;
        }
        const group = knownGroup(err);
        if (group) {
          setKnown(group);
          return;
        }
        throw err;
      } finally {
        inFlight.current = null;
        setWaiting(false);
      }
      setPayload("");
      onJoined();
      setNotice(t("pairing.join.joined"));
      onChanged();
    });

  return (
    <section className="group">
      <h2>{t("pairing.join.title")}</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">{t("pairing.join.why")}</p>
        <textarea
          ref={field}
          className="mono"
          value={payload}
          onChange={(e) => setPayload(e.target.value)}
          placeholder={t("pairing.join.placeholder")}
          disabled={waiting}
        />
        <div className="row">
          <button className="action primary" disabled={!payload.trim() || waiting} onClick={() => join()}>
            {waiting ? <span className="spinner" /> : null}
            {waiting ? t("pairing.join.waiting") : t("pairing.join.join")}
          </button>
          {waiting ? (
            <button className="action" onClick={() => inFlight.current?.abort()}>
              {t("common.cancel")}
            </button>
          ) : null}
        </div>
        {fingerprint ? (
          <>
            <p className="muted small">{t("pairing.join.fingerprint")}</p>
            <div className="copy-row">
              <code className="value mono">{fingerprint}</code>
            </div>
          </>
        ) : null}
      </div>

      <Modal
        open={known !== null}
        title={known ? t("pairing.known.title", { name: groupLabel(known) }) : t("pairing.join.title")}
        onClose={() => setKnown(null)}
        footer={
          <>
            <button className="action" onClick={() => setKnown(null)}>
              {t("common.cancel")}
            </button>
            <button className="action" onClick={() => join(true)}>
              {t("pairing.known.replace")}
            </button>
            <button className="action primary" onClick={() => (known ? goBack(known) : undefined)}>
              {t("pairing.known.switch")}
            </button>
          </>
        }
      >
        <p>{t("pairing.known.why")}</p>
        <p className="muted">{t("pairing.known.replaceWhy")}</p>
      </Modal>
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
  const { t } = useTranslation();
  const [creationUrl, setCreationUrl] = useState("");

  return (
    <section className="group">
      <h2>{t("pairing.create.title")}</h2>
      <div className="card stack" style={{ gap: "0.7rem" }}>
        <p className="muted">{t("pairing.create.why")}</p>
        <div className="inline-form">
          <label className="field">
            <span className="label">{t("pairing.create.link")}</span>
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
                setNotice(t("pairing.create.created"));
                onChanged();
              })
            }
          >
            {t("pairing.create.create")}
          </button>
        </div>
      </div>
    </section>
  );
}
