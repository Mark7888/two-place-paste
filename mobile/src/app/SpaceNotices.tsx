/**
 * The out-of-space banners and popup (SPEC §7), over every tab.
 *
 * Two banners are advice — the store is nearly full, history entries were
 * removed early — and close with ✕ until next triggered; Settings can hide
 * them for good. A save or upload the relay refused for lack of room opens a
 * native dialog whatever that setting says. When the relay names its
 * operator's website, each of them offers to open it, with the group's id.
 */

import React, { useEffect, useRef, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, Linking, Pressable, Text, View } from 'react-native';

import { Icon } from './icons';
import { useSession } from './SessionContext';
import {
  dismissSpace,
  getSpaceSnapshot,
  spaceView,
  subscribeSpace,
  type SpaceBanner,
  type SpaceFailure,
} from './spaceState';
import { getStoreSnapshot, subscribeStore } from './storeState';
import { colors } from './theme';

/** operatorHost is the host a link to the operator's website shows, read by hand: Hermes has no URL parser to lean on. */
export function operatorHost(url: string): string {
  const rest = url.replace(/^[A-Za-z]+:\/\//, '');
  const end = rest.search(/[/?#]/);
  return end < 0 ? rest : rest.slice(0, end);
}

/** openOperatorWebsite opens the link in the browser. */
export function openOperatorWebsite(url: string): void {
  void Linking.openURL(url).catch(() => undefined);
}

/** FAILURES is each refusal's group of texts in the catalog. */
const FAILURES = {
  store_full: 'space.storeFull',
  relay_store_full: 'space.relayStoreFull',
  relay_full: 'space.relayFull',
} as const satisfies Record<SpaceFailure, string>;

export function SpaceNotices(): React.JSX.Element | null {
  const session = useSession();
  const { t } = useTranslation();
  const space = useSyncExternalStore(subscribeSpace, getSpaceSnapshot);
  const store = useSyncExternalStore(subscribeStore, getStoreSnapshot);
  const view = spaceView(space, store.limits);
  const link = session.operatorLink;
  const dismiss = (banner: SpaceBanner) => dismissSpace(banner, getStoreSnapshot().limits);

  // One dialog per refusal: failureSeq tells a new one from the one already shown.
  const shown = useRef(0);
  useEffect(() => {
    if (view.failure === null || view.failureSeq === shown.current) {
      return;
    }
    shown.current = view.failureSeq;
    const texts = FAILURES[view.failure];
    const ok = { text: t('common.ok'), onPress: () => dismiss('failure') };
    Alert.alert(
      t(`${texts}.title`),
      t(`${texts}.body`),
      link === null
        ? [ok]
        : [
            {
              text: t('space.operatorWebsite'),
              onPress: () => {
                openOperatorWebsite(link);
                dismiss('failure');
              },
            },
            ok,
          ],
      { cancelable: true, onDismiss: () => dismiss('failure') },
    );
  });

  if (session.demo) {
    return null;
  }
  const banners: { key: SpaceBanner; icon: 'store' | 'history'; text: string }[] = [];
  if (view.storeNearlyFull) {
    const bytes = { used: view.storeUsedBytes, max: view.storeMaxBytes };
    const items = { items: view.storeUsedItems, count: view.storeMaxItems };
    const usage =
      view.storeMaxItems <= 0
        ? t('space.usageBytes', bytes)
        : view.storeMaxBytes <= 0
          ? t('space.usageItems', items)
          : t('space.usageBoth', { ...bytes, ...items });
    banners.push({ key: 'store', icon: 'store', text: t('space.nearlyFull', { usage }) });
  }
  if (view.evicted > 0) {
    banners.push({
      key: 'evicted',
      icon: 'history',
      text: t('space.evicted', { count: view.evicted }),
    });
  }
  if (banners.length === 0) {
    return null;
  }
  return (
    <View style={{ paddingHorizontal: 12, paddingTop: 8, gap: 8 }}>
      {banners.map((b) => (
        <View
          key={b.key}
          accessibilityRole="alert"
          style={{
            flexDirection: 'row',
            alignItems: 'flex-start',
            gap: 10,
            padding: 12,
            borderRadius: 12,
            backgroundColor: colors.warnSoft,
          }}
        >
          <Icon name={b.icon} size={16} color={colors.warn} />
          <View style={{ flex: 1, gap: 6 }}>
            <Text style={{ color: colors.warn, fontSize: 14, lineHeight: 20 }}>{b.text}</Text>
            {link !== null && (
              <Pressable
                accessibilityRole="link"
                accessibilityLabel={t('space.operatorWebsite')}
                onPress={() => openOperatorWebsite(link)}
                hitSlop={8}
              >
                <Text style={{ color: colors.warn, fontWeight: '600', textDecorationLine: 'underline' }}>
                  {t('space.operatorWebsite')}
                </Text>
              </Pressable>
            )}
          </View>
          <Pressable
            accessibilityRole="button"
            accessibilityLabel={t('common.close')}
            onPress={() => dismiss(b.key)}
            hitSlop={12}
          >
            <Icon name="close" size={16} color={colors.warn} />
          </Pressable>
        </View>
      ))}
    </View>
  );
}
