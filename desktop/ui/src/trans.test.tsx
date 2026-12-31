import { renderToStaticMarkup } from "react-dom/server";
import { Trans } from "react-i18next";
import { beforeEach, expect, test, vi } from "vitest";
import { startI18n } from "./i18n";

vi.mock("./api", () => ({ hasToken: false, api: {} }));

beforeEach(startI18n);

// Trans reads tags out of a text after its values are filled in, so a name the
// user or another device chose goes in as a component, which is never read.
test("a name that looks like markup is shown as it is", () => {
  const name = "<strong>x</strong> {{name}} $t(common.ok)";
  const html = renderToStaticMarkup(
    <Trans i18nKey="devices.revokeWhy" components={{ name: <strong>{name}</strong> }} />,
  );
  expect(html).toBe(
    "A new group key will be generated and given to the devices below. " +
      "<strong>&lt;strong&gt;x&lt;/strong&gt; {{name}} $t(common.ok)</strong> " +
      "loses access immediately and cannot rejoin without pairing again.",
  );
});

test("a text's own tags and byte counts are filled in", () => {
  const html = renderToStaticMarkup(
    <Trans
      i18nKey="store.space.used"
      components={{ muted: <span className="muted" /> }}
      values={{ used: 1024, max: 2048 }}
    />,
  );
  expect(html).toBe('1.0 KB<span class="muted"> of 2.0 KB</span>');
});
