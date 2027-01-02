import type { ReactNode } from "react";
import type { Render } from "../api";
import { textLines } from "../textLines";

/**
 * Skeletons stand in for content that waits on the relay: the outline of the
 * rows or the preview about to arrive, so the page does not jump when it does.
 *
 * Only where there is nothing to show yet. A refresh keeps the rows on screen,
 * and what the local service answers by itself is there too soon to need one.
 * A panel draws its skeleton only while it is waiting: after a failure the
 * error stands alone, or it would look as if an answer were still coming.
 */

/** Skeleton holds the bones. It stays invisible for a moment, so a quick
 *  answer does not flicker; a screen reader gets the label in their place. */
export function Skeleton({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div role="status">
      <span className="sr-only">{label}</span>
      <div className="skeleton" aria-hidden>
        {children}
      </div>
    </div>
  );
}

/** Bone is one grey bar: a line of text by default, a button or a box with a
 *  height of its own. */
function Bone({ width, height }: { width: string; height?: string }) {
  return <span className="bone" style={{ width, height }} />;
}

/** Rows differ in width the way real ones do; the pattern is fixed, so a
 *  re-render does not reshuffle them. */
const widths = ["58%", "42%", "66%", "50%", "38%", "60%"];

function Actions({ of }: { of: string[] }) {
  return (
    <div className="actions">
      {of.map((width, i) => (
        <Bone key={i} width={width} height="1.9rem" />
      ))}
    </div>
  );
}

/** HistorySkeleton: when, then what and how large, with Preview and Copy. */
export function HistorySkeleton({ label }: { label: string }) {
  return (
    <Skeleton label={label}>
      <div className="list">
        {widths.map((width) => (
          <div className="item" key={width}>
            <div className="body">
              <Bone width="7rem" />
              <Bone width={width} height="0.75rem" />
            </div>
            <Actions of={["5rem", "4.5rem"]} />
          </div>
        ))}
      </div>
    </Skeleton>
  );
}

/** DevicesSkeleton: a device's name, its dates and its fingerprint. */
export function DevicesSkeleton({ label }: { label: string }) {
  return (
    <Skeleton label={label}>
      <div className="list">
        {widths.slice(0, 3).map((width) => (
          <div className="item" key={width}>
            <div className="body">
              <Bone width="8rem" />
              <Bone width={width} height="0.75rem" />
              <Bone width="75%" height="0.75rem" />
            </div>
            <Actions of={["5.5rem"]} />
          </div>
        ))}
      </div>
    </Skeleton>
  );
}

/** StoreSkeleton is the whole tab under its heading: the space bar, the add
 *  zone and the search all arrive with the first answer, as the items do. */
export function StoreSkeleton({ label }: { label: string }) {
  return (
    <Skeleton label={label}>
      <div className="space-bar">
        <div className="spread">
          <Bone width="9rem" height="0.75rem" />
          <Bone width="11rem" height="0.75rem" />
        </div>
        <Bone width="100%" height="0.4rem" />
      </div>
      <div className="drop-zone">
        <div className="add-zone-text">
          <Bone width="11rem" />
          <Bone width="7rem" height="0.75rem" />
        </div>
        <Bone width="9rem" height="2.2rem" />
        <Bone width="7rem" height="2.2rem" />
      </div>
      <div className="store-filters">
        <Bone width="100%" height="2.2rem" />
        <Bone width="9rem" height="2.2rem" />
      </div>
      <div className="list">
        {widths.slice(0, 5).map((width) => (
          <div className="item" key={width}>
            <div className="body">
              <Bone width={width} />
              <Bone width="45%" height="0.75rem" />
            </div>
            <Actions of={["4.5rem", "1.9rem", "1.9rem", "1.9rem"]} />
          </div>
        ))}
      </div>
    </Skeleton>
  );
}

/**
 * PreviewSkeleton is an opened entry or item still being fetched and
 * decrypted. What it will be drawn as, and its size, are known from its sealed
 * header, so the outline has the shape of it: as many lines as the text
 * roughly takes, a picture, or a player.
 */
export function PreviewSkeleton({ render, size, label }: { render?: Render; size: number; label: string }) {
  return (
    <Skeleton label={label}>
      {render === "image" || render === "video" ? (
        <Bone width="min(100%, 18rem)" height="11rem" />
      ) : render === "audio" ? (
        <Bone width="min(100%, 28rem)" height="3.4rem" />
      ) : (
        // The box and the type of the text itself, so a line is as high as one.
        <div className="preview mono">
          {textLines(size).map((width, i) => (
            <div className="bone-line" key={i}>
              <Bone width={`${width}%`} height="0.75rem" />
            </div>
          ))}
        </div>
      )}
      <div className="bone-line small">
        <Bone width="8rem" height="0.75rem" />
      </div>
    </Skeleton>
  );
}
