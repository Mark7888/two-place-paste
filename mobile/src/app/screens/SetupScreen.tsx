/**
 * The whole app until this device is in a group.
 *
 * There are three ways in (SPEC §3, docs/internal/plans/joiner-emitted-pairing.md):
 * read a code a device that is already in a group is showing, show a code of
 * this device's own for a member to accept, or create the first group from the
 * link a relay's admin page gives an operator. All three are on this one
 * screen, and there is no tab bar behind it — nothing else in the app can do
 * anything without a group key, so offering it would be offering dead ends.
 *
 * Reading and showing are the same pairing, from the two ends. Which one the
 * user wants depends on which device has the screen they are looking at: a
 * phone scanning a desktop, or a desktop — which has no camera by design
 * (SPEC §7.2) — reading a code this phone shows.
 *
 * The scanner accepts any of this system's QR codes and decides from the code
 * itself which flow it is (`enterGroup`), because the user holding the phone up
 * to a screen should not have to have pressed the right button first.
 *
 * At the very bottom, while this device has never been in a real group, is a
 * text link to the demo (docs/internal/plans/demo-mode.md): a simulated relay
 * and devices in memory, for anyone — an app-store reviewer above all — who
 * has no relay to try the app with. It is a link, not a button, because it is
 * not one of the ways in.
 *
 * Joining lives here and nowhere else, for a reason worth stating: a device
 * that already holds a group key cannot join a second group without
 * discarding the key it has. Moving a paired device to another group is
 * "delete this device's keys" in Settings, which brings the app back here.
 */

import React, { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, PermissionsAndroid, Platform, Text, TextInput, View } from 'react-native';
import { Camera, CameraType } from 'react-native-camera-kit';
import QRCode from 'react-native-qrcode-svg';

import type { Offer, ParkedGroup } from '../../core';
import { KnownGroupError, classifyCode, fingerprint, isKind, pairingLink } from '../../core';
import { useSession } from '../SessionContext';
import { describeError } from '../i18n/errors';
import { clock } from '../i18n/format';
import { enterGroup } from '../session';
import { Button, Card, CopyButton, LinkButton, Notice, Screen } from '../ui';
import { ParkedGroupList, groupLabel } from './GroupsScreen';
import { useExpiry } from '../expiry';
import { colors, styles } from '../theme';

export function SetupScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const [typed, setTyped] = useState('');
  const [scanning, setScanning] = useState(false);
  const [busy, setBusy] = useState(false);
  // joining is true while this phone waits for the other device's user to
  // confirm it, which can take minutes; the banner offers Cancel meanwhile.
  const [joining, setJoining] = useState(false);
  const [message, setMessage] = useState('');
  const [ok, setOk] = useState(true);
  const [relayUrl, setRelayUrl] = useState('');
  const [offer, setOffer] = useState<Offer | null>(null);
  // Hooks stay above the camera's early return (rules-of-hooks).
  const offerExpired = useExpiry(offer?.expiresAt ?? null);

  // A code this device stops showing must stop being live: the socket it holds
  // open is the relay's only route to a device with no identity.
  useEffect(() => () => offer?.cancel(), [offer]);

  // A code that arrived through a scanned link. An unpaired phone is exactly
  // the device someone scans one on, so it is claimed here as well as on the
  // pairing screen — whichever of the two is showing.
  //
  // It lives up here with the other hooks, and that placement is the point:
  // this screen returns early to show the camera, and a hook written below
  // that return vanishes on the render where the scanner opens — which is
  // exactly the "rendered fewer hooks than expected" crash it caused.
  const pendingCode = session.pendingCode;
  useEffect(() => {
    if (pendingCode === '') {
      return;
    }
    const claimed = session.claimPendingCode();
    if (claimed !== '') {
      setTyped(claimed);
      submit(claimed);
    }
    // Keyed on the arriving code alone: claiming it clears the trigger.
  }, [pendingCode]);

  const show = () => {
    const client = session.client;
    if (client === null || busy || relayUrl.trim() === '') {
      return;
    }
    setBusy(true);
    void (async () => {
      try {
        offer?.cancel();
        const started = await client.startOffer(relayUrl);
        setOffer(started);
        setOk(true);
        setMessage(t('setup.offer.shown'));
        started.accepted
          .then(() => {
            setMessage(t('results.groupJoined'));
            setOffer(null);
            session.refresh();
          })
          .catch((err: unknown) => {
            setOk(false);
            setMessage(describeError(err));
            setOffer(null);
          });
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
      } finally {
        setBusy(false);
      }
    })();
  };

  // This phone already has the group the code is for, set aside. Going back to
  // it is what is nearly always wanted; pairing again is for a membership that
  // no longer works. There is no "keep both": it would be the same group, with
  // the same key and history, and this phone in it twice.
  const askKnown = (code: string, group: ParkedGroup) => {
    Alert.alert(
      t('setup.known.title', { name: groupLabel(group.groupName, group.serverUrl) }),
      t('setup.known.body'),
      [
        { text: t('setup.known.replace'), onPress: () => submit(code, true) },
        { text: t('common.cancel'), style: 'cancel' },
        { text: t('setup.known.switch'), onPress: () => goBackTo(group.ref) },
      ],
      { cancelable: true },
    );
  };

  const goBackTo = (ref: string) => {
    setBusy(true);
    // Success swaps this screen for the app's tabs.
    void session
      .switchGroup(ref)
      .catch((err: unknown) => {
        setOk(false);
        setMessage(describeError(err));
      })
      .finally(() => setBusy(false));
  };

  const submit = (code: string, again = false) => {
    const client = session.client;
    if (client === null || busy || code.trim() === '') {
      return;
    }
    setBusy(true);
    setScanning(false);
    void (async () => {
      try {
        setOk(true);
        if (classifyCode(code) === 'pairing-code') {
          setJoining(true);
          // The other device's user confirms this phone before it hands the
          // key over (SPEC §3.2 step 4), so joining waits on a person.
          setMessage(t('setup.waiting', { fingerprint: fingerprint(client.publicKey) }));
        }
        setMessage(await enterGroup(client, code, again));
      } catch (err) {
        if (err instanceof KnownGroupError) {
          setMessage('');
          askKnown(code, err.group);
          return;
        }
        setOk(isKind(err, 'join-cancelled'));
        setMessage(describeError(err));
      } finally {
        setJoining(false);
        setBusy(false);
        // Success puts the client in a group, which is what swaps this screen
        // for the rest of the app.
        session.refresh();
      }
    })();
  };

  const tryDemo = () => {
    if (busy) {
      return;
    }
    offer?.cancel();
    setOffer(null);
    setMessage('');
    setBusy(true);
    // Success swaps this screen for the app's tabs; a failure is left in the
    // session's error, rendered below.
    void session.startDemo().finally(() => setBusy(false));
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
          onReadCode={(event) => submit(event.nativeEvent.codeStringValue)}
        />
        <View style={styles.content}>
          <Text style={styles.muted}>
            {t('setup.camera')}
          </Text>
          <Button label={t('common.cancel')} variant="secondary" onPress={() => setScanning(false)} />
        </View>
      </View>
    );
  }

  return (
    <Screen
      banner={
        message !== '' || session.error !== '' ? (
          <>
            {message !== '' && <Notice message={message} tone={ok ? 'ok' : 'error'} />}
            {joining && (
              <Button label={t('common.cancel')} variant="secondary" onPress={() => session.client?.cancelJoin()} />
            )}
            {session.error !== '' && <Notice message={session.error} tone="error" />}
          </>
        ) : null
      }
    >
      <Text style={styles.title}>TwoPlacePaste</Text>
      <Text style={styles.muted}>
        {t('setup.why')}
      </Text>

      {/*
        After "Add a group", or after leaving the group in use, this screen is
        the whole app: no tab bar, so no Groups tab. The groups set aside are
        offered here, so the user is never stuck with groups they cannot reach.
      */}
      {session.multiGroup && session.parkedGroups.length > 0 && (
        <Card title={t('setup.otherGroups')}>
          <ParkedGroupList
            groups={session.parkedGroups}
            busy={busy}
            onError={(text) => {
              setOk(text === '');
              setMessage(text);
            }}
          />
        </Card>
      )}

      <Card title={t('setup.join.title')}>
        <Text style={styles.muted}>
          {t('setup.join.why')}
        </Text>
        <Text style={styles.mono} selectable>
          {fingerprint(session.client?.publicKey ?? new Uint8Array())}
        </Text>
        <Button label={t('setup.join.scan')} onPress={scan} disabled={busy} />
      </Card>

      <Card title={t('setup.offer.title')}>
        <Text style={styles.muted}>
          {t('setup.offer.why')}
        </Text>
        <TextInput
          style={styles.input}
          value={relayUrl}
          onChangeText={setRelayUrl}
          placeholder="https://tpp.example.com"
          placeholderTextColor={colors.muted}
          autoCapitalize="none"
          autoCorrect={false}
          keyboardType="url"
        />
        <Button
          label={offer === null ? t('setup.offer.show') : t('setup.offer.again')}
          variant="secondary"
          onPress={show}
          disabled={busy || relayUrl.trim() === ''}
        />
        {offer !== null && (
          <View style={{ alignItems: 'center', gap: 10 }}>
            <View
              style={[
                { backgroundColor: '#ffffff', padding: 12, borderRadius: 8 },
                offerExpired && styles.expiredCode,
              ]}
            >
              {/*
                Rendered on device by a bundled library: a code carrying an
                offer must not travel to a remote QR service to be drawn.

                It carries a link into the relay the user just named, not the
                bare code: a general-purpose scanner shows a base64url string
                as text and offers nothing to open. The code is in the
                fragment, so that relay never receives it.
              */}
              <QRCode value={pairingLink(relayUrl, offer.code)} size={220} />
            </View>
            <Text style={styles.mono} selectable>
              {pairingLink(relayUrl, offer.code)}
            </Text>
            <CopyButton
              value={pairingLink(relayUrl, offer.code)}
              label={t('pairing.copyCode')}
              onResult={(text, good) => {
                setOk(good);
                setMessage(text);
              }}
            />
            {offerExpired ? (
              <Text style={styles.expiredTag}>{t('pairing.expired')}</Text>
            ) : (
              <Text style={styles.muted}>
                {t('pairing.validUntil', { time: clock(offer.expiresAt) })}
              </Text>
            )}
            <Text style={styles.muted}>
              {t('setup.offer.note')}
            </Text>
            <Text style={styles.mono} selectable>
              {fingerprint(session.client?.publicKey ?? new Uint8Array())}
            </Text>
          </View>
        )}
        {offer !== null && (
          <Button
            label={t('setup.offer.withdraw')}
            variant="secondary"
            onPress={() => {
              offer.cancel();
              setOffer(null);
              setMessage(t('setup.offer.withdrawn'));
            }}
          />
        )}
      </Card>

      <Card title={t('setup.create.title')}>
        <Text style={styles.muted}>
          {t('setup.create.why')}
        </Text>
      </Card>

      <Card title={t('setup.paste.title')}>
        <Text style={styles.muted}>
          {t('setup.paste.why')}
        </Text>
        <TextInput
          style={styles.input}
          value={typed}
          onChangeText={setTyped}
          placeholder={t('setup.paste.placeholder')}
          placeholderTextColor={colors.muted}
          autoCapitalize="none"
          autoCorrect={false}
          multiline
        />
        <Button
          label={t('common.continue')}
          variant="secondary"
          onPress={() => submit(typed)}
          disabled={busy || typed.trim() === ''}
        />
      </Card>

      {session.demoAvailable && (
        <View style={{ alignItems: 'center', marginTop: 8 }}>
          <LinkButton label={t('setup.demo.start')} onPress={tryDemo} disabled={busy} />
          <Text style={[styles.small, { textAlign: 'center' }]}>
            {t('setup.demo.why')}
          </Text>
        </View>
      )}
    </Screen>
  );
}
