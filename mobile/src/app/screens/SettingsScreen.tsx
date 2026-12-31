/**
 * What this installation is, and the two things a user can do to it: name this
 * device, and leave the group. In the demo, leaving is "Close demo": there is
 * no relay to warn about, only a simulation to discard.
 *
 * The screen used to explain itself at length — four cards, each with a
 * paragraph, one of them a rationale for a feature that does not exist. The
 * facts are now rows, the two policies that a user might otherwise go looking
 * for are one line each, and the long explanation lives where the decision is
 * made: in the dialog that leaves the group.
 */

import React, { useEffect, useState } from 'react';
import { t as translate } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Alert, Linking, Switch, Text, View } from 'react-native';

import { fingerprint, publicKey, toHex } from '../../core';
import { appInfo, tile, type AppVersion } from '../../platform';
import { chooseLanguage, languages, useLanguage } from '../i18n';
import { LanguageChoice } from '../LanguageChoice';
import { builtAt } from '../buildStamp';
import { LicensesScreen } from '../LicensesScreen';
import { useSession } from '../SessionContext';
import { describeError } from '../i18n/errors';
import { when } from '../i18n/format';
import { Button, Notice, Screen, Section } from '../ui';
import { colors, styles } from '../theme';
import { openOperatorWebsite, operatorHost } from '../SpaceNotices';

export function SettingsScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const language = useLanguage();
  const [message, setMessage] = useState('');
  const [showLicenses, setShowLicenses] = useState(false);
  const [build, setBuild] = useState<AppVersion | null>(null);
  const client = session.client;
  const state = client?.snapshot();

  useEffect(() => {
    let live = true;
    appInfo.version().then(
      (v) => live && setBuild(v),
      // The rows stay "—": a version that cannot be read is not worth an error notice.
      () => undefined,
    );
    return () => {
      live = false;
    };
  }, []);

  const forget = () => {
    Alert.alert(
      t('settings.leave.title'),
      t('settings.leave.body'),
      [
        { text: t('common.cancel'), style: 'cancel' },
        {
          text: t('settings.leave.confirm'),
          style: 'destructive',
          onPress: () => {
            void (async () => {
              try {
                // The app follows the client: with no group key the shell
                // shows the setup screen, so there is nothing to restart.
                await session.forget();
              } catch (err) {
                setMessage(describeError(err));
              }
            })();
          },
        },
      ],
    );
  };

  // Turning it off hides the Groups tab and nothing else: the group in use
  // stays in use, and the ones set aside keep their keys.
  const toggleMultiGroup = (on: boolean) => {
    void session.setMultiGroup(on).then(
      () =>
        setMessage(
          on ? '' : t('settings.group.multiOff'),
        ),
      (err: unknown) => setMessage(describeError(err)),
    );
  };

  const closeDemo = () => {
    Alert.alert(
      t('settings.closeDemo.title'),
      t('settings.closeDemo.body'),
      [
        { text: t('common.cancel'), style: 'cancel' },
        { text: t('settings.group.closeDemo'), style: 'destructive', onPress: () => session.closeDemo() },
      ],
    );
  };

  const relay = session.demo
    ? t('settings.device.relayDemo')
    : state?.serverUrl === ''
      ? t('settings.device.relayNone')
      : (state?.serverUrl ?? t('common.none'));

  return (
    <Screen banner={message !== '' ? <Notice message={message} tone="error" /> : null}>
      <Text style={styles.title}>{t('settings.title')}</Text>

      <Section title={t('settings.device.title')}>
        <Fact label={t('settings.device.name')} value={state?.deviceName ?? t('common.none')} />
        <Fact label={t('settings.device.relay')} value={relay} />
        {session.operatorLink !== null && !session.demo && (
          <View style={{ gap: 8 }}>
            <Text style={styles.muted}>
              {t('settings.device.operator', { host: operatorHost(session.operatorLink) })}
            </Text>
            <Button
              label={t('space.operatorWebsite')}
              variant="secondary"
              onPress={() => openOperatorWebsite(session.operatorLink ?? '')}
            />
          </View>
        )}
        <Fact label={t('settings.device.keyGeneration')} value={t('common.epoch', { epoch: session.epoch.toString() })} />
        {/*
          The public key is shown; the private key and the group key are in the
          Android Keystore and are never rendered, logged or exported
          (spec/crypto.md §10).
        */}
        {/*
          What another device's join or revoke dialog shows for this one, so
          the user can compare the two.
        */}
        <Fact
          label={t('settings.device.fingerprint')}
          value={state === undefined ? t('common.none') : fingerprint(publicKeyOf(state))}
          mono
        />
        <Fact
          label={t('settings.device.publicKey')}
          value={state === undefined ? t('common.none') : toHex(publicKeyOf(state))}
          mono
        />
      </Section>

      {languages.length > 1 && (
        <Section title={t('language.label')}>
          <LanguageChoice
            value={language.tag}
            onChange={(tag) =>
              void chooseLanguage(tag).then(
                () => setMessage(''),
                (err: unknown) => setMessage(describeError(err)),
              )
            }
          />
          <Text style={styles.muted}>{t('language.settingsWhy')}</Text>
        </Section>
      )}

      <Section title={t('settings.syncing.title')}>
        <Text style={styles.text}>{t('settings.syncing.tile')}</Text>
        <Text style={styles.muted}>
          {tile.available
            ? t('settings.syncing.tileWhy')
            : t('settings.syncing.tileUnavailable')}
        </Text>
        <Text style={styles.text}>{t('settings.syncing.background')}</Text>
        <Text style={styles.muted}>
          {t('settings.syncing.backgroundWhy')}
        </Text>
      </Section>

      <Section title={t('settings.group.title')}>
        {session.demo ? (
          <View style={{ gap: 10 }}>
            <Text style={styles.muted}>
              {t('settings.group.demoWhy')}
            </Text>
            <Button label={t('settings.group.closeDemo')} variant="danger" onPress={closeDemo} />
          </View>
        ) : (
          <View style={{ gap: 10 }}>
            <Text style={styles.muted}>
              {session.multiGroup
                ? t('settings.group.leaveWhyMulti')
                : t('settings.group.leaveWhy')}
            </Text>
            <Button label={t('settings.group.leave')} variant="danger" onPress={forget} />
          </View>
        )}
        {!session.demo && (
          <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12 }}>
            <View style={styles.rowBody}>
              <Text style={styles.text}>{t('settings.group.multi')}</Text>
              <Text style={styles.muted}>
                {t('settings.group.multiWhy')}
              </Text>
            </View>
            <Switch
              accessibilityLabel={t('settings.group.multi')}
              value={session.multiGroup}
              onValueChange={toggleMultiGroup}
              trackColor={{ false: colors.border, true: colors.accent }}
            />
          </View>
        )}
        <View style={{ flexDirection: 'row', alignItems: 'center', gap: 12 }}>
          <View style={styles.rowBody}>
            <Text style={styles.text}>{t('settings.group.hideSpace')}</Text>
            <Text style={styles.muted}>
              {t('settings.group.hideSpaceWhy')}
            </Text>
          </View>
          <Switch
            accessibilityLabel={t('settings.group.hideSpace')}
            value={session.hideSpaceBanners}
            onValueChange={(on) =>
              void session.setHideSpaceBanners(on).catch((err: unknown) => setMessage(describeError(err)))
            }
            trackColor={{ false: colors.border, true: colors.accent }}
          />
        </View>
      </Section>

      <Section title={t('settings.version.title')}>
        <Fact
          label={t('settings.version.version')}
          value={build === null || build.version === '' ? t('common.none') : build.version}
          mono
        />
        <Fact label={t('settings.version.built')} value={builtLabel(build)} />
      </Section>

      <Section title={t('settings.about.title')}>
        <View style={{ gap: 10 }}>
          <Text style={styles.muted}>
            {t('settings.about.license')}
          </Text>
          <Button
            label={t('settings.about.source')}
            variant="secondary"
            onPress={() => void Linking.openURL(SOURCE_URL)}
          />
          <Button
            label={t('settings.about.notices')}
            variant="secondary"
            onPress={() => setShowLicenses(true)}
          />
        </View>
      </Section>

      <LicensesScreen visible={showLicenses} onClose={() => setShowLicenses(false)} />
    </Screen>
  );
}

/** SOURCE_URL is where the app's source code is published. */
const SOURCE_URL = 'https://github.com/Mark7888/two-place-paste';

/** builtLabel says when the running build was made, as the desktop's Updates section does. */
function builtLabel(build: AppVersion | null): string {
  if (build === null || build.version === '') {
    return translate('common.none');
  }
  const at = builtAt(build.stamp);
  return at === null ? translate('settings.version.builtLocally') : when(at);
}

/** Fact is one label-and-value row. */
function Fact({
  label,
  value,
  mono,
}: {
  label: string;
  value: string;
  mono?: boolean;
}): React.JSX.Element {
  return (
    <View style={styles.rowBody}>
      <Text style={styles.small}>{label}</Text>
      <Text style={mono === true ? styles.mono : styles.text} numberOfLines={mono === true ? 2 : 1}>
        {value}
      </Text>
    </View>
  );
}

/** publicKeyOf derives the public half for display, and renders nothing rather than throwing if the key is unusable. */
function publicKeyOf(state: { devicePrivateKey: Uint8Array }): Uint8Array {
  try {
    return publicKey(state.devicePrivateKey);
  } catch {
    return new Uint8Array(0);
  }
}
