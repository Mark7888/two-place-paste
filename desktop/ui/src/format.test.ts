import i18next from "i18next";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { bytes, clock, day, daysLeft, locale, relative, when } from "./format";
import { startI18n } from "./i18n";

vi.mock("./api", () => ({ hasToken: false, api: {} }));

const NOW = new Date("2027-05-10T12:00:00Z");
const ago = (secs: number) => new Date(NOW.getTime() - secs * 1000).toISOString();
const inDays = (n: number) => new Date(NOW.getTime() + n * 86_400_000).toISOString();

beforeEach(async () => {
  vi.useFakeTimers({ now: NOW, toFake: ["Date"] });
  vi.stubGlobal("navigator", { languages: [] });
  await startI18n();
  await i18next.changeLanguage("en");
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test.each([
  [0, "0 B"],
  [1023, "1,023 B"],
  [1024, "1.0 KB"],
  [1_572_864, "1.5 MB"],
  [2 * 1024 ** 3, "2.0 GB"],
])("bytes(%i) is %s", (n, want) => {
  expect(bytes(n)).toBe(want);
});

test("a byte count in a text is formatted by the text", () => {
  expect(i18next.t("app.uploadingLarge", { done: 1024, total: 1_572_864 })).toBe(
    "Uploading a large item — 1.0 KB of 1.5 MB",
  );
});

test.each([
  [undefined, "never"],
  [ago(1), "just now"],
  [ago(30), "30 s ago"],
  [ago(120), "2 min ago"],
  [ago(7200), "2 h ago"],
])("relative(%s) is %s", (iso, want) => {
  expect(relative(iso)).toBe(want);
});

test("daysLeft counts in words where the language has them", async () => {
  expect(daysLeft(inDays(0.1))).toBe("today");
  expect(daysLeft(inDays(1))).toBe("tomorrow");
  expect(daysLeft(inDays(5))).toBe("in 5 days");
  await i18next.changeLanguage("hu");
  expect(daysLeft(inDays(1))).toBe("holnap");
});

test("numbers and dates follow the app's language, not the browser's", async () => {
  vi.stubGlobal("navigator", { languages: ["en-US"] });
  await i18next.changeLanguage("hu");
  expect(bytes(1536)).toBe("1,5 KB");
  expect(day("2027-05-05T12:00:00Z")).toBe("2027. május 5.");
});

test("the browser's regional form of the app's language is used", () => {
  vi.stubGlobal("navigator", { languages: ["hu-HU", "en-GB", "en-US"] });
  expect(locale()).toBe("en-GB");
  expect(day("2027-05-05T12:00:00Z")).toBe("5 May 2027");
  expect(clock("2027-05-05T15:04:00Z")).not.toMatch(/PM/i);
});

test("a time that is not there is a dash", () => {
  expect(when(undefined)).toBe("—");
  expect(day("not a date")).toBe("—");
});
