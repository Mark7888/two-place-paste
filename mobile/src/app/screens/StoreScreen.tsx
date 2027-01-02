/**
 * Store: what the group keeps on purpose, beside its 24-hour history
 * (SPEC §6b).
 *
 * Items do not expire. Their names, descriptions and tags are opened here and
 * searched here — the relay cannot search what it cannot read — and an item's
 * body is downloaded only when the user copies, saves or opens it.
 *
 * Saving comes from three places: the clipboard and a file (here), and an
 * entry of the History. A file comes through the system's own picker, which
 * hands this app only the one file the user chose. It is staged rather than
 * read — copied and hashed by the platform — and saved in the background,
 * sealed and sent natively, the same way as a file shared to the app
 * (`backgroundJobs.ts`).
 */

import React, { useEffect, useMemo, useRef, useState, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';
import { Alert, FlatList, Pressable, ScrollView, Text, TextInput, View } from 'react-native';

import type { Item, StoreItem, StoreSort } from '../../core';
import { background, clipboard, files, share, type SavedFile, type StagedFile } from '../../platform';
import { enqueue } from '../backgroundJobs';
import { describePayload, payloadHash, suggestedName, type Payload } from '../share';
import { storeBody } from '../downloads';
import { queueDownload } from '../transfers';
import { useSession } from '../SessionContext';
import { TransferPanel } from '../TransferPanel';
import { Icon, type IconName } from '../icons';
import { PreviewBody } from '../PreviewBody';
import { Opening, PreviewSkeleton, StoreSkeleton } from '../Skeleton';
import { describeError, UserError } from '../i18n/errors';
import { day, formatSize, when } from '../i18n/format';
import { headerPreviewable, MAX_FILE_PREVIEW_BYTES, previewOf, previewShape, storeRoom, type Preview } from '../preview';
import { receiveLabel } from '../choices';
import {
  choiceFor,
  deliver,
  describeItem,
  handleFile,
  pendingFromStore,
  toClipboardItem,
  type FileChoice,
  type PendingFile,
} from '../session';
import { chip, chipOn, chipOnText, chipRow, chipText, StoreSheet } from '../StoreSheet';
import {
  DuplicateError,
  deleteItem,
  editItem,
  getStoreSnapshot,
  index,
  loadStore,
  saveItem,
  subscribeStore,
} from '../storeState';
import { colors, styles } from '../theme';
import { Button, FileChoices, Notice, OutcomeNotice, Sheet } from '../ui';

const SORTS = [
  { id: 'newest', label: 'store.sort.newest' },
  { id: 'oldest', label: 'store.sort.oldest' },
  { id: 'name', label: 'store.sort.name' },
  { id: 'name-desc', label: 'store.sort.nameDesc' },
  { id: 'largest', label: 'store.sort.largest' },
  { id: 'smallest', label: 'store.sort.smallest' },
] as const satisfies readonly { id: StoreSort; label: string }[];

/** Loaded is a preview that arrived, or the reason one could not. */
type Loaded = { ok: true; preview: Preview } | { ok: false; error: string };

/** previewable says whether an item offers a preview: by the same rule as a
 *  history entry, from what its opened metadata says. */
const previewable = (it: StoreItem) =>
  headerPreviewable({ contentType: it.contentType, filename: it.filename, size: it.bodySize });

type Dialog =
  | { kind: 'clipboard'; item: { contentType: string; filename: string; body: Uint8Array } }
  | { kind: 'staged'; payload: Payload }
  | { kind: 'edit'; item: StoreItem }
  | null;

/** stagedShare describes a staged payload as a share, for the name the sheet suggests. */
function stagedShare(p: Payload) {
  return p.kind === 'file'
    ? { id: 0, kind: 'file' as const, name: p.filename, contentType: p.contentType, size: p.file.size, previewUri: '' }
    : { id: 0, kind: 'unsupported' as const };
}

export function StoreScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const client = session.client;
  const store = useSyncExternalStore(subscribeStore, getStoreSnapshot);
  const [text, setText] = useState('');
  const [tags, setTags] = useState<string[]>([]);
  const [sort, setSort] = useState<StoreSort>('newest');
  const [open, setOpen] = useState<string | null>(null);
  const [busy, setBusy] = useState<string | null>(null);
  const [message, setMessage] = useState('');
  const [ok, setOk] = useState(true);
  const [saved, setSaved] = useState<SavedFile | null>(null);
  const [dialog, setDialog] = useState<Dialog>(null);
  const [file, setFile] = useState<PendingFile | null>(null);

  // Previews live for as long as this screen does, as in the History. The
  // last item opened is kept whole too, so Copy, Save, Open or Share right after
  // its preview does not download it again.
  const [previews, setPreviews] = useState<Record<string, Loaded>>({});
  const fetching = useRef<Set<string>>(new Set());
  const lastFetched = useRef<{ id: string; item: Item } | null>(null);

  useEffect(() => {
    if (client !== null) {
      void loadStore(client);
    }
  }, [client]);

  // The query runs again whenever the index changes (store.version) or the
  // user types, picks a tag or a sort order.
  const items = useMemo(
    () => index.query({ text, tags, sort }),
    [text, tags, sort, store.version],
  );
  const tagCounts = useMemo(
    () => index.tags(),
    [store.version],
  );
  const total = index.size;

  const report = (good: boolean, msg: string, file?: SavedFile | null) => {
    setOk(good);
    setMessage(msg);
    setSaved(file ?? null);
  };

  const run = (id: string, work: () => Promise<void>) => {
    if (busy !== null) {
      return;
    }
    setBusy(id);
    void (async () => {
      try {
        await work();
      } catch (err) {
        report(false, describeError(err));
      } finally {
        setBusy(null);
      }
    })();
  };

  const saveClipboard = () =>
    run('clipboard', async () => {
      const item = await clipboard.read();
      if (item === null) {
        report(false, t('store.clipboardEmpty'));
        return;
      }
      setDialog({ kind: 'clipboard', item });
    });

  const addFile = () =>
    run('file', async () => {
      const room = store.limits?.availableBytes ?? 0;
      const picked = await files.pickToStage(room);
      if (picked === null) {
        return;
      }
      if (picked.tooLarge) {
        report(false, t('store.fileTooLarge', { name: picked.name, size: picked.size, room }));
        return;
      }
      if (picked.size === 0) {
        share.discard(picked.token);
        report(false, t('errors.fileEmpty'));
        return;
      }
      const file: StagedFile = {
        token: picked.token,
        name: picked.name,
        contentType: picked.contentType,
        size: picked.size,
        sha256: picked.sha256,
      };
      setDialog({ kind: 'staged', payload: { kind: 'file', file, contentType: picked.contentType, filename: picked.name } });
    });

  /** closeDialog closes the save sheet, deleting a staged file that will not be saved. */
  const closeDialog = () => {
    if (dialog?.kind === 'staged' && dialog.payload.kind === 'file') {
      share.discard(dialog.payload.file.token);
    }
    setDialog(null);
  };

  /** fetchItem downloads an item, or reuses the one its preview just read. */
  const fetchItem = async (it: StoreItem): Promise<Item> => {
    if (client === null) {
      throw new UserError(t('errors.notPaired'));
    }
    const kept = lastFetched.current;
    if (kept !== null && kept.id === it.id) {
      return kept.item;
    }
    // A large item waits its turn in the transfer queue, and carries on if
    // the user switches apps meanwhile.
    const item = await queueDownload({ target: 'store', name: it.name, size: it.blobSize, key: `store:${it.id}` }, () =>
      storeBody(client, it),
    );
    // Only something a preview could have read is kept: a large file copied
    // once is not worth holding in memory.
    lastFetched.current = item.body.length <= MAX_FILE_PREVIEW_BYTES ? { id: it.id, item } : null;
    return item;
  };

  const toggle = (it: StoreItem) => {
    if (open === it.id) {
      setOpen(null);
      return;
    }
    setOpen(it.id);
    if (!previewable(it) || previews[it.id] !== undefined || fetching.current.has(it.id) || client === null) {
      return;
    }
    fetching.current.add(it.id);
    void (async () => {
      try {
        const item = await fetchItem(it);
        setPreviews((prev) => ({ ...prev, [it.id]: { ok: true, preview: previewOf(item) } }));
      } catch (err) {
        setPreviews((prev) => ({ ...prev, [it.id]: { ok: false, error: describeError(err) } }));
      } finally {
        fetching.current.delete(it.id);
      }
    })();
  };

  const copy = (it: StoreItem) => {
    const rule = choiceFor(it.contentType, it.filename, true);
    if (rule.ask && lastFetched.current?.id !== it.id) {
      // A file or an image: ask first, from its metadata, and download after
      // the answer — natively, when it is to be saved, opened or shared.
      setFile(pendingFromStore(it, rule.canCopy));
      return;
    }
    fetchAndDeliver(it);
  };

  const fetchAndDeliver = (it: StoreItem) =>
    run(it.id, async () => {
      if (client === null) {
        return;
      }
      const item = toClipboardItem(await fetchItem(it));
      const result = await deliver(item, true);
      if (result.direction === 'file' && result.file !== undefined) {
        setFile(result.file);
        return;
      }
      report(true, result.message);
    });

  const choose = (choice: FileChoice) => {
    const pending = file;
    if (pending === null || client === null) {
      return;
    }
    setFile(null);
    run('file-choice', async () => {
      const result = await handleFile(client, pending, choice);
      report(true, result.message, result.saved);
    });
  };

  // name is null for an item this device cannot open.
  const confirmDelete = (it: { id: string; name: string | null }) => {
    Alert.alert(
      t('store.deleteTitle'),
      it.name === null ? t('store.deleteBodyUnreadable') : t('store.deleteBody', { name: it.name }),
      [
        { text: t('common.cancel'), style: 'cancel' },
        {
          text: t('common.delete'),
          style: 'destructive',
          onPress: () =>
            run(it.id, async () => {
              if (client === null) {
                return;
              }
              await deleteItem(client, it.id);
              setOpen(null);
              report(true, it.name === null ? t('store.deletedUnreadable') : t('store.deleted', { name: it.name }));
            }),
        },
      ],
    );
  };

  const header = (
    <View style={{ gap: 12 }}>
      <Text style={styles.title}>{t('store.title')}</Text>
      <Text style={styles.lede}>
        {t('store.why')}
      </Text>
      <TransferPanel />
      {message !== '' && (
        <OutcomeNotice message={message} ok={ok} saved={saved} onError={(m) => report(false, m)} />
      )}
      {store.status === 'error' && <Notice message={store.error} tone="error" />}
      {store.status === 'ready' && store.limits !== null && (
        <>
          <SpaceBar limits={store.limits} />
          <View style={{ flexDirection: 'row', gap: 8 }}>
            <View style={{ flex: 1 }}>
              <Button label={t('store.saveClipboard')} icon="upload" onPress={saveClipboard} disabled={busy !== null} />
            </View>
            {files.available && (
              <View style={{ flex: 1 }}>
                <Button label={t('store.addFile')} icon="plus" variant="secondary" onPress={addFile} disabled={busy !== null} />
              </View>
            )}
          </View>
          <View style={[styles.input, { flexDirection: 'row', alignItems: 'center', gap: 8, paddingVertical: 0 }]}>
            <Icon name="search" size={18} color={colors.faint} />
            <TextInput
              style={{ flex: 1, color: colors.text, fontSize: 15, minHeight: 44 }}
              value={text}
              onChangeText={setText}
              placeholder={t('store.searchPlaceholder')}
              placeholderTextColor={colors.faint}
              accessibilityLabel={t('store.searchLabel')}
            />
          </View>
          <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={{ gap: 6 }}>
            {SORTS.map((s) => (
              <Pressable
                key={s.id}
                accessibilityRole="button"
                accessibilityState={{ selected: sort === s.id }}
                onPress={() => setSort(s.id)}
                style={[chip, sort === s.id && chipOn]}
              >
                <Text style={sort === s.id ? chipOnText : chipText}>{t(s.label)}</Text>
              </Pressable>
            ))}
          </ScrollView>
          {tagCounts.length > 0 && (
            <View style={chipRow}>
              {tagCounts.map(({ tag, count }) => {
                const on = tags.includes(tag);
                return (
                  <Pressable
                    key={tag}
                    accessibilityRole="button"
                    accessibilityState={{ selected: on }}
                    accessibilityLabel={t('store.tagLabel', { tag, count })}
                    onPress={() => setTags(on ? tags.filter((x) => x !== tag) : [...tags, tag])}
                    style={[chip, on && chipOn]}
                  >
                    <Icon name="tag" size={12} color={on ? colors.accent : colors.muted} />
                    <Text style={on ? chipOnText : chipText}>
                      {tag} <Text style={{ color: colors.faint }}>{count}</Text>
                    </Text>
                  </Pressable>
                );
              })}
            </View>
          )}
        </>
      )}
    </View>
  );

  const empty =
    store.status === 'off' ? (
      <View style={styles.card}>
        <Text style={styles.muted}>
          {t('store.notEnabled')}
        </Text>
      </View>
    ) : store.status === 'loading' || store.status === 'idle' ? (
      <StoreSkeleton label={t('store.opening')} />
    ) : store.status === 'ready' ? (
      <View style={styles.card}>
        <Text style={styles.muted}>
          {total === 0
            ? t('store.empty')
            : t('store.noMatch')}
        </Text>
      </View>
    ) : undefined;

  const knownTags = tagCounts.map((x) => x.tag);

  return (
    <View style={styles.screen}>
      <FlatList
        data={store.status === 'ready' ? items : []}
        keyExtractor={(it) => it.id}
        contentContainerStyle={styles.content}
        keyboardShouldPersistTaps="handled"
        ListHeaderComponent={header}
        ListEmptyComponent={empty}
        onRefresh={client === null ? undefined : () => void loadStore(client, true)}
        // 'loading' is only ever a store not listed yet, which has the skeleton.
        refreshing={false}
        renderItem={({ item: it }) => {
          const expanded = open === it.id;
          const loaded = previews[it.id];
          // Whether Copy asks first (a file, or an image), and whether Copy is among the answers.
          const rule = choiceFor(it.contentType, it.filename, true);
          return (
            <View style={styles.card}>
              <Pressable
                accessibilityRole="button"
                accessibilityState={{ expanded }}
                accessibilityLabel={it.name}
                onPress={() => toggle(it)}
                android_ripple={{ color: colors.accentSoft }}
                style={{ flexDirection: 'row', gap: 10 }}
              >
                <Icon name={iconOf(it)} size={20} color={colors.muted} />
                <View style={{ flex: 1, gap: 3 }}>
                  <Text style={[styles.text, { fontWeight: '600' }]}>{it.name}</Text>
                  {it.description !== '' && <Text style={styles.muted}>{it.description}</Text>}
                  <Text style={styles.small}>
                    {day(it.savedAt)} · {it.filename !== '' ? it.filename : it.contentType.split(';')[0]} ·{' '}
                    {formatSize(it.bodySize)}
                  </Text>
                  {it.tags.length > 0 && (
                    <View style={chipRow}>
                      {it.tags.map((tag) => (
                        <View key={tag} style={[chip, { minHeight: 24 }]}>
                          <Text style={[chipText, { fontSize: 12 }]}>{tag}</Text>
                        </View>
                      ))}
                    </View>
                  )}
                </View>
              </Pressable>
              {expanded && (
                <Opening waiting={previewable(it) && loaded === undefined}>
                  <View style={{ gap: 8, paddingTop: 4 }}>
                    {!previewable(it) ? null : loaded === undefined ? (
                      <PreviewSkeleton
                        shape={previewShape(it.contentType, it.filename)}
                        size={it.bodySize}
                        label={t('common.decrypting')}
                      />
                    ) : !loaded.ok ? (
                      <Notice message={loaded.error} tone="error" />
                    ) : (
                      <PreviewBody preview={loaded.preview} />
                    )}
                    <Button
                      label={busy === it.id ? t('common.downloading') : receiveLabel(rule)}
                      icon={rule.ask ? 'download' : 'check'}
                      onPress={() => copy(it)}
                      disabled={busy !== null}
                    />
                    <View style={{ flexDirection: 'row', gap: 8 }}>
                      <View style={{ flex: 1 }}>
                        <Button
                          label={t('store.edit')}
                          icon="edit"
                          variant="secondary"
                          onPress={() => setDialog({ kind: 'edit', item: it })}
                          disabled={busy !== null}
                        />
                      </View>
                      <View style={{ flex: 1 }}>
                        <Button
                          label={t('common.delete')}
                          icon="trash"
                          variant="secondary"
                          onPress={() => confirmDelete(it)}
                          disabled={busy !== null}
                        />
                      </View>
                    </View>
                  </View>
                </Opening>
              )}
            </View>
          );
        }}
        ListFooterComponent={
          store.status === 'ready' && store.unreadable.length > 0 ? (
            <View style={{ gap: 8 }}>
              <Text style={styles.sectionTitle}>{t('store.unreadable.title')}</Text>
              {store.unreadable.map((u) => (
                <View key={u.id} style={[styles.card, styles.rowInline]}>
                  <View style={{ flex: 1 }}>
                    <Text style={styles.text}>{t('store.unreadable.saved', { when: when(u.savedAt) })}</Text>
                    <Text style={styles.small}>
                      {u.reason === 'newer-key' ? t('store.unreadable.newerKey') : t('store.unreadable.notDecrypted')}
                    </Text>
                  </View>
                  <Pressable
                    accessibilityRole="button"
                    accessibilityLabel={t('store.unreadable.delete')}
                    onPress={() => confirmDelete({ id: u.id, name: null })}
                    hitSlop={12}
                  >
                    <Icon name="trash" size={20} color={colors.danger} />
                  </Pressable>
                </View>
              ))}
            </View>
          ) : undefined
        }
      />

      <StoreSheet
        visible={dialog !== null}
        title={dialog?.kind === 'edit' ? t('storeForm.editTitle') : t('common.saveToStore')}
        what={
          dialog === null || dialog.kind === 'edit'
            ? undefined
            : dialog.kind === 'staged'
              ? describePayload(dialog.payload)
              : describeItem(dialog.item)
        }
        available={dialog?.kind === 'edit' ? undefined : storeRoom(store.limits)}
        initial={
          dialog?.kind === 'edit'
            ? { name: dialog.item.name, description: dialog.item.description, tags: dialog.item.tags }
            : { name: dialog?.kind === 'staged' ? suggestedName(stagedShare(dialog.payload)) : '', description: '', tags: [] }
        }
        knownTags={knownTags}
        saveLabel={dialog?.kind === 'edit' ? t('storeForm.saveChanges') : t('common.save')}
        onClose={closeDialog}
        onSubmit={async (details, allowDuplicate) => {
          if (client === null || dialog === null) {
            return '';
          }
          if (dialog.kind === 'edit') {
            const it = await editItem(client, dialog.item, details);
            return t('store.savedChanges', { name: it.name });
          }
          if (dialog.kind === 'staged') {
            // The duplicate check is made here, while "Save anyway" can still
            // be answered; the save runs in the background, with a notification.
            if (!allowDuplicate) {
              await loadStore(client);
              const dups = index.duplicates(await payloadHash(dialog.payload));
              if (dups.length > 0) {
                throw new DuplicateError(dups);
              }
            }
            await background.askToNotify();
            await enqueue(dialog.payload, 'store', details);
            return t('store.savingInBackground', { name: details.name });
          }
          const it = await saveItem(client, dialog.item, details, allowDuplicate);
          return t('store.savedNamed', { name: it.name });
        }}
        onDone={(msg) => {
          setDialog(null);
          report(true, msg);
        }}
      />

      <Sheet visible={file !== null} title={t('fileChoice.title')} onClose={() => setFile(null)}>
        <FileChoices
          name={file?.name ?? ''}
          detail={file?.detail ?? ''}
          canCopy={file?.canCopy ?? false}
          disabled={busy !== null}
          onChoose={choose}
        />
      </Sheet>
    </View>
  );
}

/** SpaceBar is the store's room: bytes and items used against the limits. */
function SpaceBar({ limits }: { limits: { maxBytes: number; usedBytes: number; availableBytes: number; maxItems: number; usedItems: number } }): React.JSX.Element {
  const { t } = useTranslation();
  const pct = limits.maxBytes > 0 ? Math.min(100, (limits.usedBytes / limits.maxBytes) * 100) : 0;
  const room = {
    used: limits.usedBytes,
    items: limits.usedItems,
    count: limits.maxItems,
    free: limits.availableBytes,
  };
  return (
    <View style={{ gap: 6 }}>
      <Text style={styles.small}>
        {limits.maxBytes > 0 ? t('store.space', { ...room, max: limits.maxBytes }) : t('store.spaceNoLimit', room)}
      </Text>
      {limits.maxBytes > 0 && (
        <View style={{ height: 6, borderRadius: 3, backgroundColor: colors.surfaceRaised, overflow: 'hidden' }}>
          <View
            style={{ width: `${pct}%`, height: '100%', backgroundColor: pct >= 90 ? colors.danger : colors.accent }}
          />
        </View>
      )}
    </View>
  );
}

function iconOf(it: StoreItem): IconName {
  if (it.filename !== '') {
    return 'file';
  }
  if (it.contentType.startsWith('image/')) {
    return 'image';
  }
  return it.contentType.startsWith('text/') ? 'text' : 'file';
}
