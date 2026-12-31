/**
 * History: the group's entry metadata, listed when the screen is opened
 * (SPEC §6, §7.1).
 *
 * Opening this tab is the user asking — that is the whole of the rule, and the
 * fetch button that used to stand in front of it was asking twice. Nothing
 * here runs while the tab is closed, nothing runs on reconnect, and what is
 * listed is what the relay holds — a size, an epoch, two timestamps — plus
 * each entry's sealed header, opened here, which says what the entry is
 * without fetching it (spec/crypto.md §5.5).
 *
 * Tapping a text or image row, or a file of a format src/app/preview.ts can
 * draw, opens a preview, which is the one thing that decrypts an entry — the
 * same operation copying it would do, on that entry alone and only when
 * asked; the client keeps what it just read, so saving a file right after its
 * preview does not download it again. Any other row opens to its Copy button only; a
 * file, which the Android clipboard cannot hold, is saved to Downloads or
 * opened in another app instead, whichever the user picks. An entry from an older epoch has no preview and no copy: this
 * device no longer holds the key it was written under (SPEC §3.3).
 */

import React, { useCallback, useEffect, useRef, useState, useSyncExternalStore } from 'react';
import { useTranslation } from 'react-i18next';
import { FlatList, Pressable, RefreshControl, Text, View } from 'react-native';

import type { EntryMeta, Progress } from '../../core';
import type { SavedFile } from '../../platform';
import { entryBody } from '../downloads';
import { queueDownload, queueTransfer } from '../transfers';
import { useSession } from '../SessionContext';
import { TransferPanel } from '../TransferPanel';
import { receiveLabel } from '../choices';
import {
  choiceFor,
  deliver,
  handleFile,
  needsFileChoice,
  pendingFromEntry,
  toClipboardItem,
  type FileChoice,
  type PendingFile,
  nameOf,
} from '../session';
import { currentEntries, currentLists } from '../lists';
import { describeError } from '../i18n/errors';
import { formatSize, when } from '../i18n/format';
import { describeHeader, headerPreviewable, previewOf, previewShape, storeRoom, type Preview } from '../preview';
import { Button, FileChoices, Notice, OutcomeNotice, Sheet, Shimmer } from '../ui';
import { colors, styles } from '../theme';
import { PreviewBody } from '../PreviewBody';
import { HistorySkeleton, Opening, PreviewSkeleton } from '../Skeleton';
import { StoreSheet } from '../StoreSheet';
import { getStoreSnapshot, index as storeIndex, loadStore, saveItem, savedHash, subscribeStore } from '../storeState';

/** Loaded is a preview that arrived, or the reason one could not. */
type Loaded = { ok: true; preview: Preview } | { ok: false; error: string };

export function HistoryScreen(): React.JSX.Element {
  const session = useSession();
  const { t } = useTranslation();
  const [entries, setEntries] = useState<EntryMeta[] | null>(() => currentEntries());
  const [loading, setLoading] = useState(false);
  // Whether the user pulled for the listing under way: only then is it shown.
  const [pulled, setPulled] = useState(false);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState('');
  // saved is the file the last outcome saved, which its notice offers to open.
  const [saved, setSaved] = useState<SavedFile | null>(null);
  const [ok, setOk] = useState(true);
  const [open, setOpen] = useState<string | null>(null);
  // Previews live for as long as this screen does and no longer; reopening a
  // row does not decrypt it a second time.
  const [previews, setPreviews] = useState<Record<string, Loaded>>({});
  // downloading is the entries this screen is fetching right now, which their
  // rows show with a light sweeping along the top edge.
  const [downloading, setDownloading] = useState<ReadonlySet<string>>(new Set());
  const fetchingEntry = useCallback((id: string, on: boolean) => {
    setDownloading((prev) => {
      const next = new Set(prev);
      if (on) {
        next.add(id);
      } else {
        next.delete(id);
      }
      return next;
    });
  }, []);
  // jobs are the file rows being saved or opened right now, each on its own.
  const [jobs, setJobs] = useState<ReadonlySet<string>>(new Set());
  const setJob = useCallback((id: string, on: boolean) => {
    if (id === '') {
      return;
    }
    setJobs((prev) => {
      const next = new Set(prev);
      if (on) {
        next.add(id);
      } else {
        next.delete(id);
      }
      return next;
    });
  }, []);
  // A file or image waiting for the user's choice: asked before its download, from its header.
  const [file, setFile] = useState<PendingFile | null>(null);
  // The entry being saved to the store, while its sheet is open.
  const [saving, setSaving] = useState<EntryMeta | null>(null);
  // The store, for the "saved" marks and whether Save to store is offered.
  const store = useSyncExternalStore(subscribeStore, getStoreSnapshot);

  const client = session.client;
  const inFlight = useRef(false);
  const fetching = useRef<Set<string>>(new Set());

  const load = useCallback(async () => {
    if (client === null || inFlight.current) {
      return;
    }
    inFlight.current = true;
    setLoading(true);
    const lists = currentLists();
    try {
      await client.connect();
      const page = await client.getHistory({ limit: 50 });
      setEntries(page.entries);
      lists.history = page.entries;
      setOk(true);
      setMessage('');
    } catch (err) {
      setOk(false);
      setMessage(describeError(err));
    } finally {
      inFlight.current = false;
      setLoading(false);
      setPulled(false);
    }
  }, [client]);

  useEffect(() => {
    void load();
    if (client !== null) {
      void loadStore(client);
    }
  }, [load, client]);

  // The relay removed an entry early to stay within its storage limit: it is
  // gone, so it leaves the list now rather than failing when tapped.
  const evicted = session.evicted;
  useEffect(() => {
    if (evicted === null) {
      return;
    }
    setEntries((prev) => prev?.filter((e) => e.id !== evicted.id) ?? prev);
    setOpen((cur) => (cur === evicted.id ? null : cur));
  }, [evicted]);

  const toggle = (meta: EntryMeta) => {
    const id = meta.id;
    if (open === id) {
      setOpen(null);
      return;
    }
    setOpen(id);
    if (!headerPreviewable(meta.header)) {
      return;
    }
    if (previews[id] !== undefined || fetching.current.has(id) || client === null) {
      return;
    }
    fetching.current.add(id);
    fetchingEntry(id, true);
    void (async () => {
      try {
        // A large image waits its turn in the transfer queue like any download.
        const item = await queueDownload({ target: 'group', name: nameOf(meta), size: meta.size, key: `entry:${id}` }, () =>
          entryBody(client, id, meta),
        );
        setPreviews((prev) => ({ ...prev, [id]: { ok: true, preview: previewOf(item) } }));
      } catch (err) {
        setPreviews((prev) => ({ ...prev, [id]: { ok: false, error: describeError(err) } }));
      } finally {
        fetching.current.delete(id);
        fetchingEntry(id, false);
      }
    })();
  };

  const copy = (meta: EntryMeta) => {
    if (client === null) {
      return;
    }
    if (needsFileChoice(meta.header, true)) {
      // A file or an image: ask first, from what its header says — the
      // question appears at once and names the entry, and the download runs
      // after the answer.
      setFile(pendingFromEntry(meta, true));
      return;
    }
    if (busy) {
      return;
    }
    setBusy(true);
    setSaved(null);
    fetchingEntry(meta.id, true);
    void (async () => {
      try {
        const item = await queueDownload(
          { target: 'group', name: nameOf(meta), size: meta.size, key: `entry:${meta.id}` },
          () => entryBody(client, meta.id, meta),
        );
        // The download is over; what follows is local.
        fetchingEntry(meta.id, false);
        const result = await deliver(toClipboardItem(item), true);
        if (result.direction === 'file' && result.file !== undefined) {
          // Only when the header could not be read: the download came first.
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
        fetchingEntry(meta.id, false);
        setBusy(false);
      }
    })();
  };

  /**
   * choose runs the answer to a file question as a job of its own: the sheet
   * closes at once, the row shows the light while its entry downloads, and the
   * rest of the screen stays usable — another row can be started meanwhile.
   */
  const choose = (choice: FileChoice) => {
    const pending = file;
    if (pending === null || client === null) {
      return;
    }
    const id = pending.entry?.id ?? '';
    if (id !== '' && jobs.has(id)) {
      return;
    }
    setFile(null);
    setJob(id, true);
    void (async () => {
      try {
        const result = await handleFile(client, pending, choice);
        setOk(true);
        setMessage(result.message);
        setSaved(result.saved ?? null);
      } catch (err) {
        // The question comes back, naming the file, with the reason: the
        // other option is one tap away, and the entry is cached by now.
        setOk(false);
        setMessage(describeError(err));
        setSaved(null);
        setFile(pending);
      } finally {
        setJob(id, false);
      }
    })();
  };

  // An entry from an older epoch predates a rekey: this device no longer holds
  // the key it was written under, so it can be neither previewed nor copied.
  const readable = (meta: EntryMeta) => meta.epoch === session.epoch;

  // Nothing to show yet, and no failure to report: the first listing is on its
  // way, or about to be asked for once this frame is drawn.
  const waiting = entries === null && client !== null && (loading || message === '');

  return (
    <View style={styles.screen}>
      <View style={{ paddingHorizontal: 16, paddingTop: 16, gap: 8 }}>
        <Text style={styles.title}>{t('history.title')}</Text>
        <Text style={styles.lede}>
          {t('history.why')}
        </Text>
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
      </View>

      <FlatList
        data={entries ?? []}
        keyExtractor={(item) => item.id}
        contentContainerStyle={styles.content}
        refreshControl={
          <RefreshControl
            // The first listing has the skeleton, and one that opening the tab
            // started over remembered rows is not the user's to wait for.
            refreshing={loading && pulled && entries !== null}
            onRefresh={() => {
              setPulled(true);
              void load();
            }}
            tintColor={colors.accent}
            colors={[colors.accent]}
          />
        }
        ListEmptyComponent={
          waiting ? (
            <HistorySkeleton label={t('history.loading')} />
          ) : (
            <View style={styles.card}>
              <Text style={styles.muted}>
                {entries === null ? t('history.pull') : t('history.empty')}
              </Text>
            </View>
          )
        }
        renderItem={({ item }) => {
          const canOpen = readable(item);
          const expanded = open === item.id;
          const loaded = previews[item.id];
          const previewable = headerPreviewable(item.header);
          // Whether tapping Copy asks first (a file, or an image) and whether
          // Copy is among the answers. With no readable header, it copies.
          const rule =
            item.header === null
              ? { ask: false, canCopy: true }
              : choiceFor(item.header.contentType, item.header.filename, true);
          return (
            <View style={[styles.card, { overflow: 'hidden' }, !canOpen && { opacity: 0.6 }]}>
              <Shimmer
                active={downloadingNow(item.id, downloading, jobs, session.transfers)}
              />
              <Pressable
                accessibilityRole="button"
                accessibilityLabel={t('history.entryFrom', { when: when(item.createdAt) })}
                accessibilityState={{ disabled: !canOpen, expanded }}
                onPress={() => toggle(item)}
                disabled={!canOpen}
                android_ripple={{ color: colors.accentSoft }}
                style={{ gap: 4 }}
              >
                <Text style={styles.text}>{when(item.createdAt)}</Text>
                <Text style={styles.small}>
                  {describeHeader(item.header)} · {formatSize(item.header?.size ?? item.size)}
                  {savedHash(item.header?.sha256Hex) ? '  ·  ' : ''}
                  {savedHash(item.header?.sha256Hex) && (
                    <Text style={{ color: colors.ok }}>{t('history.saved')}</Text>
                  )}
                </Text>
                <Text style={{ color: canOpen ? colors.accent : colors.faint, fontSize: 13 }}>
                  {!canOpen
                    ? t('history.hint.oldEpoch')
                    : expanded
                      ? t('history.hint.hide')
                      : previewable
                        ? t('history.hint.preview')
                        : !rule.ask
                          ? t('history.hint.copy')
                          : rule.canCopy
                            ? t('history.hint.copySaveShare')
                            : t('history.hint.saveOpen')}
                </Text>
              </Pressable>

              {expanded && (
                <Opening waiting={previewable && loaded === undefined}>
                  <View style={{ gap: 10, paddingTop: 2 }}>
                    {!previewable ? null : loaded === undefined ? (
                      <PreviewSkeleton
                        shape={previewShape(item.header?.contentType ?? '', item.header?.filename ?? '')}
                        size={item.header?.size ?? item.size}
                        label={t('common.decrypting')}
                      />
                    ) : !loaded.ok ? (
                      <Notice message={loaded.error} tone="error" />
                    ) : (
                      <PreviewBody preview={loaded.preview} />
                    )}
                    <Button
                      label={
                        jobs.has(item.id) ? t('common.downloading') : receiveLabel(rule)
                      }
                      variant="secondary"
                      onPress={() => copy(item)}
                      disabled={jobs.has(item.id) || (busy && !rule.ask)}
                    />
                    {store.status === 'ready' && (
                      <Button
                        label={t('common.saveToStore')}
                        icon="store"
                        variant="secondary"
                        onPress={() => setSaving(item)}
                        disabled={busy}
                      />
                    )}
                  </View>
                </Opening>
              )}
            </View>
          );
        }}
      />

      <StoreSheet
        visible={saving !== null}
        title={t('common.saveToStore')}
        what={saving === null ? undefined : t('history.saveWhat', { what: describeHeader(saving.header) })}
        available={storeRoom(store.limits)}
        initial={{ name: saving?.header?.filename ?? '', description: '', tags: [] }}
        knownTags={storeIndex.tags().map((x) => x.tag)}
        onClose={() => setSaving(null)}
        onSubmit={async (details, allowDuplicate) => {
          if (client === null || saving === null) {
            return '';
          }
          fetchingEntry(saving.id, true);
          try {
            // Downloaded from the group and saved to the store as one
            // transfer, in its turn in the queue.
            const it = await queueTransfer(
              { direction: 'upload', target: 'store', name: details.name, size: saving.size, key: `entry:${saving.id}` },
              async () => {
                const entry = await entryBody(client, saving.id, saving);
                return saveItem(client, toClipboardItem(entry), details, allowDuplicate);
              },
              () => t('transfers.stored'),
            );
            return t('store.savedNamed', { name: it.name });
          } finally {
            fetchingEntry(saving.id, false);
          }
        }}
        onDone={(msg) => {
          setSaving(null);
          setOk(true);
          setMessage(msg);
          setSaved(null);
        }}
      />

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
    </View>
  );
}

/**
 * downloadingNow says whether an entry's row shows the sweeping light: it is
 * being read right now, and not merely queued behind another download. A
 * small entry has no progress reports, so this screen's own fetch is what
 * says it is moving.
 */
function downloadingNow(
  id: string,
  fetching: ReadonlySet<string>,
  jobs: ReadonlySet<string>,
  transfers: readonly Progress[],
): boolean {
  const t = transfers.find((x) => x.direction === 'download' && x.entryId === id);
  if (t !== undefined) {
    return !t.waiting;
  }
  return fetching.has(id) || jobs.has(id);
}
