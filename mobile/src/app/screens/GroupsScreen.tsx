/**
 * The groups this device keeps: one in use, the others set aside with their
 * keys (spec/crypto.md §10.1, docs/internal/plans/multi-group-mobile.md).
 * Shown only while "Keep several groups" is on.
 *
 * Switching is the app closing and starting again with the other group, so
 * nothing here knows what the other screens show: the session resets them,
 * and they read the new group when they next load.
 */

import React, { useState } from 'react';
import { t as translate } from 'i18next';
import { useTranslation } from 'react-i18next';
import { Alert, Text, View } from 'react-native';

import type { ParkedGroup } from '../../core';
import { useSession } from '../SessionContext';
import { describeError } from '../i18n/errors';
import { Button, Notice, Screen, Section } from '../ui';
import { styles } from '../theme';

/** groupLabel is what a group is called on screen: its name, or its relay when the admin gave it none. */
export function groupLabel(name: string, serverUrl: string): string {
  return name !== '' ? name : serverUrl !== '' ? serverUrl : translate('groups.unnamed');
}

export function GroupsScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  const state = session.client?.snapshot();
  const current = groupLabel(session.groupName, state?.serverUrl ?? '');

  const run = (op: () => Promise<void>) => {
    if (busy) {
      return;
    }
    setBusy(true);
    setMessage('');
    void op()
      .catch((err: unknown) => setMessage(describeError(err)))
      .finally(() => setBusy(false));
  };

  const add = () => {
    Alert.alert(
      t('groups.addTitle'),
      session.groupDeleted
        ? t('groups.addBodyDeleted', { name: current })
        : t('groups.addBody', { name: current }),
      [
        { text: t('common.cancel'), style: 'cancel' },
        { text: t('common.continue'), onPress: () => run(() => session.addGroup()) },
      ],
    );
  };

  return (
    <Screen>
      <Text style={styles.title}>{t('groups.title')}</Text>
      <Text style={styles.muted}>
        {t('groups.why')}
      </Text>

      <Section title={t('groups.inUse')}>
        <View style={styles.rowBody}>
          <Text style={styles.text} numberOfLines={1}>
            {current}
          </Text>
          <Text style={styles.small} numberOfLines={1}>
            {session.groupDeleted
              ? t('groups.deleted')
              : session.outdated
                ? t('groups.outdated')
                : session.probablyRevoked
                  ? t('groups.revoked')
                  : (state?.serverUrl ?? '')}
          </Text>
        </View>
      </Section>

      <Section title={t('groups.setAside')}>
        {session.parkedGroups.length === 0 ? (
          <Text style={styles.muted}>
            {t('groups.noneSetAside')}
          </Text>
        ) : (
          <ParkedGroupList groups={session.parkedGroups} busy={busy} onError={setMessage} />
        )}
      </Section>

      <Button label={t('groups.add')} icon="plus" variant="secondary" onPress={add} disabled={busy} />

      {message !== '' && <Notice message={message} tone="error" />}
    </Screen>
  );
}

/**
 * ParkedGroupList is the groups set aside with Switch and Remove. The setup
 * screen shows it too: there, with no group in use, it is the way back.
 */
export function ParkedGroupList({
  groups,
  busy: outerBusy = false,
  onError,
}: {
  groups: readonly ParkedGroup[];
  busy?: boolean;
  onError: (message: string) => void;
}): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const [busy, setBusy] = useState('');

  const run = (ref: string, op: () => Promise<void>) => {
    if (busy !== '' || outerBusy) {
      return;
    }
    setBusy(ref);
    onError('');
    void op()
      .catch((err: unknown) => onError(describeError(err)))
      .finally(() => setBusy(''));
  };

  const remove = (g: ParkedGroup) => {
    Alert.alert(
      t('groups.removeTitle', { name: groupLabel(g.groupName, g.serverUrl) }),
      t('groups.removeBody'),
      [
        { text: t('common.cancel'), style: 'cancel' },
        {
          text: t('common.remove'),
          style: 'destructive',
          onPress: () => run(g.ref, () => session.removeGroup(g.ref)),
        },
      ],
    );
  };

  return (
    <View style={{ gap: 14 }}>
      {groups.map((g) => (
        <View key={g.ref} style={{ gap: 8 }}>
          <View style={styles.rowBody}>
            <Text style={styles.text} numberOfLines={1}>
              {groupLabel(g.groupName, g.serverUrl)}
            </Text>
            <Text style={styles.small} numberOfLines={1}>
              {g.serverUrl}
            </Text>
          </View>
          <View style={{ flexDirection: 'row', gap: 8 }}>
            <View style={{ flex: 1 }}>
              <Button
                label={busy === g.ref ? t('groups.switching') : t('groups.switch')}
                icon="sync"
                onPress={() => run(g.ref, () => session.switchGroup(g.ref))}
                disabled={busy !== '' || outerBusy}
              />
            </View>
            <View style={{ flex: 1 }}>
              <Button
                label={t('common.remove')}
                icon="trash"
                variant="secondary"
                onPress={() => remove(g)}
                disabled={busy !== '' || outerBusy}
              />
            </View>
          </View>
        </View>
      ))}
    </View>
  );
}
