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
import { AccessibilityInfo, Animated, Easing, View, type DimensionValue } from 'react-native';

import { colors, styles } from './theme';

/** How long the bones stay invisible, so a quick answer does not flicker. */
const DELAY_MS = 150;

/**
 * Skeleton holds the bones and pulses them together, with one animation for
 * all of them, unless the system asks for reduced motion. To a screen reader
 * it is one element with a label.
 */
function Skeleton({ label, children }: { label: string; children: React.ReactNode }): React.JSX.Element {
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
    }, DELAY_MS);
    return () => {
      live = false;
      clearTimeout(timer);
      loop?.stop();
    };
  }, [opacity]);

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

/**
 * PreviewSkeleton is an opened entry or item still being fetched and
 * decrypted, in the shape its header says it will have. An image's box is as
 * high as the one ImagePreview holds until the picture is decoded.
 */
export function PreviewSkeleton({ shape, label }: { shape: 'text' | 'image'; label: string }): React.JSX.Element {
  return (
    <Skeleton label={label}>
      <View style={{ gap: 10 }}>
        {shape === 'image' ? (
          <Bone width="100%" height={160} radius={10} />
        ) : (
          <View style={[styles.previewBox, styles.previewBoxContent, { gap: 8 }]}>
            <Bone width="85%" />
            <Bone width="70%" />
            <Bone width="45%" />
          </View>
        )}
        <Bone width="35%" />
      </View>
    </Skeleton>
  );
}
