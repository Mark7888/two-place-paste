/**
 * The texts the service sends (docs/internal/plans/localization.md, D7).
 *
 * The service never writes a sentence: it names one, and hands over the values
 * that go in it. They are put together here, in the language the page is in.
 */

import { t } from "i18next";
import { locale } from "./format";

/** Text is a key of the catalog and its values. A value can be another Text,
 *  or a list of them, for a sentence that quotes a reason. */
export interface Text {
  key: string;
  params?: Record<string, unknown>;
}

// The service's keys are checked against en.json by a Go test, which the type
// of t cannot know.
const untyped = t as unknown as (key: string, params: Record<string, unknown>) => string;

function isText(v: unknown): v is Text {
  return typeof v === "object" && v !== null && "key" in v && typeof v.key === "string";
}

/** textFrom reads a Text out of an answer whose shape is not known. */
export function textFrom(v: unknown): Text | undefined {
  return isText(v) ? v : undefined;
}

/** renderText words a text from the service, or is empty when there is none. */
export function renderText(text: Text | undefined): string {
  if (!text) return "";
  const params: Record<string, unknown> = {};
  for (const [name, v] of Object.entries(text.params ?? {})) params[name] = value(v);
  return untyped(text.key, params);
}

function value(v: unknown): unknown {
  if (isText(v)) return renderText(v);
  if (Array.isArray(v)) {
    return new Intl.ListFormat(locale(), { type: "conjunction" }).format(v.map((item) => String(value(item))));
  }
  return v;
}
