import { useCallback, useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import type { Lists } from "../lists";
import { api, type RevokePlan, type RosterView } from "../api";
import { relative, useNow, when } from "../format";
import { Icon } from "../components/Icon";
import { DevicesSkeleton } from "../components/Skeleton";
import { Modal } from "../components/Modal";

// The revocation dialog of SPEC §3.3 step 2.
//
// Confirming requires a plan, and a plan only exists once the service has
// fetched the roster and this component has rendered the devices it names. The
// button below is therefore not merely disabled until the roster loads: there
// is nothing to confirm with until it does. It is a real modal now rather than
// a panel that appeared below the table — the previous one could be scrolled
// off screen while it was the only thing waiting for an answer.
//
// Every device carries its fingerprint. The new key is wrapped to the public
// keys the relay lists, and a name is whatever the relay says it is, so the
// fingerprint is the one thing the user can check against the device itself.
export function DevicesPanel({
  lists,
  inGroup,
  onChanged,
}: {
  /** What the group's tabs last showed. */
  lists: Lists;
  /** null until the first status says. */
  inGroup: boolean | null;
  onChanged: () => void;
}) {
  const { t } = useTranslation();
  const [roster, setRoster] = useState<RosterView | null>(lists.devices ?? null);
  const [plan, setPlan] = useState<RevokePlan | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useNow();

  const load = useCallback(async () => {
    if (!inGroup) return;
    setError("");
    try {
      const roster = await api.devices();
      setRoster(roster);
      lists.devices = roster;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, [inGroup, lists]);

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
      const roster = await api.confirmRevoke(plan.id);
      setRoster(roster);
      lists.devices = roster;
      setPlan(null);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  if (inGroup === false) {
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
        error ? null : <DevicesSkeleton label={t("devices.loading")} />
      ) : (
        <div className="list">
          {roster.devices.map((d) => (
            <div className="item" key={d.id}>
              <div className="body">
                <div className="title">
                  {d.name}
                  {d.this ? <span className="muted small"> · {t("common.thisDevice")}</span> : null}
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

      <Modal
        open={plan !== null}
        title={plan ? t("devices.revokeTitle", { name: plan.target.name }) : t("devices.revoke")}
        onClose={() => (busy ? undefined : setPlan(null))}
        footer={
          <>
            <button className="action" disabled={busy} onClick={() => setPlan(null)}>
              {t("common.cancel")}
            </button>
            <button className="action solid-danger" disabled={busy} onClick={() => void confirm()}>
              {busy ? <span className="spinner" /> : <Icon name="trash" size={15} />}
              {busy
                ? t("devices.revoking")
                : plan
                  ? t("devices.revokeNamed", { name: plan.target.name })
                  : t("devices.revoke")}
            </button>
          </>
        }
      >
        {plan ? (
          <>
            <p>
              <Trans
                i18nKey="devices.revokeWhy"
                components={{ name: <strong>{plan.target.name}</strong> }}
              />
            </p>
            <h3 style={{ margin: "1rem 0 0.4rem" }}>{t("devices.keepAccess")}</h3>
            <p className="muted small">{t("devices.keepAccessWhy")}</p>
            <div className="list">
              {plan.remaining.map((d) => (
                <div className="item" key={d.id}>
                  <div className="body">
                    <div className="title">
                      {d.name}
                      {d.this ? <span className="muted small"> · {t("common.thisDevice")}</span> : null}
                    </div>
                    <div className="muted small mono">{d.fingerprint}</div>
                  </div>
                </div>
              ))}
            </div>
            <p className="muted small" style={{ marginTop: "0.9rem" }}>
              {t("devices.revokeNote")}
            </p>
          </>
        ) : null}
      </Modal>
    </>
  );
}
