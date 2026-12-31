/**
 * Manual sync, with the direction said out loud (SPEC §6, §7.1).
 *
 * "Sync now" is the button; the two directional ones are underneath because
 * the timestamp comparison SPEC §6 defines is not always available, and a
 * wrong guess overwrites whichever side it chose against. When the comparison
 * cannot be made, this no longer reports that as an outcome and stop — it asks,
 * in a dialog with the two answers on it, and carries out the one picked.
 */

import React, { useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Text, View } from 'react-native';

import { useSession } from '../SessionContext';
import { TransferPanel } from '../TransferPanel';
import type { SavedFile } from '../../platform';
import { describeError } from '../i18n/errors';
import {
  download,
  handleFile,
  sync,
  upload,
  type FileChoice,
  type PendingFile,
} from '../session';
import {
  Button,
  Choice,
  FileChoices,
  Notice,
  OutcomeNotice,
  Screen,
  Section,
  Sheet,
  Status,
} from '../ui';
import { colors, styles } from '../theme';

export function SyncScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  // saved is the file the last outcome saved, which its notice offers to open.
  const [saved, setSaved] = useState<SavedFile | null>(null);
  const [ok, setOk] = useState(true);
  const [asking, setAsking] = useState(false);
  // A file the clipboard cannot hold, waiting for save-or-open. It is asked
  // before the download, so the sheet appears at once and names the file.
  const [file, setFile] = useState<PendingFile | null>(null);

  const run = (action: 'sync' | 'up' | 'down') => {
    const client = session.client;
    if (client === null || busy) {
      return;
    }
    setBusy(true);
    setMessage('');
    setSaved(null);
    void (async () => {
      try {
        await client.connect();
        const result =
          action === 'sync'
            ? await sync(client)
            : action === 'up'
              ? await upload(client)
              : await download(client);
        if (result.direction === 'ambiguous') {
          // Not an outcome to report — a question to put.
          setAsking(true);
          return;
        }
        setAsking(false);
        if (result.direction === 'file' && result.file !== undefined) {
          setFile(result.file);
          return;
        }
        setOk(true);
        setMessage(result.message);
      } catch (err) {
        setOk(false);
        setMessage(describeError(err));
        setSaved(null);
      } finally {
        setBusy(false);
        session.refresh();
      }
    })();
  };

  const choose = (choice: FileChoice) => {
    const pending = file;
    const client = session.client;
    if (pending === null || client === null || busy) {
      return;
    }
    // The sheet closes at once; the download shows on the progress bar, and
    // the screen stays usable while it runs.
    setFile(null);
    setBusy(true);
    setMessage('');
    setSaved(null);
    void (async () => {
      try {
        const result = await handleFile(client, pending, choice);
        setOk(true);
        setMessage(result.message);
        setSaved(result.saved ?? null);
      } catch (err) {
        // The question comes back with the reason, so the other option is
        // one tap away — "no app opens this" is exactly when Save is the
        // answer, and by now the entry is downloaded and cached.
        setOk(false);
        setMessage(describeError(err));
        setSaved(null);
        setFile(pending);
      } finally {
        setBusy(false);
      }
    })();
  };

  return (
    <>
      <Screen>
        <Text style={styles.title}>{t('sync.title')}</Text>
        {session.groupName !== '' && <Text style={styles.muted}>{session.groupName}</Text>}
        <Text style={styles.lede}>
          {session.groupDeleted
            ? t('sync.groupDeleted')
            : session.connected
              ? t('sync.connected', { epoch: session.epoch.toString() })
              : t('sync.offline')}
        </Text>

        <View style={{ gap: 10 }}>
          <Button label={t('sync.now')} icon="sync" onPress={() => run('sync')} disabled={busy} />
          <Text style={styles.small}>
            {t('sync.nowWhy')}
          </Text>
        </View>

        <Section title={t('sync.choose')}>
          <Button
            label={t('sync.send')}
            icon="upload"
            variant="secondary"
            onPress={() => run('up')}
            disabled={busy}
          />
          <Button
            label={t('sync.receive')}
            icon="download"
            variant="secondary"
            onPress={() => run('down')}
            disabled={busy}
          />
        </Section>

        {/*
          Three sources, one place. `message` is this screen's own last action;
          `session.error` is a failure from elsewhere — a tile tap whose panel
          has since closed — which would otherwise have existed only as a toast
          nobody was looking at; `session.notice` is what merely happened.
        */}
        <TransferPanel />
        {message !== '' && (
          <OutcomeNotice
            message={message}
            ok={ok}
            saved={saved}
            onError={(m) => {
              setOk(false);
              setMessage(m);
              setSaved(null);
            }}
          />
        )}
        {session.error !== '' && (
          <View style={{ gap: 8 }}>
            <Notice message={session.error} tone="error" />
            <Button label={t('common.dismiss')} variant="secondary" onPress={() => session.clearError()} />
          </View>
        )}
        <Status message={session.notice} />

        {session.groupDeleted && (
          <Section title={t('sync.deleted.title')}>
            <Text style={styles.text}>
              {t('sync.deleted.body')}
            </Text>
          </Section>
        )}
        {!session.groupDeleted && session.outdated && (
          <Section title={t('sync.outdated.title')}>
            <Text style={styles.text}>
              {t('sync.outdated.body')}
            </Text>
          </Section>
        )}
        {session.keyRefused !== '' && !session.groupDeleted && (
          <Section title={t('sync.keyRefusedTitle')}>
            <Text style={styles.text}>{session.keyRefused}</Text>
          </Section>
        )}
        {!session.groupDeleted && !session.outdated && session.probablyRevoked && (
          <Section title={t('sync.revoked.title')}>
            <Text style={styles.text}>
              {t('sync.revoked.body')}
            </Text>
          </Section>
        )}
      </Screen>

      <Sheet
        visible={asking}
        title={t('direction.title')}
        onClose={() => setAsking(false)}
      >
        <Text style={styles.muted}>
          {t('direction.why')}
        </Text>
        <Choice
          icon="upload"
          title={t('direction.up')}
          why={t('direction.upWhy')}
          disabled={busy}
          onPress={() => run('up')}
        />
        <Choice
          icon="download"
          title={t('direction.down')}
          why={t('direction.downWhy')}
          disabled={busy}
          onPress={() => run('down')}
        />
        <Text style={[styles.small, { color: colors.faint }]}>
          {t('direction.untouched')}
        </Text>
      </Sheet>

      <Sheet visible={file !== null} title={t('fileChoice.title')} onClose={() => setFile(null)}>
        <FileChoices
          name={file?.name ?? ''}
          detail={file?.detail ?? ''}
          canCopy={file?.canCopy ?? false}
          disabled={busy}
          onChoose={choose}
        />
        {!ok && message !== '' && <Notice message={message} tone="error" />}
      </Sheet>
    </>
  );
}
