import { useEffect, useState, type ReactNode } from "react";

/** How long an opened row stays closed for content that is on its way. */
const HOLD_MS = 250;

/**
 * Opening is the body of a row the user just opened. While `waiting` it holds
 * back for a moment: most entries are small and arrive within it, so the row
 * opens once, at its final height, instead of opening on a skeleton and moving
 * again a blink later. What takes longer opens on the skeleton it is given.
 */
export function Opening({ waiting, children }: { waiting: boolean; children: ReactNode }) {
  const [held, setHeld] = useState(true);
  useEffect(() => {
    const id = window.setTimeout(() => setHeld(false), HOLD_MS);
    return () => window.clearTimeout(id);
  }, []);
  return waiting && held ? null : <>{children}</>;
}
