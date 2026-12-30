import { useEffect, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type ServiceEvent, type SettingsView, type Status } from "../api";
import { languages, setLanguage } from "../i18n";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";
import { FilterEditor } from "./FilterEditor";
import { UpdatesSection } from "./UpdatesSection";

/**
 * Settings.
 *
 * Every switch used to carry a paragraph, and every group of two fields its own
 * border, so the screen read as a stack of leaflets. The rule here: a control
 * gets one line saying what it does, the group gets a heading, and anything
 * longer than that belongs where the consequence is — the leave dialog spells
 * out what leaving does, because that is where the user is deciding.
 */
export function SettingsPanel({
  status,
  onChanged,
  lastEvent,
  onRunSetup,
}: {
  status: Status | null;
  onChanged: () => void;
  lastEvent: ServiceEvent | null;
  /** onRunSetup opens the first-run setup again. */
  onRunSetup: () => void;
}) {
  const { t } = useTranslation();
  const [settings, setSettings] = useState<SettingsView | null>(null);
  const [port, setPort] = useState("");
  const [name, setName] = useState("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [confirmingLeave, setConfirmingLeave] = useState(false);
  const [leaving, setLeaving] = useState(false);
  const [editingFilters, setEditingFilters] = useState(false);

  useEffect(() => {
    void (async () => {
      try {
        const s = await api.settings();
        setSettings(s);
        setPort(s.port ? String(s.port) : "");
        setName(s.device_name);
      } catch (err) {
        setError(err instanceof Error ? err.message : String(err));
      }
    })();
  }, []);

  // Opened from the tray's "Check for updates…": bring that section into view.
  useEffect(() => {
    if (settings && window.location.hash === "#updates") {
      document.getElementById("updates")?.scrollIntoView();
    }
  }, [settings]);

  const patch = async (body: Parameters<typeof api.updateSettings>[0]): Promise<boolean> => {
    setError("");
    setNotice("");
    try {
      const s = await api.updateSettings(body);
      setSettings(s);
      setPort(s.port ? String(s.port) : "");
      setName(s.device_name);
      setNotice(s.restart_required ? t("settings.savedPort") : t("common.saved"));
      return true;
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return false;
    }
  };

  // The catalog is loaded first: with none, the app stays as it is and nothing
  // is saved that it could not show.
  const pickLanguage = async (tag: string) => {
    const before = settings?.language;
    try {
      await setLanguage(tag);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
      return;
    }
    if (!(await patch({ language: tag })) && before) void setLanguage(before).catch(() => undefined);
  };

  // Turning it off hides the Groups tab and nothing else: the group in use
  // stays in use, and the ones set aside keep their keys.
  const toggleMultiGroup = async (on: boolean) => {
    if (await patch({ multi_group: on })) {
      setNotice(on ? t("settings.savedMultiGroupOn") : t("settings.savedMultiGroupOff"));
    }
  };

  // Leaving is two steps, not one, and the second spells out what does and does
  // not happen: the keys go from this machine, and nothing at all is removed
  // from the relay, which still lists this device until another one revokes it
  // (SPEC §3.3).
  const leave = async () => {
    setError("");
    setNotice("");
    setLeaving(true);
    try {
      await api.forgetGroup();
      setConfirmingLeave(false);
      setNotice(t("settings.left"));
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setLeaving(false);
    }
  };

  if (!settings) {
    return (
      <>
        <h1>{t("settings.title")}</h1>
        {error ? (
          <div className="notice error">
            <Icon name="alert" />
            <span>{error}</span>
          </div>
        ) : (
          <div className="row">
            <span className="spinner" />
            <span className="muted">{t("common.loading")}</span>
          </div>
        )}
      </>
    );
  }

  return (
    <>
      <h1>{t("settings.title")}</h1>
      <p className="lede">{t("settings.why")}</p>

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

      {languages().length > 1 ? (
        <section className="group">
          <h2>{t("language.label")}</h2>
          <div className="card stack" style={{ gap: "1rem" }}>
            <div className="inline-form">
              <select
                aria-label={t("language.label")}
                value={settings.language}
                onChange={(e) => void pickLanguage(e.target.value)}
              >
                {languages().map((l) => (
                  <option key={l.tag} value={l.tag} lang={l.tag}>
                    {l.name}
                  </option>
                ))}
              </select>
            </div>
            <p className="muted small">{t("language.settingsWhy")}</p>
          </div>
        </section>
      ) : null}

      <section className="group">
        <h2>{t("settings.behaviour.title")}</h2>
        <div className="list">
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.auto_watch}
              disabled={!settings.clipboard_supported}
              onChange={(e) => void patch({ auto_watch: e.target.checked })}
            />
            <span className="text">
              <strong>{t("settings.behaviour.watch")}</strong>
              <span className="why">
                {settings.clipboard_supported
                  ? t("settings.behaviour.watchWhy")
                  : t("common.noClipboard")}
              </span>
            </span>
          </label>
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.auto_apply}
              disabled={!settings.clipboard_supported}
              onChange={(e) => void patch({ auto_apply: e.target.checked })}
            />
            <span className="text">
              <strong>{t("settings.behaviour.apply")}</strong>
              <span className="why">
                {settings.clipboard_supported
                  ? t("settings.behaviour.applyWhy")
                  : t("common.noClipboard")}
              </span>
            </span>
          </label>
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.multi_group}
              onChange={(e) => void toggleMultiGroup(e.target.checked)}
            />
            <span className="text">
              <strong>{t("settings.behaviour.multiGroup")}</strong>
              <span className="why">{t("settings.behaviour.multiGroupWhy")}</span>
            </span>
          </label>
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.autostart}
              disabled={!settings.autostart_supported}
              onChange={(e) => void patch({ autostart: e.target.checked })}
            />
            <span className="text">
              <strong>{t("settings.behaviour.autostart")}</strong>
              <span className="why">
                {settings.autostart_supported
                  ? t("settings.behaviour.autostartWhy")
                  : t("settings.behaviour.autostartUnsupported")}
              </span>
            </span>
          </label>
        </div>
      </section>

      <section className="group">
        <h2>{t("settings.limits.title")}</h2>
        <div className="card stack" style={{ gap: "1rem" }}>
          <LimitField
            label={t("settings.limits.upload")}
            bytes={settings.auto_upload_max_bytes}
            onSave={(b) => patch({ auto_upload_max_bytes: b })}
          />
          <LimitField
            label={t("settings.limits.download")}
            bytes={settings.auto_download_max_bytes}
            onSave={(b) => patch({ auto_download_max_bytes: b })}
          />
          <p className="muted small">{t("settings.limits.why")}</p>
        </div>
      </section>

      <section className="group">
        <h2>{t("settings.sensitive.title")}</h2>
        <div className="list">
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.detect_sensitive}
              onChange={(e) => void patch({ detect_sensitive: e.target.checked })}
            />
            <span className="text">
              <strong>{t("settings.sensitive.detect")}</strong>
              <span className="why">{t("settings.sensitive.detectWhy")}</span>
            </span>
          </label>
          <div className="item">
            <div className="body">
              <div className="title">{t("settings.sensitive.filters")}</div>
              <div className="muted small">
                {t("settings.sensitive.summary", {
                  custom: settings.filters.length,
                  customOn: settings.filters.filter((f) => f.enabled).length,
                  builtin: settings.detectors.length,
                  builtinOn: settings.detectors.filter((d) => d.enabled).length,
                })}
              </div>
            </div>
            <div className="actions">
              <button className="action" onClick={() => setEditingFilters(true)}>
                {t("settings.sensitive.edit")}
              </button>
            </div>
          </div>
        </div>
      </section>

      <section className="group">
        <h2>{t("settings.device.title")}</h2>
        <div className="card stack" style={{ gap: "1rem" }}>
          <div className="inline-form">
            <label className="field">
              <span className="label">{t("common.name")}</span>
              <input type="text" value={name} onChange={(e) => setName(e.target.value)} />
            </label>
            <button
              className="action"
              disabled={name.trim() === "" || name === settings.device_name}
              onClick={() => void patch({ device_name: name.trim() })}
            >
              {t("common.save")}
            </button>
          </div>
          <p className="muted small">{t("settings.device.nameWhy")}</p>

          <div className="inline-form">
            <label className="field" style={{ maxWidth: "12rem" }}>
              <span className="label">{t("settings.device.port")}</span>
              <input
                type="text"
                inputMode="numeric"
                value={port}
                placeholder="47821"
                onChange={(e) => setPort(e.target.value.replace(/[^0-9]/g, ""))}
              />
            </label>
            <button
              className="action"
              onClick={() => void patch({ port: port === "" ? 0 : Number(port) })}
            >
              {t("common.save")}
            </button>
          </div>
          <p className="muted small">
            {t("settings.device.portWhy", { port: settings.listen_port })}
          </p>
          {settings.restart_required ? (
            <div className="notice warn">
              <Icon name="alert" />
              <span>{t("settings.device.restart", { port: settings.port })}</span>
            </div>
          ) : null}

          {status ? (
            <dl className="facts">
              <dt>{t("common.keysStoredIn")}</dt>
              <dd>{status.keystore}</dd>
              {status.fingerprint ? (
                <>
                  {/* What another device's join or revoke dialog shows for
                      this one, so the user can compare the two. */}
                  <dt>{t("common.fingerprint")}</dt>
                  <dd className="mono">{status.fingerprint}</dd>
                </>
              ) : null}
            </dl>
          ) : null}

          <div className="row">
            <button type="button" className="action" onClick={onRunSetup}>
              {t("settings.device.runSetup")}
            </button>
            <span className="muted small">{t("settings.device.runSetupWhy")}</span>
          </div>
        </div>
      </section>

      <UpdatesSection settings={settings} onPatch={patch} lastEvent={lastEvent} />

      <section className="group">
        <h2>{t("settings.misc.title")}</h2>
        <div className="list">
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.hide_space_banners}
              onChange={(e) => void patch({ hide_space_banners: e.target.checked })}
            />
            <span className="text">
              <strong>{t("settings.misc.hideSpace")}</strong>
              <span className="why">{t("settings.misc.hideSpaceWhy")}</span>
            </span>
          </label>
        </div>
      </section>

      <section className="group">
        <h2>{t("settings.group.title")}</h2>
        <div className="card stack" style={{ gap: "0.85rem" }}>
          {status?.in_group ? (
            <dl className="facts">
              <dt>{t("common.relay")}</dt>
              <dd className="mono">{status.server_url || "—"}</dd>
              <dt>{t("common.keyGeneration")}</dt>
              <dd>{t("common.epoch", { epoch: status.epoch })}</dd>
            </dl>
          ) : (
            <p className="muted">{t("settings.group.none")}</p>
          )}
          <div>
            <button
              className="action danger"
              disabled={!status?.in_group}
              onClick={() => setConfirmingLeave(true)}
            >
              <Icon name="trash" size={15} />
              {t("settings.group.leave")}
            </button>
          </div>
        </div>
      </section>

      {/*
        The notices file is written by the UI build next to these assets
        (scripts/notices.mjs), so it is served like them, without the token.
      */}
      <section className="group">
        <h2>{t("settings.about.title")}</h2>
        <div className="card stack" style={{ gap: "0.85rem" }}>
          <p className="muted">{t("settings.about.license")}</p>
          <p>
            <a href="https://github.com/Mark7888/two-place-paste" target="_blank" rel="noreferrer">
              {t("settings.about.source")}
            </a>
            {" · "}
            <a href="/THIRD_PARTY_NOTICES.txt" target="_blank" rel="noreferrer">
              {t("settings.about.notices")}
            </a>
          </p>
        </div>
      </section>

      <FilterEditor
        open={editingFilters}
        settings={settings}
        onClose={() => setEditingFilters(false)}
        onSaved={(s) => {
          setSettings(s);
          setError("");
          setNotice(t("common.saved"));
        }}
      />

      <Modal
        open={confirmingLeave}
        title={t("settings.leave.title")}
        onClose={() => (leaving ? undefined : setConfirmingLeave(false))}
        footer={
          <>
            <button
              className="action"
              disabled={leaving}
              onClick={() => setConfirmingLeave(false)}
            >
              {t("common.cancel")}
            </button>
            <button className="action solid-danger" disabled={leaving} onClick={() => void leave()}>
              {leaving ? <span className="spinner" /> : <Icon name="trash" size={15} />}
              {leaving ? t("settings.leave.busy") : t("settings.leave.confirm")}
            </button>
          </>
        }
      >
        <p>{t("settings.leave.keys")}</p>
        <p className="muted">{t("settings.leave.relay")}</p>
        <p className="muted">
          {settings.multi_group ? t("settings.leave.multi") : t("settings.leave.single")}
        </p>
      </Modal>
    </>
  );
}

const MB = 1024 * 1024;

/**
 * LimitField edits one automatic size limit in megabytes. Empty is no limit;
 * the service stores bytes, and 0 there means the same.
 */
function LimitField({
  label,
  bytes,
  onSave,
}: {
  label: string;
  bytes: number;
  onSave: (bytes: number) => Promise<boolean>;
}) {
  const { t } = useTranslation();
  const shown = bytes > 0 ? String(Math.round((bytes / MB) * 10) / 10) : "";
  const [value, setValue] = useState(shown);
  useEffect(() => setValue(shown), [shown]);

  const trimmed = value.trim();
  const mb = trimmed === "" ? 0 : Number(trimmed);
  const valid = trimmed === "" || (Number.isFinite(mb) && mb > 0 && mb <= 1024 * 1024);
  const next = Math.round(mb * MB);

  return (
    <div className="inline-form">
      <label className="field">
        <span className="label">{label}</span>
        <input
          type="number"
          inputMode="decimal"
          min={0}
          step="any"
          placeholder={t("settings.limits.none")}
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
      </label>
      <span className="muted">{t("units.megabytesShort")}</span>
      <button className="action" disabled={!valid || next === bytes} onClick={() => void onSave(next)}>
        {t("common.save")}
      </button>
    </div>
  );
}
