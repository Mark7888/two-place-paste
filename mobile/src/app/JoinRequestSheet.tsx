/**
 * The question a device asking to join puts to this one (SPEC §3.2 step 4).
 *
 * The joining device used the code this device showed, and its public key
 * reached this device through the relay — so a relay that wanted the group key
 * could have put its own in its place. The fingerprint is what catches that:
 * the user compares it with what the joining device shows, and only then is
 * anything handed over.
 *
 * Like PairingRequest it sits above every tab: the request arrives whenever
 * the other device gets round to it, and the user may have moved on by then.
 */

import React, { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Text, View } from 'react-native';

import { useSession } from './SessionContext';
import { describeError } from './i18n/errors';
import { dropExpiredJoins } from './sessionStore';
import { Button, Notice, Sheet } from './ui';
import { styles } from './theme';

export function JoinRequestSheet(): React.JSX.Element | null {
  const session = useSession();
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState('');

  const request = session.joinRequests[0] ?? null;

  // A request whose code ran out has nothing left to confirm: the relay
  // refuses its key. It is dropped when that moment comes.
  useEffect(() => {
    if (request === null) {
      return;
    }
    const wait = request.expiresAt.getTime() - Date.now();
    const timer = setTimeout(() => dropExpiredJoins(new Date()), Math.max(wait, 0));
    return () => clearTimeout(timer);
  }, [request]);

  if (request === null && error === '') {
    return null;
  }

  const answer = (confirm: boolean) => {
    if (request === null || busy) {
      return;
    }
    setBusy(true);
    setError('');
    void (async () => {
      try {
        const device = await session.answerJoin(request, confirm);
        session.setNotice(
          device === null
            ? t('join.rejected')
            : t('notice.deviceJoined', { name: device.name }),
        );
      } catch (err) {
        setError(describeError(err));
      } finally {
        setBusy(false);
        session.refresh();
      }
    })();
  };

  const name = request?.deviceName ?? '';
  return (
    <Sheet
      visible
      dismissable={request === null}
      title={
        request === null
          ? t('pairing.title')
          : name !== ''
            ? t('join.title', { name })
            : t('join.titleUnnamed')
      }
      // Closing is not an answer: the request stays until it gets one, or its
      // code runs out. Only an error can be closed.
      onClose={() => (request === null ? setError('') : undefined)}
    >
      {request !== null && (
        <>
          <Text style={styles.text}>
            {t('join.why')}
          </Text>
          <Text style={styles.muted}>
            {t('join.check')}
          </Text>
          <Text style={styles.mono} selectable>
            {request.fingerprint}
          </Text>
        </>
      )}
      {error !== '' && <Notice message={error} tone="error" />}
      <View style={{ gap: 10 }}>
        {request !== null && (
          <>
            <Button
              label={busy ? t('common.adding') : t('common.addNamed', { name })}
              onPress={() => answer(true)}
              disabled={busy}
            />
            <Button label={t('join.reject')} variant="secondary" onPress={() => answer(false)} disabled={busy} />
          </>
        )}
        {request === null && <Button label={t('common.close')} variant="secondary" onPress={() => setError('')} />}
      </View>
    </Sheet>
  );
}
