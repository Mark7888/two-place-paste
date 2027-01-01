/**
 * The app's texts, one JSON file per language in src/locales
 * (docs/internal/plans/localization.md). Adding a language is adding its file:
 * Metro bundles whatever is there. Jest reads the folder instead
 * (catalogsFromDisk.ts).
 */

/** Catalog is one language's file. A text it lacks is shown in English. */
export type Catalog = { _meta: { name: string; englishName: string } } & Record<string, unknown>;

/** RequireContext is Metro's `require.context`, which no published types declare. */
interface RequireContext {
  keys(): string[];
  (key: string): Catalog;
}

const files = (
  require as unknown as {
    context(dir: string, recursive: boolean, match: RegExp): RequireContext;
  }
).context('../../locales', false, /\.json$/);

/** catalogs maps each language's tag to its catalog. */
export const catalogs: Record<string, Catalog> = Object.fromEntries(
  files.keys().map((key) => [key.replace(/^\.\//, '').replace(/\.json$/, ''), files(key)]),
);
