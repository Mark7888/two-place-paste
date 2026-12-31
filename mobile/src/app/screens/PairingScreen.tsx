/**
 * Bringing another device into this group (SPEC §3.2,
 * docs/internal/plans/joiner-emitted-pairing.md).
 *
 * Pairing runs in both directions, and this screen has both, because which one
 * the user wants depends on which device has the screen they are looking at.
 *
 * **Showing a code.** This phone holds the group key, mints a pairing token and
 * displays it. The joining device scans it, or — a desktop has no camera by
 * design (SPEC §7.2) — pastes the string under it. Both forms are the same
 * string, which is why they sit together.
 *
 * **Reading a code.** The other device holds no group key, so it cannot mint a
 * token; the relay holds an *offer* for it instead, and this phone admits it.
 * That is the half that needs a confirmation, and needs it normatively.
 *
 * The asymmetry is worth being plain about. A hostile code a *joiner* reads
 * costs it a failed pairing: it holds no key to lose. A hostile code a *member*
 * reads costs the group its key, because accepting admits a device and hands it
 * everything this group copies from now on. So the button that admits anything
 * does not exist until the code has been read and this screen has rendered the
 * offering device's name and the fingerprint of its public key — and the client
 * enforces that too, in `prepareAcceptOffer`, rather than trusting this screen
 * to remember (SPEC §3.3 step 2, applied here for the same reason).
 *
 * There is deliberately no scanner for *joining another group* here. A device
 * holding a group key cannot join a second one without discarding the key it
 * has, so the way to move this phone elsewhere is Settings — not a button that
 * would have to mean "leave the group" in disguise.
 */

import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Linking, PermissionsAndroid, Platform, Text, TextInput, View } from 'react-native';
import { Camera, CameraType } from 'react-native-camera-kit';
import QRCode from 'react-native-qrcode-svg';

import type { Invitation, OfferAcceptance } from '../../core';
import { classifyCode, pairingLink } from '../../core';
import { useSession } from '../SessionContext';
import { describeError, UserError } from '../i18n/errors';
import { clock } from '../i18n/format';
import { Button, Card, CopyButton, Notice, Screen, Sheet } from '../ui';
import { useExpiry } from '../expiry';
import { colors, styles } from '../theme';

export function PairingScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const [invitation, setInvitation] = useState<Invitation | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  const [ok, setOk] = useState(true);
  const [typed, setTyped] = useState('');
  const [scanning, setScanning] = useState(false);
  const [pending, setPending] = useState<OfferAcceptance | null>(null);
  // Hooks stay above the camera's early return (rules-of-hooks).
  const invitationExpired = useExpiry(invitation?.expiresAt ?? null);

  const show = () => {
    const client = session.client;
    if (client === null || busy) {
      return;
    }
    setBusy(true);
    void (async () => {
      try {
        await client.connect();
        const started = await client.startPairing();
        setInvitation(started);
        setOk(true);
        setMessage(t('pairing.invite.shown'));
        // Nothing is handed over when the relay reports the join: the shell's
        // JoinRequestSheet asks the user first (§3.2 step 4). This only
        // reports the outcome.
        started.joined
          .then((device) => setMessage(t('notice.deviceJoined', { name: device.name })))
          .catch(() => undefined);
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
      } finally {
        setBusy(false);
      }
    })();
  };

  /**
   * link wraps a code in the link the QR carries: this group's own relay,
   * with the code in the fragment. Built here rather than in the core's
   * `startPairing` because only the screen knows which relay this device is
   * talking to, and a self-hosted deployment has no other name for it.
   */
  const link = (code: string) => pairingLink(session.client?.serverUrl ?? '', code);

  // A code that arrives through a scanned link is claimed by PairingRequest at
  // the shell, not here: it can land while any tab is showing, and this screen
  // may well not be the one in front of the user.

  // read decodes a code and stops. Nothing is wrapped and no device is
  // admitted here: that is `admit`, below, and it only exists once this has
  // produced something to show the user.
  const read = (code: string) => {
    const client = session.client;
    if (client === null || busy || code.trim() === '') {
      return;
    }
    setBusy(true);
    setScanning(false);
    void (async () => {
      try {
        if (classifyCode(code) !== 'offer-code') {
          // Telling the user which code they are holding beats a failure
          // further in: an invitation here is one this device could have shown
          // itself, and a creation link belongs to a device with no group.
          throw new UserError(t('pairing.accept.notWaiting'));
        }
        setPending(await client.prepareAcceptOffer(code));
        setOk(true);
        setMessage('');
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
      } finally {
        setBusy(false);
      }
    })();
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
        setTyped('');
        setOk(true);
        setMessage(t('pairing.added', { name: device.name }));
        session.refresh();
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
      } finally {
        setBusy(false);
      }
    })();
  };

  const scan = () => {
    void (async () => {
      if (Platform.OS === 'android') {
        const granted = await PermissionsAndroid.request(PermissionsAndroid.PERMISSIONS.CAMERA);
        if (granted !== PermissionsAndroid.RESULTS.GRANTED) {
          setOk(false);
          setMessage(t('pairing.cameraDenied'));
          return;
        }
      }
      setMessage('');
      setScanning(true);
    })();
  };

  // While the scanner is open it is the screen: a viewfinder and one way out.
  if (scanning) {
    return (
      <View style={styles.screen}>
        <Camera
          style={{ flex: 1 }}
          cameraType={CameraType.Back}
          scanBarcode
          onReadCode={(event) => read(event.nativeEvent.codeStringValue)}
        />
        <View style={styles.content}>
          <Text style={styles.muted}>
            {t('pairing.accept.camera')}
          </Text>
          <Button label={t('common.cancel')} variant="secondary" onPress={() => setScanning(false)} />
        </View>
      </View>
    );
  }

  return (
    <Screen>
      <Text style={styles.title}>{t('pairing.title')}</Text>

      <Card title={t('pairing.invite.title')}>
        <Text style={styles.muted}>
          {t('pairing.invite.why')}
        </Text>
        {session.demo && (
          <Text style={styles.muted}>
            {t('pairing.invite.demo')}
          </Text>
        )}
        <Button
          label={invitation === null ? t('pairing.invite.show') : t('pairing.invite.again')}
          onPress={show}
          disabled={busy}
        />
        {invitation !== null && (
          <View style={{ alignItems: 'center', gap: 10 }}>
            <View
              style={[
                { backgroundColor: '#ffffff', padding: 12, borderRadius: 8 },
                invitationExpired && styles.expiredCode,
              ]}
            >
              {/*
                Rendered on device by a bundled library: a code carrying a
                pairing token must not travel to a remote QR service to be
                drawn.

                What it carries is a link into this group's own relay, not the
                bare code. A general-purpose scanner — Google Lens, a camera
                app — shows a bare base64url string as text and offers nothing
                to open; as a link it is something to tap, and the relay's page
                hands it back to this app. The code is in the fragment, so the
                relay never receives it.
              */}
              <QRCode value={link(invitation.payload)} size={220} />
            </View>
            <Text style={styles.mono} selectable>
              {link(invitation.payload)}
            </Text>
            <CopyButton
              value={link(invitation.payload)}
              label={t('pairing.copyCode')}
              onResult={(text, good) => {
                setOk(good);
                setMessage(text);
              }}
            />
            {/* Dimmed and said out loud rather than removed: a code taken off
                screen leaves the user unsure they ever showed one, and a code
                left looking live fails on the device that reads it. */}
            {invitationExpired ? (
              <Text style={styles.expiredTag}>{t('pairing.expired')}</Text>
            ) : (
              <Text style={styles.muted}>
                {t('pairing.validUntil', { time: clock(invitation.expiresAt) })}
              </Text>
            )}
          </View>
        )}
      </Card>

      <Card title={t('pairing.accept.title')}>
        <Text style={styles.muted}>
          {t('pairing.accept.why')}
        </Text>
        {session.demo && (
          <Text style={styles.muted}>
            {t('pairing.accept.demo')}
          </Text>
        )}
        <Button label={t('pairing.accept.scan')} variant="secondary" onPress={scan} disabled={busy} />
        <TextInput
          style={styles.input}
          value={typed}
          onChangeText={(text) => {
            setTyped(text);
            setPending(null);
          }}
          placeholder={t('pairing.accept.placeholder')}
          placeholderTextColor={colors.muted}
          autoCapitalize="none"
          autoCorrect={false}
          multiline
        />
        {/* Primary once there is something to act on: the button is the
            screen's next step, not a secondary alternative to it. */}
        <Button
          label={t('pairing.accept.connect')}
          variant={typed.trim() === '' ? 'secondary' : 'primary'}
          onPress={() => read(typed)}
          disabled={busy || typed.trim() === ''}
        />
      </Card>

      {/*
        The confirmation of docs/internal/plans/joiner-emitted-pairing.md §5. It is the
        whole of the user's protection here, so it says what is at stake and it
        shows the fingerprint, which is the only part of this that a hostile
        code cannot choose freely.
      */}
      <Sheet
        visible={pending !== null}
        title={
          pending === null
            ? t('pairing.invite.title')
            : t('pairing.accept.confirmTitle', { name: pending.deviceName })
        }
        onClose={() => setPending(null)}
      >
        {pending !== null && (
          <>
          <Text style={styles.muted}>
            {t('pairing.accept.confirmWhy')}
          </Text>
          <Text style={styles.muted}>{t('pairing.accept.check')}</Text>
          <Text style={styles.mono} selectable>
            {pending.fingerprint}
          </Text>
            <Button label={t('common.addNamed', { name: pending.deviceName })} onPress={admit} disabled={busy} />
            <Button
              label={t('common.cancel')}
              variant="secondary"
              onPress={() => setPending(null)}
              disabled={busy}
            />
          </>
        )}
      </Sheet>

      {message !== '' && <Notice message={message} tone={ok ? 'ok' : 'error'} />}

      <Card title={t('pairing.move.title')}>
        <Text style={styles.muted}>
          {t('pairing.move.why')}
        </Text>
      </Card>

      <Card title={t('pairing.admin.title')}>
        <Text style={styles.muted}>
          {t('pairing.admin.why')}
        </Text>
        <Button
          label={t('pairing.admin.open')}
          variant="secondary"
          disabled={session.client === null || session.client.serverUrl === ''}
          onPress={() => {
            const base = session.client?.serverUrl ?? '';
            if (base !== '') {
              void Linking.openURL(`${base}/admin/`);
            }
          }}
        />
      </Card>
    </Screen>
  );
}
