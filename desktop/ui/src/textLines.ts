/** Roughly what fits on one line of a text preview, at the page's full width. */
const LINE_BYTES = 80;

/** More lines than the preview box shows at once: it scrolls from there on. */
const MAX_LINES = 12;

/**
 * textLines outlines a text of so many bytes that has not arrived yet: the
 * width of each line, in percent. The size is all that is known, so this is a
 * guess: line breaks make a text taller, and letters outside ASCII take more
 * than a byte each.
 */
export function textLines(size: number): number[] {
  const count = Math.min(MAX_LINES, Math.max(1, Math.ceil(size / LINE_BYTES)));
  const rest = ((size - (count - 1) * LINE_BYTES) / LINE_BYTES) * 100;
  return Array.from({ length: count }, (_, i) =>
    i < count - 1 ? 92 + ((i * 5) % 8) : Math.min(95, Math.max(6, Math.round(rest))),
  );
}
