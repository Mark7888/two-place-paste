/**
 * Turning a decrypted entry into something a screen can show.
 *
 * The classification here deliberately matches the desktop service's
 * `clipboard.Content.Kind` and its preview endpoint, so the two clients
 * describe the same entry the same way: a filename makes it a file, an
 * `image/*` media type makes it an image, and everything else is text — of
 * which only a `text/*` body is actually rendered.
 *
 * A file is previewed when its extension names a format in FILE_FORMATS — a
 * shorter list than the desktop's, of what this app can draw — and its bytes
 * are what the extension claims, the same check the desktop makes.
 *
 * Nothing in here is cached or stored. A preview exists for as long as the
 * screen showing it does, and building one costs exactly the same decryption
 * that copying the entry would.
 */

import { t } from 'i18next';

import type { EntryHeaderView, Item, StoreLimits } from '../core';
import { fromUTF8 } from '../core';
import type en from '../locales/en.json';

/**
 * PREVIEW_CHARS bounds a text preview, copied text and text files alike:
 * either is opened to be read, and the preview box scrolls. The desktop uses
 * the same number.
 */
export const PREVIEW_CHARS = 4000;

/**
 * MAX_IMAGE_BYTES bounds an image rendered inline. Base64 costs a third on top
 * and Hermes has to hold the whole string, so past this the screen says how
 * big it is instead of trying to draw it.
 */
export const MAX_IMAGE_BYTES = 4 << 20;

/**
 * MAX_FILE_PREVIEW_BYTES bounds a file the history offers to preview. A
 * preview downloads the whole file, so past this the row offers Save or open
 * only, as it does for a type with no preview.
 */
export const MAX_FILE_PREVIEW_BYTES = MAX_IMAGE_BYTES;

export type PreviewKind = 'text' | 'image' | 'file';

/** Preview is a decrypted entry as a screen shows it. */
export interface Preview {
  kind: PreviewKind;
  contentType: string;
  filename: string;
  bytes: number;
  /** text is a bounded rendering of a text entry; truncated says there was more. */
  text: string;
  truncated: boolean;
  /** imageUri is a data URI for an image small enough to draw, or ''. */
  imageUri: string;
  imageTooLarge: boolean;
  /** format names what is shown: "PNG image" for a file, else the media type. */
  format: string;
  /** mismatch says a file's bytes are not what its name claims, so it is not shown. */
  mismatch: boolean;
}

/** FormatName is a format's key in the catalog, under `formats`. */
type FormatName = keyof typeof en.formats;

/** FileFormat is a file type the history previews, known by its extension. */
interface FileFormat {
  name: FormatName;
  render: 'text' | 'image';
  /** mime is the type it is drawn as: the table's, never the sender's. */
  mime: string;
  /** check says whether the bytes are what the extension claims. */
  check: (b: Uint8Array) => boolean;
}

const startsWith = (b: Uint8Array, ...sig: number[]) => sig.every((v, i) => b[i] === v);
const ascii = (s: string) => Array.from(s, (c) => c.charCodeAt(0));

function image(name: FormatName, mime: string, check: (b: Uint8Array) => boolean): FileFormat {
  return { name, render: 'image', mime, check };
}

// The images Android's <Image> draws. SVG and AVIF, which the desktop shows,
// are not among them.
const IMAGES: [string[], FileFormat][] = [
  [['.png'], image('png', 'image/png', (b) => startsWith(b, 0x89, ...ascii('PNG\r\n'), 0x1a, 0x0a))],
  [['.jpg', '.jpeg', '.jpe', '.jfif'], image('jpeg', 'image/jpeg', (b) => startsWith(b, 0xff, 0xd8, 0xff))],
  [['.gif'], image('gif', 'image/gif', (b) => startsWith(b, ...ascii('GIF87a')) || startsWith(b, ...ascii('GIF89a')))],
  [['.webp'], image('webp', 'image/webp', (b) => startsWith(b, ...ascii('RIFF')) && ascii('WEBP').every((v, i) => b[8 + i] === v))],
  [['.bmp'], image('bmp', 'image/bmp', (b) => startsWith(b, ...ascii('BM')))],
];

// The text files the desktop previews (desktop/internal/preview), shown as
// text here too: an .html file is its source, never a page.
const TEXTS: [FormatName, string[]][] = [
  ['text', ['.txt', '.text', '.log', '.csv', '.tsv', '.srt', '.vtt', '.diff', '.patch']],
  ['markdown', ['.md', '.markdown']],
  ['data', ['.json', '.jsonl', '.ndjson', '.xml', '.yaml', '.yml', '.toml']],
  ['config', ['.ini', '.cfg', '.conf', '.env', '.properties']],
  ['web', ['.html', '.htm', '.css', '.scss', '.less']],
  [
    'source',
    [
      '.go', '.py', '.rb', '.rs', '.java', '.kt', '.kts', '.scala', '.groovy', '.gradle',
      '.js', '.mjs', '.cjs', '.jsx', '.ts', '.tsx', '.c', '.h', '.cc', '.cpp', '.hpp',
      '.cs', '.swift', '.m', '.php', '.pl', '.lua', '.r', '.dart', '.sql', '.proto',
      '.sh', '.bash', '.zsh', '.fish', '.ps1', '.bat', '.cmd', '.tex',
    ],
  ],
];

const FILE_FORMATS: ReadonlyMap<string, FileFormat> = new Map([
  ...IMAGES.flatMap(([exts, f]) => exts.map((e): [string, FileFormat] => [e, f])),
  ...TEXTS.flatMap(([name, exts]) =>
    exts.map((e): [string, FileFormat] => [e, { name, render: 'text', mime: 'text/plain', check: isText }]),
  ),
]);

/** fileFormat finds a file's format from its name, or undefined. */
export function fileFormat(filename: string): FileFormat | undefined {
  const dot = filename.lastIndexOf('.');
  return dot < 0 ? undefined : FILE_FORMATS.get(filename.slice(dot).toLowerCase());
}

/**
 * isText says whether bytes read as text: valid UTF-8 with no NUL, the
 * desktop's check. A binary file renamed .txt is not drawn as mojibake.
 */
export function isText(b: Uint8Array): boolean {
  let i = 0;
  while (i < b.length) {
    const c = b[i];
    if (c === 0) {
      return false;
    }
    const size = c < 0x80 ? 1 : (c & 0xe0) === 0xc0 && c >= 0xc2 ? 2 : (c & 0xf0) === 0xe0 ? 3 : (c & 0xf8) === 0xf0 && c <= 0xf4 ? 4 : 0;
    if (size === 0 || i + size > b.length) {
      return false;
    }
    for (let k = 1; k < size; k++) {
      if ((b[i + k] & 0xc0) !== 0x80) {
        return false;
      }
    }
    i += size;
  }
  return true;
}

/** kindOf classifies an entry exactly as the desktop's clipboard does. */
export function kindOf(contentType: string, filename: string): PreviewKind {
  if (filename !== '') {
    return 'file';
  }
  if (contentType.startsWith('image/')) {
    return 'image';
  }
  return 'text';
}

/**
 * headerPreviewable says whether the history offers a preview for an entry,
 * from its sealed header and without fetching it: copied text and images,
 * and a file whose name is a format in FILE_FORMATS, up to
 * MAX_FILE_PREVIEW_BYTES. An entry whose header is missing or unreadable has
 * an unknown type, and no preview.
 */
export function headerPreviewable(header: EntryHeaderView | null): boolean {
  if (header === null) {
    return false;
  }
  if (header.filename !== '') {
    return fileFormat(header.filename) !== undefined && header.size <= MAX_FILE_PREVIEW_BYTES;
  }
  return header.contentType.startsWith('text/') || header.contentType.startsWith('image/');
}

/**
 * previewShape is what a previewable entry or item will be drawn as, for the
 * outline shown while it downloads. A file goes by its name, as in previewOf.
 */
export function previewShape(contentType: string, filename: string): 'text' | 'image' {
  if (filename !== '') {
    return fileFormat(filename)?.render ?? 'text';
  }
  return contentType.startsWith('image/') ? 'image' : 'text';
}

/** More lines than the preview box shows at once: it scrolls from there on. */
const MAX_LINES = 12;

/**
 * textLines outlines a text of so many bytes that has not arrived yet, on
 * lines of so many letters: the width of each line, in percent. The size is
 * all that is known, so this is a guess: line breaks make a text taller, and
 * letters outside ASCII take more than a byte each.
 */
export function textLines(size: number, letters: number): number[] {
  const count = Math.min(MAX_LINES, Math.max(1, Math.ceil(size / letters)));
  const rest = ((size - (count - 1) * letters) / letters) * 100;
  return Array.from({ length: count }, (_, i) =>
    i < count - 1 ? 92 + ((i * 5) % 8) : Math.min(95, Math.max(6, Math.round(rest))),
  );
}

/** describeHeader names an entry from its header: its filename, else its type. */
export function describeHeader(header: EntryHeaderView | null): string {
  if (header === null) {
    return t('item.typeUnknown');
  }
  return header.filename !== '' ? header.filename : header.contentType;
}

/** previewOf renders one decrypted entry for display. */
export function previewOf(item: Item): Preview {
  const kind = kindOf(item.contentType, item.filename);
  const out: Preview = {
    kind,
    contentType: item.contentType,
    filename: item.filename,
    bytes: item.body.length,
    text: '',
    truncated: false,
    imageUri: '',
    imageTooLarge: false,
    format: item.contentType,
    mismatch: false,
  };

  if (kind === 'file') {
    const format = fileFormat(item.filename);
    if (format === undefined) {
      return out;
    }
    out.format = t(`formats.${format.name}`);
    if (!format.check(item.body)) {
      out.mismatch = true;
      return out;
    }
    out.kind = format.render;
    if (format.render === 'text') {
      textOf(out, item.body, PREVIEW_CHARS);
    } else {
      imageOf(out, item.body, format.mime);
    }
    return out;
  }

  if (kind === 'text' && item.contentType.startsWith('text/')) {
    textOf(out, item.body, PREVIEW_CHARS);
    return out;
  }

  if (kind === 'image') {
    imageOf(out, item.body, item.contentType);
  }
  return out;
}

/** textOf fills in a text preview of at most limit characters. */
function textOf(out: Preview, body: Uint8Array, limit: number): void {
  const text = fromUTF8(body).replace(/^\uFEFF/, '');
  // Counted in code points rather than UTF-16 units, so an emoji is one
  // character and a surrogate pair is never cut in half.
  const chars = Array.from(text);
  out.truncated = chars.length > limit;
  out.text = out.truncated ? chars.slice(0, limit).join('') + '…' : text;
}

/** imageOf fills in an image preview, drawn as mime, unless it is too large. */
function imageOf(out: Preview, body: Uint8Array, mime: string): void {
  if (body.length > MAX_IMAGE_BYTES) {
    out.imageTooLarge = true;
    return;
  }
  out.imageUri = `data:${mime};base64,${toBase64(body)}`;
}

const BASE64 = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/';

/**
 * toBase64 encodes bytes as standard, padded base64 — the alphabet a data URI
 * needs.
 *
 * `src/core` has base64**url** without padding, because that is what the wire
 * contract uses; feeding that to an <Image> gives a picture that silently
 * fails to decode. The two are deliberately separate: this one is a display
 * concern and must never be used for anything the other end parses.
 */
export function toBase64(b: Uint8Array): string {
  let out = '';
  for (let i = 0; i < b.length; i += 3) {
    const remaining = b.length - i;
    const n =
      (b[i] << 16) | ((remaining > 1 ? b[i + 1] : 0) << 8) | (remaining > 2 ? b[i + 2] : 0);
    out += BASE64[(n >> 18) & 0x3f] + BASE64[(n >> 12) & 0x3f];
    out += remaining > 1 ? BASE64[(n >> 6) & 0x3f] : '=';
    out += remaining > 2 ? BASE64[n & 0x3f] : '=';
  }
  return out;
}

/**
 * storeRoom is how much the store has left, for the save sheet to say.
 *
 * availableBytes is not it: that is the largest item a save may still be,
 * which the relay cuts to the per-item limit. Below that limit it is the
 * room left; at it, the room is the store limit less what is used, and a
 * store with no limit has nothing to say. Whether one file fits is still
 * availableBytes's to answer.
 */
export function storeRoom(limits: StoreLimits | null | undefined): number | undefined {
  if (!limits) {
    return undefined;
  }
  if (limits.availableBytes < limits.maxItemBytes) {
    return limits.availableBytes;
  }
  return limits.maxBytes > 0 ? Math.max(limits.maxBytes - limits.usedBytes, 0) : undefined;
}
