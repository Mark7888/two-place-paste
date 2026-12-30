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
      setNotice(s.restart_required ? "Saved. The port changes at the next launch." : "Saved.");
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
      setNotice(
        on
          ? "Saved. Groups is now in the sidebar."
          : "Saved. The group in use stays; the others are kept for when you turn this back on.",
      );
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
      setNotice("This device left the group. Its keys are gone; pair again from Pairing.");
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
        <h1>Settings</h1>
        {error ? (
          <div className="notice error">
            <Icon name="alert" />
            <span>{error}</span>
          </div>
        ) : (
          <div className="row">
            <span className="spinner" />
            <span className="muted">Loading…</span>
          </div>
        )}
      </>
    );
  }

  return (
    <>
      <h1>Settings</h1>
      <p className="lede">This installation, and what you can change about it.</p>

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
        <h2>Behaviour</h2>
        <div className="list">
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.auto_watch}
              disabled={!settings.clipboard_supported}
              onChange={(e) => void patch({ auto_watch: e.target.checked })}
            />
            <span className="text">
              <strong>Watch the clipboard</strong>
              <span className="why">
                {settings.clipboard_supported
                  ? "Anything you copy is encrypted and uploaded as the group’s latest entry. Off by default."
                  : "This build cannot reach a clipboard."}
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
              <strong>Take what other devices upload</strong>
              <span className="why">
                {settings.clipboard_supported
                  ? "A new entry from another device replaces this clipboard as soon as it arrives. Off by default."
                  : "This build cannot reach a clipboard."}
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
              <strong>Keep several groups</strong>
              <span className="why">
                Adds a Groups tab to keep other groups next to this one and switch between them. Off
                by default.
              </span>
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
              <strong>Start at login</strong>
              <span className="why">
                {settings.autostart_supported
                  ? "Installs a login item for your account only. Off by default."
                  : "This platform has no login item in this build."}
              </span>
            </span>
          </label>
        </div>
      </section>

      <section className="group">
        <h2>Automatic size limits</h2>
        <div className="card stack" style={{ gap: "1rem" }}>
          <LimitField
            label="Upload automatically up to"
            bytes={settings.auto_upload_max_bytes}
            onSave={(b) => patch({ auto_upload_max_bytes: b })}
          />
          <LimitField
            label="Download automatically up to"
            bytes={settings.auto_download_max_bytes}
            onSave={(b) => patch({ auto_download_max_bytes: b })}
          />
          <p className="muted small">
            In megabytes; leave empty for no limit. Anything larger is left for you to send with
            Upload or fetch with Download or History — those are never limited.
          </p>
        </div>
      </section>

      <section className="group">
        <h2>Sensitive content</h2>
        <div className="list">
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.detect_sensitive}
              onChange={(e) => void patch({ detect_sensitive: e.target.checked })}
            />
            <span className="text">
              <strong>Detect password managers and private copies</strong>
              <span className="why">
                A copy its app marks as private is not uploaded automatically, and Upload asks
                first. On by default.
              </span>
            </span>
          </label>
          <div className="item">
            <div className="body">
              <div className="title">Filters</div>
              <div className="muted small">
                {settings.filters.length} custom ({settings.filters.filter((f) => f.enabled).length} on)
                {" · "}
                {settings.detectors.filter((d) => d.enabled).length} of {settings.detectors.length}{" "}
                built-in on
              </div>
            </div>
            <div className="actions">
              <button className="action" onClick={() => setEditingFilters(true)}>
                Edit…
              </button>
            </div>
          </div>
        </div>
      </section>

      <section className="group">
        <h2>This device</h2>
        <div className="card stack" style={{ gap: "1rem" }}>
          <div className="inline-form">
            <label className="field">
              <span className="label">Name</span>
              <input type="text" value={name} onChange={(e) => setName(e.target.value)} />
            </label>
            <button
              className="action"
              disabled={name.trim() === "" || name === settings.device_name}
              onClick={() => void patch({ device_name: name.trim() })}
            >
              Save
            </button>
          </div>
          <p className="muted small">
            Shown on your other devices. Used the next time this device creates a group or pairs.
          </p>

          <div className="inline-form">
            <label className="field" style={{ maxWidth: "12rem" }}>
              <span className="label">Localhost port</span>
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
              Save
            </button>
          </div>
          <p className="muted small">
            Listening on 127.0.0.1:{settings.listen_port}. Empty means the default, 47821. Applies at
            the next launch.
          </p>
          {settings.restart_required ? (
            <div className="notice warn">
              <Icon name="alert" />
              <span>
                Saved port {settings.port} differs from the one in use; restart TwoPlacePaste to
                apply it.
              </span>
            </div>
          ) : null}

          {status ? (
            <dl className="facts">
              <dt>Keys stored in</dt>
              <dd>{status.keystore}</dd>
              {status.fingerprint ? (
                <>
                  {/* What another device's join or revoke dialog shows for
                      this one, so the user can compare the two. */}
                  <dt>Fingerprint</dt>
                  <dd className="mono">{status.fingerprint}</dd>
                </>
              ) : null}
            </dl>
          ) : null}

          <div className="row">
            <button type="button" className="action" onClick={onRunSetup}>
              Run setup again…
            </button>
            <span className="muted small">
              The first-run questions: login, updates, syncing and this device&rsquo;s name.
            </span>
          </div>
        </div>
      </section>

      <UpdatesSection settings={settings} onPatch={patch} lastEvent={lastEvent} />

      <section className="group">
        <h2>Miscellaneous</h2>
        <div className="list">
          <label className="toggle">
            <input
              type="checkbox"
              checked={settings.hide_space_banners}
              onChange={(e) => void patch({ hide_space_banners: e.target.checked })}
            />
            <span className="text">
              <strong>Hide out-of-space banners</strong>
              <span className="why">
                Stops the banners that say the store is almost full or that history removed older entries
                to make room. A save or upload the relay refuses for lack of room is still shown. Off by
                default.
              </span>
            </span>
          </label>
        </div>
      </section>

      <section className="group">
        <h2>Group</h2>
        <div className="card stack" style={{ gap: "0.85rem" }}>
          {status?.in_group ? (
            <dl className="facts">
              <dt>Relay</dt>
              <dd className="mono">{status.server_url || "—"}</dd>
              <dt>Key generation</dt>
              <dd>epoch {status.epoch}</dd>
            </dl>
          ) : (
            <p className="muted">
              This device is not in a group. Create one or pair with a device that is, from Pairing.
            </p>
          )}
          <div>
            <button
              className="action danger"
              disabled={!status?.in_group}
              onClick={() => setConfirmingLeave(true)}
            >
              <Icon name="trash" size={15} />
              Leave the group…
            </button>
          </div>
        </div>
      </section>

      {/*
        The notices file is written by the UI build next to these assets
        (scripts/notices.mjs), so it is served like them, without the token.
      */}
      <section className="group">
        <h2>About</h2>
        <div className="card stack" style={{ gap: "0.85rem" }}>
          <p className="muted">
            TwoPlacePaste is open source under the Mozilla Public License 2.0, and is built on other
            open-source software.
          </p>
          <p>
            <a href="https://github.com/Mark7888/two-place-paste" target="_blank" rel="noreferrer">
              Source code
            </a>
            {" · "}
            <a href="/THIRD_PARTY_NOTICES.txt" target="_blank" rel="noreferrer">
              Open-source licenses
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
          setNotice("Saved.");
        }}
      />

      <Modal
        open={confirmingLeave}
        title="Leave the group?"
        onClose={() => (leaving ? undefined : setConfirmingLeave(false))}
        footer={
          <>
            <button
              className="action"
              disabled={leaving}
              onClick={() => setConfirmingLeave(false)}
            >
              Cancel
            </button>
            <button className="action solid-danger" disabled={leaving} onClick={() => void leave()}>
              {leaving ? <span className="spinner" /> : <Icon name="trash" size={15} />}
              {leaving ? "Leaving…" : "Delete this device’s keys"}
            </button>
          </>
        }
      >
        <p>
          This device&apos;s private key and the group key are deleted from this machine, and a new
          identity is generated. Nothing here can read what the group writes next.
        </p>
        <p className="muted">
          Nothing is removed from the relay. The group still lists this device, and the group key it
          held is still the group&apos;s key — to change that, revoke this device from another one,
          which re-keys the group. Your clipboard is not touched.
        </p>
        {settings.multi_group ? (
          <p className="muted">
            Only the group in use is left. The groups set aside in Groups keep their keys.
          </p>
        ) : (
          <p className="muted">
            This is also how the device is moved to another group: it can hold only one group key at
            a time, unless Keep several groups is on.
          </p>
        )}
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
          placeholder="No limit"
          value={value}
          onChange={(e) => setValue(e.target.value)}
        />
      </label>
      <span className="muted">MB</span>
      <button className="action" disabled={!valid || next === bytes} onClick={() => void onSave(next)}>
        Save
      </button>
    </div>
  );
}
