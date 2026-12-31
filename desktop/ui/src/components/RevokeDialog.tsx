import { Trans, useTranslation } from "react-i18next";
import type { RevokePlan } from "../api";
import { Icon } from "./Icon";
import { Modal } from "./Modal";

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
export function RevokeDialog({
  plan,
  busy,
  error = "",
  onClose,
  onConfirm,
}: {
  plan: RevokePlan | null;
  busy: boolean;
  /** error is shown in the dialog, for a caller with nowhere behind it to show one. */
  error?: string;
  onClose: () => void;
  onConfirm: () => void;
}) {
  const { t } = useTranslation();
  return (
    <Modal
      open={plan !== null}
      title={plan ? t("devices.revokeTitle", { name: plan.target.name }) : t("devices.revoke")}
      onClose={() => (busy ? undefined : onClose())}
      footer={
        <>
          <button className="action" disabled={busy} onClick={onClose}>
            {t("common.cancel")}
          </button>
          <button className="action solid-danger" disabled={busy} onClick={onConfirm}>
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
          {error ? (
            <div className="notice error">
              <Icon name="alert" />
              <span>{error}</span>
            </div>
          ) : null}
        </>
      ) : null}
    </Modal>
  );
}
