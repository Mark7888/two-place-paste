import { useTranslation } from "react-i18next";
import { Caption } from "./Caption";
import type { PreviewProps } from "./index";

/** ImagePreview draws an image the service inlined as a data URL. It is
 *  always an <img>: that is what keeps an SVG's scripts from running. */
export function ImagePreview({ preview, action }: PreviewProps) {
  const { t } = useTranslation();
  if (preview.image_too_large || !preview.image_data_url) {
    return <Caption preview={preview} note={t("preview.tooLarge")} action={action} />;
  }
  return (
    <>
      <img className="preview-image" src={preview.image_data_url} alt={t("preview.imageAlt")} />
      <Caption preview={preview} action={action} />
    </>
  );
}
