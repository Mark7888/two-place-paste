import i18next from "i18next";
import { beforeEach, expect, test, vi } from "vitest";
import { api } from "./api";
import { languages, setLanguage, startI18n } from "./i18n";

vi.mock("./api", () => ({
  hasToken: true,
  api: { languages: vi.fn(), catalog: vi.fn() },
}));

const list = [
  { tag: "en", name: "English", english_name: "English" },
  { tag: "hu", name: "Magyar", english_name: "Hungarian" },
  { tag: "de", name: "Deutsch", english_name: "German" },
];

beforeEach(async () => {
  vi.mocked(api.languages).mockReset().mockResolvedValue({ language: "en", languages: list });
  vi.mocked(api.catalog).mockReset().mockResolvedValue({ common: { back: "Vissza", continue: "" } });
  await startI18n();
  i18next.removeResourceBundle("hu", "translation");
  i18next.removeResourceBundle("de", "translation");
});

test("starts in the language the service names", async () => {
  vi.mocked(api.languages).mockResolvedValue({ language: "hu", languages: list });
  await startI18n();
  expect(i18next.t("common.back")).toBe("Vissza");
  expect(languages()).toHaveLength(3);
});

test("a text a language lacks, or has empty, is shown in English", async () => {
  await setLanguage("hu");
  expect(i18next.t("setup.title")).toBe("Set up TwoPlacePaste");
  expect(i18next.t("common.continue")).toBe("Continue");
});

test("starts in English when the service does not answer", async () => {
  vi.mocked(api.languages).mockRejectedValue(new Error("gone"));
  await startI18n();
  expect(i18next.t("common.back")).toBe("Back");
});

test("a catalog that cannot be loaded leaves the language as it is", async () => {
  vi.mocked(api.catalog).mockRejectedValue(new Error("gone"));
  await expect(setLanguage("hu")).rejects.toThrow("gone");
  expect(i18next.language).toBe("en");
});

test("the later of two quick picks wins, whichever loads first", async () => {
  let arrive: (c: Record<string, unknown>) => void = () => undefined;
  vi.mocked(api.catalog).mockImplementation((tag) =>
    tag === "hu" ? new Promise((resolve) => (arrive = resolve)) : Promise.resolve({ common: { back: "Zurück" } }),
  );
  const first = setLanguage("hu");
  await setLanguage("de");
  arrive({});
  await first;
  expect(i18next.t("common.back")).toBe("Zurück");
});
