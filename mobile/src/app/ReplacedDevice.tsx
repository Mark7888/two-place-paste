/**
 * The notice that this phone is in its group twice, over every tab.
 *
 * It paired again into a group it had set aside, so the relay lists its old
 * device next to the new one, and nothing uses the old one any more. Taking it
 * off the list is a revocation, which re-keys the group, so it is offered here
 * and confirmed by the user like any other (SPEC §3.3 step 2). Closing the
 * notice hides it until the app starts again; Devices still marks the entry.
 */

import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Pressable, Text, View } from 'react-native';

import type { Revocation } from '../core';
import { describeError } from './i18n/errors';
import { Icon } from './icons';
import { RevokeSheet } from './RevokeSheet';
import { useSession } from './SessionContext';
import { colors } from './theme';

export function ReplacedDevice(): React.JSX.Element | null {
  const session = useSession();
  const { t } = useTranslation();
  const [plan, setPlan] = useState<Revocation | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [closed, setClosed] = useState('');

  const client = session.client;
  const old = session.replacedDeviceId;
  if (client === null || old === '' || old === closed) {
    return null;
  }

  const run = (op: () => Promise<void>) => {
    if (busy) {
      return;
    }
    setBusy(true);
    setError('');
    void op()
      .catch((err: unknown) => setError(describeError(err)))
      .finally(() => {
        setBusy(false);
        session.refresh();
      });
  };

  const prepare = () =>
    run(async () => {
      await client.connect();
      setPlan(await client.prepareRevoke(old));
    });

  const confirm = () =>
    run(async () => {
      await plan?.confirm();
      setPlan(null);
    });

  return (
    <View style={{ paddingHorizontal: 12, paddingTop: 8 }}>
      <View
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
        <Icon name="devices" size={16} color={colors.warn} />
        <View style={{ flex: 1, gap: 6 }}>
          <Text style={{ color: colors.warn, fontSize: 14, lineHeight: 20 }}>{t('replaced.why')}</Text>
          {error !== '' && plan === null && (
            <Text style={{ color: colors.warn, fontSize: 14, lineHeight: 20 }}>{error}</Text>
          )}
          <Pressable accessibilityRole="button" onPress={prepare} disabled={busy} hitSlop={8}>
            <Text style={{ color: colors.warn, fontWeight: '600', textDecorationLine: 'underline' }}>
              {t('replaced.remove')}
            </Text>
          </Pressable>
        </View>
        <Pressable
          accessibilityRole="button"
          accessibilityLabel={t('common.close')}
          onPress={() => setClosed(old)}
          hitSlop={12}
        >
          <Icon name="close" size={16} color={colors.warn} />
        </Pressable>
      </View>
      <RevokeSheet
        plan={plan}
        busy={busy}
        error={error}
        onClose={() => {
          setPlan(null);
          setError('');
        }}
        onConfirm={confirm}
      />
    </View>
  );
}
