/**
 * The confirmation of SPEC §3.3 step 2: the devices that keep access, by name
 * and fingerprint, before a new group key is handed to them. The Devices tab
 * and the notice about this phone's old entry (ReplacedDevice.tsx) share it,
 * so neither can revoke anything without it.
 */

import React from 'react';
import { useTranslation } from 'react-i18next';
import { Text, View } from 'react-native';

import type { Revocation } from '../core';
import { fingerprint } from '../core';
import { styles } from './theme';
import { Button, Notice, Sheet } from './ui';

export function RevokeSheet({
  plan,
  busy,
  error = '',
  onClose,
  onConfirm,
}: {
  plan: Revocation | null;
  busy: boolean;
  /** error is shown in the sheet, for a caller with nowhere behind it to show one. */
  error?: string;
  onClose: () => void;
  onConfirm: () => void;
}): React.JSX.Element {
  const { t } = useTranslation();
  return (
    <Sheet
      visible={plan !== null}
      title={plan === null ? t('common.remove') : t('devices.removeTitle', { name: plan.target.name })}
      onClose={onClose}
    >
      {plan !== null && (
        <>
          <Text style={styles.text}>
            {t('devices.removeWhy')}
          </Text>
          <Text style={styles.muted}>
            {t('devices.removeCheck')}
          </Text>
          {plan.remaining.map((device) => (
            <View key={device.id}>
              <Text style={styles.text}>
                {t(device.self ? 'devices.listedSelf' : 'devices.listed', { name: device.name })}
              </Text>
              <Text style={styles.mono}>{fingerprint(device.publicKey)}</Text>
            </View>
          ))}
          {error !== '' && <Notice message={error} tone="error" />}
          <View style={styles.inline}>
            <View style={{ flex: 1 }}>
              <Button label={t('common.cancel')} variant="secondary" onPress={onClose} />
            </View>
            <View style={{ flex: 1 }}>
              <Button label={t('common.remove')} variant="danger" onPress={onConfirm} disabled={busy} />
            </View>
          </View>
        </>
      )}
    </Sheet>
  );
}
