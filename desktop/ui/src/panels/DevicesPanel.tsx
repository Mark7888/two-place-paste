import { useCallback, useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type RevokePlan, type RosterView } from "../api";
import { relative, useNow, when } from "../format";
import { Icon } from "../components/Icon";
import { RevokeDialog } from "../components/RevokeDialog";

// The devices that hold this group's key, and the way to remove one: a plan
// from the service, confirmed in RevokeDialog.
export function DevicesPanel({
  inGroup,
  replacedId,
  onChanged,
}: {
  inGroup: boolean;
  /** replacedId is this device's old entry in the group, if it still has one. */
  replacedId?: string;
  onChanged: () => void;
}) {
  const { t } = useTranslation();
  const [roster, setRoster] = useState<RosterView | null>(null);
  const [plan, setPlan] = useState<RevokePlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useNow();

  const load = useCallback(async () => {
    if (!inGroup) return;
    setError("");
    try {
      setRoster(await api.devices());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [inGroup]);

  useEffect(() => {
    void load();
  }, [load]);

  const prepare = async (deviceId: string) => {
    setError("");
    try {
      setPlan(await api.prepareRevoke(deviceId));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const confirm = async () => {
    if (!plan) return;
    setBusy(true);
    try {
      setRoster(await api.confirmRevoke(plan.id));
      setPlan(null);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  if (!inGroup) {
    return (
      <>
        <h1>{t("devices.title")}</h1>
        <div className="empty">{t("common.notInGroup")}</div>
      </>
    );
  }

  return (
    <>
      <h1>{t("devices.title")}</h1>
      <p className="lede">{t("devices.why")}</p>

      <div className="group-head">
        <h2>{roster ? t("devices.inGroupEpoch", { epoch: roster.epoch }) : t("devices.inGroup")}</h2>
        <button className="action small" onClick={() => void load()}>
          <Icon name="refresh" size={15} />
          {t("common.refresh")}
        </button>
      </div>

      {error ? (
        <div className="notice error">
          <Icon name="alert" />
          <span>{error}</span>
        </div>
      ) : null}

      {!roster ? (
        <div className="row">
          <span className="spinner" />
          <span className="muted">{t("devices.loading")}</span>
        </div>
      ) : (
        <div className="list">
          {roster.devices.map((d) => (
            <div className="item" key={d.id}>
              <div className="body">
                <div className="title">
                  {d.name}
                  {d.this ? <span className="muted small"> · {t("common.thisDevice")}</span> : null}
                  {d.id === replacedId ? (
                    <span className="muted small"> · {t("devices.oldEntry")}</span>
                  ) : null}
                </div>
                <div className="muted small">
                  {t("devices.seen", { added: when(d.created_at), seen: relative(d.last_seen) })}
                </div>
                <div className="muted small mono" title={t("common.fingerprint")}>
                  {d.fingerprint}
                </div>
              </div>
              <div className="actions">
                {d.this ? null : (
                  <button className="action small danger" onClick={() => void prepare(d.id)}>
                    <Icon name="trash" size={15} />
                    {t("devices.revoke")}
                  </button>
                )}
              </div>
            </div>
          ))}
        </div>
      )}

      <RevokeDialog plan={plan} busy={busy} onClose={() => setPlan(null)} onConfirm={() => void confirm()} />
    </>
  );
}
