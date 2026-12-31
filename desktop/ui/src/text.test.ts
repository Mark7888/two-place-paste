import i18next from "i18next";
import { beforeEach, expect, test, vi } from "vitest";
import { startI18n } from "./i18n";
import { renderText, textFrom } from "./text";

vi.mock("./api", () => ({ hasToken: false, api: {} }));

beforeEach(async () => {
  await startI18n();
  i18next.removeResourceBundle("xx", "translation");
});

test("words a text with its values", () => {
  expect(renderText({ key: "skipped.upload", params: { size: 1536, limit: 1 << 20 } })).toBe(
    "Not uploaded automatically: 1.5 KB is over your 1.0 MB auto-upload limit. Use Upload to send it.",
  );
});

test("words a reason inside a sentence", () => {
  const reason = { key: "sensitive.detector", params: { name: { key: "filters.detectors.jwt.title" } } };
  expect(renderText({ key: "filters.importDialog.invalidReason", params: { reason } })).toBe(
    `Can't import: matches built-in filter “${i18next.t("filters.detectors.jwt.title")}”`,
  );
});

test("joins a list the way the language does", () => {
  const list = [{ key: "filters.importDialog.change.value" }, { key: "filters.importDialog.change.label" }];
  expect(renderText({ key: "filters.importDialog.changes", params: { list } })).toBe(
    "Update — changes the value and the label",
  );
});

test("shows a value that looks like a template as it is", () => {
  expect(renderText({ key: "sensitive.filter", params: { label: "{{size}} $t(common.back)" } })).toBe(
    "matches custom filter “{{size}} $t(common.back)”",
  );
});

test("follows the app's language, and is English where that has no text", async () => {
  i18next.addResourceBundle("xx", "translation", { errors: { update: { check: "Xx: {{reason}}" } } });
  await i18next.changeLanguage("xx");
  expect(renderText({ key: "errors.update.check", params: { reason: { key: "errors.update.checksum" } } })).toBe(
    "Xx: The download does not match its manifest.",
  );
  await i18next.changeLanguage("en");
});

test("picks the plural by the count", () => {
  expect(renderText({ key: "filters.export.copied", params: { count: 1 } })).toContain("1 custom filter ");
  expect(renderText({ key: "filters.export.copied", params: { count: 2 } })).toContain("2 custom filters ");
});

test("nothing to say is empty", () => {
  expect(renderText(undefined)).toBe("");
  expect(textFrom("an older answer")).toBeUndefined();
  expect(textFrom({ key: "results.nothing" })).toEqual({ key: "results.nothing" });
});
