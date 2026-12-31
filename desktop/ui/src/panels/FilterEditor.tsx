import { t as translate } from "i18next";
import { useEffect, useMemo, useRef, useState } from "react";
import { useTranslation } from "react-i18next";
import {
  ApiError,
  api,
  type DetectorView,
  type FilterExportResult,
  type FilterImportCheck,
  type FilterKind,
  type FilterMatch,
  type FilterTarget,
  type FilterView,
  type SettingsView,
} from "../api";
import { renderText } from "../text";
import { Icon } from "../components/Icon";
import { Modal } from "../components/Modal";
import { FilterExportDialog } from "./FilterExportDialog";
import { FilterImportDialog, type ImportChoice } from "./FilterImportDialog";
import { KINDS, kindLabel } from "./filterKinds";

/** What the export dialog is asked to export. */
interface ExportAsk {
  ids?: string[];
  summary: string;
  defaultName: string;
}

/**
 * The filter editor (docs/internal/plans/auto-upload-filters.md §4.7).
 *
 * Two tabs over one draft: Custom, the user's own filters, which can be added,
 * edited, deleted and switched; and Built-in, the detectors, which can only be
 * switched. Each tab has "Turn all on" and "Turn all off", which flip that
 * tab's switches in the draft and nothing more. One Save sends both.
 *
 * The test box under the tabs asks the service, not the browser: Go's regular
 * expressions are not JavaScript's, and the box must answer exactly as the
 * clipboard watcher will. What is typed there is never saved.
 */

type Tab = "custom" | "builtin";

/** newId names a filter before it is saved, so a test can point at its row. */
function newId(): string {
  if (typeof crypto.randomUUID === "function") return crypto.randomUUID();
  const b = crypto.getRandomValues(new Uint8Array(16));
  return Array.from(b, (x) => x.toString(16).padStart(2, "0")).join("");
}

function blankFilter(): FilterView {
  return {
    id: newId(),
    kind: "contains",
    target: "text",
    value: "",
    case_insensitive: true,
    enabled: true,
    label: "",
  };
}

/** casePossible is whether a kind has a case switch of its own. */
function casePossible(kind: FilterKind): boolean {
  return kind === "contains" || kind === "prefix" || kind === "suffix";
}

/**
 * testable is whether a row can be sent to the test endpoint as it stands: a
 * row still waiting for its value would only be refused.
 */
function testable(f: FilterView, savedExact: Set<string>): boolean {
  if (f.kind === "exact") return f.value !== "" || savedExact.has(f.id);
  return f.value !== "";
}

/** rowOfError is the filter a refusal is about, as its place in what was sent. */
function rowOfError(err: unknown): number | null {
  const text = err instanceof ApiError ? err.text : undefined;
  if (text?.key !== "errors.filters.at") return null;
  const position = Number(text.params?.position);
  return Number.isInteger(position) ? position - 1 : null;
}

/** matchName names a filter that matched: a built-in one by its title, one of
 *  the user's by its label, or by its kind without one. */
function matchName(m: FilterMatch, filters: FilterView[], detectors: DetectorView[]): string {
  if (m.source === "detector") {
    const detector = detectors.find((d) => d.name === m.rule);
    return translate("filters.test.matchBuiltin", { name: renderText(detector?.title) || m.rule });
  }
  if (m.name) return translate("filters.test.matchCustom", { name: m.name });
  const filter = filters.find((f) => f.id === m.rule);
  return translate("filters.test.matchUnnamed", { kind: filter ? kindLabel(filter.kind) : "" });
}

export function FilterEditor({
  open,
  settings,
  importFrom,
  onClose,
  onSaved,
}: {
  open: boolean;
  settings: SettingsView;
  /** A store item holding an exported filter set: the editor opens straight
   *  into importing it, as the Store tab's Import filters asks. */
  importFrom?: string;
  onClose: () => void;
  onSaved: (s: SettingsView) => void;
}) {
  const { t } = useTranslation();
  const [tab, setTab] = useState<Tab>("custom");
  const [filters, setFilters] = useState<FilterView[]>([]);
  const [detectors, setDetectors] = useState<DetectorView[]>([]);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [errorRow, setErrorRow] = useState<number | null>(null);
  const [discarding, setDiscarding] = useState(false);
  const [sample, setSample] = useState("");
  const [sampleName, setSampleName] = useState("");
  const [matches, setMatches] = useState<FilterMatch[] | null>(null);
  const [testError, setTestError] = useState("");
  const [notice, setNotice] = useState("");
  const [exportAsk, setExportAsk] = useState<ExportAsk | null>(null);
  const [importOpen, setImportOpen] = useState(false);
  // Where the open import reads from: a store item, or the clipboard.
  const [importSource, setImportSource] = useState<string | undefined>(undefined);
  const [importCheck, setImportCheck] = useState<FilterImportCheck | null>(null);
  // What the last import brought in, highlighted until the draft is saved.
  const [imported, setImported] = useState<Set<string>>(new Set());

  // Exact filters that have a hash saved: their secret is never shown, and a
  // row without a new value keeps it.
  const savedExact = useMemo(
    () => new Set(settings.filters.filter((f) => f.kind === "exact").map((f) => f.id)),
    [settings.filters],
  );

  // Each opening starts from what is saved.
  useEffect(() => {
    if (!open) return;
    setFilters(settings.filters.map((f) => ({ ...f })));
    setDetectors(settings.detectors.map((d) => ({ ...d })));
    setTab("custom");
    setError("");
    setErrorRow(null);
    setDiscarding(false);
    setSample("");
    setSampleName("");
    setMatches(null);
    setTestError("");
    setNotice("");
    setExportAsk(null);
    // Opened from a store item, the import comes first; it is compared with
    // the filters set just above, as the next render sees them.
    setImportSource(importFrom);
    setImportOpen(importFrom !== undefined);
    setImported(new Set());
    // importFrom is read on opening only.
  }, [open, settings]);

  // Whether the clipboard holds an export, for the Import button. The page
  // hears of clipboard changes only while auto-watch is on, so it also looks
  // again whenever the window comes back into focus — which is when the user
  // returns from copying one.
  useEffect(() => {
    if (!open) return;
    let live = true;
    const check = () => {
      void api
        .checkFilterImport()
        .then((c) => live && setImportCheck(c))
        .catch(() => live && setImportCheck(null));
    };
    check();
    window.addEventListener("focus", check);
    return () => {
      live = false;
      window.removeEventListener("focus", check);
    };
  }, [open]);

  const dirty = useMemo(
    () =>
      JSON.stringify(filters) !== JSON.stringify(settings.filters) ||
      JSON.stringify(detectors.map((d) => d.enabled)) !==
        JSON.stringify(settings.detectors.map((d) => d.enabled)),
    [filters, detectors, settings],
  );

  // The test box, debounced. Only rows that are complete are sent; the
  // message of a refused one is mapped back to its row number.
  const testSeq = useRef(0);
  useEffect(() => {
    if (!open) return;
    if (sample === "" && sampleName === "") {
      setMatches(null);
      setTestError("");
      return;
    }
    const seq = ++testSeq.current;
    const sent = filters.filter((f) => testable(f, savedExact));
    const timer = window.setTimeout(() => {
      void (async () => {
        try {
          const res = await api.testFilters({
            text: sample,
            filename: sampleName,
            detectors: detectors.filter((d) => d.enabled).map((d) => d.name),
            filters: sent,
          });
          if (seq !== testSeq.current) return;
          setMatches(res.matches);
          setTestError("");
        } catch (err) {
          if (seq !== testSeq.current) return;
          let msg = err instanceof Error ? err.message : String(err);
          const i = rowOfError(err);
          if (i !== null && sent[i] && err instanceof ApiError && err.text) {
            // Rows still being filled in were not sent, so the service
            // counted without them.
            const position = filters.indexOf(sent[i]) + 1;
            msg = renderText({ ...err.text, params: { ...err.text.params, position } });
          }
          setMatches(null);
          setTestError(msg);
        }
      })();
    }, 300);
    return () => window.clearTimeout(timer);
  }, [open, sample, sampleName, filters, detectors, savedExact]);

  const matched = new Set((matches ?? []).map((m) => m.rule));
  const customMatched = (matches ?? []).some((m) => m.source === "filter");
  const builtinMatched = (matches ?? []).some((m) => m.source === "detector");

  const update = (i: number, change: Partial<FilterView>) =>
    setFilters((fs) => fs.map((f, j) => (j === i ? { ...f, ...change } : f)));

  const close = () => {
    if (saving) return;
    if (dirty && !discarding) {
      setDiscarding(true);
      return;
    }
    onClose();
  };

  const save = async () => {
    setSaving(true);
    setError("");
    setErrorRow(null);
    try {
      const s = await api.updateSettings({
        filters,
        detectors: detectors.filter((d) => d.enabled).map((d) => d.name),
      });
      onSaved(s);
      onClose();
    } catch (err) {
      const msg = err instanceof Error ? err.message : String(err);
      setError(msg);
      const row = rowOfError(err);
      setErrorRow(row);
      if (row !== null) setTab("custom");
    } finally {
      setSaving(false);
    }
  };

  // Exports are made from the saved filters, so they are offered only with
  // nothing left unsaved.
  const exactCount = settings.filters.filter((f) => f.kind === "exact").length;
  const onCount = settings.detectors.filter((d) => d.enabled).length;
  const askExportAll = () => {
    const n = settings.filters.length - exactCount;
    let summary = t("filters.export.summaryAll", {
      count: n,
      on: onCount,
      total: settings.detectors.length,
    });
    if (exactCount > 0) summary += ` ${t("filters.export.exactLeftOut", { count: exactCount })}`;
    setExportAsk({ summary, defaultName: t("filters.export.nameAll", { custom: n, on: onCount }) });
  };
  const askExportOne = (f: FilterView) => {
    const kind = kindLabel(f.kind);
    setExportAsk({
      ids: [f.id],
      summary: f.label
        ? t("filters.export.summaryLabelled", { label: f.label })
        : t("filters.export.summaryKind", { kind }),
      defaultName: f.label
        ? t("filters.export.nameLabelled", { label: f.label })
        : t("filters.export.nameKind", { kind }),
    });
  };
  const exported = (res: FilterExportResult) => {
    setExportAsk(null);
    setNotice(renderText(res.message));
  };

  // Applies what the user ticked to the draft: an update replaces the filter
  // with the same id, a new one is added at the end.
  const applyImport = (choice: ImportChoice) => {
    setImportOpen(false);
    setFilters((fs) => {
      const next = [...fs];
      for (const f of choice.filters) {
        const i = next.findIndex((x) => x.id === f.id);
        if (i >= 0) next[i] = { ...f };
        else next.push({ ...f });
      }
      return next;
    });
    setDetectors((ds) =>
      ds.map((d) => {
        const c = choice.detectors.find((x) => x.name === d.name);
        return c ? { ...d, enabled: c.enabled } : d;
      }),
    );
    setImported(new Set([...choice.filters.map((f) => f.id), ...choice.detectors.map((d) => d.name)]));
    const total = choice.filters.length + choice.detectors.length;
    setNotice(t("filters.imported", { count: total }));
    setTab(choice.filters.length > 0 ? "custom" : "builtin");
  };

  const allCustom = (on: boolean) => setFilters((fs) => fs.map((f) => ({ ...f, enabled: on })));
  const allBuiltin = (on: boolean) => setDetectors((ds) => ds.map((d) => ({ ...d, enabled: on })));

  const rows = tab === "custom" ? filters : detectors;
  const allOn = rows.length > 0 && rows.every((r) => r.enabled);
  const allOff = rows.every((r) => !r.enabled);

  return (
    <>
      <Modal
        open={open}
        wide
        title={t("filters.title")}
        onClose={close}
        // With unsaved changes, Escape and the backdrop do nothing: Cancel is
        // the way out, and it asks before throwing the draft away.
        dismissable={!dirty}
        footer={
          discarding ? (
            <>
              <span className="muted small grow-left">{t("filters.discardAsk")}</span>
              <button className="action" onClick={() => setDiscarding(false)}>
                {t("filters.keepEditing")}
              </button>
              <button className="action danger" onClick={onClose}>
                {t("filters.discard")}
              </button>
            </>
          ) : (
            <>
              <button className="action" disabled={saving} onClick={close}>
                {t("common.cancel")}
              </button>
              <button className="action primary" disabled={saving || !dirty} onClick={() => void save()}>
                {saving ? <span className="spinner" /> : <Icon name="check" size={16} />}
                {t("common.save")}
              </button>
            </>
          )
        }
      >
        <div className="tabs" role="tablist">
          <button
            type="button"
            role="tab"
            aria-selected={tab === "custom"}
            onClick={() => setTab("custom")}
          >
            {t("filters.custom")}
            <span className="faint"> · {filters.length}</span>
            {customMatched && tab !== "custom" ? <span className="tab-dot" aria-label={t("filters.hasMatch")} /> : null}
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={tab === "builtin"}
            onClick={() => setTab("builtin")}
          >
            {t("filters.builtin")}
            <span className="faint">
              {" "}
              · {detectors.filter((d) => d.enabled).length}/{detectors.length}
            </span>
            {builtinMatched && tab !== "builtin" ? <span className="tab-dot" aria-label={t("filters.hasMatch")} /> : null}
          </button>
        </div>

        <div className="row tab-tools">
          <span className="row tight io">
            <button
              type="button"
              className="action small"
              disabled={dirty}
              title={dirty ? t("filters.exportAllUnsaved") : t("filters.exportAllWhy")}
              onClick={askExportAll}
            >
              <Icon name="upload" size={14} />
              {t("filters.exportAll")}
            </button>
            {/* A disabled button shows no tooltip, so the hint is on a wrapper. */}
            <span
              title={importCheck?.available ? t("filters.importWhy") : t("filters.importUnavailable")}
            >
              <button
                type="button"
                className="action small"
                disabled={!importCheck?.available}
                onClick={() => {
                setImportSource(undefined);
                setImportOpen(true);
              }}
              >
                <Icon name="download" size={14} />
                {t("filters.import")}
              </button>
            </span>
          </span>
          <button
            type="button"
            className="action small quiet"
            disabled={allOn}
            onClick={() => (tab === "custom" ? allCustom(true) : allBuiltin(true))}
          >
            {t("common.turnAllOn")}
          </button>
          <button
            type="button"
            className="action small quiet"
            disabled={allOff}
            onClick={() => (tab === "custom" ? allCustom(false) : allBuiltin(false))}
          >
            {t("common.turnAllOff")}
          </button>
        </div>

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

        {tab === "custom" ? (
          <div className="stack filter-scroll" style={{ gap: "0.6rem" }} role="tabpanel">
            {filters.length === 0 ? (
              <p className="muted">{t("filters.empty")}</p>
            ) : null}
            {filters.map((f, i) => (
              <div
                key={f.id}
                className={`filter-row${matched.has(f.id) ? " match" : ""}${errorRow === i ? " invalid" : ""}${imported.has(f.id) ? " imported" : ""}`}
              >
                <div className="filter-line">
                  <input
                    type="checkbox"
                    aria-label={t("filters.enabled")}
                    checked={f.enabled}
                    onChange={(e) => update(i, { enabled: e.target.checked })}
                  />
                  <select
                    aria-label={t("filters.kindLabel")}
                    value={f.kind}
                    onChange={(e) => {
                      const kind = e.target.value as FilterKind;
                      update(i, {
                        kind,
                        // An exact secret is not carried over from another kind's
                        // value, which was shown in clear.
                        value: kind === "exact" || f.kind === "exact" ? "" : f.value,
                        target: kind === "exact" ? "text" : f.target,
                        case_insensitive: casePossible(kind) ? f.case_insensitive : false,
                      });
                    }}
                  >
                    {KINDS.map((k) => (
                      <option key={k} value={k} disabled={k === "exact" && f.target === "filename"}>
                        {kindLabel(k)}
                      </option>
                    ))}
                  </select>
                  <select
                    aria-label={t("filters.targetLabel")}
                    value={f.target}
                    onChange={(e) => update(i, { target: e.target.value as FilterTarget })}
                  >
                    <option value="text">{t("filters.target.text")}</option>
                    <option value="filename" disabled={f.kind === "exact"}>
                      {t("filters.target.filename")}
                    </option>
                  </select>
                  <span
                    title={
                      f.kind === "exact"
                        ? t("filters.exportOneExact")
                        : dirty
                          ? t("filters.exportOneUnsaved")
                          : t("filters.exportOne")
                    }
                  >
                    <button
                      type="button"
                      className="icon-button"
                      aria-label={t("filters.exportOne")}
                      disabled={f.kind === "exact" || dirty}
                      onClick={() => askExportOne(f)}
                    >
                      <Icon name="upload" size={16} />
                    </button>
                  </span>
                  <button
                    type="button"
                    className="icon-button"
                    aria-label={t("filters.deleteFilter")}
                    title={t("filters.deleteFilter")}
                    onClick={() => setFilters((fs) => fs.filter((_, j) => j !== i))}
                  >
                    <Icon name="trash" size={16} />
                  </button>
                </div>
                <div className="filter-line">
                  <input
                    className={f.kind === "regex" ? "mono grow" : "grow"}
                    type={f.kind === "exact" ? "password" : "text"}
                    autoComplete="off"
                    spellCheck={false}
                    aria-label={t("filters.value")}
                    placeholder={
                      f.kind === "exact"
                        ? savedExact.has(f.id)
                          ? t("filters.valueSaved")
                          : t("filters.valueExact")
                        : f.kind === "regex"
                          ? t("filters.valueRegex")
                          : t("filters.valueText")
                    }
                    value={f.value}
                    onChange={(e) => update(i, { value: e.target.value })}
                  />
                  <input
                    type="text"
                    aria-label={t("filters.label")}
                    placeholder={t("filters.labelPlaceholder")}
                    value={f.label}
                    onChange={(e) => update(i, { label: e.target.value })}
                  />
                </div>
                {casePossible(f.kind) ? (
                  <label className="row tight small muted">
                    <input
                      type="checkbox"
                      checked={f.case_insensitive}
                      onChange={(e) => update(i, { case_insensitive: e.target.checked })}
                    />
                    {t("filters.ignoreCase")}
                  </label>
                ) : null}
              </div>
            ))}
            <div>
              <button type="button" className="action small" onClick={() => setFilters((fs) => [...fs, blankFilter()])}>
                <Icon name="plus" size={15} />
                {t("filters.add")}
              </button>
            </div>
          </div>
        ) : (
          <div className="list filter-scroll" role="tabpanel">
            {detectors.map((d) => (
              <label
                key={d.name}
                className={`toggle${matched.has(d.name) ? " match" : ""}${imported.has(d.name) ? " imported" : ""}`}
              >
                <input
                  type="checkbox"
                  checked={d.enabled}
                  onChange={(e) =>
                    setDetectors((ds) => ds.map((x) => (x.name === d.name ? { ...x, enabled: e.target.checked } : x)))
                  }
                />
                <span className="text">
                  <strong>{renderText(d.title)}</strong>
                  <span className="why">{renderText(d.description)}</span>
                </span>
              </label>
            ))}
          </div>
        )}

        <div className="filter-test">
          <h3>{t("filters.test.title")}</h3>
          <textarea
            rows={3}
            spellCheck={false}
            placeholder={t("filters.test.samplePlaceholder")}
            value={sample}
            onChange={(e) => setSample(e.target.value)}
          />
          <input
            type="text"
            spellCheck={false}
            placeholder={t("filters.test.namePlaceholder")}
            value={sampleName}
            onChange={(e) => setSampleName(e.target.value)}
          />
          {testError ? (
            <p className="small" style={{ color: "var(--danger)" }}>
              {testError}
            </p>
          ) : matches === null ? null : matches.length === 0 ? (
            <p className="muted small">{t("filters.test.none")}</p>
          ) : (
            <p className="small">
              <Icon name="lock" size={13} />{" "}
              {t("filters.test.matches", { list: matches.map((m) => matchName(m, filters, detectors)).join(", ") })}
            </p>
          )}
        </div>
      </Modal>
      <FilterExportDialog
        open={exportAsk !== null}
        ids={exportAsk?.ids}
        summary={exportAsk?.summary ?? ""}
        defaultName={exportAsk?.defaultName ?? ""}
        onClose={() => setExportAsk(null)}
        onDone={exported}
      />
      <FilterImportDialog
        open={importOpen}
        draft={{ filters, detectors: detectors.filter((d) => d.enabled).map((d) => d.name) }}
        storeItemId={importSource}
        onClose={() => setImportOpen(false)}
        onImport={applyImport}
      />
    </>
  );
}
