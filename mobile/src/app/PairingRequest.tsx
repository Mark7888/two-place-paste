/**
 * The confirmation that admits a device, wherever the user happens to be.
 *
 * A code can arrive when nothing is watching for it: a scanned link opens the
 * app through the `tpp://` scheme and lands on whatever tab was last shown.
 * Putting this on the Pairing screen meant a request the user had just scanned
 * sat there unseen until they thought to go and look for it — so it lives at
 * the shell instead, above every tab, and appears the moment a code arrives.
 *
 * It is a modal for the same reason the revocation dialog is: this is the one
 * decision in the app that hands over the group key, and SPEC §3.2 requires the
 * user to have seen the joining device's name and fingerprint before it can be
 * confirmed. A section further down a scrolling screen can be scrolled past;
 * this cannot.
 */

import React, { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Text, View } from 'react-native';

import type { OfferAcceptance } from '../core';
import { classifyCode } from '../core';
import { useSession } from './SessionContext';
import { describeError } from './i18n/errors';
import { Button, Notice, Sheet } from './ui';
import { styles } from './theme';

export function PairingRequest(): React.JSX.Element | null {
  const session = useSession();
  const { t } = useTranslation();
  const [pending, setPending] = useState<OfferAcceptance | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');
  const [done, setDone] = useState('');

  const client = session.client;
  const pendingCode = session.pendingCode;

  // Claimed here rather than on the Pairing screen: the shell is mounted
  // whatever tab is showing, so a code is never waiting on a screen the user
  // has not opened. The setup screen claims it instead while this device has
  // no group, and the two are never mounted at once.
  useEffect(() => {
    if (pendingCode === '' || client === null) {
      return;
    }
    const code = session.claimPendingCode();
    if (code === '') {
      return;
    }
    setError('');
    setDone('');
    if (classifyCode(code) !== 'offer-code') {
      setError(
        t('pairing.accept.notWaiting'),
      );
      return;
    }
    setBusy(true);
    void (async () => {
      try {
        setPending(await client.prepareAcceptOffer(code));
      } catch (err) {
        setError(describeError(err));
      } finally {
        setBusy(false);
      }
    })();
    // Keyed on the arriving code alone: claiming it clears the trigger.
  }, [pendingCode, client]);

  const dismiss = () => {
    setPending(null);
    setError('');
    setDone('');
  };

  const admit = () => {
    if (pending === null || busy) {
      return;
    }
    setBusy(true);
    void (async () => {
      try {
        const device = await pending.confirm();
        setPending(null);
        setDone(t('pairing.added', { name: device.name }));
        session.setNotice(t('notice.deviceJoined', { name: device.name }));
      } catch (err) {
        setError(describeError(err));
      } finally {
        setBusy(false);
        session.refresh();
      }
    })();
  };

  const visible = pending !== null || error !== '' || done !== '';
  if (!visible) {
    return null;
  }

  return (
    <Sheet
      visible={visible}
      title={pending === null ? t('pairing.title') : t('pairing.accept.confirmTitle', { name: pending.deviceName })}
      onClose={dismiss}
    >
      {pending !== null && (
        <>
          <Text style={styles.text}>
            {t('pairing.accept.confirmWhy')}
          </Text>
          <Text style={styles.muted}>
            {t('pairing.accept.check')}
          </Text>
          <Text style={styles.mono} selectable>
            {pending.fingerprint}
          </Text>
        </>
      )}
      {error !== '' && <Notice message={error} tone="error" />}
      {done !== '' && <Notice message={done} tone="ok" />}
      <View style={{ gap: 10 }}>
        {pending !== null && (
          <Button
            label={busy ? t('common.adding') : t('common.addNamed', { name: pending.deviceName })}
            onPress={admit}
            disabled={busy}
          />
        )}
        <Button
          label={pending === null ? t('common.close') : t('common.cancel')}
          variant="secondary"
          onPress={dismiss}
          disabled={busy}
        />
      </View>
    </Sheet>
  );
}
