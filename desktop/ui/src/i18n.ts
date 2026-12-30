/**
 * The UI's texts (docs/internal/plans/localization.md).
 *
 * The catalogs are files in desktop/internal/i18n/locales, which the service
 * embeds and serves. English is also built into the page: it types the keys,
 * and it is what is shown when another language lacks a text or cannot be
 * loaded at all.
 */

import i18next from "i18next";
import { initReactI18next } from "react-i18next";
import en from "../../internal/i18n/locales/en.json";
import { api, hasToken, type Language } from "./api";
import { bytes } from "./format";

const ENGLISH = "en";

let available: readonly Language[] = [];
// The last language asked for, so that of two quick picks the later one wins
// even when its catalog arrives first.
let wanted = ENGLISH;

/** languages lists the languages to choose from. One is no choice: hide the picker. */
export function languages(): readonly Language[] {
  return available;
}

/**
 * startI18n sets the texts up in the app's language. It never rejects: when
 * the service does not answer, the app says so itself, in English.
 */
export async function startI18n(): Promise<void> {
  await i18next.use(initReactI18next).init({
    lng: ENGLISH,
    fallbackLng: ENGLISH,
    resources: { [ENGLISH]: { translation: en } },
    // React escapes what it renders.
    interpolation: { escapeValue: false },
    // An empty text is one nobody has translated yet.
    returnEmptyString: false,
  });
  // {{size, bytes}} in a text: a byte count, shown as "1.5 MB".
  i18next.services.formatter?.add("bytes", (value) => bytes(Number(value)));
  if (!hasToken) return;
  try {
    const view = await api.languages();
    available = view.languages;
    await setLanguage(view.language);
  } catch {
    // English, which is already set.
  }
}

/** setLanguage switches the app to a language, loading its catalog the first time. */
export async function setLanguage(tag: string): Promise<void> {
  wanted = tag;
  if (!i18next.hasResourceBundle(tag, "translation")) {
    i18next.addResourceBundle(tag, "translation", await api.catalog(tag));
  }
  if (wanted !== tag) return;
  await i18next.changeLanguage(tag);
  if (typeof document !== "undefined") document.documentElement.lang = tag;
}
