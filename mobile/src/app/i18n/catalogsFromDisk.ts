/** What catalogs.ts exports, read from the folder: Jest has no `require.context`. */

import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

import type { Catalog } from './catalogs';

const folder = join(__dirname, '..', '..', 'locales');

export const catalogs: Record<string, Catalog> = Object.fromEntries(
  readdirSync(folder)
    .filter((name) => name.endsWith('.json'))
    .map((name) => [
      name.replace(/\.json$/, ''),
      JSON.parse(readFileSync(join(folder, name), 'utf8')) as Catalog,
    ]),
);
