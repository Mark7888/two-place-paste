import i18next, { t } from 'i18next';

import { formatSize, locale, setPreferredLanguages } from '../i18n/format';

afterEach(async () => {
  setPreferredLanguages([]);
  await i18next.changeLanguage('en');
});

test('numbers and dates follow the app’s language, in the phone’s region', async () => {
  expect(locale()).toBe('en');
  setPreferredLanguages(['hu-HU', 'en-GB', 'en-US']);
  expect(locale()).toBe('en-GB');
  await i18next.changeLanguage('de');
  expect(locale()).toBe('de');
  expect(formatSize(1.5 * (1 << 20))).toBe('1,5 MB');
});

test('a byte count in a text is shown as a size', () => {
  expect(t('space.usageBytes', { used: 1536, max: 50 * (1 << 20) })).toBe('1.5 KB of 50 MB');
});
