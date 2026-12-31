/** The texts themselves: i18next, with every catalog this build has. */

import i18next, { type i18n } from 'i18next';
import { initReactI18next } from 'react-i18next';

import type { Catalog } from '../../locales';
import { formatSize } from './format';
import { ENGLISH } from './language';

/** startTexts sets i18next up, in English. It is done when it returns. */
export function startTexts(catalogs: Record<string, Catalog>): i18n {
  void i18next.use(initReactI18next).init({
    lng: ENGLISH,
    fallbackLng: ENGLISH,
    resources: Object.fromEntries(
      Object.entries(catalogs).map(([tag, catalog]) => [tag, { translation: catalog }]),
    ),
    // The catalogs are in the bundle, so there is nothing to wait for.
    initAsync: false,
    // React Native draws text, not HTML.
    interpolation: { escapeValue: false },
    // An empty text is one nobody has translated yet.
    returnEmptyString: false,
  });
  // {{size, bytes}} in a text: a byte count, shown as "1.5 MB".
  i18next.services.formatter?.add('bytes', (value) => formatSize(Number(value)));
  return i18next;
}
