/**
 * The app's language and texts, wired to the device. The rule is in
 * language.ts and the texts in texts.ts, both of which run in Node.
 */

import { useEffect, useSyncExternalStore } from 'react';
import { AppState } from 'react-native';

import { catalogs } from '../../locales';
import { appInfo, secureStore } from '../../platform';
import { setPreferredLanguages } from './format';
import { LanguageStore, type LanguageState } from './language';
import { startTexts } from './texts';

const texts = startTexts(catalogs);

/** languages lists the languages to choose from. One is no choice: hide the picker. */
export const languages: readonly { tag: string; name: string }[] = Object.entries(catalogs)
  .map(([tag, catalog]) => ({ tag, name: catalog._meta.name }))
  // By code point rather than localeCompare, which follows the phone.
  .sort((a, b) => (a.tag === 'en' ? -1 : b.tag === 'en' ? 1 : a.name < b.name ? -1 : 1));

const store = new LanguageStore({
  available: Object.keys(catalogs),
  system: appInfo,
  store: secureStore,
  apply: (tag) => void texts.changeLanguage(tag),
});

/** chooseLanguage sets the app's language; it rejects when the system would not keep it. */
export const chooseLanguage = (tag: string): Promise<void> => store.choose(tag);

/** previewLanguage shows a language on the first-run screen without choosing it. */
export const previewLanguage = (tag: string): void => store.preview(tag);

/** setExistingInstall is told by the session, once, whether this install was in use before. */
export const setExistingInstall = (existing: boolean): void => store.setExisting(existing);

/** useLanguage is the language the app is in. */
export function useLanguage(): LanguageState {
  return useSyncExternalStore(store.subscribe, store.snapshot);
}

/**
 * refreshLanguage reads the language from the system again, and the phone's own
 * languages, whose region decides how a date is written. It never rejects.
 */
export async function refreshLanguage(): Promise<void> {
  await Promise.all([
    store.refresh(),
    appInfo.preferredLanguages().then(setPreferredLanguages, () => undefined),
  ]);
}

/**
 * useLanguageSync keeps the language current while a window of the app is up.
 * Each surface mounts it once: the shell, the tile's panel and the share panel,
 * either of which may be all there is of the app.
 *
 * It is read from here rather than when the process starts: before Android 13
 * the system has the answer only once a window exists.
 */
export function useLanguageSync(sessionReady: boolean): void {
  useEffect(() => {
    if (!sessionReady) {
      return undefined;
    }
    void refreshLanguage();
    const subscription = AppState.addEventListener('change', (state) => {
      if (state === 'active') {
        void refreshLanguage();
      }
    });
    return () => subscription.remove();
  }, [sessionReady]);
}
