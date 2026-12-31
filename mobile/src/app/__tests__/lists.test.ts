import type { EntryMeta } from '../../core';
import { currentEntries, currentLists, forgetEntry, forgetLists } from '../lists';

const entry = (id: string, expires: number) => ({ id, expiresAt: new Date(expires) }) as EntryMeta;
const ids = (now: number) => currentEntries(now)?.map((e) => e.id);

describe('remembered lists', () => {
  beforeEach(forgetLists);

  it('leave out entries that expired meanwhile, and one the relay removed', () => {
    expect(currentEntries(0)).toBeNull();
    currentLists().history = [entry('a', 200), entry('b', 200), entry('old', 50)];
    expect(ids(100)).toEqual(['a', 'b']);
    forgetEntry('a');
    expect(ids(100)).toEqual(['b']);
  });

  it('do not take an answer that was asked for in the group before', () => {
    const asked = currentLists();
    forgetLists();
    asked.history = [entry('a', 200)];
    expect(currentEntries(100)).toBeNull();
  });
});
