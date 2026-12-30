/**
 * The question a device asking to join puts to this one (SPEC §3.2 step 4).
 *
 * The joining device's public key reached this device through the relay, so
 * a relay that wanted the group key could have put its own in its place. The
 * fingerprint is what catches that: the user compares it with what the joining
 * device shows, and only then does this device hand anything over.
 *
 * It lives at the top of the app rather than in the Pairing panel because the
 * request arrives whenever the other device gets round to it, and the user may
 * have moved on to another tab by then.
 */

import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type JoinPlan } from "../api";
import { Modal } from "./Modal";

export function JoinRequestDialog({
  request,
  onDone,
  onError,
}: {
  request: JoinPlan | null;
  onDone: (message: string) => void;
  onError: (message: string) => void;
}) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);

  const answer = async (confirm: boolean) => {
    if (!request) return;
    setBusy(true);
    try {
      if (confirm) {
        const device = await api.confirmJoin(request.id);
        onDone(device.name ? t("join.addedNamed", { name: device.name }) : t("join.added"));
      } else {
        await api.rejectJoin(request.id);
        onDone(t("join.rejected"));
      }
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  const name = request?.device_name;
  return (
    <Modal
      open={request !== null}
      title={name ? t("join.titleNamed", { name }) : t("join.title")}
      // Closing without an answer is not an answer: the request stays until
      // the user picks one, or the code it came from expires.
      dismissable={false}
      onClose={() => undefined}
      footer={
        <>
          <button className="action" disabled={busy} onClick={() => void answer(false)}>
            {t("join.reject")}
          </button>
          <button className="action primary" disabled={busy} onClick={() => void answer(true)}>
            {busy ? <span className="spinner" /> : null}
            {name ? t("common.addNamed", { name }) : t("common.add")}
          </button>
        </>
      }
    >
      {request ? (
        <>
          <p>{t("join.why")}</p>
          <p className="muted">{t("join.check")}</p>
          <div className="copy-row">
            <code className="value mono">{request.fingerprint}</code>
          </div>
        </>
      ) : null}
    </Modal>
  );
}
