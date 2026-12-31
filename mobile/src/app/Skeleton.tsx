/**
 * Skeletons stand in for content that waits on the relay: the outline of the
 * cards or the preview about to arrive, so the screen does not jump when it
 * does.
 *
 * Only where there is nothing to show yet: a refresh keeps the rows on screen.
 * After a failure the screen drops its skeleton, which would otherwise look as
 * if an answer were still coming.
 */

import React from 'react';
import { AccessibilityInfo, Animated, Easing, useWindowDimensions, View, type DimensionValue } from 'react-native';

import { textLines } from './preview';
import { colors, styles } from './theme';

/** How long the bones stay invisible, so a quick answer does not flicker. */
const DELAY_MS = 150;

/**
 * Skeleton holds the bones and pulses them together, with one animation for
 * all of them, unless the system asks for reduced motion. To a screen reader
 * it is one element with a label.
 */
function Skeleton({
  label,
  delay = DELAY_MS,
  children,
}: {
  label: string;
  delay?: number;
  children: React.ReactNode;
}): React.JSX.Element {
  const opacity = React.useRef(new Animated.Value(0)).current;

  React.useEffect(() => {
    let live = true;
    let loop: Animated.CompositeAnimation | null = null;
    const timer = setTimeout(() => {
      opacity.setValue(1);
      void AccessibilityInfo.isReduceMotionEnabled()
        // Not knowing is no reason to leave the animation out.
        .catch(() => false)
        .then((reduced) => {
          if (!live || reduced) {
            return;
          }
          const to = (toValue: number) =>
            Animated.timing(opacity, {
              toValue,
              duration: 700,
              easing: Easing.inOut((x) => Easing.quad(x)),
              useNativeDriver: true,
            });
          loop = Animated.loop(Animated.sequence([to(0.45), to(1)]));
          loop.start();
        });
    }, delay);
    return () => {
      live = false;
      clearTimeout(timer);
      loop?.stop();
    };
  }, [opacity, delay]);

  return (
    <View accessible accessibilityLabel={label} accessibilityState={{ busy: true }}>
      <Animated.View style={{ gap: styles.content.gap, opacity }}>{children}</Animated.View>
    </View>
  );
}

/** Bone is one bar: a line of text by default, a button or a box with a
 *  height of its own. */
function Bone({
  width,
  height = 12,
  radius = 6,
}: {
  width: DimensionValue;
  height?: number;
  radius?: number;
}): React.JSX.Element {
  return <View style={{ width, height, borderRadius: radius, backgroundColor: colors.border }} />;
}

/** Cards differ in width the way real ones do; the pattern is fixed, so a
 *  re-render does not reshuffle them. */
const WIDTHS = ['58%', '42%', '66%', '50%', '38%'] as const;

/** HistorySkeleton: when, then what and how large, then what a tap does. */
export function HistorySkeleton({ label }: { label: string }): React.JSX.Element {
  return (
    <Skeleton label={label}>
      {WIDTHS.map((width) => (
        <View key={width} style={styles.card}>
          <Bone width="45%" height={15} />
          <Bone width={width} />
          <Bone width="30%" />
        </View>
      ))}
    </Skeleton>
  );
}

/** DevicesSkeleton: a device's name, its dates, its fingerprint and Remove. */
export function DevicesSkeleton({ label }: { label: string }): React.JSX.Element {
  return (
    <Skeleton label={label}>
      {WIDTHS.slice(0, 3).map((width) => (
        <View key={width} style={styles.card}>
          <Bone width={width} height={16} />
          <Bone width="80%" />
          <Bone width="90%" />
          <Bone width="100%" height={48} radius={12} />
        </View>
      ))}
    </Skeleton>
  );
}

/** StoreSkeleton is the whole screen under its heading: the space bar, the
 *  buttons and the search all arrive with the first answer, as the items do. */
export function StoreSkeleton({ label }: { label: string }): React.JSX.Element {
  return (
    <Skeleton label={label}>
      <View style={{ gap: 12 }}>
        <View style={{ gap: 6 }}>
          <Bone width="70%" />
          <Bone width="100%" height={6} radius={3} />
        </View>
        <Bone width="100%" height={48} radius={12} />
        <Bone width="100%" height={48} radius={12} />
      </View>
      {WIDTHS.slice(0, 4).map((width) => (
        <View key={width} style={[styles.card, { flexDirection: 'row', gap: 10 }]}>
          <Bone width={20} height={20} />
          <View style={{ flex: 1, gap: 8 }}>
            <Bone width={width} height={15} />
            <Bone width="75%" />
          </View>
        </View>
      ))}
    </Skeleton>
  );
}

/** How long an opened row stays closed for content that is on its way. */
const HOLD_MS = 250;

/**
 * Opening is the body of a row the user just opened. While `waiting` it holds
 * back for a moment: most entries are small and arrive within it, so the row
 * opens once, at its final height, instead of opening on a skeleton and moving
 * again a blink later. What takes longer opens on the skeleton it is given.
 */
export function Opening({ waiting, children }: { waiting: boolean; children: React.ReactNode }): React.JSX.Element | null {
  const [held, setHeld] = React.useState(true);
  React.useEffect(() => {
    const timer = setTimeout(() => setHeld(false), HOLD_MS);
    return () => clearTimeout(timer);
  }, []);
  return waiting && held ? null : <>{children}</>;
}

/** What a text preview's line does not have of the window: the screen's, the
 *  card's and the box's padding, on both sides. */
const TEXT_MARGINS = 2 * (16 + 14 + 12);
/** Roughly how wide a letter of previewText is. */
const LETTER_WIDTH = 6.5;

/**
 * PreviewSkeleton is an opened entry or item still being fetched and
 * decrypted, in the shape its header says it will have: as many lines as a
 * text of its size roughly takes, or an image's box, as high as the one
 * ImagePreview holds until the picture is decoded. Opening has already waited,
 * so it shows at once.
 */
export function PreviewSkeleton({
  shape,
  size,
  label,
}: {
  shape: 'text' | 'image';
  size: number;
  label: string;
}): React.JSX.Element {
  const { width: window } = useWindowDimensions();
  const letters = Math.max(20, Math.floor((window - TEXT_MARGINS) / LETTER_WIDTH));
  return (
    <Skeleton label={label} delay={0}>
      <View style={{ gap: 10 }}>
        {shape === 'image' ? (
          <Bone width="100%" height={160} radius={10} />
        ) : (
          <View style={[styles.previewBox, styles.previewBoxContent, { overflow: 'hidden' }]}>
            {textLines(size, letters).map((width, i) => (
              <Line key={i} height={styles.previewText.lineHeight}>
                <Bone width={`${width}%`} />
              </Line>
            ))}
          </View>
        )}
        <Line height={styles.small.lineHeight}>
          <Bone width="35%" />
        </Line>
      </View>
    </Skeleton>
  );
}

/** Line gives a bone the height of the line of text it stands for. */
function Line({ height, children }: { height: number; children: React.ReactNode }): React.JSX.Element {
  return <View style={{ height, flexShrink: 0, justifyContent: 'center' }}>{children}</View>;
}
