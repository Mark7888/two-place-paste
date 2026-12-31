import { useCallback, useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import {
  api,
  type InstallRequest,
  type ServiceEvent,
  type SettingsPatch,
  type SettingsView,
  type TokenView,
  type UpdateCandidate,
  type UpdateView,
} from "../api";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";
import { day, daysLeft, relative, when } from "../format";

// A build's stamp is seconds since this instant (scripts/version.sh).
const STAMP_EPOCH = Date.UTC(2025, 0, 1);

function builtAt(stamp: number): string | undefined {
  return stamp > 0 ? new Date(STAMP_EPOCH + stamp * 1000).toISOString() : undefined;
}

// The service's messages are sentence fragments ("the check failed: …").
function sentence(s: string): string {
  return s ? s[0].toUpperCase() + s.slice(1) : s;
}

function shortCommit(sha?: string): string {
  return sha ? sha.slice(0, 7) : "";
}

// A dev build's version already ends in +<commit>; a release's does not.
function commitSuffix(version: string, sha?: string): string {
  const c = shortCommit(sha);
  return c && !version.includes(c) ? ` · ${c}` : "";
}

const channels = ["stable", "beta", "nightly"] as const;

const busyStates = new Set(["checking", "downloading", "installing", "restarting"]);

/**
 * Updates: which channel this installation follows, what it is running, and
 * what that channel offers (docs/internal/plans/versioning-releases-and-updates.md §3).
 *
 * Installing restarts the service, and a restarted service has a new launch
 * token, so this page cannot follow it. The new build opens a fresh page of
 * its own, and this one says it has lost the service once the old token stops
 * working (App.tsx).
 */
export function UpdatesSection({
  settings,
  onPatch,
  lastEvent,
}: {
  settings: SettingsView;
  /** Resolves to whether the change was saved. */
  onPatch: (patch: SettingsPatch) => Promise<boolean>;
  lastEvent: ServiceEvent | null;
}) {
  const { t } = useTranslation();
  const [view, setView] = useState<UpdateView | null>(null);
  const [error, setError] = useState("");
  const [commit, setCommit] = useState(settings.nightly_commit);
  const [confirming, setConfirming] = useState<UpdateCandidate | null>(null);
  const [working, setWorking] = useState(false);

  const load = useCallback(async () => {
    try {
      setView(await api.updateStatus());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load]);

  useEffect(() => {
    if (lastEvent?.kind === "update" || lastEvent?.kind === "settings") {
      setError("");
      void load();
    }
  }, [lastEvent, load]);

  useEffect(() => setCommit(settings.nightly_commit), [settings.nightly_commit]);

  // A failed check or install is also the updater's state, which the notice
  // below shows; repeating it here would say the same thing twice. Only an
  // error the state does not carry (a refused request) is shown on its own.
  const run = async (action: () => Promise<UpdateView>) => {
    setError("");
    setWorking(true);
    try {
      setView(await action());
    } catch (err) {
      const next = await api.updateStatus().catch(() => null);
      if (next) setView(next);
      if (!next || next.state !== "error") {
        setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setWorking(false);
    }
  };

  const install = (req: InstallRequest) => {
    setConfirming(null);
    void run(() => api.installUpdate(req));
  };

  // An older or an unsigned build is never one click: the dialog says which,
  // and what it means, before anything is downloaded.
  const startInstall = (c: UpdateCandidate) => {
    if (c.older || c.needs_confirmation) setConfirming(c);
    else install({});
  };

  if (!view) {
    return (
      <section className="group" id="updates">
        <h2>{t("updates.title")}</h2>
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
      </section>
    );
  }

  const busy = working || busyStates.has(view.state);
  const nightly = settings.update_channel === "nightly";
  const avail = view.available;

  return (
    <section className="group" id="updates">
      <h2>{t("updates.title")}</h2>
      <div className="card stack" style={{ gap: "1rem" }}>
        <dl className="facts">
          <dt>{t("updates.version")}</dt>
          <dd>
            {view.current.version}
            <span className="muted mono">{commitSuffix(view.current.version, view.current.commit)}</span>
          </dd>
          <dt>{t("updates.built")}</dt>
          <dd>{builtAt(view.current.stamp) ? when(builtAt(view.current.stamp)) : t("updates.builtLocally")}</dd>
          <dt>{t("updates.lastChecked")}</dt>
          <dd>{relative(view.last_checked)}</dd>
        </dl>

        <label className="field" style={{ maxWidth: "22rem" }}>
          <span className="label">{t("updates.channel")}</span>
          <select
            value={settings.update_channel}
            disabled={busy}
            onChange={(e) => void onPatch({ update_channel: e.target.value as SettingsView["update_channel"] })}
          >
            {channels.map((c) => (
              <option key={c} value={c}>
                {t(`updates.channels.${c}`)}
              </option>
            ))}
          </select>
        </label>

        {nightly ? (
          <>
            <div className="inline-form">
              <label className="field">
                <span className="label">{t("updates.commit")}</span>
                <input
                  type="text"
                  className="mono"
                  value={commit}
                  placeholder="a1b2c3d"
                  spellCheck={false}
                  onChange={(e) => setCommit(e.target.value.trim())}
                />
              </label>
              <button
                className="action"
                disabled={busy || commit === "" || commit === settings.nightly_commit}
                onClick={() =>
                  void (async () => {
                    // A short hash is expanded by the service; once saved,
                    // the commit's build is looked up straight away.
                    if (await onPatch({ nightly_commit: commit })) await run(api.checkUpdate);
                  })()
                }
              >
                {t("updates.useCommit")}
              </button>
            </div>
            <p className="muted small">{t("updates.commitWhy")}</p>
            <TokenControls view={view} onView={setView} disabled={busy} />
          </>
        ) : null}

        <label className="toggle">
          <input
            type="checkbox"
            checked={settings.auto_update}
            disabled={nightly}
            onChange={(e) => void onPatch({ auto_update: e.target.checked })}
          />
          <span className="text">
            <strong>{t("updates.auto")}</strong>
            <span className="why">{nightly ? t("updates.autoNightly") : t("updates.autoWhy")}</span>
          </span>
        </label>

        {error ? (
          <div className="notice error">
            <Icon name="alert" />
            <span>{sentence(error)}</span>
          </div>
        ) : null}
        <StateNotice view={view} />
        {avail ? (
          <Candidate
            candidate={avail}
            canInstall={view.can_install && !busy}
            onInstall={() => startInstall(avail)}
          />
        ) : null}
        {!view.can_install && view.cannot_install ? (
          <div className="notice info">
            <Icon name="info" />
            <span>{t("updates.cannotInstall", { reason: view.cannot_install })}</span>
          </div>
        ) : null}

        <div className="row" style={{ gap: "0.5rem", flexWrap: "wrap" }}>
          <button className="action" disabled={busy} onClick={() => void run(api.checkUpdate)}>
            {view.state === "checking" ? <span className="spinner" /> : <Icon name="refresh" size={15} />}
            {t("updates.checkNow")}
          </button>
          {view.previous ? (
            <button
              className="action"
              disabled={busy || !view.can_install}
              onClick={() => void run(api.rollbackUpdate)}
            >
              {t("updates.rollBack", { version: view.previous.version })}
            </button>
          ) : null}
        </div>
      </div>

      <Modal
        open={confirming !== null}
        title={confirming?.needs_confirmation ? t("updates.confirm.unsignedTitle") : t("updates.confirm.olderTitle")}
        onClose={() => setConfirming(null)}
        wide={confirming?.needs_confirmation}
        footer={
          <>
            <button className="action" onClick={() => setConfirming(null)}>
              {t("common.cancel")}
            </button>
            <button
              className={confirming?.needs_confirmation ? "action solid-danger" : "action primary"}
              onClick={() =>
                install({
                  confirm: confirming?.needs_confirmation,
                  allow_older: confirming?.older,
                })
              }
            >
              {confirming?.needs_confirmation ? t("updates.confirm.installCommit") : t("updates.confirm.installAnyway")}
            </button>
          </>
        }
      >
        {confirming ? <ConfirmBody candidate={confirming} current={view.current.version} /> : null}
      </Modal>
    </section>
  );
}

// Where a fine-grained token is created, and what it needs.
const NEW_TOKEN_URL = "https://github.com/settings/personal-access-tokens/new";

/**
 * The Nightly channel's GitHub token. It goes to the service once, is kept in
 * the OS keystore, and is never shown again: this only ever knows whether one
 * is set and when it expires.
 */
function TokenControls({
  view,
  onView,
  disabled,
}: {
  view: UpdateView;
  onView: (v: UpdateView) => void;
  disabled: boolean;
}) {
  const { t } = useTranslation();
  const [token, setToken] = useState("");
  const [replacing, setReplacing] = useState(false);
  const [error, setError] = useState("");
  const [saving, setSaving] = useState(false);
  const current = view.token;

  const save = async () => {
    setError("");
    setSaving(true);
    try {
      onView(await api.setUpdateToken(token));
      setToken("");
      setReplacing(false);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setSaving(false);
    }
  };

  const remove = async () => {
    setError("");
    try {
      onView(await api.deleteUpdateToken());
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  const left = current.expires_at !== undefined ? new Date(current.expires_at).getTime() - Date.now() : Infinity;
  const expired = left <= 0;
  const expiresSoon = !expired && left < 14 * 86_400_000;

  return (
    <div className="stack" style={{ gap: "0.6rem" }}>
      {current.set && !replacing ? (
        <div className="row" style={{ gap: "0.5rem", flexWrap: "wrap" }}>
          <span>
            {current.source === "environment"
              ? t("updates.token.fromEnvironment", { variable: "TPP_DESKTOP_GITHUB_TOKEN" })
              : t("updates.token.saved")}
            <TokenExpiry token={current} />
          </span>
          {current.source === "keystore" ? (
            <>
              <button className="action" disabled={disabled} onClick={() => setReplacing(true)}>
                {t("updates.token.replace")}
              </button>
              <button className="action" disabled={disabled} onClick={() => void remove()}>
                {t("common.remove")}
              </button>
            </>
          ) : null}
        </div>
      ) : (
        <>
          <div className="inline-form">
            <label className="field">
              <span className="label">{t("updates.token.label")}</span>
              <input
                type="password"
                value={token}
                autoComplete="off"
                spellCheck={false}
                placeholder="github_pat_…"
                onChange={(e) => setToken(e.target.value.trim())}
              />
            </label>
            <button className="action" disabled={disabled || saving || token === ""} onClick={() => void save()}>
              {saving ? <span className="spinner" /> : null}
              {t("updates.token.save")}
            </button>
            {replacing ? (
              <button className="action" onClick={() => setReplacing(false)}>
                {t("common.cancel")}
              </button>
            ) : null}
          </div>
          <p className="muted small">
            <Trans
              i18nKey="updates.token.why"
              components={{ create: <a href={NEW_TOKEN_URL} target="_blank" rel="noreferrer" /> }}
            />
          </p>
        </>
      )}
      {current.invalid ? (
        <div className="notice warn">
          <Icon name="alert" />
          <span>{t("updates.token.invalid")}</span>
        </div>
      ) : expired && !replacing ? (
        <div className="notice warn">
          <Icon name="alert" />
          <span>{t("updates.token.expired", { day: day(current.expires_at) })}</span>
        </div>
      ) : expiresSoon && current.expires_at && !replacing ? (
        <div className="notice warn">
          <Icon name="alert" />
          <span>{t("updates.token.expiresSoon", { left: daysLeft(current.expires_at) })}</span>
        </div>
      ) : null}
      {error ? (
        <div className="notice error">
          <Icon name="alert" />
          <span>{sentence(error)}</span>
        </div>
      ) : null}
    </div>
  );
}

/**
 * TokenExpiry is the token's expiry, after the "GitHub token saved." line: the
 * date and how far off it is, that there is none, or nothing while GitHub has
 * not been asked yet.
 */
function TokenExpiry({ token }: { token: TokenView }) {
  const { t } = useTranslation();
  if (token.no_expiry) return <span className="muted"> {t("updates.token.noExpiry")}</span>;
  const at = token.expires_at;
  if (!at) return null;
  const past = new Date(at).getTime() <= Date.now();
  return (
    <span className="muted" title={when(at)}>
      {" "}
      {past
        ? t("updates.token.expiredOn", { day: day(at) })
        : t("updates.token.expiresOn", { day: day(at), left: daysLeft(at) })}
    </span>
  );
}

/**
 * ProgressRing is a download's progress as a ring that fills clockwise, the
 * spinner's size and colours, with the percentage for assistive tech.
 */
function ProgressRing({ percent }: { percent: number }) {
  const { t } = useTranslation();
  const r = 7;
  const c = 2 * Math.PI * r;
  return (
    <svg
      className="progress-ring"
      viewBox="0 0 18 18"
      role="progressbar"
      aria-valuemin={0}
      aria-valuemax={100}
      aria-valuenow={percent}
      aria-label={t("updates.state.progressLabel")}
    >
      <circle cx="9" cy="9" r={r} className="track" />
      <circle
        cx="9"
        cy="9"
        r={r}
        className="fill"
        strokeDasharray={c}
        strokeDashoffset={c * (1 - percent / 100)}
      />
    </svg>
  );
}

function StateNotice({ view }: { view: UpdateView }) {
  const { t } = useTranslation();
  switch (view.state) {
    case "up_to_date":
      return (
        <div className="notice ok" role="status">
          <Icon name="check" />
          <span>{view.message ? sentence(view.message) : t("updates.state.upToDate")}</span>
        </div>
      );
    case "error":
      return (
        <div className="notice error" role="status">
          <Icon name="alert" />
          <span>
            {view.message ? sentence(view.message) : t("updates.state.failed")}
            {view.failed_run ? (
              <>
                .{" "}
                <a href={view.failed_run} target="_blank" rel="noreferrer">
                  {t("updates.state.viewRun")}
                </a>
              </>
            ) : null}
          </span>
        </div>
      );
    case "downloading": {
      const p = view.progress;
      const pct = p && p.total > 0 ? Math.min(100, Math.floor((p.done / p.total) * 100)) : null;
      return (
        <div className="notice info" role="status">
          {pct === null ? <span className="spinner" /> : <ProgressRing percent={pct} />}
          <span>
            {p === undefined
              ? t("updates.state.downloading")
              : pct === null
                ? t("updates.state.downloadingBytes", { done: p.done })
                : pct >= 100
                  ? t("updates.state.verifying")
                  : t("updates.state.downloadingOf", { percent: pct, done: p.done, total: p.total })}
          </span>
        </div>
      );
    }
    case "installing":
      return (
        <div className="notice info" role="status">
          <span className="spinner" />
          <span>{t("updates.state.installing")}</span>
        </div>
      );
    case "restarting":
      return (
        <div className="notice ok" role="status">
          <Icon name="check" />
          <span>{t("updates.state.restarting")}</span>
        </div>
      );
    case "building":
      return (
        <div className="notice info" role="status">
          <span className="spinner" />
          <span>{t("updates.state.building")}</span>
        </div>
      );
    default:
      return null;
  }
}

function Candidate({
  candidate,
  canInstall,
  onInstall,
}: {
  candidate: UpdateCandidate;
  canInstall: boolean;
  onInstall: () => void;
}) {
  const { t } = useTranslation();
  if (candidate.building) return null;
  return (
    <div className={`notice ${candidate.older || !candidate.signed ? "warn" : "info"}`}>
      <Icon name={candidate.older || !candidate.signed ? "alert" : "download"} />
      <span className="stack" style={{ gap: "0.5rem", flex: 1 }}>
        <span>
          <strong>{candidate.version}</strong>
          <span className="mono">{commitSuffix(candidate.version, candidate.commit)}</span>
          {builtAt(candidate.stamp) ? (
            <span> · {t("updates.candidate.built", { when: when(builtAt(candidate.stamp)) })}</span>
          ) : null}
          {candidate.older ? <span> · {t("updates.candidate.older")}</span> : null}
          {!candidate.signed ? <span> · {t("updates.candidate.unsigned")}</span> : null}
        </span>
        <span>
          <button className="action" disabled={!canInstall} onClick={onInstall}>
            <Icon name="download" size={15} />
            {t("updates.installRestart")}
          </button>
        </span>
      </span>
    </div>
  );
}

function ConfirmBody({ candidate, current }: { candidate: UpdateCandidate; current: string }) {
  const { t } = useTranslation();
  if (!candidate.needs_confirmation) {
    return (
      <p>{t("updates.confirm.older", { version: candidate.version, current })}</p>
    );
  }
  const o = candidate.origin;
  return (
    <>
      <p>{t("updates.confirm.unsigned")}</p>
      {o ? (
        <dl className="facts">
          <dt>{t("updates.commit")}</dt>
          <dd className="mono">
            <a href={o.url} target="_blank" rel="noreferrer">
              {shortCommit(candidate.commit)}
            </a>
          </dd>
          {o.commit_message ? (
            <>
              <dt>{t("updates.confirm.message")}</dt>
              <dd>{o.commit_message}</dd>
            </>
          ) : null}
          {o.author ? (
            <>
              <dt>{t("updates.confirm.author")}</dt>
              <dd>{o.author}</dd>
            </>
          ) : null}
          <dt>{t("updates.confirm.from")}</dt>
          <dd>
            {o.repository}
            {o.branch ? <span className="mono"> ({o.branch})</span> : null}
            {o.fork ? <strong> · {t("updates.confirm.fork")}</strong> : null}
          </dd>
          {o.pull_request ? (
            <>
              <dt>{t("updates.confirm.pullRequest")}</dt>
              <dd>
                #{o.pull_request}
                {o.pull_request_title ? ` ${o.pull_request_title}` : ""}
              </dd>
            </>
          ) : null}
          {o.run_url ? (
            <>
              <dt>{t("updates.confirm.build")}</dt>
              <dd>
                <a href={o.run_url} target="_blank" rel="noreferrer">
                  {t("updates.confirm.ciRun")}
                </a>
              </dd>
            </>
          ) : null}
        </dl>
      ) : null}
      {o?.changes_workflows ? (
        <div className="notice warn">
          <Icon name="alert" />
          <span>{t("updates.confirm.workflows")}</span>
        </div>
      ) : null}
    </>
  );
}
