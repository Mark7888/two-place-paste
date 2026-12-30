/**
 * Sizes, dates and times as the app shows them, in the app's language
 * (docs/internal/plans/localization.md, D14).
 */

import i18next, { t } from "i18next";
import { useEffect, useState } from "react";

/**
 * locale is what numbers and dates are formatted in: the app's language, in the
 * regional form the browser asks for if it has one. English alone would give
 * someone in Britain American dates.
 */
export function locale(): string {
  const app = i18next.language || "en";
  const regional = typeof navigator === "undefined" ? [] : navigator.languages;
  return regional.find((l) => l.toLowerCase().startsWith(`${app.toLowerCase()}-`)) ?? app;
}

export function bytes(n: number): string {
  const whole = new Intl.NumberFormat(locale(), { maximumFractionDigits: 0 });
  const tenths = new Intl.NumberFormat(locale(), { minimumFractionDigits: 1, maximumFractionDigits: 1 });
  if (n < 1024) return t("units.bytes", { n: whole.format(n) });
  if (n < 1024 ** 2) return t("units.kilobytes", { n: tenths.format(n / 1024) });
  if (n < 1024 ** 3) return t("units.megabytes", { n: tenths.format(n / 1024 ** 2) });
  return t("units.gigabytes", { n: tenths.format(n / 1024 ** 3) });
}

/** when renders a timestamp as a date and time. */
export function when(iso?: string): string {
  const at = parse(iso);
  return at === null ? t("time.none") : at.toLocaleString(locale());
}

/** day renders a timestamp as a date alone. */
export function day(iso?: string): string {
  const at = parse(iso);
  if (at === null) return t("time.none");
  return at.toLocaleDateString(locale(), { year: "numeric", month: "long", day: "numeric" });
}

/** clock renders a timestamp as the time of day alone. */
export function clock(iso: string): string {
  return new Date(iso).toLocaleTimeString(locale(), { hour: "2-digit", minute: "2-digit" });
}

/** relative renders how long ago a timestamp was, as the date once that is over a day. */
export function relative(iso?: string): string {
  const at = parse(iso);
  if (at === null) return t("time.never");
  const secs = Math.round((Date.now() - at.getTime()) / 1000);
  if (secs < 5) return t("time.justNow");
  if (secs < 60) return t("time.secondsAgo", { n: secs });
  if (secs < 3600) return t("time.minutesAgo", { n: Math.round(secs / 60) });
  if (secs < 86400) return t("time.hoursAgo", { n: Math.round(secs / 3600) });
  return when(iso);
}

/** daysLeft renders how far off a timestamp is in days: "today", "tomorrow", "in 5 days". */
export function daysLeft(iso: string): string {
  const days = Math.max(0, Math.round((new Date(iso).getTime() - Date.now()) / 86_400_000));
  return new Intl.RelativeTimeFormat(locale(), { numeric: "auto" }).format(days, "day");
}

/** lowerFirst puts a reason, which the service writes as a sentence, mid-sentence. */
export function lowerFirst(s: string): string {
  return s.charAt(0).toLowerCase() + s.slice(1);
}

/**
 * useNow re-renders the caller on an interval, so a relative timestamp counts
 * up on its own.
 *
 * Without it "changed 2 min ago" is only ever as fresh as the last event from
 * the service — which, on a machine nobody is touching, is never: the line
 * says "2 min ago" for an hour. This is display only and asks the service for
 * nothing; the value itself still arrives by push.
 */
export function useNow(intervalMs = 30_000): void {
  const [, setTick] = useState(0);
  useEffect(() => {
    const id = window.setInterval(() => setTick((n) => n + 1), intervalMs);
    return () => window.clearInterval(id);
  }, [intervalMs]);
}

function parse(iso?: string): Date | null {
  if (!iso) return null;
  const at = new Date(iso);
  if (Number.isNaN(at.getTime()) || at.getTime() === 0) return null;
  return at;
}

/**
 * useExpiry reports whether an instant has passed, and re-renders when it does.
 *
 * A pairing code on screen after its expiry is worse than no code: it scans,
 * it looks live, and the failure only arrives on the device that read it. The
 * timer fires once, at the moment itself, rather than polling.
 */
export function useExpiry(iso?: string): boolean {
  const at = iso ? new Date(iso).getTime() : Number.NaN;
  const [expired, setExpired] = useState(() => Number.isFinite(at) && at <= Date.now());

  useEffect(() => {
    if (!Number.isFinite(at)) {
      setExpired(false);
      return;
    }
    const remaining = at - Date.now();
    if (remaining <= 0) {
      setExpired(true);
      return;
    }
    setExpired(false);
    const id = window.setTimeout(() => setExpired(true), remaining);
    return () => window.clearTimeout(id);
  }, [at]);

  return expired;
}
