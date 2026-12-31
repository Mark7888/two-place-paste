/**
 * What History and Devices last showed, so that a tab opened again draws it at
 * once and refreshes it, rather than starting from nothing. The Store has its
 * own (`storeState`).
 *
 * It is the group in use's, and in memory only: like the store's index, it is
 * never written to disk. Leaving or switching replaces the whole object. A
 * request keeps the one it was made for, so an answer that comes in after a
 * switch is written to an object nobody reads any more.
 */

import type { Device, EntryMeta } from '../core';

export interface Lists {
  history?: EntryMeta[];
  devices?: Device[];
}

let lists: Lists = {};

export function currentLists(): Lists {
  return lists;
}

/** forgetLists starts over: the group they were from is going away. */
export function forgetLists(): void {
  lists = {};
}

/** currentEntries is the remembered history without what has expired since. */
export function currentEntries(now = Date.now()): EntryMeta[] | null {
  return lists.history?.filter((e) => e.expiresAt.getTime() > now) ?? null;
}

/** forgetEntry drops an entry the relay removed early. */
export function forgetEntry(id: string): void {
  lists.history = lists.history?.filter((e) => e.id !== id);
}
