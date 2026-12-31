/**
 * The first-run setup: a few questions in one dialog, asked before the user
 * pairs, because the defaults (everything off) are safe but leave the app
 * doing nothing.
 *
 * Nothing is saved until the last page, and then in one request together with
 * setup_done. Back is free that way, and a choice the service refuses (the
 * login item, most likely) leaves setup unfinished so it is asked again rather
 * than half applied.
 */

import { useMemo, useState } from "react";
import { useTranslation } from "react-i18next";
import { api, type SettingsPatch, type SettingsView } from "../api";
import { languages, setLanguage } from "../i18n";
import { ChoiceButtons, onOff } from "./ChoiceButtons";
import { Icon } from "./Icon";
import { Modal } from "./Modal";

type Step = "language" | "autostart" | "updates" | "sync" | "name" | "done";

export function SetupWizard({
  open,
  settings,
  onDone,
}: {
  open: boolean;
  settings: SettingsView;
  /** onDone gets the settings as saved. */
  onDone: (saved: SettingsView) => void;
}) {
  const { t } = useTranslation();

  // A page for something this build cannot do would be a question with no
  // answer, so it is left out.
  const steps = useMemo(() => {
    const s: Step[] = [];
    // First, so that the rest of the setup is already in it.
    if (languages().length > 1) s.push("language");
    if (settings.autostart_supported) s.push("autostart");
    s.push("updates");
    if (settings.clipboard_supported) s.push("sync");
    s.push("name", "done");
    return s;
  }, [settings.autostart_supported, settings.clipboard_supported]);

  const [index, setIndex] = useState(0);
  const step = steps[index];

  // Picking one switches the app at once, and like every answer it is saved
  // on the last page.
  const [language, pickLanguage] = useState(settings.language);
  const switchLanguage = (tag: string) => {
    pickLanguage(tag);
    setError("");
    setLanguage(tag).catch((err: unknown) => setError(err instanceof Error ? err.message : String(err)));
  };

  // null is "not answered yet": these two have to be picked on purpose.
  const [autostart, setAutostart] = useState<boolean | null>(null);
  const [autostartOffConfirmed, setAutostartOffConfirmed] = useState(false);
  const [autoUpdate, setAutoUpdate] = useState<boolean | null>(null);
  // Sending and taking clipboards start off, as they are off by default.
  const [watch, setWatch] = useState(false);
  const [apply, setApply] = useState(false);
  const [name, setName] = useState(settings.device_name);

  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");

  const pickAutostart = (on: boolean) => {
    setAutostart(on);
    setAutostartOffConfirmed(false);
  };

  const canContinue = (() => {
    switch (step) {
      case "autostart":
        return autostart === true || (autostart === false && autostartOffConfirmed);
      case "updates":
        return autoUpdate !== null;
      case "name":
        return name.trim() !== "";
      default:
        return true;
    }
  })();

  const finish = async () => {
    setSaving(true);
    setError("");
    const patch: SettingsPatch = {
      auto_update: autoUpdate ?? false,
      device_name: name.trim(),
      setup_done: true,
    };
    if (steps.includes("language")) patch.language = language;
    if (settings.autostart_supported) patch.autostart = autostart ?? false;
    if (settings.clipboard_supported) {
      patch.auto_watch = watch;
      patch.auto_apply = apply;
    }
    try {
      onDone(await api.updateSettings(patch));
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const next = () => {
    if (!canContinue) return;
    if (step === "done") void finish();
    else setIndex((i) => Math.min(i + 1, steps.length - 1));
  };

  const onOffText = (on: boolean | null) => (on ? t("common.on") : t("common.off"));

  return (
    <Modal
      open={open}
      title={t("setup.title")}
      onClose={() => undefined}
      dismissable={false}
      footer={
        <>
          <span className="muted small grow-left">
            {t("setup.step", { current: index + 1, total: steps.length })}
          </span>
          {index > 0 ? (
            <button
              type="button"
              className="action quiet"
              disabled={saving}
              onClick={() => {
                setError("");
                setIndex((i) => i - 1);
              }}
            >
              {t("common.back")}
            </button>
          ) : null}
          <button
            type="button"
            className="action primary"
            disabled={!canContinue || saving}
            onClick={next}
          >
            {saving ? <span className="spinner" /> : null}
            {step === "done" ? (error ? t("common.tryAgain") : t("setup.pair")) : t("common.continue")}
          </button>
        </>
      }
    >
      <form
        className="setup"
        onSubmit={(e) => {
          e.preventDefault();
          next();
        }}
      >
        {step === "language" ? (
          <>
            <h3>{t("language.title")}</h3>
            <p className="muted">{t("language.why")}</p>
            <ChoiceButtons
              label={t("language.label")}
              options={languages().map((l) => ({ value: l.tag, label: l.name }))}
              value={language}
              onChange={switchLanguage}
            />
            {error ? (
              <div className="notice error">
                <Icon name="alert" />
                <span>{error}</span>
              </div>
            ) : null}
          </>
        ) : null}

        {step === "autostart" ? (
          <>
            <h3>{t("setup.autostart.title")}</h3>
            <p className="muted">{t("setup.autostart.why")}</p>
            <ChoiceButtons
              label={t("setup.startAtLogin")}
              options={onOff(true)}
              value={autostart}
              onChange={pickAutostart}
            />
            {autostart === false ? (
              <div className="notice warn setup-confirm">
                <Icon name="alert" />
                <div className="stack">
                  <span>{t("setup.autostart.offWarning")}</span>
                  <div className="row tight">
                    <button
                      type="button"
                      className="action small"
                      aria-pressed={autostartOffConfirmed}
                      onClick={() => setAutostartOffConfirmed(true)}
                    >
                      {autostartOffConfirmed ? <Icon name="check" size={14} /> : null}
                      {t("setup.autostart.keepOff")}
                    </button>
                    <button
                      type="button"
                      className="action small primary"
                      onClick={() => pickAutostart(true)}
                    >
                      {t("setup.autostart.turnOn")}
                    </button>
                  </div>
                </div>
              </div>
            ) : null}
          </>
        ) : null}

        {step === "updates" ? (
          <>
            <h3>{t("setup.updates.title")}</h3>
            <p className="muted">{t("setup.updates.why")}</p>
            <ChoiceButtons
              label={t("setup.updates.label")}
              options={onOff(true)}
              value={autoUpdate}
              onChange={setAutoUpdate}
            />
          </>
        ) : null}

        {step === "sync" ? (
          <>
            <h3>{t("setup.sync.title")}</h3>
            <p className="muted">{t("setup.sync.why")}</p>
            <div className="setup-row">
              <div className="text">
                <strong>{t("setup.sendCopies")}</strong>
                <span className="why">{t("setup.sync.sendWhy")}</span>
              </div>
              <ChoiceButtons
                label={t("setup.sendCopies")}
                options={onOff()}
                value={watch}
                onChange={setWatch}
              />
            </div>
            <div className="setup-row">
              <div className="text">
                <strong>{t("setup.sync.take")}</strong>
                <span className="why">{t("setup.sync.takeWhy")}</span>
              </div>
              <ChoiceButtons
                label={t("setup.sync.take")}
                options={onOff()}
                value={apply}
                onChange={setApply}
              />
            </div>
          </>
        ) : null}

        {step === "name" ? (
          <>
            <h3>{t("setup.name.title")}</h3>
            <p className="muted">{t("setup.name.why")}</p>
            <label className="field">
              <span className="label">{t("setup.deviceName")}</span>
              <input
                type="text"
                value={name}
                maxLength={64}
                onChange={(e) => setName(e.target.value)}
              />
            </label>
          </>
        ) : null}

        {step === "done" ? (
          <>
            <h3>{t("setup.done.title")}</h3>
            <p className="muted">{t("setup.done.why")}</p>
            <dl className="facts">
              {settings.autostart_supported ? (
                <>
                  <dt>{t("setup.startAtLogin")}</dt>
                  <dd>{onOffText(autostart)}</dd>
                </>
              ) : null}
              <dt>{t("setup.done.updates")}</dt>
              <dd>{onOffText(autoUpdate)}</dd>
              {settings.clipboard_supported ? (
                <>
                  <dt>{t("setup.sendCopies")}</dt>
                  <dd>{onOffText(watch)}</dd>
                  <dt>{t("setup.done.take")}</dt>
                  <dd>{onOffText(apply)}</dd>
                </>
              ) : null}
              <dt>{t("setup.deviceName")}</dt>
              <dd>{name.trim()}</dd>
            </dl>
            {error ? (
              <div className="notice error" style={{ marginTop: "0.9rem" }}>
                <Icon name="alert" />
                <span>{error}</span>
              </div>
            ) : null}
          </>
        ) : null}
      </form>
    </Modal>
  );
}
