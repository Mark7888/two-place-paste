import type { EntryView, HistoryPage, RosterView, ServiceEvent, StoreView } from "./api";

/**
 * Lists is what History, Store and Devices last showed, so that a tab opened
 * again draws it at once and refreshes it, rather than starting from nothing.
 *
 * One belongs to one group and is held by App, in memory only: it has
 * filenames and item names in it, so it is never put in the browser's storage.
 * A change of group replaces the whole object. A request keeps the one it was
 * made for, so an answer that comes in after a switch is written to an object
 * nobody reads any more.
 */
export interface Lists {
  /** The first page. */
  history?: HistoryPage;
  /** The whole store, unfiltered and in the default order. */
  store?: StoreView;
  devices?: RosterView;
}

/** currentEntries is the remembered page without what has expired since. */
export function currentEntries(lists: Lists, now = Date.now()): EntryView[] | null {
  return lists.history?.entries.filter((e) => new Date(e.expires_at).getTime() > now) ?? null;
}

/** forgetChanged drops what an event says is no longer so. The tab that is
 *  open reloads by itself; this is for the ones that are not. */
export function forgetChanged(lists: Lists, ev: ServiceEvent): void {
  if (ev.kind === "store") delete lists.store;
  if (ev.kind === "evicted" && lists.history) {
    lists.history = { ...lists.history, entries: lists.history.entries.filter((e) => e.id !== ev.entry_id) };
  }
}
