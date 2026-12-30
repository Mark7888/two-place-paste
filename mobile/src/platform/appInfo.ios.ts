/**
 * iOS is deferred (SPEC §7.3): there is no iOS build yet, so there is no
 * version to report and no language to keep. An iOS build will read its
 * bundle's version here, and the app's language, which iOS keeps too.
 */

import type { AppInfoPort } from './types';

export const appInfo: AppInfoPort = {
  version: async () => ({ version: '', stamp: 0 }),
  preferredLanguages: async () => [],
  getAppLanguage: async () => '',
  setAppLanguage: async () => undefined,
};
