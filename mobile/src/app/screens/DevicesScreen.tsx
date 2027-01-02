/**
 * The group roster, and the named confirmation SPEC §3.3 step 2 requires.
 *
 * The dialog cannot be confirmed before the roster has loaded, and it is not
 * the screen that remembers this: `prepareRevoke` returns a plan carrying the
 * roster, and the only way to revoke anything is to confirm a plan. A screen
 * that skipped the dialog would have nothing to confirm with.
 */

import React, { useCallback, useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Text, View } from 'react-native';

import type { Device, Revocation } from '../../core';
import { fingerprint } from '../../core';
import { useSession } from '../SessionContext';
import { currentLists } from '../lists';
import { describeError } from '../i18n/errors';
import { when } from '../i18n/format';
import { Button, Card, Notice, Screen, Sheet } from '../ui';
import { DevicesSkeleton } from '../Skeleton';
import { colors, styles } from '../theme';

export function DevicesScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const [devices, setDevices] = useState<Device[] | null>(() => currentLists().devices ?? null);
  const [plan, setPlan] = useState<Revocation | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [ok, setOk] = useState(true);

  const client = session.client;

  // Opening the screen is the ask. The roster is names and timestamps the
  // relay already holds — it is not clipboard content, and nothing here is
  // fetched while the screen is closed.
  const load = useCallback(() => {
    if (client === null) {
      return;
    }
    setBusy(true);
    const lists = currentLists();
    void (async () => {
      try {
        await client.connect();
        const roster = await client.devices();
        setDevices(roster.devices);
        lists.devices = roster.devices;
        setOk(true);
        setMessage('');
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
      } finally {
        setBusy(false);
      }
    })();
  }, [client]);

  useEffect(() => {
    load();
  }, [load]);

  const prepare = (device: Device) => {
    if (client === null || busy) {
      return;
    }
    setBusy(true);
    void (async () => {
      try {
        setPlan(await client.prepareRevoke(device.id));
        setMessage('');
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
      } finally {
        setBusy(false);
      }
    })();
  };

  const confirm = () => {
    if (plan === null || busy) {
      return;
    }
    setBusy(true);
    const lists = currentLists();
    void (async () => {
      try {
        const remaining = await plan.confirm();
        setDevices(remaining.devices);
        lists.devices = remaining.devices;
        setPlan(null);
        setOk(true);
        setMessage(
          t('devices.removed', { name: plan.target.name, epoch: remaining.epoch.toString() }),
        );
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
      } finally {
        setBusy(false);
        session.refresh();
      }
    })();
  };

  // Nothing to show yet, and no failure to report: the roster is on its way,
  // or about to be asked for once this frame is drawn.
  const waiting = devices === null && client !== null && (busy || message === '');

  return (
    <Screen>
      <Text style={styles.title}>{t('devices.title')}</Text>
      <Text style={styles.lede}>
        {t('devices.why')}
      </Text>
      {message !== '' && <Notice message={message} tone={ok ? 'ok' : 'error'} />}
      <Button
        label={busy ? t('devices.loading') : t('devices.refresh')}
        variant="secondary"
        onPress={load}
        disabled={busy}
      />

      {/*
        The confirmation is a sheet rather than a card in the flow: it is the
        one thing on screen waiting for an answer, and as a card it could be
        scrolled away from while it waited.
      */}
      <Sheet
        visible={plan !== null}
        title={plan === null ? t('common.remove') : t('devices.removeTitle', { name: plan.target.name })}
        onClose={() => setPlan(null)}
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
            <View style={styles.inline}>
              <View style={{ flex: 1 }}>
                <Button label={t('common.cancel')} variant="secondary" onPress={() => setPlan(null)} />
              </View>
              <View style={{ flex: 1 }}>
                <Button label={t('common.remove')} variant="danger" onPress={confirm} disabled={busy} />
              </View>
            </View>
          </>
        )}
      </Sheet>

      {(devices ?? []).map((device) => (
        <Card key={device.id} title={device.name}>
          <Text style={styles.muted}>
            {device.lastSeen === null
              ? t('devices.neverSeen', { joined: when(device.createdAt) })
              : t('devices.seen', { joined: when(device.createdAt), seen: when(device.lastSeen) })}
          </Text>
          <Text style={styles.mono} selectable>
            {fingerprint(device.publicKey)}
          </Text>
          {device.self ? (
            <Text style={{ color: colors.ok, fontSize: 13 }}>{t('devices.thisDevice')}</Text>
          ) : (
            <Button
              label={t('devices.remove')}
              variant="secondary"
              onPress={() => prepare(device)}
              disabled={busy}
            />
          )}
        </Card>
      ))}

      {devices === null &&
        (waiting ? (
          <DevicesSkeleton label={t('devices.loading')} />
        ) : (
          <Card>
            <Text style={styles.muted}>
              {t('devices.notLoaded')}
            </Text>
          </Card>
        ))}
    </Screen>
  );
}
