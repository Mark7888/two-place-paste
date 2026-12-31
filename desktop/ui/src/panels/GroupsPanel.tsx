import { t as translate } from "i18next";
import { useCallback, useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { api, type GroupView, type GroupsView, type ServiceEvent } from "../api";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";

/** Events after which the list may have changed. */
const groupEvents = new Set(["groups", "connected", "group_name", "revoked", "group_deleted"]);

/** groupLabel is what a group is called on screen: its name, or its relay when the admin gave it none. */
export function groupLabel(g: GroupView): string {
  return g.name || g.server_url || translate("groups.unnamed");
}

/**
 * Groups: the groups this device keeps, one in use and the others set aside
 * (/spec/crypto.md §10.1). Only shown while "Keep several groups" is on.
 *
 * Switching is the app closing and starting again with the other group, so
 * nothing here needs to know what the other panels show: the service resets,
 * pushes an event, and every panel reloads.
 */
export function GroupsPanel({
  lastEvent,
  onChanged,
  onAdded,
}: {
  lastEvent: ServiceEvent | null;
  onChanged: () => void;
  /** onAdded opens Pairing once the group in use is set aside. */
  onAdded: () => void;
}) {
  const { t } = useTranslation();
  const [groups, setGroups] = useState<GroupsView | null>(null);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState("");
  const [adding, setAdding] = useState(false);
  const [switching, setSwitching] = useState<GroupView | null>(null);
  const [removing, setRemoving] = useState<GroupView | null>(null);

  const load = useCallback(async () => {
    try {
      setGroups(await api.groups());
      setError("");
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (lastEvent && groupEvents.has(lastEvent.kind)) void load();
  }, [lastEvent, load]);

  const run = async (what: string, op: () => Promise<GroupsView>): Promise<boolean> => {
    setError("");
    setBusy(what);
    try {
      setGroups(await op());
      onChanged();
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    } finally {
      setBusy("");
    }
  };

  const active = groups?.active ?? null;
  const dead = active?.dead === true;

  const switchTo = async (g: GroupView) => {
    if (await run(g.ref, () => api.switchGroup(g.ref))) setSwitching(null);
  };

  // A dead group is about to be thrown away, so that is asked first; a
  // working one is only set aside, and switching back costs nothing.
  const askSwitch = (g: GroupView) => {
    if (dead) setSwitching(g);
    else void switchTo(g);
  };

  const add = async () => {
    if (await run("add", () => api.addGroup())) {
      setAdding(false);
      onAdded();
    }
  };

  const remove = async () => {
    if (!removing) return;
    const ref = removing.ref;
    if (await run(ref, () => api.removeGroup(ref))) setRemoving(null);
  };

  return (
    <>
      <h1>{t("groups.title")}</h1>
      <p className="lede">{t("groups.why")}</p>

      {error ? (
        <div className="notice error">
          <Icon name="alert" />
          <span>{error}</span>
        </div>
      ) : null}

      {!groups ? (
        error ? null : (
          <div className="row">
            <span className="spinner" />
            <span className="muted">{t("common.loading")}</span>
          </div>
        )
      ) : (
        <>
          <section className="group">
            <h2>{t("groups.inUse")}</h2>
            {active ? (
              <div className="list">
                <div className="item">
                  <div className="body">
                    <div className="title">{groupLabel(active)}</div>
                    <div className="muted small mono">{active.server_url}</div>
                  </div>
                  <div className="actions">
                    <span className={`pill ${dead ? "off" : "on"}`}>
                      <span className="dot" />
                      {dead ? t("groups.stateDead") : t("groups.stateInUse")}
                    </span>
                  </div>
                </div>
              </div>
            ) : (
              <div className="empty">{t("groups.noneInUse")}</div>
            )}
            {dead ? (
              <div className="notice warn" style={{ marginTop: "0.75rem" }}>
                <Icon name="alert" />
                <span>{t("groups.dead")}</span>
              </div>
            ) : null}
          </section>

          <section className="group">
            <h2>{t("groups.setAside")}</h2>
            {groups.parked.length === 0 ? (
              <div className="empty">{t("groups.noneSetAside")}</div>
            ) : (
              <div className="list">
                {groups.parked.map((g) => (
                  <div className="item" key={g.ref}>
                    <div className="body">
                      <div className="title">{groupLabel(g)}</div>
                      <div className="muted small mono">{g.server_url}</div>
                    </div>
                    <div className="actions">
                      <button
                        type="button"
                        className="action small"
                        disabled={busy !== ""}
                        onClick={() => askSwitch(g)}
                      >
                        {busy === g.ref ? <span className="spinner" /> : <Icon name="sync" size={15} />}
                        {busy === g.ref ? t("groups.switching") : t("groups.switch")}
                      </button>
                      <button
                        type="button"
                        className="action small danger"
                        disabled={busy !== ""}
                        onClick={() => setRemoving(g)}
                      >
                        <Icon name="trash" size={15} />
                        {t("groups.remove")}
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            )}
            <div className="row" style={{ marginTop: "0.9rem" }}>
              <button
                type="button"
                className="action"
                disabled={busy !== ""}
                onClick={() => setAdding(true)}
              >
                <Icon name="plus" size={15} />
                {t("groups.add")}
              </button>
            </div>
          </section>
        </>
      )}

      <Modal
        open={adding}
        title={t("groups.addDialog.title")}
        onClose={() => (busy ? undefined : setAdding(false))}
        footer={
          <>
            <button className="action" disabled={busy !== ""} onClick={() => setAdding(false)}>
              {t("common.cancel")}
            </button>
            <button className="action primary" disabled={busy !== ""} onClick={() => void add()}>
              {busy === "add" ? <span className="spinner" /> : <Icon name="plus" size={15} />}
              {busy === "add" ? t("groups.addDialog.busy") : t("groups.addDialog.confirm")}
            </button>
          </>
        }
      >
        {active && !dead ? (
          <p>
            <Trans
              i18nKey="groups.addDialog.setAside"
              components={{ name: <strong>{groupLabel(active)}</strong> }}
            />
          </p>
        ) : active ? (
          <p>
            <Trans
              i18nKey="groups.addDialog.dead"
              components={{ name: <strong>{groupLabel(active)}</strong> }}
            />
          </p>
        ) : null}
        <p>{t("groups.addDialog.next")}</p>
      </Modal>

      <Modal
        open={switching !== null}
        title={switching ? t("groups.switchDialog.title", { name: groupLabel(switching) }) : t("groups.switch")}
        onClose={() => (busy ? undefined : setSwitching(null))}
        footer={
          <>
            <button className="action" disabled={busy !== ""} onClick={() => setSwitching(null)}>
              {t("common.cancel")}
            </button>
            <button
              className="action solid-danger"
              disabled={busy !== ""}
              onClick={() => (switching ? void switchTo(switching) : undefined)}
            >
              {busy ? <span className="spinner" /> : <Icon name="sync" size={15} />}
              {busy ? t("groups.switching") : t("groups.switchDialog.confirm")}
            </button>
          </>
        }
      >
        {active ? (
          <p>
            <Trans
              i18nKey="groups.switchDialog.dead"
              components={{ name: <strong>{groupLabel(active)}</strong> }}
            />
          </p>
        ) : null}
      </Modal>

      <Modal
        open={removing !== null}
        title={removing ? t("groups.removeDialog.title", { name: groupLabel(removing) }) : t("common.remove")}
        onClose={() => (busy ? undefined : setRemoving(null))}
        footer={
          <>
            <button className="action" disabled={busy !== ""} onClick={() => setRemoving(null)}>
              {t("common.cancel")}
            </button>
            <button className="action solid-danger" disabled={busy !== ""} onClick={() => void remove()}>
              {busy ? <span className="spinner" /> : <Icon name="trash" size={15} />}
              {busy ? t("groups.removeDialog.busy") : t("groups.removeDialog.confirm")}
            </button>
          </>
        }
      >
        <p>{t("groups.removeDialog.body")}</p>
        <p className="muted">{t("groups.removeDialog.note")}</p>
      </Modal>
    </>
  );
}
