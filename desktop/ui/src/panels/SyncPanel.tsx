import { useEffect, useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import {
  ApiError,
  api,
  protectedEntry,
  type Direction,
  type ProtectedEntry,
  type Status,
  type SyncResult,
} from "../api";
import { bytes, relative, useNow, when } from "../format";
import { renderText } from "../text";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";

export function SyncPanel({ status, onChanged }: { status: Status | null; onChanged: () => void }) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState<Direction | null>(null);
  const [result, setResult] = useState<SyncResult | null>(null);
  const [error, setError] = useState("");
  const [asking, setAsking] = useState(false);
  // A manual upload the service held back as a protected entry, waiting for
  // "push anyway".
  const [guarded, setGuarded] = useState<ProtectedEntry | null>(null);
  // The masked clipboard's text, fetched only when the eye is pressed.
  const [revealed, setRevealed] = useState<string | null>(null);
  const [revealing, setRevealing] = useState(false);
  const [pausing, setPausing] = useState(false);

  // "changed 2 min ago" counts up on its own; without this it is only as fresh
  // as the last push from the service.
  useNow();

  const run = async (d: Direction, planId?: string) => {
    setBusy(d);
    setError("");
    try {
      const res = await api.sync(d, planId);
      setResult(res);
      setAsking(false);
      setGuarded(null);
      onChanged();
    } catch (err) {
      // A protected entry is a question too: push it anyway, or not. A
      // confirmation that finds the clipboard changed comes back as a new
      // question about what is there now.
      const guard = protectedEntry(err);
      if (guard) {
        setResult(null);
        setAsking(false);
        setGuarded(guard);
        return;
      }
      // Any other 409 is the service saying it cannot tell which side is
      // newer. That is a question, not a failure: ask it instead of
      // reporting it.
      if (err instanceof ApiError && err.status === 409) {
        setResult(null);
        setAsking(true);
      } else {
        setResult(null);
        setError(err instanceof Error ? err.message : String(err));
      }
    } finally {
      setBusy(null);
    }
  };

  // One button for both directions of auto-sync: pause for five minutes, or
  // resume. The notice above every tab says how long is left.
  const togglePause = async (paused: boolean) => {
    setPausing(true);
    setError("");
    try {
      await api.setPaused(paused);
      onChanged();
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setPausing(false);
    }
  };

  // What was revealed belongs to the clipboard it was revealed for: a new
  // copy hides it again.
  const clipKey = status
    ? `${status.clipboard.changed_at ?? ""}|${status.clipboard.bytes}|${status.clipboard.sensitive ? 1 : 0}`
    : "";
  useEffect(() => setRevealed(null), [clipKey]);

  const reveal = async () => {
    if (revealed !== null) {
      setRevealed(null);
      return;
    }
    setRevealing(true);
    try {
      const res = await api.revealClipboard();
      setRevealed(res.preview);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setRevealing(false);
    }
  };

  if (!status) {
    return (
      <div className="row">
        <span className="spinner" />
        <span className="muted">{t("sync.reading")}</span>
      </div>
    );
  }

  if (!status.in_group) {
    return (
      <>
        <h1>{t("sync.title")}</h1>
        <p className="lede">{t("common.notInGroup")}</p>
        <div className="empty">
          <Trans i18nKey="sync.openPairing" components={{ strong: <strong /> }} />
        </div>
      </>
    );
  }

  const clip = status.clipboard;
  const kind = clip.kind === "image" || clip.kind === "file" ? clip.kind : "text";
  const known = status.direction_known;

  return (
    <>
      <h1>{t("sync.title")}</h1>
      <p className="lede">
        {known ? (
          <Trans
            i18nKey={status.suggested_direction === "download" ? "sync.wouldDownload" : "sync.wouldUpload"}
            components={{ strong: <strong /> }}
            values={{ changed: relative(clip.changed_at), latest: relative(status.latest?.created_at) }}
          />
        ) : (
          t("sync.directionUnknown")
        )}
      </p>

      <section className="group">
        <div className="row">
          <button
            className="action primary"
            disabled={busy !== null}
            onClick={() => void (known ? run("auto") : setAsking(true))}
          >
            {busy === "auto" ? <span className="spinner" /> : <Icon name="sync" size={16} />}
            {busy === "auto" ? t("sync.syncing") : t("sync.syncNow")}
          </button>
          <button className="action" disabled={busy !== null} onClick={() => void run("upload")}>
            <Icon name="upload" size={16} />
            {busy === "upload" ? t("sync.uploading") : t("sync.upload")}
          </button>
          <button className="action" disabled={busy !== null} onClick={() => void run("download")}>
            <Icon name="download" size={16} />
            {busy === "download" ? t("sync.downloading") : t("sync.download")}
          </button>
          {status.pause?.paused ? (
            <button className="action push-right" disabled={pausing} onClick={() => void togglePause(false)}>
              <Icon name="play" size={16} />
              {t("sync.resume")}
            </button>
          ) : (
            <button
              className="action quiet push-right"
              disabled={pausing || !status.pause?.available}
              title={
                status.pause?.available
                  ? t("sync.pauseWhy")
                  : t("sync.pauseUnavailable")
              }
              onClick={() => void togglePause(true)}
            >
              <Icon name="pause" size={16} />
              {t("sync.pause")}
            </button>
          )}
        </div>

        {error ? (
          <div className="notice error" style={{ marginTop: "0.9rem" }}>
            <Icon name="alert" />
            <span>{error}</span>
          </div>
        ) : null}
        {result ? (
          <div
            className={`notice ${result.changed ? "ok" : "info"}`}
            style={{ marginTop: "0.9rem" }}
            role="status"
          >
            <Icon name={result.changed ? "check" : "info"} />
            <span>{renderText(result.message)}</span>
          </div>
        ) : null}
      </section>

      <section className="group">
        <h2>{t("sync.clipboard.title")}</h2>
        <div className="card">
          {!clip.available ? (
            <p className="muted">{t("common.noClipboard")}</p>
          ) : clip.empty ? (
            <p className="muted">{t("sync.clipboard.empty")}</p>
          ) : (
            <>
              <div className="spread">
                <span className="row tight">
                  <Icon
                    name={kind}
                    size={16}
                  />
                  <strong>{t(`sync.clipboard.kind.${kind}`)}</strong>
                  {clip.filename ? <span className="muted">{clip.filename}</span> : null}
                  <span className="muted">{bytes(clip.bytes)}</span>
                </span>
                <span className="muted small" title={when(clip.changed_at)}>
                  {t("sync.clipboard.changed", { when: relative(clip.changed_at) })}
                </span>
              </div>
              {clip.sensitive ? (
                <div className="masked">
                  <span className="row tight">
                    <Icon name="lock" size={15} />
                    <span>
                      <strong>{t(`sync.clipboard.sensitive.${kind}`)}</strong>
                      {clip.kind === "text" && clip.chars ? (
                        <span className="muted"> · {t("sync.clipboard.characters", { count: clip.chars })}</span>
                      ) : null}
                      {clip.sensitive_reason ? (
                        <span className="muted"> · {renderText(clip.sensitive_reason)}</span>
                      ) : null}
                    </span>
                  </span>
                  {clip.kind === "text" ? (
                    <button
                      type="button"
                      className="icon-button"
                      aria-label={revealed !== null ? t("common.hide") : t("common.show")}
                      title={revealed !== null ? t("common.hide") : t("common.show")}
                      disabled={revealing}
                      onClick={() => void reveal()}
                    >
                      <Icon name={revealed !== null ? "eye-off" : "eye"} size={16} />
                    </button>
                  ) : null}
                </div>
              ) : null}
              {clip.sensitive && revealed ? <pre className="preview mono">{revealed}</pre> : null}
              {!clip.sensitive && clip.preview ? (
                <pre className="preview mono">{clip.preview}</pre>
              ) : null}
            </>
          )}
          {status.sensitive_note ? (
            <p className="muted small row tight" style={{ marginTop: "0.6rem" }}>
              <Icon name="lock" size={13} />
              <span>
                {t("sync.clipboard.heldBack", { reason: renderText(status.sensitive_note.reason) })}
              </span>
            </p>
          ) : null}
          {clip.error ? (
            <div className="notice error" style={{ marginTop: "0.6rem" }}>
              <Icon name="alert" />
              <span>{renderText(clip.error)}</span>
            </div>
          ) : null}
        </div>
      </section>

      <section className="group">
        <h2>{t("sync.group.title")}</h2>
        <div className="card">
          <dl className="facts">
            <dt>{t("common.relay")}</dt>
            <dd className="mono">{status.server_url}</dd>
            <dt>{t("common.keyGeneration")}</dt>
            <dd>{t("common.epoch", { epoch: status.epoch })}</dd>
            <dt>{t("common.keysStoredIn")}</dt>
            <dd>{status.keystore}</dd>
            <dt>{t("sync.group.latest")}</dt>
            <dd>
              {status.latest
                ? `${bytes(status.latest.size)} · ${when(status.latest.created_at)}`
                : t("sync.group.latestNone")}
            </dd>
            <dt>{t("sync.group.lastSync")}</dt>
            <dd title={when(status.last_sync)}>{relative(status.last_sync)}</dd>
          </dl>
          {status.last_error ? (
            <div className="notice error" style={{ marginTop: "0.9rem" }}>
              <Icon name="alert" />
              <span>{renderText(status.last_error)}</span>
            </div>
          ) : null}
        </div>
      </section>

      {/*
        "Push anyway?" Cancel is first and takes the focus: the safe answer is
        the one a stray Enter gives.
      */}
      <Modal
        open={guarded !== null}
        title={t("sync.guard.title")}
        onClose={() => setGuarded(null)}
        footer={
          <>
            <button className="action" data-autofocus onClick={() => setGuarded(null)}>
              {t("common.cancel")}
            </button>
            <button
              className="action primary"
              disabled={busy !== null}
              onClick={() => guarded && void run("upload", guarded.planId)}
            >
              {busy === "upload" ? <span className="spinner" /> : <Icon name="upload" size={16} />}
              {t("sync.guard.confirm")}
            </button>
          </>
        }
      >
        {/* The same warning as the store's Save clipboard asks with. */}
        <div className="notice warn">
          <Icon name="lock" />
          <span>
            {guarded?.reason
              ? t("sync.guard.bodyReason", { reason: renderText(guarded.reason) })
              : t("sync.guard.body")}
          </span>
        </div>
      </Modal>

      {/*
        The direction chooser. It replaces the old behaviour — a disabled "Sync
        now" and a paragraph explaining why — because a disabled button with an
        explanation is a question the user has to answer anyway, asked in the
        one form they cannot answer.
      */}
      <Modal
        open={asking}
        title={t("sync.choose.title")}
        onClose={() => setAsking(false)}
        footer={
          <button className="action" onClick={() => setAsking(false)}>
            {t("common.cancel")}
          </button>
        }
      >
        <p className="muted">{t("sync.choose.why")}</p>
        {/*
          The icon is a sibling of the text rather than part of the title, so
          it forms its own column and the two lines of text line up with each
          other instead of with the glyph.
        */}
        <div className="choice-list">
          <button
            className="action choice"
            disabled={busy !== null}
            onClick={() => void run("upload")}
          >
            <Icon name="upload" size={18} />
            <span className="choice-body">
              <span className="choice-title">{t("sync.choose.up")}</span>
              <span className="choice-why">{t("sync.choose.upWhy")}</span>
            </span>
          </button>
          <button
            className="action choice"
            disabled={busy !== null}
            onClick={() => void run("download")}
          >
            <Icon name="download" size={18} />
            <span className="choice-body">
              <span className="choice-title">{t("sync.choose.down")}</span>
              <span className="choice-why">{t("sync.choose.downWhy")}</span>
            </span>
          </button>
        </div>
        {status.latest ? (
          <p className="muted small" style={{ marginTop: "0.9rem" }}>
            {t("sync.choose.latest", {
              size: status.latest.size,
              when: when(status.latest.created_at),
            })}
          </p>
        ) : (
          <p className="muted small" style={{ marginTop: "0.9rem" }}>
            {t("sync.choose.latestNone")}
          </p>
        )}
      </Modal>
    </>
  );
}
