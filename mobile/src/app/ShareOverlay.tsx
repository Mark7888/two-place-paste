/**
 * The panel "Share → TwoPlacePaste" opens over the sharing app.
 *
 * Like the tile's panel (`SyncOverlay.tsx`) it is a second React surface on
 * the app's one JavaScript context, mounted by a transparent activity, so it
 * runs on the app's own session. It asks one question — send what was shared
 * to the group, or save it to the store — and nothing leaves the device until
 * the user answers. Dismissing it is an answer too: nothing is read and nothing
 * is sent.
 *
 * Once the user has answered, the panel only gets the upload ready — checks
 * the limit, copies a shared file into the app's own storage — and closes. The
 * upload itself runs in the background with a progress notification
 * (`backgroundJobs.ts`), so a large file does not keep the user waiting here.
 *
 * It always goes to the group in use. With "Keep several groups" on, the user
 * switches group in the app first.
 */

import React, { useEffect, useState, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';
import { ActivityIndicator, BackHandler, Pressable, ScrollView, Text, View } from 'react-native';

import { background, share, type Shared } from '../platform';
import { enqueue } from './backgroundJobs';
import { ImagePreview } from './PreviewBody';
import { SessionProvider, useSession } from './SessionContext';
import { useLanguage, useLanguageSync } from './i18n';
import { describeError } from './i18n/errors';
import {
  describePayload,
  describeShared,
  payloadHash,
  prepareSend,
  prepareStore,
  suggestedName,
  type Payload,
} from './share';
import { finishShare, getShared, openAppFromShare, subscribeShare } from './shareState';
import { StoreSheet } from './StoreSheet';
import { DuplicateError, getStoreSnapshot, index as storeIndex, loadStore, subscribeStore } from './storeState';
import { colors, styles } from './theme';
import { Button, Choice, Notice } from './ui';
import { storeRoom } from './preview';

/** stage and discard are the platform's, as the functions `share.ts` takes. */
const stage = (id: number, maxBytes: number) => share.stage(id, maxBytes);
const discard = (token: string) => share.discard(token);

/** dropPayload deletes the staged copy of a payload that will not be uploaded. */
function dropPayload(p: Payload | null): void {
  if (p !== null && p.kind === 'file') {
    discard(p.file.token);
  }
}

/** Busy is what the panel is doing while it is not waiting on the user. */
type Busy = 'send' | 'store' | null;

function Panel(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const language = useLanguage();
  useLanguageSync(session.ready);
  const shared = useSyncExternalStore(subscribeShare, getShared);
  const store = useSyncExternalStore(subscribeStore, getStoreSnapshot);
  const [busy, setBusy] = useState<Busy>(null);
  const [error, setError] = useState('');
  const [storing, setStoring] = useState<Payload | null>(null);

  const id = shared?.id ?? 0;

  // A new share starts the panel over.
  useEffect(() => {
    setBusy(null);
    setError('');
    setStoring(null);
  }, [id]);

  const cancel = () => {
    dropPayload(storing);
    setStoring(null);
    if (shared === null) {
      share.finish(0, '');
      return;
    }
    finishShare(shared.id, '');
  };

  // Back is Cancel. While a file is being copied it is ignored: the copy needs
  // the permission that goes with this panel.
  useEffect(() => {
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      if (busy === null) {
        cancel();
      }
      return true;
    });
    return () => sub.remove();
  });

  const client = session.client;

  const send = (s: Shared) => {
    if (client === null || busy !== null) {
      return;
    }
    setBusy('send');
    setError('');
    void (async () => {
      try {
        await background.askToNotify();
        const payload = await prepareSend(client, s, stage, discard);
        await enqueue(payload, 'send');
        finishShare(s.id, t('share.sending'));
      } catch (err) {
        setError(describeError(err));
      } finally {
        setBusy(null);
      }
    })();
  };

  const toStore = (s: Shared) => {
    if (client === null || busy !== null) {
      return;
    }
    setBusy('store');
    setError('');
    void (async () => {
      try {
        // Listed meanwhile, for the duplicate check and the tag suggestions.
        void loadStore(client);
        await background.askToNotify();
        setStoring(await prepareStore(client, s, stage, discard));
      } catch (err) {
        setError(describeError(err));
      } finally {
        setBusy(null);
      }
    })();
  };

  let body: React.JSX.Element;
  if (shared === null || !session.ready || language.stage === 'loading') {
    body = (
      <>
        <View style={[styles.rowInline, { paddingVertical: 4 }]}>
          <ActivityIndicator color={colors.accent} />
          <Text style={[styles.text, { flex: 1 }]}>{t('share.opening')}</Text>
        </View>
        <Button label={t('common.close')} variant="secondary" onPress={cancel} />
      </>
    );
  } else if (shared.kind === 'unsupported') {
    body = (
      <>
        <Notice message={t('share.unsupported')} tone="error" />
        <Button label={t('common.close')} variant="secondary" onPress={cancel} />
      </>
    );
  } else if (!session.inGroup) {
    body = (
      <>
        <Notice
          message={t('share.notPaired')}
          tone="info"
        />
        <Button label={t('share.openApp')} onPress={openAppFromShare} />
        <Button label={t('common.close')} variant="secondary" onPress={cancel} />
      </>
    );
  } else {
    const { title, detail } = describeShared(shared);
    body = (
      <>
        <View style={{ gap: 4 }}>
          <Text style={styles.text} numberOfLines={2}>
            {title}
          </Text>
          {detail !== '' && <Text style={styles.small}>{detail}</Text>}
        </View>
        {shared.kind === 'file' && shared.previewUri !== '' && <ImagePreview uri={shared.previewUri} />}
        {shared.kind === 'text' && (
          <ScrollView style={styles.previewBox} contentContainerStyle={styles.previewBoxContent} nestedScrollEnabled>
            <Text style={styles.previewText}>{shared.text}</Text>
          </ScrollView>
        )}
        {session.groupName !== '' && <Text style={styles.small}>{t('share.group', { name: session.groupName })}</Text>}
        {error !== '' && <Notice message={error} tone="error" />}
        {busy !== null ? (
          // Only the copy happens here; the upload runs after the panel closes.
          <View style={[styles.rowInline, { paddingVertical: 4 }]}>
            <ActivityIndicator color={colors.accent} />
            <Text style={[styles.text, { flex: 1 }]}>{t('transfers.phase.preparing')}</Text>
          </View>
        ) : (
          <>
            <Choice
              icon="upload"
              title={t('share.send')}
              why={t('share.sendWhy')}
              onPress={() => send(shared)}
            />
            <Choice
              icon="store"
              title={t('common.saveToStore')}
              why={t('share.storeWhy')}
              onPress={() => toStore(shared)}
            />
            <Button label={t('common.cancel')} variant="secondary" onPress={cancel} />
          </>
        )}
      </>
    );
  }

  return (
    <Pressable
      style={styles.overlayRoot}
      accessibilityRole="button"
      accessibilityLabel={t('common.dismiss')}
      onPress={() => {
        if (busy === null) {
          cancel();
        }
      }}
    >
      <Pressable style={styles.sheet} onPress={() => undefined}>
        <Text style={styles.sheetTitle}>{t('share.title')}</Text>
        {body}
      </Pressable>
      {shared !== null && (
        <StoreSheet
          visible={storing !== null}
          title={t('common.saveToStore')}
          what={storing === null ? undefined : describePayload(storing)}
          available={storeRoom(store.limits)}
          initial={{ name: suggestedName(shared), description: '', tags: [] }}
          knownTags={storeIndex.tags().map((x) => x.tag)}
          onClose={() => {
            dropPayload(storing);
            setStoring(null);
          }}
          onSubmit={async (details, allowDuplicate) => {
            if (client === null || storing === null) {
              return '';
            }
            // The duplicate check is made here, while the user can still
            // answer "Save anyway"; the save itself runs in the background.
            if (!allowDuplicate) {
              await loadStore(client);
              const dups = storeIndex.duplicates(await payloadHash(storing));
              if (dups.length > 0) {
                throw new DuplicateError(dups);
              }
            }
            await enqueue(storing, 'store', details);
            return t('share.storing');
          }}
          onDone={(message) => finishShare(shared.id, message)}
        />
      )}
    </Pressable>
  );
}

export default function ShareOverlay(): React.JSX.Element {
  // No <StatusBar>, for the reason the tile's panel gives: this window sits
  // over another app's screen, and the bars belong to that app.
  return (
    <SessionProvider>
      <Panel />
    </SessionProvider>
  );
}
