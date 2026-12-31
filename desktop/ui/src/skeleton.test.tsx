import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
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
      renderToStaticMarkup(<PreviewSkeleton render={render} label={label} />);
    expect(of("text")).toContain('class="preview"');
    expect(of(undefined)).toBe(of("text"));
    expect(of("video")).toBe(of("image"));
    expect(new Set([of("text"), of("image"), of("audio")]).size).toBe(3);
  });
});
