import { useTranslation } from "react-i18next";
import { Icon } from "./Icon";

/**
 * OutdatedNotice says the relay no longer serves this version of the app
 * (SPEC §5.3). It is not a revocation: the group and its keys are untouched,
 * and once the app is updated it connects as before. It stays until then,
 * because nothing syncs meanwhile.
 */
export function OutdatedNotice({ onCheck }: { onCheck: () => void }) {
  const { t } = useTranslation();
  return (
    <div className="notice warn" role="status">
      <Icon name="alert" />
      <span className="grow">{t("app.outdated")}</span>
      <button type="button" className="action" onClick={onCheck}>
        <Icon name="refresh" size={15} />
        {t("common.checkForUpdates")}
      </button>
    </div>
  );
}
