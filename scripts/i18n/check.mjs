#!/usr/bin/env node
/**
 * Compares every translation catalog with the English one beside it
 * (docs/internal/plans/localization.md §4.6).
 *
 *   node scripts/i18n/check.mjs [--warn-only] [--notes FILE] [NAME=DIR…]
 *
 * DIR holds one <language tag>.json per language, en.json being the source of
 * truth; NAME is what the reports call the app. Without any, both apps are
 * checked.
 *
 * It exits 1 when a translation has a gap, which the apps fill with English.
 * --warn-only reports the same and exits 0. --notes writes a section for the
 * release notes, or an empty file when every language is complete.
 *
 * In GitHub Actions it also annotates each incomplete file and writes a table
 * to the job summary. There is one annotation per file and not one per key,
 * because GitHub shows only the first ten of a step.
 */

import { appendFileSync, existsSync, readFileSync, readdirSync, writeFileSync } from "node:fs";
import { basename, dirname, join, relative } from "node:path";
import { fileURLToPath } from "node:url";

const SOURCE = "en";
const PLURAL = /^(.+)_(zero|one|two|few|many|other)$/;

const root = join(dirname(fileURLToPath(import.meta.url)), "..", "..");
const DEFAULT_CATALOGS = [
  ["desktop", join(root, "desktop/internal/i18n/locales")],
  ["android", join(root, "mobile/src/locales")],
];

function usage(message) {
  console.error(`check.mjs: ${message}`);
  console.error("usage: check.mjs [--warn-only] [--notes FILE] [NAME=DIR…]");
  process.exit(2);
}

function parseArgs(argv) {
  const opts = { warnOnly: false, notes: "", catalogs: [] };
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i];
    if (arg === "--warn-only") {
      opts.warnOnly = true;
    } else if (arg === "--notes") {
      opts.notes = argv[++i] ?? usage("--notes needs a file");
    } else if (/^[^-=][^=]*=./.test(arg)) {
      const at = arg.indexOf("=");
      opts.catalogs.push([arg.slice(0, at), arg.slice(at + 1)]);
    } else {
      usage(`unknown argument ${arg}`);
    }
  }
  if (opts.catalogs.length === 0) opts.catalogs = DEFAULT_CATALOGS;
  return opts;
}

/**
 * read loads a catalog as a flat map of dotted key to text. Top-level names
 * starting with "_" describe the file and are not text.
 */
function read(file) {
  const errors = [];
  const texts = new Map();
  let json;
  try {
    json = JSON.parse(readFileSync(file, "utf8"));
  } catch (err) {
    return { errors: [`not valid JSON: ${err.message}`], texts, name: "", englishName: "" };
  }
  const isObject = (v) => typeof v === "object" && v !== null && !Array.isArray(v);
  if (!isObject(json)) {
    return { errors: ["not a JSON object"], texts, name: "", englishName: "" };
  }
  const walk = (node, prefix) => {
    for (const [key, value] of Object.entries(node)) {
      if (prefix === "" && key.startsWith("_")) continue;
      const path = prefix + key;
      if (typeof value === "string") texts.set(path, value);
      else if (isObject(value)) walk(value, `${path}.`);
      else errors.push(`${path} is neither text nor a group`);
    }
  };
  walk(json, "");
  const name = json._meta?.name;
  if (typeof name !== "string" || name.trim() === "") {
    errors.push("_meta.name is missing; the language picker shows it");
  }
  return { errors, texts, name: name ?? "", englishName: json._meta?.englishName ?? "" };
}

/** placeholders lists the {{…}} in a text, each with its format, sorted. */
function placeholders(text) {
  const found = [...text.matchAll(/\{\{\s*-?\s*([^}]*?)\s*\}\}/g)];
  return [...new Set(found.map((m) => m[1].replace(/\s*,\s*/g, ", ")))].sort();
}

/**
 * split separates a catalog's plain texts from its plurals. A key is a plural
 * when English has both its _one and its _other form.
 */
function split(source) {
  const plain = [];
  const plurals = new Map();
  for (const key of source.keys()) {
    const base = PLURAL.exec(key)?.[1];
    if (base !== undefined && source.has(`${base}_one`) && source.has(`${base}_other`)) {
      plurals.set(base, []);
    } else {
      plain.push(key);
    }
  }
  return { plain, plurals: [...plurals.keys()] };
}

function pluralCategories(tag, base) {
  const type = base.endsWith("_ordinal") ? "ordinal" : "cardinal";
  return new Intl.PluralRules(tag, { type }).resolvedOptions().pluralCategories;
}

/** compare finds what a translation lacks. */
function compare(tag, source, catalog) {
  const { texts } = catalog;
  const result = { missing: [], stale: [], placeholders: [], same: [], total: 0, done: 0 };
  const known = new Set();

  const check = (key, english, optional) => {
    known.add(key);
    result.total++;
    const text = texts.get(key);
    // An empty text is one nobody has written yet: the apps show English.
    if (text === undefined || (text.trim() === "" && english.trim() !== "")) {
      result.missing.push(key);
      return;
    }
    const want = placeholders(english);
    const got = placeholders(text);
    const lost = want.filter((p) => !got.includes(p) && !optional.includes(p));
    const unknown = got.filter((p) => !want.includes(p));
    if (lost.length > 0 || unknown.length > 0) {
      const parts = [];
      if (lost.length > 0) parts.push(`lacks ${lost.map((p) => `{{${p}}}`).join(", ")}`);
      if (unknown.length > 0) parts.push(`has unknown ${unknown.map((p) => `{{${p}}}`).join(", ")}`);
      result.placeholders.push(`${key} ${parts.join(" and ")}`);
      return;
    }
    result.done++;
    if (text === english) result.same.push(key);
  };

  const { plain, plurals } = split(source);
  for (const key of plain) check(key, source.get(key), []);
  for (const base of plurals) {
    for (const category of pluralCategories(tag, base)) {
      const key = `${base}_${category}`;
      // "One file" need not say its count, in any language.
      check(key, source.get(`${base}_other`), ["count", "count, number"]);
    }
    // i18next uses a _zero form in every language when there is one.
    known.add(`${base}_zero`);
  }
  for (const key of texts.keys()) {
    if (!known.has(key)) result.stale.push(key);
  }
  return result;
}

/** percent never rounds an incomplete language up to 100. */
const percent = (done, total) => (total === 0 ? 100 : Math.floor((done / total) * 100));

const validTag = (tag) => {
  try {
    return Intl.getCanonicalLocales(tag)[0] === tag;
  } catch {
    return false;
  }
};

/** checkFile gives a file's problems as lines of text, grouped by kind. */
function checkFile(file, source) {
  const tag = basename(file, ".json");
  const catalog = read(file);
  const problems = catalog.errors.map((e) => ["invalid", e]);
  if (!validTag(tag)) {
    problems.push(["invalid", `${tag} is not a language tag such as hu or pt-BR`]);
    return { tag, file, catalog, problems, same: [], done: 0, total: source.size };
  }
  const r = compare(tag, source, catalog);
  for (const key of r.missing) problems.push(["missing", key]);
  for (const text of r.placeholders) problems.push(["placeholders", text]);
  for (const key of r.stale) problems.push(["not in English", key]);
  return { tag, file, catalog, problems, same: r.same, done: r.done, total: r.total };
}

const escapeData = (s) => s.replace(/%/g, "%25").replace(/\r/g, "%0D").replace(/\n/g, "%0A");
const escapeProperty = (s) => escapeData(s).replace(/:/g, "%3A").replace(/,/g, "%2C");

function report(app, results, opts) {
  const inActions = process.env.GITHUB_ACTIONS === "true";
  for (const r of results) {
    const where = relative(process.cwd(), r.file) || r.file;
    console.log(`${app} ${r.tag}: ${r.done}/${r.total} (${percent(r.done, r.total)}%)`);
    for (const [kind, text] of r.problems) console.log(`  ${kind}: ${text}`);
    for (const key of r.same) console.log(`  same as English: ${key}`);
    if (inActions && r.problems.length > 0) {
      const level = opts.warnOnly ? "warning" : "error";
      const lines = r.problems.map(([kind, text]) => `${kind}: ${text}`).join("\n");
      console.log(`::${level} file=${escapeProperty(where)}::${escapeData(`${app} ${r.tag}\n${lines}`)}`);
    }
  }
}

function summary(apps) {
  const lines = ["## Translations", ""];
  const all = apps.flatMap(({ app, results }) => results.map((r) => ({ app, ...r })));
  if (all.length === 0) {
    lines.push("There is no language besides English yet.");
    return `${lines.join("\n")}\n`;
  }
  lines.push("| Language | App | Translated | Problems |", "|---|---|---|---|");
  for (const r of all) {
    lines.push(
      `| ${r.catalog.name || r.tag} (\`${r.tag}\`) | ${r.app} | ${r.done}/${r.total} (${percent(r.done, r.total)}%) | ${r.problems.length} |`,
    );
  }
  for (const r of all.filter((x) => x.problems.length + x.same.length > 0)) {
    lines.push("", `<details><summary>${r.app} <code>${r.tag}</code></summary>`, "");
    for (const [kind, text] of r.problems) lines.push(`- ${kind}: \`${text}\``);
    for (const key of r.same) lines.push(`- same as English, which may be right: \`${key}\``);
    lines.push("", "</details>");
  }
  return `${lines.join("\n")}\n`;
}

/** notes is the release notes' section: only languages with a gap are named. */
function notes(apps) {
  const byTag = new Map();
  for (const { app, results } of apps) {
    for (const r of results) {
      const entry = byTag.get(r.tag) ?? { name: "", parts: [], incomplete: false };
      entry.name ||= r.catalog.englishName || r.catalog.name;
      entry.parts.push(`${app} ${percent(r.done, r.total)}%`);
      entry.incomplete ||= r.done < r.total;
      byTag.set(r.tag, entry);
    }
  }
  const incomplete = [...byTag].filter(([, e]) => e.incomplete);
  if (incomplete.length === 0) return "";
  const lines = incomplete.map(([tag, e]) => `- ${e.name || tag}: ${e.parts.join(", ")}`);
  return `## Translations\n\nNot fully translated yet; the rest shows in English:\n\n${lines.join("\n")}\n`;
}

const opts = parseArgs(process.argv.slice(2));
const apps = [];
let failed = false;

for (const [app, dir] of opts.catalogs) {
  if (!existsSync(dir)) {
    console.log(`${app}: no catalogs in ${dir}, nothing to check`);
    continue;
  }
  const sourceFile = join(dir, `${SOURCE}.json`);
  const source = existsSync(sourceFile) ? read(sourceFile) : { errors: ["the file is missing"], texts: new Map() };
  const results = [];
  if (source.errors.length > 0) {
    results.push({
      tag: SOURCE,
      file: sourceFile,
      catalog: { name: "English", englishName: "English" },
      problems: source.errors.map((e) => ["invalid", e]),
      same: [],
      done: 0,
      total: source.texts.size,
    });
  } else {
    for (const name of readdirSync(dir).sort()) {
      if (!name.endsWith(".json") || name === `${SOURCE}.json`) continue;
      results.push(checkFile(join(dir, name), source.texts));
    }
    if (results.length === 0) console.log(`${app}: no language besides English`);
  }
  report(app, results, opts);
  failed ||= results.some((r) => r.problems.length > 0);
  apps.push({ app, results });
}

if (process.env.GITHUB_STEP_SUMMARY) appendFileSync(process.env.GITHUB_STEP_SUMMARY, summary(apps));
if (opts.notes !== "") writeFileSync(opts.notes, notes(apps));
process.exit(failed && !opts.warnOnly ? 1 : 0);
