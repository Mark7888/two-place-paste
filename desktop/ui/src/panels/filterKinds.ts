// The filter kinds in the words the filter editor and its dialogs use.

import { t } from "i18next";
import type { FilterKind } from "../api";

export const KINDS: readonly FilterKind[] = ["contains", "prefix", "suffix", "regex", "exact"];

/** kindLabel names a kind; one from a newer version is shown as it is. */
export function kindLabel(kind: string): string {
  const known = KINDS.find((k) => k === kind);
  return known ? t(`filters.kind.${known}`) : kind;
}
