const { getDefaultConfig, mergeConfig } = require('@react-native/metro-config');

/**
 * Metro bundles `src/` for the app. The crypto vectors under `/spec` are read
 * by the Jest tests through the filesystem and are deliberately not part of
 * the bundle: nothing the app ships needs them.
 *
 * `unstable_allowRequireContext` lets `src/app/i18n/catalogs.ts` take in
 * whatever languages `src/locales` holds, so that adding one is adding a file
 * (docs/internal/plans/localization.md, D12).
 *
 * @type {import('@react-native/metro-config').MetroConfig}
 */
module.exports = mergeConfig(getDefaultConfig(__dirname), {
  transformer: { unstable_allowRequireContext: true },
});
