/**
 * The notice for a paused auto-sync, shown above every tab: what is held, how
 * long for, and the button that ends it now. It counts down on its own, and
 * goes when the service says the pause has ended.
 */

import { useState } from "react";
import { Trans, useTranslation } from "react-i18next";
import { api, type PauseView } from "../api";
import { clock, useNow } from "../format";
import { Icon } from "./Icon";

/** minutesLeft is how long until a timestamp, rounded up to a minute. */
function minutesLeft(iso: string): number {
  return Math.max(1, Math.ceil((new Date(iso).getTime() - Date.now()) / 60_000));
}

export function PauseNotice({
  pause,
  onChanged,
  onError,
}: {
  pause: PauseView;
  onChanged: () => void;
  onError: (message: string) => void;
}) {
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  useNow(15_000);

  if (!pause.paused || !pause.until) return null;

  const resume = async () => {
    setBusy(true);
    try {
      await api.setPaused(false);
      onChanged();
    } catch (err) {
      onError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div className="notice warn" role="status">
      <Icon name="pause" />
      <span className="grow">
        <Trans
          i18nKey="app.paused"
          components={{ strong: <strong /> }}
          values={{ time: clock(pause.until), minutes: minutesLeft(pause.until) }}
        />
      </span>
      <button type="button" className="action quiet" disabled={busy} onClick={() => void resume()}>
        <Icon name="play" size={15} />
        {t("common.resume")}
      </button>
    </div>
  );
}
