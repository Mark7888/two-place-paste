/**
 * The out-of-space banners and popup (SPEC §7).
 *
 * Two banners are advice: the store is nearly full, and history entries were
 * removed early to make room. Each closes with X until it is next triggered,
 * and Settings can hide both for good. A save or upload the relay refused for
 * lack of room is a failure, so it is a popup and always shown.
 *
 * The service keeps all of it, not this page: a refusal from auto-watch, or
 * an eviction, most likely happened while no window was open. When the relay
 * names its operator's website, every one of them offers to open it.
 */

import { useTranslation } from "react-i18next";
import { t as translate } from "i18next";
import type { SpaceBanner, SpaceFailure, SpaceView } from "../api";
import { Icon } from "./Icon";
import { Modal } from "./Modal";

/** operatorHost is the host a link to the operator's website shows. */
export function operatorHost(url: string): string {
  try {
    return new URL(url).host;
  } catch {
    return url;
  }
}

/** OperatorLink opens the operator's website in a new tab. */
export function OperatorLink({ url, className }: { url: string; className?: string }) {
  const { t } = useTranslation();
  return (
    <a className={className} href={url} target="_blank" rel="noopener noreferrer">
      {t("app.operatorWebsite")}
    </a>
  );
}

const failureKeys = {
  store_full: "storeFull",
  relay_store_full: "relayStoreFull",
  relay_full: "relayFull",
} as const satisfies Record<SpaceFailure, string>;

/** storeUsage names how full the store is, by whichever limits it has. */
function storeUsage(space: SpaceView): string {
  const size = { used: space.store_used_bytes, max: space.store_max_bytes };
  const items = { items: space.store_used_items, count: space.store_max_items };
  if (space.store_max_items <= 0) return translate("space.usageBytes", size);
  if (space.store_max_bytes <= 0) return translate("space.usageItems", items);
  return translate("space.usageBoth", { ...size, ...items });
}

export function SpaceNotices({
  space,
  operatorUrl,
  onDismiss,
}: {
  space: SpaceView;
  operatorUrl?: string;
  onDismiss: (banner: SpaceBanner) => void;
}) {
  const { t } = useTranslation();
  const failure = space.failure ? failureKeys[space.failure] : null;
  const link = operatorUrl ? <OperatorLink url={operatorUrl} className="action quiet" /> : null;
  const close = (banner: SpaceBanner) => (
    <button
      type="button"
      className="icon-button"
      aria-label={t("common.close")}
      title={t("common.close")}
      onClick={() => onDismiss(banner)}
    >
      <Icon name="close" size={16} />
    </button>
  );

  return (
    <>
      {space.store_nearly_full ? (
        <div className="notice warn space" role="status">
          <Icon name="store" />
          <span className="grow">{t("space.nearlyFull", { usage: storeUsage(space) })}</span>
          {link}
          {close("store")}
        </div>
      ) : null}
      {space.evicted > 0 ? (
        <div className="notice warn space" role="status">
          <Icon name="history" />
          <span className="grow">{t("space.evicted", { count: space.evicted })}</span>
          {link}
          {close("evicted")}
        </div>
      ) : null}
      <Modal
        open={failure !== null}
        title={failure ? t(`space.${failure}.title`) : ""}
        onClose={() => onDismiss("failure")}
        footer={
          <>
            {operatorUrl ? <OperatorLink url={operatorUrl} className="action" /> : null}
            <button type="button" className="action primary" onClick={() => onDismiss("failure")}>
              {t("common.ok")}
            </button>
          </>
        }
      >
        <p>{failure ? t(`space.${failure}.body`) : null}</p>
      </Modal>
    </>
  );
}
