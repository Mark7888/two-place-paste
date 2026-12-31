import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { textLines } from "./textLines";
import { HistorySkeleton, PreviewSkeleton } from "./components/Skeleton";

// Not a catalog text: what is tested is where a label ends up.
const label = "Waiting";

describe("skeletons", () => {
  it("give a screen reader the label and hide the bones", () => {
    const html = renderToStaticMarkup(<HistorySkeleton label={label} />);
    expect(html).toContain('<div role="status"><span class="sr-only">Waiting</span>');
    expect(html).toContain('<div class="skeleton" aria-hidden="true">');
  });

  it("outline a preview by how it will be drawn", () => {
    const of = (render?: "text" | "image" | "audio" | "video") =>
      renderToStaticMarkup(<PreviewSkeleton render={render} size={10} label={label} />);
    expect(of("text")).toContain('class="preview mono"');
    expect(of(undefined)).toBe(of("text"));
    expect(of("video")).toBe(of("image"));
    expect(new Set([of("text"), of("image"), of("audio")]).size).toBe(3);
  });

  it("outline a text by its size, up to what the box shows", () => {
    expect(textLines(4)).toEqual([6]);
    expect(textLines(0)).toHaveLength(1);
    expect(textLines(80)).toHaveLength(1);
    expect(textLines(81)).toHaveLength(2);
    expect(textLines(300)).toHaveLength(4);
    expect(textLines(200_000)).toHaveLength(12);
    for (const width of textLines(200_000)) expect(width).toBeLessThanOrEqual(100);
  });
});
