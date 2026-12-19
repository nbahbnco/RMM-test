import React, { useEffect, useMemo, useRef, useState } from 'react';
import { Tag } from '@carbon/react';
import { useI18n } from '../i18n';
import { YamlHighlightedText } from './YamlHighlight';
import {
  getYamlCompletions,
  validateYamlTemplate,
  type YamlCompletionItem,
  type YamlDiagnostic,
} from './yamlValidator';

interface TemplateSummary {
  slug: string;
  name: string;
  kind: string;
}

export function YamlTemplateEditor({
  value,
  onChange,
  knownTemplates,
  readOnly = false,
  onDiagnosticsChange,
}: {
  value: string;
  onChange: (next: string) => void;
  knownTemplates: TemplateSummary[];
  readOnly?: boolean;
  onDiagnosticsChange?: (diags: YamlDiagnostic[]) => void;
}) {
  const { t } = useI18n();
  const textareaRef = useRef<HTMLTextAreaElement | null>(null);
  const highlightRef = useRef<HTMLPreElement | null>(null);
  const gutterRef = useRef<HTMLDivElement | null>(null);

  const [acOpen, setAcOpen] = useState(false);
  const [acItems, setAcItems] = useState<YamlCompletionItem[]>([]);
  const [acIndex, setAcIndex] = useState(0);
  const [acReplace, setAcReplace] = useState<{ start: number; end: number }>({ start: 0, end: 0 });
  const [acPos, setAcPos] = useState<{ top: number; left: number }>({ top: 36, left: 24 });

  const knownSlugs = useMemo(() => knownTemplates.map((t) => t.slug), [knownTemplates]);
  const diagnostics = useMemo(() => validateYamlTemplate(value, knownSlugs), [value, knownSlugs]);

  useEffect(() => {
    onDiagnosticsChange?.(diagnostics);
  }, [diagnostics, onDiagnosticsChange]);

  const diagByLine = useMemo(() => {
    const map = new Map<number, 'error' | 'warning'>();
    for (const d of diagnostics) {
      const prev = map.get(d.line);
      if (d.severity === 'error' || !prev) {
        map.set(d.line, d.severity);
      }
    }
    return map;
  }, [diagnostics]);

  const errorCount = diagnostics.filter((d) => d.severity === 'error').length;
  const warningCount = diagnostics.filter((d) => d.severity === 'warning').length;
  const lines = useMemo(() => value.split('\n'), [value]);

  const syncScroll = () => {
    const ta = textareaRef.current;
    if (!ta) return;
    if (highlightRef.current) {
      highlightRef.current.scrollTop = ta.scrollTop;
      highlightRef.current.scrollLeft = ta.scrollLeft;
    }
    if (gutterRef.current) {
      gutterRef.current.scrollTop = ta.scrollTop;
    }
  };

  const openAutocomplete = (text: string, cursor: number, force = false) => {
    if (readOnly) {
      setAcOpen(false);
      return;
    }
    const res = getYamlCompletions(text, cursor, knownTemplates);
    if (res.items.length === 0) {
      setAcOpen(false);
      return;
    }
    // Only auto-open while typing when triggered by meaningful context or explicit Ctrl+Space
    const before = text.slice(0, cursor);
    const curLine = before.split('\n').pop() ?? '';
    const autoTrigger =
      force ||
      /\{\{/.test(curLine.slice(-18)) ||
      /:\s*[A-Za-z0-9_.-]*$/.test(curLine) ||
      /^[A-Za-z_][A-Za-z0-9_.-]*$/.test(curLine) ||
      /^\s+[A-Za-z_][A-Za-z0-9_.-]*$/.test(curLine);
    if (!autoTrigger) {
      setAcOpen(false);
      return;
    }

    const ta = textareaRef.current;
    const lineNum = before.split('\n').length - 1;
    const col = curLine.length;
    const lineHeight = 20.15;
    const top = Math.max(24, Math.min(340, 12 + (lineNum + 1) * lineHeight - (ta?.scrollTop ?? 0)));
    const left = Math.max(12, Math.min(320, 14 + col * 7.8 - (ta?.scrollLeft ?? 0)));

    setAcItems(res.items.slice(0, 20));
    setAcReplace({ start: res.replaceStart, end: res.replaceEnd });
    setAcIndex(0);
    setAcPos({ top, left });
    setAcOpen(true);
  };

  const applyCompletion = (item: YamlCompletionItem) => {
    const next = value.slice(0, acReplace.start) + item.insertText + value.slice(acReplace.end);
    const nextCursor = acReplace.start + item.insertText.length;
    onChange(next);
    setAcOpen(false);
    window.requestAnimationFrame(() => {
      if (textareaRef.current) {
        textareaRef.current.focus();
        textareaRef.current.setSelectionRange(nextCursor, nextCursor);
      }
    });
  };

  const handleKeyDown = (e: React.KeyboardEvent<HTMLTextAreaElement>) => {
    if (e.ctrlKey && e.code === 'Space') {
      e.preventDefault();
      openAutocomplete(value, e.currentTarget.selectionStart, true);
      return;
    }

    if (acOpen && acItems.length > 0) {
      if (e.key === 'ArrowDown') {
        e.preventDefault();
        setAcIndex((prev) => (prev + 1) % acItems.length);
        return;
      }
      if (e.key === 'ArrowUp') {
        e.preventDefault();
        setAcIndex((prev) => (prev - 1 + acItems.length) % acItems.length);
        return;
      }
      if (e.key === 'Enter' || e.key === 'Tab') {
        e.preventDefault();
        applyCompletion(acItems[acIndex]);
        return;
      }
      if (e.key === 'Escape') {
        e.preventDefault();
        setAcOpen(false);
        return;
      }
    }

    if (e.key === 'Tab' && !readOnly) {
      e.preventDefault();
      const ta = e.currentTarget;
      const start = ta.selectionStart;
      const end = ta.selectionEnd;
      const next = value.slice(0, start) + '  ' + value.slice(end);
      onChange(next);
      window.requestAnimationFrame(() => {
        ta.selectionStart = ta.selectionEnd = start + 2;
      });
    }
  };

  const jumpToLine = (lineNum: number) => {
    const ta = textareaRef.current;
    if (!ta) return;
    const parts = value.split('\n');
    let pos = 0;
    for (let i = 0; i < Math.min(lineNum - 1, parts.length); i++) {
      pos += parts[i].length + 1;
    }
    ta.focus();
    ta.setSelectionRange(pos, pos + (parts[lineNum - 1]?.length ?? 0));
    ta.scrollTop = Math.max(0, (lineNum - 4) * 20.15);
    syncScroll();
  };

  return (
    <div>
      <div
        style={{
          display: 'flex',
          justifyContent: 'space-between',
          alignItems: 'center',
          flexWrap: 'wrap',
          gap: '0.5rem',
          marginBottom: '0.35rem',
        }}
      >
        <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
          {t('yaml.editor.title')} · {t('yaml.editor.hint_press')}{' '}
          <span className="rmm-mono">Ctrl+Space</span> {t('yaml.editor.hint_autocomplete')}{' '}
          <span className="rmm-mono">Tab</span> {t('yaml.editor.hint_indent')}
        </span>
        <div className="rmm-row" style={{ gap: '0.375rem' }}>
          {errorCount === 0 && warningCount === 0 ? (
            <Tag size="sm" type="green">
              {t('yaml.editor.syntax_ok')}
            </Tag>
          ) : (
            <>
              {errorCount > 0 && (
                <Tag size="sm" type="red">
                  {errorCount > 1 ? t('yaml.editor.error_many', { count: errorCount }) : t('yaml.editor.error_one', { count: errorCount })}
                </Tag>
              )}
              {warningCount > 0 && (
                <Tag size="sm" type="warm-gray">
                  {warningCount > 1 ? t('yaml.editor.warning_many', { count: warningCount }) : t('yaml.editor.warning_one', { count: warningCount })}
                </Tag>
              )}
            </>
          )}
        </div>
      </div>

      <div className="rmm-yaml-editor" data-testid="yaml-editor">
        <div className="rmm-yaml-gutter" ref={gutterRef} aria-hidden="true">
          {lines.map((_, idx) => {
            const sev = diagByLine.get(idx + 1);
            return (
              <div key={idx} className="rmm-yaml-gutter-line">
                {sev && <span className={`rmm-yaml-gutter-dot rmm-yaml-gutter-dot--${sev}`} />}
                <span>{idx + 1}</span>
              </div>
            );
          })}
        </div>

        <div className="rmm-yaml-surface">
          <pre className="rmm-yaml-highlight" ref={highlightRef} aria-hidden="true">
            <code>
              <YamlHighlightedText code={value.endsWith('\n') ? `${value} ` : value} />
            </code>
          </pre>

          <textarea
            id="studio-yaml-editor"
            ref={textareaRef}
            className="rmm-yaml-input"
            aria-label={t('yaml.editor.title')}
            spellCheck={false}
            autoCapitalize="off"
            autoComplete="off"
            autoCorrect="off"
            readOnly={readOnly}
            value={value}
            onScroll={syncScroll}
            onBlur={() => window.setTimeout(() => setAcOpen(false), 150)}
            onKeyDown={handleKeyDown}
            onChange={(e) => {
              const next = e.target.value;
              const cursor = e.target.selectionStart;
              onChange(next);
              openAutocomplete(next, cursor, false);
            }}
          />

          {acOpen && acItems.length > 0 && (
            <div
              className="rmm-yaml-ac"
              data-testid="yaml-autocomplete"
              style={{ top: `${acPos.top}px`, left: `${acPos.left}px` }}
            >
              {acItems.map((item, idx) => (
                <button
                  key={`${item.kind}-${item.label}-${idx}`}
                  type="button"
                  className={`rmm-yaml-ac-item ${idx === acIndex ? 'rmm-yaml-ac-item--active' : ''}`}
                  onMouseDown={(e) => {
                    e.preventDefault();
                    applyCompletion(item);
                  }}
                >
                  <span className="rmm-yaml-ac-label">{item.label}</span>
                  <span className="rmm-yaml-ac-detail">{item.detail}</span>
                </button>
              ))}
            </div>
          )}
        </div>
      </div>

      {diagnostics.length > 0 && (
        <div className="rmm-yaml-diag" data-testid="yaml-diagnostics">
          {diagnostics.map((d, idx) => (
            <button
              key={`${d.line}-${idx}`}
              type="button"
              className="rmm-yaml-diag-row"
              onClick={() => jumpToLine(d.line)}
            >
              <Tag size="sm" type={d.severity === 'error' ? 'red' : 'warm-gray'}>
                {t('yaml.diag.line', { line: d.line })}
              </Tag>
              <span>{d.message}</span>
            </button>
          ))}
        </div>
      )}
    </div>
  );
}
