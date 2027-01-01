import i18next from 'i18next';

import { MemoryStore } from '../../core';
import { catalogs } from '../i18n/catalogs';
import { LANGUAGE_SET_NAME, LanguageStore, matchLanguage } from '../i18n/language';
import { startTexts } from '../i18n/texts';

const available = ['en', 'hu', 'pt-BR'];

/** phone is an Android that keeps a language for the app. */
function phone(preferred: string[] = ['hu-HU', 'en-US']) {
  const system = {
    language: '',
    refuses: false,
    preferredLanguages: async () => preferred,
    getAppLanguage: async () => system.language,
    setAppLanguage: async (tag: string) => {
      if (system.refuses) {
        throw new Error('refused');
      }
      system.language = tag;
    },
  };
  return system;
}

function open(system: ReturnType<typeof phone>, store = new MemoryStore(), tags = available) {
  const applied: string[] = [];
  const language = new LanguageStore({ available: tags, system, store, apply: (t) => applied.push(t) });
  return { language, store, applied };
}

test.each([
  [['hu-HU'], 'hu'],
  [['pt-BR'], 'pt-BR'],
  [['PT-br'], 'pt-BR'],
  [['pt-PT'], 'en'],
  [['fr-FR', 'hu'], 'hu'],
  [['en-GB', 'hu'], 'en'],
  [[], 'en'],
  [[''], 'en'],
])('matchLanguage(%j) is %s', (preferred, want) => {
  expect(matchLanguage(available, preferred)).toBe(want);
});

describe('LanguageStore', () => {
  test('asks a new install, with the phone’s language picked, and keeps the choice', async () => {
    const system = phone();
    const { language, store, applied } = open(system);
    language.setExisting(false);
    await language.refresh();
    expect(language.snapshot()).toEqual({ stage: 'ask', tag: 'hu' });

    language.preview('pt-BR');
    // Coming back to the app does not undo what was picked so far.
    await language.refresh();
    expect(language.snapshot()).toEqual({ stage: 'ask', tag: 'pt-BR' });
    expect(system.language).toBe('');

    await language.choose('pt-BR');
    expect(language.snapshot()).toEqual({ stage: 'ready', tag: 'pt-BR' });
    expect(system.language).toBe('pt-BR');
    expect(await store.load(LANGUAGE_SET_NAME)).toBe('1');
    expect(applied).toEqual(['hu', 'pt-BR']);
  });

  test('keeps an existing install in English without asking', async () => {
    const system = phone();
    const { language } = open(system);
    language.setExisting(true);
    await language.refresh();
    expect(language.snapshot()).toEqual({ stage: 'ready', tag: 'en' });
    expect(system.language).toBe('en');
  });

  test('follows a change made in Android’s settings', async () => {
    const system = phone();
    const { language } = open(system);
    language.setExisting(true);
    await language.refresh();

    system.language = 'hu-HU';
    await language.refresh();
    expect(language.snapshot()).toEqual({ stage: 'ready', tag: 'hu' });

    // "System default" there is a choice too: not a new install to ask, nor an
    // old one to put back into English.
    system.language = '';
    await language.refresh();
    expect(language.snapshot()).toEqual({ stage: 'ready', tag: 'hu' });
    expect(system.language).toBe('');
  });

  test('asks and sets nothing while there is one language', async () => {
    const system = phone();
    const { language, store } = open(system, new MemoryStore(), ['en']);
    language.setExisting(false);
    await language.refresh();
    expect(language.snapshot()).toEqual({ stage: 'ready', tag: 'en' });
    expect(system.language).toBe('');
    expect(await store.load(LANGUAGE_SET_NAME)).toBeNull();
  });

  test('a choice the system refuses still applies, and is not asked again', async () => {
    const system = phone();
    system.refuses = true;
    const { language } = open(system);
    language.setExisting(false);
    await language.refresh();
    await expect(language.choose('pt-BR')).rejects.toThrow('refused');
    await language.refresh();
    expect(language.snapshot()).toEqual({ stage: 'ready', tag: 'pt-BR' });
  });

  test('is in English when the session or the system cannot say', async () => {
    const unopened = open(phone());
    await unopened.language.refresh();
    expect(unopened.language.snapshot()).toEqual({ stage: 'ready', tag: 'en' });

    const system = phone();
    system.getAppLanguage = async () => {
      throw new Error('gone');
    };
    const broken = open(system);
    broken.language.setExisting(false);
    await broken.language.refresh();
    expect(broken.language.snapshot()).toEqual({ stage: 'ready', tag: 'en' });
  });
});

describe('texts', () => {
  test('every catalog in the folder names itself', () => {
    expect(Object.keys(catalogs)).toContain('en');
    for (const catalog of Object.values(catalogs)) {
      expect(catalog._meta.name).not.toBe('');
    }
  });

  test('a text a language lacks, or has empty, is shown in English', () => {
    startTexts({
      ...catalogs,
      hu: { _meta: { name: 'Magyar', englishName: 'Hungarian' }, language: { title: 'Nyelv', why: '' } },
    });
    void i18next.changeLanguage('hu');
    const en = i18next.getFixedT('en');
    expect(i18next.t('language.title')).toBe('Nyelv');
    expect(i18next.t('language.why')).toBe(en('language.why'));
    expect(i18next.t('language.label')).toBe('Language');
  });
});
