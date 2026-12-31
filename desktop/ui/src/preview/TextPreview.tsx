import { useTranslation } from "react-i18next";
import { Caption } from "./Caption";
import type { PreviewProps } from "./index";

/** TextPreview shows a text entry or a text file as text — an HTML file is
 *  its source, never a page. */
export function TextPreview({ preview, action }: PreviewProps) {
  const { t } = useTranslation();
  return (
    <>
      <pre className="preview mono">{preview.text}</pre>
      <Caption preview={preview} note={preview.truncated ? t("preview.truncated") : undefined} action={action} />
    </>
  );
}
