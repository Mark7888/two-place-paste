import { useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type RevokePlan } from "../api";
import { Icon } from "./Icon";
import { RevokeDialog } from "./RevokeDialog";

/**
 * The notice that this device is in its group twice, over every tab.
 *
 * It paired again into a group it had set aside, so the relay lists its old
 * device next to the new one, and nothing uses the old one any more. Taking it
 * off the list is a revocation, which re-keys the group, so it is offered here
 * and confirmed by the user like any other (SPEC §3.3 step 2). Dismissing the
 * notice hides it until the page is opened again; Devices still marks the
 * entry.
 */
export function ReplacedDeviceNotice({ deviceId, onChanged }: { deviceId: string; onChanged: () => void }) {
  const { t } = useTranslation();
  const [plan, setPlan] = useState<RevokePlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [dismissed, setDismissed] = useState("");

  const run = async (op: () => Promise<void>) => {
    setBusy(true);
    setError("");
    try {
      await op();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  if (dismissed === deviceId) return null;

  return (
    <>
      <div className="notice warn" role="status">
        <Icon name="alert" />
        <span className="grow">{error && !plan ? error : t("replaced.why")}</span>
        <button
          type="button"
          className="action quiet"
          disabled={busy}
          onClick={() => void run(async () => setPlan(await api.prepareRevoke(deviceId)))}
        >
          {t("replaced.remove")}
        </button>
        <button
          type="button"
          className="icon-button"
          aria-label={t("common.dismiss")}
          title={t("common.dismiss")}
          onClick={() => setDismissed(deviceId)}
        >
          <Icon name="close" size={16} />
        </button>
      </div>
      <RevokeDialog
        plan={plan}
        busy={busy}
        error={error}
        onClose={() => {
          setPlan(null);
          setError("");
        }}
        onConfirm={() =>
          void run(async () => {
            if (!plan) return;
            await api.confirmRevoke(plan.id);
            setPlan(null);
            onChanged();
          })
        }
      />
    </>
  );
}
