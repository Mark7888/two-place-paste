import "i18next";
import type en from "../../internal/i18n/locales/en.json";

// Types every key from the English catalog, so a key it lacks fails the
// typecheck instead of showing up on the screen.
declare module "i18next" {
  interface CustomTypeOptions {
    defaultNS: "translation";
    resources: { translation: typeof en };
  }
}
