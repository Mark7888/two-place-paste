/**
 * Sizes, dates and times as the app shows them, in the app's language
 * (docs/internal/plans/localization.md, D14). It imports nothing from React
 * Native, so it is tested in Node.
 */

import i18next, { t } from 'i18next';

let preferred: readonly string[] = [];

/**
 * setPreferredLanguages is told the phone's own languages, which carry the
 * region that a catalog's tag lacks: English alone would give someone in
 * Britain American dates.
 */
export function setPreferredLanguages(tags: readonly string[]): void {
  preferred = tags;
}

/** locale is what numbers and dates are formatted in: the app's language, in the phone's regional form of it if it has one. */
export function locale(): string {
  const app = i18next.language || 'en';
  return preferred.find((tag) => tag.toLowerCase().startsWith(`${app.toLowerCase()}-`)) ?? app;
}

const SIZE_UNITS = ['units.kilobytes', 'units.megabytes', 'units.gigabytes'] as const;

/**
 * formatSize renders a byte count for people: "512 B", "3.4 KB", "12 MB".
 *
 * Units are binary (1 KB = 1024 bytes), like the desktop's. One decimal below
 * 10 of a unit and whole numbers above, so a list of sizes stays short and
 * still tells 1.2 MB from 1.8 MB.
 */
export function formatSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 1024) {
    return t('units.bytes', { n: Math.max(0, Math.round(bytes) || 0).toString() });
  }
  let value = bytes;
  let unit = -1;
  while (value >= 1024 && unit < SIZE_UNITS.length - 1) {
    value /= 1024;
    unit++;
  }
  // 1023.96 KB rounds to "1024 KB"; say "1.0 MB" instead.
  if (value >= 1023.5 && unit < SIZE_UNITS.length - 1) {
    value /= 1024;
    unit++;
  }
  const digits = value < 10 ? 1 : 0;
  const n = new Intl.NumberFormat(locale(), {
    minimumFractionDigits: digits,
    maximumFractionDigits: digits,
    useGrouping: false,
  }).format(value);
  return t(SIZE_UNITS[unit], { n });
}

/** when renders a moment as a date and time. */
export function when(at: Date): string {
  return at.toLocaleString(locale());
}

/** day renders a moment as a date alone. */
export function day(at: Date): string {
  return at.toLocaleDateString(locale());
}

/** clock renders a moment as the time of day alone. */
export function clock(at: Date): string {
  return at.toLocaleTimeString(locale());
}
