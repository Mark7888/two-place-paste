import { describe, expect, it } from "vitest";
import type { EntryView, StoreView } from "./api";
import { currentEntries, forgetChanged, type Lists } from "./lists";

const entry = (id: string, expires: string) => ({ id, expires_at: expires }) as EntryView;
const ids = (lists: Lists, now: number) => currentEntries(lists, now)?.map((e) => e.id);

describe("remembered lists", () => {
  const now = Date.parse("2026-01-02T00:00:00Z");

  it("leave out entries that expired meanwhile", () => {
    const lists: Lists = {
      history: { entries: [entry("new", "2026-01-02T01:00:00Z"), entry("old", "2026-01-01T23:00:00Z")] },
    };
    expect(ids(lists, now)).toEqual(["new"]);
    expect(currentEntries({}, now)).toBeNull();
  });

  it("drop an entry the relay removed, and a store that changed", () => {
    const lists: Lists = {
      history: { entries: [entry("a", "2026-01-03T00:00:00Z"), entry("b", "2026-01-03T00:00:00Z")] },
      store: {} as StoreView,
    };
    forgetChanged(lists, { kind: "evicted", at: "", entry_id: "a" });
    expect(ids(lists, now)).toEqual(["b"]);
    expect(lists.store).toBeDefined();
    forgetChanged(lists, { kind: "store", at: "" });
    expect(lists.store).toBeUndefined();
  });
});
