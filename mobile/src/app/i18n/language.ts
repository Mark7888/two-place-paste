/**
 * Which language the app is in (docs/internal/plans/localization.md, D5, D6).
 *
 * Android keeps the answer, as the app's own language, so the picker in the app
 * and the one in the system's settings are one setting. This file has no React
 * Native in it: the rule is tested in Node.
 */

import type { SecureStore } from '../../core';
import type { AppInfoPort } from '../../platform/types';

/** ENGLISH is the source language, and what everything falls back to. */
export const ENGLISH = 'en';

/**
 * LANGUAGE_SET_NAME is the secure-store entry that records that this app has
 * had a language set, by the user or by the rule for existing installs. It
 * holds only "1": which language is Android's to know.
 *
 * It tells "never asked" from "set back to the system's language" in Android's
 * settings. Both read as no language, and only the first is asked.
 */
export const LANGUAGE_SET_NAME = 'languageSet';

/** LanguageState is what the screens render from. */
export interface LanguageState {
  /**
   * stage is `loading` until the language is known, and `ask` while a new
   * install has yet to choose; `tag` is then the suggestion.
   */
  stage: 'loading' | 'ask' | 'ready';
  tag: string;
}

/**
 * matchLanguage picks the language that suits a list of preferred ones best,
 * most preferred first: for each, the exact tag, then the tag with its last
 * parts dropped (hu-HU to hu). English when nothing suits. The desktop's rule
 * is the same one (desktop/internal/i18n).
 */
export function matchLanguage(available: readonly string[], preferred: readonly string[]): string {
  for (const tag of preferred) {
    const parts = tag.toLowerCase().split('-');
    for (; parts.length > 0; parts.pop()) {
      const found = available.find((a) => a.toLowerCase() === parts.join('-'));
      if (found !== undefined) {
        return found;
      }
    }
  }
  return ENGLISH;
}

/** LanguageOptions is what a LanguageStore works with. */
export interface LanguageOptions {
  available: readonly string[];
  system: Pick<AppInfoPort, 'preferredLanguages' | 'getAppLanguage' | 'setAppLanguage'>;
  store: SecureStore;
  /** apply switches the texts. */
  apply(tag: string): void;
}

/** LanguageStore holds the language and the rule that decides it. */
export class LanguageStore {
  private state: LanguageState = { stage: 'loading', tag: ENGLISH };
  private readonly listeners = new Set<() => void>();
  private existing: boolean | null = null;
  private choosing = false;

  constructor(private readonly options: LanguageOptions) {}

  readonly snapshot = (): LanguageState => this.state;

  readonly subscribe = (listener: () => void): (() => void) => {
    this.listeners.add(listener);
    return () => this.listeners.delete(listener);
  };

  /** setExisting says whether this install was in use before. Without it, a session that failed to open, the app is in English. */
  setExisting(existing: boolean): void {
    this.existing = existing;
  }

  /**
   * refresh reads the language again: when the app opens and whenever it
   * returns to the front, since Android's settings can change it meanwhile.
   */
  async refresh(): Promise<void> {
    const { available, system, store } = this.options;
    if (this.choosing) {
      return;
    }
    // One language is no choice: nothing is asked and nothing is set, so that a
    // later version with a second one starts from the same rule.
    if (available.length < 2 || this.existing === null) {
      this.set('ready', ENGLISH);
      return;
    }
    try {
      const current = await system.getAppLanguage();
      const set = (await store.load(LANGUAGE_SET_NAME)) !== null;
      if (current !== '') {
        this.set('ready', matchLanguage(available, [current]));
        if (!set) {
          await store.save(LANGUAGE_SET_NAME, '1');
        }
        return;
      }
      if (set) {
        this.set('ready', matchLanguage(available, await system.preferredLanguages()));
        return;
      }
      // Nothing was ever kept: a user who is choosing, or whose choice the
      // system refused, is left with what is on the screen.
      if (this.state.stage !== 'loading') {
        return;
      }
      if (this.existing) {
        await this.choose(ENGLISH);
        return;
      }
      this.set('ask', matchLanguage(available, await system.preferredLanguages()));
    } catch {
      // The app works in English; it must not be stuck behind its language.
      if (this.state.stage === 'loading') {
        this.set('ready', ENGLISH);
      }
    }
  }

  /** preview shows a language on the first-run screen without choosing it. */
  preview(tag: string): void {
    this.set(this.state.stage, tag);
  }

  /**
   * choose sets the language. The app switches first, so that a system that
   * refuses to keep it still leaves the user in what they picked, for now; the
   * refusal is the caller's to show.
   */
  async choose(tag: string): Promise<void> {
    this.set('ready', tag);
    this.choosing = true;
    try {
      await this.options.system.setAppLanguage(tag);
      await this.options.store.save(LANGUAGE_SET_NAME, '1');
    } finally {
      this.choosing = false;
    }
  }

  private set(stage: LanguageState['stage'], tag: string): void {
    if (this.state.stage === stage && this.state.tag === tag) {
      return;
    }
    if (this.state.tag !== tag) {
      this.options.apply(tag);
    }
    this.state = { stage, tag };
    this.listeners.forEach((l) => l());
  }
}
