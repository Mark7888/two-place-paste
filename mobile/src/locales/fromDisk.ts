/** What index.ts exports, read from the folder: Jest has no `require.context`. */

import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';

import type { Catalog } from './index';

export const catalogs: Record<string, Catalog> = Object.fromEntries(
  readdirSync(__dirname)
    .filter((name) => name.endsWith('.json'))
    .map((name) => [
      name.replace(/\.json$/, ''),
      JSON.parse(readFileSync(join(__dirname, name), 'utf8')) as Catalog,
    ]),
);
