import { t as translate } from "i18next";
import { useCallback, useEffect, useRef, useState, type DragEvent } from "react";
import { Trans, useTranslation } from "react-i18next";
import {
  api,
  protectedEntry,
  type ClipboardView,
  type ProtectedEntry,
  type EntryPreview,
  type ServiceEvent,
  type SettingsView,
  type StoreDetails,
  type StoreItemView,
  type StoreSort,
  type StoreView,
} from "../api";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";
import { PreviewSkeleton, StoreSkeleton } from "../components/Skeleton";
import { Opening } from "../components/Opening";
import { StoreDialog, storeRoom } from "../components/StoreDialog";
import { FilterEditor } from "./FilterEditor";
import { bytes, relative, useNow, when } from "../format";
import type { Lists } from "../lists";
import { renderText } from "../text";
import { PreviewBody, entryIcon } from "../preview";

/**
 * Store: what the group keeps on purpose, beside its 24-hour history (SPEC §6b).
 *
 * Items do not expire. The service holds them opened in memory and searches
 * them there; this tab asks it again as the user types, picks tags or sorts,
 * and whenever the service says the store changed — here or on another
 * device. An item's body is fetched only when the user copies it, saves it as
 * a file, or opens its preview — offered, as in the History, only for formats
 * the service can draw within the auto-download limit.
 */

const emptyDetails: StoreDetails = { name: "", description: "", tags: [] };

type Dialog =
  | { kind: "clipboard"; clip?: ClipboardView; guard?: ProtectedEntry }
  | { kind: "file"; file: File }
  | { kind: "edit"; item: StoreItemView }
  | null;

export function StorePanel({
  lists,
  inGroup,
  lastEvent,
}: {
  /** What the group's tabs last showed. */
  lists: Lists;
  /** null until the first status says. */
  inGroup: boolean | null;
  lastEvent: ServiceEvent | null;
}) {
  const { t } = useTranslation();
  const [view, setView] = useState<StoreView | null>(lists.store ?? null);
  const [text, setText] = useState("");
  const [tags, setTags] = useState<string[]>([]);
  const [sort, setSort] = useState<StoreSort>("newest");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [busyId, setBusyId] = useState<string | null>(null);
  const [dialog, setDialog] = useState<Dialog>(null);
  const [open, setOpen] = useState<string | null>(null);
  const [deleting, setDeleting] = useState<{ id: string; name?: string } | null>(null);
  // An exported filter set being imported, in the filter editor, from here.
  const [filterImport, setFilterImport] = useState<{ itemId: string; settings: SettingsView } | null>(null);
  const seq = useRef(0);

  // Opens the filter editor straight into importing a store item. The
  // editor needs the saved filters to compare with, so they are read first.
  const importFilters = async (itemId: string) => {
    setError("");
    try {
      setFilterImport({ itemId, settings: await api.settings() });
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    }
  };

  // Previews are kept per item id, as in the History, so reopening one does
  // not fetch it again. An edit keeps the content, so its preview stays good.
  const [previews, setPreviews] = useState<Record<string, EntryPreview | { error: string }>>({});
  const loadingPreview = useRef<Set<string>>(new Set());

  useNow();

  // A file dropped beside the drop zone would otherwise be opened by the
  // browser in place of this page.
  useEffect(() => {
    const ignore = (e: globalThis.DragEvent) => {
      if (e.dataTransfer?.types.includes("Files")) e.preventDefault();
    };
    window.addEventListener("dragover", ignore);
    window.addEventListener("drop", ignore);
    return () => {
      window.removeEventListener("dragover", ignore);
      window.removeEventListener("drop", ignore);
    };
  }, []);

  const load = useCallback(async () => {
    // Answers can arrive out of order while the user types; only the newest
    // question's answer is shown.
    const mine = ++seq.current;
    try {
      const v = await api.store({ text, tags, sort });
      if (text === "" && tags.length === 0 && sort === "newest" && mine === seq.current) lists.store = v;
      if (mine !== seq.current) return;
      setView(v);
      setError("");
      // A tag filter for a tag nobody carries any more matches nothing.
      setTags((cur) => {
        const next = cur.filter((tag) => v.tags.some((x) => x.tag === tag));
        return next.length === cur.length ? cur : next;
      });
    } catch (err) {
      if (mine === seq.current) setError(err instanceof Error ? err.message : String(err));
    }
  }, [lists, text, tags, sort]);

  // A question waits a moment for the rest of what is typed. The first one,
  // when the tab opens, has nothing to wait for.
  const asked = useRef(false);
  useEffect(() => {
    if (!inGroup) return;
    if (!asked.current) {
      asked.current = true;
      void load();
      return;
    }
    const id = window.setTimeout(() => void load(), 150);
    return () => window.clearTimeout(id);
  }, [inGroup, load]);

  useEffect(() => {
    if (!inGroup || lastEvent === null) return;
    if (["store", "connected", "epoch"].includes(lastEvent.kind)) void load();
  }, [inGroup, lastEvent, load]);

  const run = async (id: string, what: () => Promise<string | void>) => {
    setBusyId(id);
    setError("");
    setNotice("");
    try {
      const msg = await what();
      if (msg) setNotice(msg);
    } catch (err) {
      setError(err instanceof Error ? err.message : String(err));
    } finally {
      setBusyId(null);
    }
  };

  const toggle = (item: StoreItemView) => {
    const id = item.id;
    if (open === id) {
      setOpen(null);
      return;
    }
    setOpen(id);
    if (previews[id] || loadingPreview.current.has(id)) return;
    loadingPreview.current.add(id);
    void (async () => {
      try {
        const view = await api.previewStoreItem(id);
        setPreviews((prev) => ({ ...prev, [id]: view }));
      } catch (err) {
        setPreviews((prev) => ({
          ...prev,
          [id]: { error: err instanceof Error ? err.message : String(err) },
        }));
      } finally {
        loadingPreview.current.delete(id);
      }
    })();
  };

  // The clipboard is read before the form opens, as a file from the drop zone
  // is: a copied file's name fills in the item's name, as it does for a file
  // dropped here or an entry saved from the History, and an empty clipboard
  // is said at once. If the read fails the form opens anyway: the save reads
  // the clipboard itself and says what is wrong.
  const saveClipboard = async () => {
    setNotice("");
    let clip: ClipboardView | undefined;
    try {
      clip = (await api.status()).clipboard;
    } catch {
      clip = undefined;
    }
    if (clip?.available && clip.empty) {
      setError(t("store.clipboardEmpty"));
      return;
    }
    // A protected entry is asked about before the form: there is no point
    // naming something the user then decides not to save.
    let guard: ProtectedEntry | undefined;
    try {
      await api.checkClipboardSave();
    } catch (err) {
      const g = protectedEntry(err);
      if (!g) {
        setError(err instanceof Error ? err.message : String(err));
        return;
      }
      guard = g;
    }
    setError("");
    setDialog({ kind: "clipboard", clip, guard });
  };

  // A file from the drop zone or the picker is checked before the details
  // are asked for, so a file that cannot fit is refused at once.
  const pickFile = (file: File) => {
    setNotice("");
    if (file.size === 0) {
      setError(t("store.fileEmpty"));
      return;
    }
    const room = view?.limits?.available_bytes;
    if (room !== undefined && file.size > room) {
      setError(t("store.fileTooLarge", { size: file.size, room }));
      return;
    }
    setError("");
    setDialog({ kind: "file", file });
  };

  const saveAsFile = (item: StoreItemView) =>
    run(item.id, async () => {
      const blob = await api.storeItemContent(item.id);
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = fileName(item);
      document.body.appendChild(a);
      a.click();
      a.remove();
      window.setTimeout(() => URL.revokeObjectURL(url), 30_000);
      return t("store.savedAsFile", { name: item.name, file: a.download });
    });

  if (inGroup === false) {
    return (
      <>
        <h1>{t("store.title")}</h1>
        <div className="empty">{t("common.notInGroup")}</div>
      </>
    );
  }

  const knownTags = view?.tags.map((x) => x.tag) ?? [];
  const limits = view?.limits;

  return (
    <>
      <h1>{t("store.title")}</h1>
      <p className="lede">{t("store.why")}</p>

      {error ? (
        <div className="notice error">
          <Icon name="alert" />
          <span>{error}</span>
        </div>
      ) : null}
      {notice ? (
        <div className="notice ok" role="status">
          <Icon name="check" />
          <span>{notice}</span>
        </div>
      ) : null}

      {view === null ? (
        error ? (
          // Nothing else on the tab is there to press after a failed opening.
          <button
            className="action"
            onClick={() => {
              setError("");
              void load();
            }}
          >
            <Icon name="refresh" size={15} />
            {t("common.refresh")}
          </button>
        ) : (
          <StoreSkeleton label={t("store.opening")} />
        )
      ) : !view.enabled ? (
        <div className="empty">{t("store.notEnabled")}</div>
      ) : (
        <>
          {limits ? <SpaceBar limits={limits} /> : null}

          <AddZone onClipboard={() => void saveClipboard()} onFile={pickFile} />

          <div className="store-filters">
            <input
              type="text"
              className="grow"
              placeholder={t("store.searchPlaceholder")}
              aria-label={t("store.searchLabel")}
              value={text}
              onChange={(e) => setText(e.target.value)}
            />
            <select aria-label={t("store.sortLabel")} value={sort} onChange={(e) => setSort(e.target.value as StoreSort)}>
              <option value="newest">{t("store.sort.newest")}</option>
              <option value="oldest">{t("store.sort.oldest")}</option>
              <option value="name">{t("store.sort.name")}</option>
              <option value="name_desc">{t("store.sort.nameDesc")}</option>
              <option value="largest">{t("store.sort.largest")}</option>
              <option value="smallest">{t("store.sort.smallest")}</option>
            </select>
          </div>
          {view.tags.length ? (
            <div className="chips" role="group" aria-label={t("store.filterByTag")}>
              {view.tags.map((entry) => {
                const on = tags.includes(entry.tag);
                return (
                  <button
                    key={entry.tag}
                    type="button"
                    className={`chip${on ? " on" : ""}`}
                    aria-pressed={on}
                    onClick={() => setTags(on ? tags.filter((x) => x !== entry.tag) : [...tags, entry.tag])}
                  >
                    <Icon name="tag" size={12} />
                    {entry.tag} <span className="count">{entry.count}</span>
                  </button>
                );
              })}
            </div>
          ) : null}

          {view.total === 0 ? (
            <div className="empty">{t("store.empty")}</div>
          ) : view.items.length === 0 ? (
            <div className="empty">{t("store.noMatch")}</div>
          ) : (
            <div className="list">
              {view.items.map((item) => {
                const expanded = item.previewable && open === item.id;
                const preview = previews[item.id];
                return (
                  <div key={item.id}>
                    <div className="item store-item">
                      <Icon name={entryIcon(item)} size={18} />
                      <div className="body">
                        <div className="title">{item.name}</div>
                        {item.description ? (
                          <div className="description small">{item.description}</div>
                        ) : null}
                        {/* One line of text, not a row of boxes: a long filename wraps
                            inside the line, and each dot stays with what follows it. */}
                        <div className="muted small item-meta">
                          <span title={when(item.saved_at)}>{relative(item.saved_at)}</span>
                          {" ·\u00a0"}
                          {item.filename ?? item.content_type}
                          {" ·\u00a0"}
                          <span className="nowrap">{bytes(item.bytes)}</span>
                        </div>
                        {item.tags.length ? (
                          <div className="chips small">
                            {item.tags.map((tag) => (
                              <span key={tag} className="chip">
                                {tag}
                              </span>
                            ))}
                          </div>
                        ) : null}
                      </div>
                      <div className="actions">
                        {item.previewable ? (
                          <button
                            className="action small quiet"
                            aria-expanded={expanded}
                            onClick={() => toggle(item)}
                          >
                            <Icon
                              name="chevron"
                              size={15}
                              style={{
                                transform: expanded ? "rotate(90deg)" : undefined,
                                transition: "transform 120ms",
                              }}
                            />
                            {expanded ? t("common.hide") : t("common.preview")}
                          </button>
                        ) : null}
                        <button
                          className="action small"
                          disabled={busyId !== null}
                          onClick={() =>
                            void run(item.id, async () => renderText((await api.copyStoreItem(item.id)).message))
                          }
                        >
                          {busyId === item.id ? <span className="spinner" /> : <Icon name="copy" size={15} />}
                          {t("common.copy")}
                        </button>
                        <button
                          className="icon-button"
                          title={t("store.saveAsFile")}
                          aria-label={t("store.saveAsFileNamed", { name: item.name })}
                          disabled={busyId !== null}
                          onClick={() => void saveAsFile(item)}
                        >
                          <Icon name="download" size={16} />
                        </button>
                        <button
                          className="icon-button"
                          title={t("store.edit")}
                          aria-label={t("store.editNamed", { name: item.name })}
                          onClick={() => setDialog({ kind: "edit", item })}
                        >
                          <Icon name="edit" size={16} />
                        </button>
                        <button
                          className="icon-button danger"
                          title={t("common.delete")}
                          aria-label={t("store.deleteNamed", { name: item.name })}
                          onClick={() => setDeleting({ id: item.id, name: item.name })}
                        >
                          <Icon name="trash" size={16} />
                        </button>
                      </div>
                    </div>
                    {expanded ? (
                      <Opening waiting={!preview}>
                        <div className="entry-detail">
                          {!preview ? (
                            <PreviewSkeleton render={item.render} size={item.bytes} label={t("common.decrypting")} />
                          ) : "error" in preview ? (
                            <div className="notice error">
                              <Icon name="alert" />
                              <span>{preview.error}</span>
                            </div>
                          ) : (
                            <PreviewBody
                              preview={preview}
                              loadMedia={api.storeItemMedia}
                              action={
                                preview.filter_export?.available ? (
                                  <button
                                    type="button"
                                    className="action small"
                                    onClick={() => void importFilters(item.id)}
                                  >
                                    <Icon name="download" size={14} />
                                    {t("store.importFilters")}
                                  </button>
                                ) : undefined
                              }
                            />
                          )}
                        </div>
                      </Opening>
                    ) : null}
                  </div>
                );
              })}
            </div>
          )}

          {view.unreadable.length ? (
            <section className="group" style={{ marginTop: "1.5rem" }}>
              <h2>{t("store.unreadableTitle")}</h2>
              <div className="list">
                {view.unreadable.map((u) => (
                  <div key={u.id} className="item">
                    <Icon name="alert" size={18} />
                    <div className="body">
                      <div className="title">{t("store.unreadableSaved", { when: when(u.saved_at) })}</div>
                      <div className="muted small">{renderText(u.reason)}</div>
                    </div>
                    <div className="actions">
                      <button
                        className="action small danger"
                        onClick={() => setDeleting({ id: u.id })}
                      >
                        <Icon name="trash" size={15} />
                        {t("common.delete")}
                      </button>
                    </div>
                  </div>
                ))}
              </div>
            </section>
          ) : null}
        </>
      )}

      {filterImport ? (
        <FilterEditor
          open
          settings={filterImport.settings}
          importFrom={filterImport.itemId}
          onClose={() => setFilterImport(null)}
          onSaved={() => setNotice(t("store.filtersImported"))}
        />
      ) : null}

      <StoreDialog
        open={dialog !== null}
        title={dialog?.kind === "edit" ? t("store.form.editTitle") : t("common.saveToStore")}
        what={
          dialog?.kind === "clipboard"
            ? clipboardWhat(dialog.clip)
            : dialog?.kind === "file"
              ? t("store.form.savingFile", { name: dialog.file.name, size: dialog.file.size })
              : undefined
        }
        available={dialog?.kind === "edit" ? undefined : storeRoom(limits)}
        initial={
          dialog?.kind === "edit"
            ? { name: dialog.item.name, description: dialog.item.description, tags: dialog.item.tags }
            : dialog?.kind === "file"
              ? { ...emptyDetails, name: dialog.file.name }
              : { ...emptyDetails, name: dialog?.clip?.filename ?? "" }
        }
        initialGuard={dialog?.kind === "clipboard" ? dialog.guard : undefined}
        knownTags={knownTags}
        saveLabel={dialog?.kind === "edit" ? t("store.form.saveChanges") : undefined}
        onClose={() => setDialog(null)}
        onSubmit={async (details, allowDuplicate, planId) => {
          if (dialog?.kind === "edit") {
            const it = await api.editStoreItem(dialog.item.id, details);
            return t("store.savedChanges", { name: it.name });
          }
          const it =
            dialog?.kind === "file"
              ? await api.uploadToStore(dialog.file, details, allowDuplicate)
              : await api.saveToStore({ source: "clipboard" }, details, allowDuplicate, planId);
          return t("common.savedToStore", { name: it.name });
        }}
        onDone={(message) => {
          setDialog(null);
          setNotice(message);
          setError("");
          void load();
        }}
      />

      <Modal
        open={deleting !== null}
        title={t("store.delete.title")}
        onClose={() => setDeleting(null)}
        footer={
          <>
            <button type="button" className="action" onClick={() => setDeleting(null)}>
              {t("common.cancel")}
            </button>
            <button
              type="button"
              className="action solid-danger"
              disabled={busyId !== null}
              onClick={() => {
                const target = deleting;
                if (!target) return;
                setDeleting(null);
                void run(target.id, async () => {
                  await api.deleteStoreItem(target.id);
                  await load();
                  return target.name === undefined ? t("store.deleted") : t("store.deletedNamed", { name: target.name });
                });
              }}
            >
              {t("common.delete")}
            </button>
          </>
        }
      >
        <p>
          {deleting?.name === undefined
            ? t("store.delete.body")
            : t("store.delete.bodyNamed", { name: deleting.name })}
        </p>
      </Modal>
    </>
  );
}

/** SpaceBar is the store's room: bytes and items used against the limits. */
function SpaceBar({ limits }: { limits: NonNullable<StoreView["limits"]> }) {
  const { t } = useTranslation();
  const pct = limits.max_bytes > 0 ? Math.min(100, (limits.used_bytes / limits.max_bytes) * 100) : 0;
  return (
    <div className="space-bar">
      <div className="spread small">
        <span>
          <Trans
            i18nKey={limits.max_bytes > 0 ? "store.space.used" : "store.space.usedNoLimit"}
            components={{ muted: <span className="muted" /> }}
            values={{ used: limits.used_bytes, max: limits.max_bytes }}
          />
        </span>
        <span className="muted">
          {t("store.space.items", {
            used: limits.used_items,
            count: limits.max_items,
            free: limits.available_bytes,
          })}
        </span>
      </div>
      {limits.max_bytes > 0 ? (
        <div className={`meter${pct >= 90 ? " high" : ""}`} aria-hidden>
          <span style={{ width: `${pct}%` }} />
        </div>
      ) : null}
    </div>
  );
}

/**
 * AddZone is how something gets into the store: a file dropped on it or
 * chosen with the system's picker, or the clipboard. The whole zone takes a
 * drop, so there is no dialog to open first.
 */
function AddZone({ onClipboard, onFile }: { onClipboard: () => void; onFile: (file: File) => void }) {
  const { t } = useTranslation();
  const [over, setOver] = useState(false);
  const input = useRef<HTMLInputElement | null>(null);

  const onDrop = (event: DragEvent<HTMLDivElement>) => {
    event.preventDefault();
    setOver(false);
    const file = event.dataTransfer.files[0];
    if (file) onFile(file);
  };

  return (
    <div
      className={`drop-zone add-zone${over ? " over" : ""}`}
      onDragOver={(e) => {
        if (!e.dataTransfer.types.includes("Files")) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = "copy";
        setOver(true);
      }}
      // Leaving for one of its own children is not leaving the zone.
      onDragLeave={(e) => {
        if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false);
      }}
      onDrop={onDrop}
    >
      <Icon name="upload" size={22} />
      <div className="add-zone-text">
        <strong>{over ? t("store.add.dropOver") : t("store.add.drop")}</strong>
        <span className="small">{t("store.add.or")}</span>
      </div>
      <div className="add-zone-actions">
        <button type="button" className="action primary" onClick={onClipboard}>
          <Icon name="copy" size={15} />
          {t("store.add.clipboard")}
        </button>
        <button type="button" className="action" onClick={() => input.current?.click()}>
          <Icon name="upload" size={15} />
          {t("store.add.file")}
        </button>
      </div>
      <input
        ref={input}
        type="file"
        hidden
        onChange={(e) => {
          const file = e.target.files?.[0];
          e.target.value = "";
          if (file) onFile(file);
        }}
      />
    </div>
  );
}

/** clipboardWhat says what Save clipboard is saving: the copied file by
 *  name, else the kind of thing on the clipboard. */
function clipboardWhat(clip?: ClipboardView): string {
  if (!clip || clip.empty || clip.error) return translate("store.form.savingClipboard");
  const size = clip.bytes;
  if (clip.filename) return translate("store.form.savingClipboardFile", { name: clip.filename, size });
  if (clip.kind === "image") return translate("store.form.savingClipboardImage", { size });
  if (clip.kind === "text") return translate("store.form.savingClipboardText", { size });
  return translate("store.form.savingClipboardOther", { size });
}

/** fileName is what Save as file calls an item: its own filename, else its
 *  name with an extension from its type. */
function fileName(item: StoreItemView): string {
  if (item.filename) return item.filename;
  const base = item.name.replace(/[\\/:*?"<>|]+/g, "_").slice(0, 120) || "item";
  const type = item.content_type.split(";")[0].trim();
  const ext: Record<string, string> = {
    "text/plain": "txt",
    "text/html": "html",
    "image/png": "png",
    "image/jpeg": "jpg",
    "image/gif": "gif",
    "image/webp": "webp",
    "application/pdf": "pdf",
  };
  return ext[type] ? `${base}.${ext[type]}` : base;
}
