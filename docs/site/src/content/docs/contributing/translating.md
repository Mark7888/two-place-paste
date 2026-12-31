---
title: Translating TwoPlacePaste
description: Add a language to the apps, or complete one.
---

The apps' texts are JSON files, one per language. Adding a language means adding a file: no code
changes, and the language pickers list whatever files there are.

:::note
Localization is being built in steps. The Android app reads all of its text from these files,
including the quick-settings tile and the notifications, and so does the desktop app's window, except
for messages from its background service. Those and the tray menu are still English in the code.
:::

## Where the files are

| App | Folder |
|---|---|
| Desktop (Windows, macOS) | `desktop/internal/i18n/locales/` |
| Android | `mobile/src/locales/` |

Each app has its own files. `en.json` is the source: every text exists there first, and a text your
file lacks is shown in English.

## Add a language

1. Copy `en.json` to `<language>.json` in the same folder. Name it by the language's
   [BCP 47 tag](https://www.w3.org/International/articles/language-tags/): `hu.json`, `de.json`,
   `pt-BR.json`.
2. Fill in `_meta`: `name` is the language's name in itself, as the picker shows it, and
   `englishName` is its name in English.

   ```json
   "_meta": { "name": "Magyar", "englishName": "Hungarian" }
   ```
3. Translate the texts. Leave the keys on the left as they are.
4. Check the result, and open a pull request.

## Rules for the texts

- Keep `{{placeholders}}` exactly as they are in English. They are replaced by a value, and you can
  move them to wherever your language needs them.
- Some placeholders name a format, such as `{{size, bytes}}`. Keep that too: it turns the number into
  "1.5 MB" in your language.
- Keep tags such as `<strong>…</strong>` and `<name/>`. The first marks the words to emphasise, so put
  it around the same words; the second is replaced by a name.
- A text that depends on a number has one key per plural form: `files_one`, `files_other`. Use the
  forms your language needs, which can be more than English has (`_few`, `_many`) or fewer.
- Leave a text out rather than guess. It is then shown in English and listed as missing.

## Check your translation

With [Node](https://nodejs.org/) installed, from the root of the repository:

```sh
node scripts/i18n/check.mjs
```

It lists missing texts, keys that English no longer has, placeholders that do not match and missing
plural forms. The same check runs on every pull request, where it only informs: an incomplete
translation is welcome.
