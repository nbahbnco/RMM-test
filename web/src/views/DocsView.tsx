import { useEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  InlineNotification,
  Search,
  Stack,
  Tab,
  TabList,
  TabPanel,
  TabPanels,
  Tabs,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Tag,
  Tile,
} from '@carbon/react';
import { ArrowLeft, ArrowRight, Book, Launch } from '@carbon/icons-react';
import { YamlCodeBlock } from '../components/YamlHighlight';
import { useConsole } from '../context/ConsoleContext';
import {
  MANUAL_ENTRIES,
  MANUAL_GROUPS,
  type ManualExample,
  type ManualPageEntry,
} from '../data/userManualData';
import { useI18n } from '../i18n';

type SelectedDocId = 'overview' | ManualPageEntry['id'];

const REAL_GROUPS = MANUAL_GROUPS.filter(
  (g): g is { key: ManualPageEntry['group']; label: string } => g.key !== 'all',
);

function classifyExample(ex: ManualExample): string {
  const t = ex.title.toLowerCase();
  if (t.startsWith('msi') || t.startsWith('wix') || t.startsWith('msix')) return 'MSI, WiX & MSIX';
  if (
    t.startsWith('innosetup') ||
    t.startsWith('nsis') ||
    t.startsWith('electron-builder') ||
    t.startsWith('tauri') ||
    t.startsWith('velopack') ||
    t.startsWith('cpack')
  ) {
    return 'EXE Builders';
  }
  if (
    t.startsWith('advanced-installer') ||
    t.startsWith('installshield') ||
    t.startsWith('installaware') ||
    t.startsWith('installbuilder') ||
    t.startsWith('qt-ifw')
  ) {
    return 'Enterprise Setups';
  }
  if (
    t.startsWith('install4j') ||
    t.startsWith('izpack') ||
    t.startsWith('jpackage') ||
    t.startsWith('clickonce')
  ) {
    return 'Java & .NET';
  }
  return 'WinGet & ZIP';
}

const EXAMPLE_CATEGORIES = [
  'All',
  'MSI, WiX & MSIX',
  'EXE Builders',
  'Enterprise Setups',
  'Java & .NET',
  'WinGet & ZIP',
];

type SectionTabKey = 'guide' | 'reference' | 'examples' | 'troubleshooting';

function getExampleSlug(ex: ManualExample): string {
  return ex.title
    .split('—')[0]
    .trim()
    .toLowerCase()
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-|-$/g, '');
}

function getAvailableTabs(entry: ManualPageEntry | null): { key: SectionTabKey; label: string }[] {
  if (!entry) return [];
  const list: { key: SectionTabKey; label: string }[] = [
    { key: 'guide', label: `Guide (${entry.procedures.length})` },
  ];
  if (entry.tables && entry.tables.length > 0) {
    list.push({ key: 'reference', label: `Reference (${entry.tables.length})` });
  }
  if (entry.examples && entry.examples.length > 0) {
    list.push({ key: 'examples', label: `Examples (${entry.examples.length})` });
  }
  if (entry.troubleshooting && entry.troubleshooting.length > 0) {
    list.push({ key: 'troubleshooting', label: `Troubleshooting (${entry.troubleshooting.length})` });
  }
  return list;
}

function readInitialDocsState(): {
  docId: SelectedDocId;
  tabIdx: number;
  category: string;
  exampleIdx: number;
} {
  try {
    const qs = new URLSearchParams(window.location.search);
    const rawDoc = qs.get('doc') || 'overview';
    const entry = MANUAL_ENTRIES.find((e) => e.id === rawDoc);
    const docId: SelectedDocId = entry ? entry.id : 'overview';

    const rawCat = qs.get('cat') || 'All';
    const category = EXAMPLE_CATEGORIES.includes(rawCat) ? rawCat : 'All';

    const tabs = getAvailableTabs(entry ?? null);
    const rawTab = qs.get('tab') || 'guide';
    const foundTab = tabs.findIndex((t) => t.key === rawTab);
    const tabIdx = foundTab >= 0 ? foundTab : 0;

    let exampleIdx = 0;
    const rawEx = qs.get('ex');
    if (entry && rawEx && entry.examples) {
      const list = entry.examples.filter((ex) => category === 'All' || classifyExample(ex) === category);
      const foundEx = list.findIndex((ex) => getExampleSlug(ex) === rawEx);
      if (foundEx >= 0) exampleIdx = foundEx;
    }

    return { docId, tabIdx, category, exampleIdx };
  } catch {
    return { docId: 'overview', tabIdx: 0, category: 'All', exampleIdx: 0 };
  }
}

function entryMatchesQuery(entry: ManualPageEntry, q: string): {
  matches: boolean;
  sections: string[];
} {
  if (!q) return { matches: true, sections: [] };
  const sections: string[] = [];
  const metaHay = `${entry.title} ${entry.purpose} ${(entry.prerequisites || []).join(' ')} ${entry.tips.join(' ')}`.toLowerCase();
  const procHay = entry.procedures.map((p) => `${p.title} ${p.steps.join(' ')}`).join(' ').toLowerCase();
  const tableHay = (entry.tables || [])
    .map((tb) => `${tb.title} ${tb.headers.join(' ')} ${tb.rows.map((r) => r.join(' ')).join(' ')}`)
    .join(' ')
    .toLowerCase();
  const exHay = (entry.examples || [])
    .map((ex) => `${ex.title} ${ex.description} ${ex.code}`)
    .join(' ')
    .toLowerCase();
  const trHay = (entry.troubleshooting || [])
    .map((tr) => `${tr.problem} ${tr.fix}`)
    .join(' ')
    .toLowerCase();

  if (metaHay.includes(q) || procHay.includes(q)) sections.push('Guide');
  if (tableHay.includes(q)) sections.push('Reference');
  if (exHay.includes(q)) sections.push('Examples');
  if (trHay.includes(q)) sections.push('Troubleshooting');

  return { matches: sections.length > 0, sections };
}

export function DocsView() {
  const { setActiveView, docTarget, clearDocTarget, notify } = useConsole();
  const { t } = useI18n();

  const [initialState] = useState(readInitialDocsState);
  const [selectedId, setSelectedId] = useState<SelectedDocId>(initialState.docId);
  const [fromPageLink, setFromPageLink] = useState<string | null>(null);
  const [search, setSearch] = useState('');
  const [sectionTabIdx, setSectionTabIdx] = useState(initialState.tabIdx);
  const [exampleCategory, setExampleCategory] = useState(initialState.category);
  const [selectedExampleIdx, setSelectedExampleIdx] = useState(initialState.exampleIdx);

  const readerTopRef = useRef<HTMLDivElement | null>(null);

  // Deep-link handler when clicking any page's "Manual" button
  useEffect(() => {
    if (!docTarget) return;
    setSelectedId(docTarget);
    setFromPageLink(docTarget);
    setSearch('');
    setSectionTabIdx(0);
    setExampleCategory('All');
    setSelectedExampleIdx(0);
    const timer = window.setTimeout(() => {
      readerTopRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
      clearDocTarget();
    }, 60);
    return () => window.clearTimeout(timer);
  }, [docTarget, clearDocTarget]);

  const query = search.trim().toLowerCase();

  const matchMap = useMemo(() => {
    const map = new Map<string, string[]>();
    for (const entry of MANUAL_ENTRIES) {
      const res = entryMatchesQuery(entry, query);
      if (res.matches) map.set(entry.id, res.sections);
    }
    return map;
  }, [query]);

  const openPage = (id: SelectedDocId) => {
    setSelectedId(id);
    setFromPageLink(null);
    setSectionTabIdx(0);
    setExampleCategory('All');
    setSelectedExampleIdx(0);
    window.requestAnimationFrame(() => {
      readerTopRef.current?.scrollIntoView({ behavior: 'smooth', block: 'start' });
    });
  };

  const activeEntry = useMemo(
    () => (selectedId === 'overview' ? null : MANUAL_ENTRIES.find((e) => e.id === selectedId) ?? null),
    [selectedId],
  );

  const activeIdx = activeEntry ? MANUAL_ENTRIES.findIndex((e) => e.id === activeEntry.id) : -1;
  const prevEntry = activeIdx > 0 ? MANUAL_ENTRIES[activeIdx - 1] : null;
  const nextEntry = activeIdx >= 0 && activeIdx < MANUAL_ENTRIES.length - 1 ? MANUAL_ENTRIES[activeIdx + 1] : null;

  const filteredExamples = useMemo(() => {
    const list = activeEntry?.examples || [];
    return list.filter((ex) => {
      if (exampleCategory !== 'All' && classifyExample(ex) !== exampleCategory) return false;
      if (!query) return true;
      return `${ex.title} ${ex.description} ${ex.code}`.toLowerCase().includes(query);
    });
  }, [activeEntry, exampleCategory, query]);

  const currentExample =
    filteredExamples[Math.min(selectedExampleIdx, Math.max(0, filteredExamples.length - 1))] ?? null;

  const copyExample = (title: string, code: string) => {
    void navigator.clipboard.writeText(code).then(
      () => notify('success', t('docs.notify.example_copied'), title),
      () => notify('warning', t('docs.notify.copy_failed'), 'Select and copy the snippet manually.'),
    );
  };

  // Build ordered sub-tabs for the active manual page
  const pageTabs = useMemo(() => getAvailableTabs(activeEntry), [activeEntry]);

  const clampedTabIdx = Math.min(sectionTabIdx, Math.max(0, pageTabs.length - 1));
  const activeTabKey = pageTabs[clampedTabIdx]?.key ?? 'guide';

  // Keep URL query parameters synchronized with the active manual page/tab/example
  useEffect(() => {
    try {
      const url = new URL(window.location.href);
      url.searchParams.set('view', 'docs');
      if (selectedId === 'overview') {
        url.searchParams.delete('doc');
        url.searchParams.delete('tab');
        url.searchParams.delete('cat');
        url.searchParams.delete('ex');
      } else {
        url.searchParams.set('doc', selectedId);
        if (activeTabKey !== 'guide') {
          url.searchParams.set('tab', activeTabKey);
        } else {
          url.searchParams.delete('tab');
        }
        if (activeTabKey === 'examples') {
          if (exampleCategory !== 'All') {
            url.searchParams.set('cat', exampleCategory);
          } else {
            url.searchParams.delete('cat');
          }
          if (currentExample) {
            url.searchParams.set('ex', getExampleSlug(currentExample));
          } else {
            url.searchParams.delete('ex');
          }
        } else {
          url.searchParams.delete('cat');
          url.searchParams.delete('ex');
        }
      }
      window.history.replaceState(null, '', `${url.pathname}${url.search}${url.hash}`);
    } catch {
      // ignore history errors
    }
  }, [selectedId, activeTabKey, exampleCategory, currentExample]);

  return (
    <div>
      <div className="rmm-page-header" ref={readerTopRef} style={{ scrollMarginTop: '4rem' }}>
        <div>
          <h1 className="rmm-page-title">{t('docs.title')}</h1>
          <p className="rmm-page-subtitle">{t('docs.subtitle')}</p>
        </div>
      </div>

      <div className="rmm-docs-layout">
        {/* Left Table of Contents Sidebar */}
        <aside className="rmm-docs-toc" aria-label={t('docs.aria.nav')}>
          <Search
            id="docs-search"
            size="sm"
            labelText={t('docs.filter.search')}
            placeholder={t('docs.filter.ph')}
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            style={{ marginBottom: '0.65rem' }}
          />

          <button
            type="button"
            className={`rmm-docs-toc-item ${selectedId === 'overview' ? 'rmm-docs-toc-item--active' : ''}`}
            onClick={() => openPage('overview')}
          >
            <span style={{ display: 'inline-flex', alignItems: 'center', gap: '0.4rem' }}>
              <Book size={14} />
              Overview &amp; Quick Start
            </span>
          </button>

          {REAL_GROUPS.map((grp) => {
            const items = MANUAL_ENTRIES.filter((e) => e.group === grp.key && matchMap.has(e.id));
            if (items.length === 0) return null;
            return (
              <div key={grp.key} className="rmm-docs-toc-group">
                <div className="rmm-docs-toc-group-label">{grp.label}</div>
                {items.map((item) => {
                  const matchedSections = query ? matchMap.get(item.id) || [] : [];
                  return (
                    <button
                      key={item.id}
                      type="button"
                      className={`rmm-docs-toc-item ${selectedId === item.id ? 'rmm-docs-toc-item--active' : ''}`}
                      onClick={() => openPage(item.id)}
                    >
                      <span>{item.title}</span>
                      {matchedSections.length > 0 && (
                        <Tag size="sm" type="blue">
                          {matchedSections.length}
                        </Tag>
                      )}
                    </button>
                  );
                })}
              </div>
            );
          })}

          {query && matchMap.size === 0 && (
            <div style={{ padding: '0.75rem 0.5rem', fontSize: '0.8rem', color: 'var(--cds-text-secondary)' }}>
              No pages match &ldquo;{search}&rdquo;.
            </div>
          )}
        </aside>

        {/* Focused Single-Page Reader Pane */}
        <section className="rmm-docs-reader">
          {!activeEntry ? (
            <Stack gap={5}>
              <Tile>
                <h2 className="rmm-section-title" style={{ marginBottom: '0.5rem' }}>
                  {t('docs.global_chrome.title')}
                </h2>
                <p style={{ margin: '0 0 0.75rem', fontSize: '0.9rem', lineHeight: 1.55, color: 'var(--cds-text-secondary)' }}>
                  Select any page from the table of contents on the left—or click the <strong>{t('docs.open_manual')}</strong> button in
                  any console page header—to open its focused step-by-step guide, reference tables, copyable examples,
                  and troubleshooting tips.
                </p>
                <div className="rmm-grid-2">
                  <div className="rmm-docs-procedure-card">
                    <strong>{t('docs.quick.top_bar')}</strong>
                    <div style={{ fontSize: '0.85rem', marginTop: '0.25rem', lineHeight: 1.5 }}>
                      Copy the active enrollment token, toggle Light (g10) / Dark (g100), switch English / Español,
                      refresh data, and open the <strong>{t('docs.quick.live_output')}</strong> drawer.
                    </div>
                  </div>
                  <div className="rmm-docs-procedure-card">
                    <strong>{t('docs.quick.carry_selection')}</strong>
                    <div style={{ fontSize: '0.85rem', marginTop: '0.25rem', lineHeight: 1.5 }}>
                      Check computers in <strong>{t('docs.quick.endpoints')}</strong> to keep them pre-selected in Scripting,
                      Software, Updates, and Inventory until you click <strong>{t('app.clear')}</strong>.
                    </div>
                  </div>
                  <div className="rmm-docs-procedure-card">
                    <strong>{t('docs.quick.two_person')}</strong>
                    <div style={{ fontSize: '0.85rem', marginTop: '0.25rem', lineHeight: 1.5 }}>
                      When enabled, high-risk scripts and Tier-0 JIT AD requests pause under{' '}
                      <strong>{t('docs.quick.oidc_approvals')}</strong>.
                    </div>
                  </div>
                  <div className="rmm-docs-procedure-card">
                    <strong>{t('docs.quick.fast_software')}</strong>
                    <div style={{ fontSize: '0.85rem', marginTop: '0.25rem', lineHeight: 1.5 }}>
                      Start with <strong>{t('docs.quick.software')}</strong> (22 ready apps) or{' '}
                      <strong>{t('docs.quick.studio')}</strong> (20 base installer examples with syntax highlighting &amp;
                      autocomplete).
                    </div>
                  </div>
                </div>
              </Tile>

              {REAL_GROUPS.map((grp) => {
                const pages = MANUAL_ENTRIES.filter((e) => e.group === grp.key && matchMap.has(e.id));
                if (pages.length === 0) return null;
                return (
                  <div key={grp.key}>
                    <h3 className="rmm-section-title" style={{ marginBottom: '0.6rem' }}>
                      {grp.label}
                    </h3>
                    <div className="rmm-grid-2">
                      {pages.map((p) => (
                        <Tile
                          key={p.id}
                          style={{ cursor: 'pointer', display: 'flex', flexDirection: 'column', gap: '0.5rem' }}
                          onClick={() => openPage(p.id)}
                        >
                          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '0.5rem' }}>
                            <strong style={{ fontSize: '0.95rem' }}>{p.title}</strong>
                            <ArrowRight size={16} />
                          </div>
                          <div style={{ fontSize: '0.825rem', lineHeight: 1.5, color: 'var(--cds-text-secondary)' }}>
                            {p.purpose}
                          </div>
                          <div className="rmm-row" style={{ gap: '0.3rem', marginTop: '0.25rem' }}>
                            <Tag size="sm" type="cool-gray">{p.procedures.length} guides</Tag>
                            {p.tables?.length ? <Tag size="sm" type="blue">{p.tables.length} ref tables</Tag> : null}
                            {p.examples?.length ? <Tag size="sm" type="purple">{p.examples.length} examples</Tag> : null}
                            {p.troubleshooting?.length ? <Tag size="sm" type="warm-gray">{p.troubleshooting.length} fixes</Tag> : null}
                          </div>
                        </Tile>
                      ))}
                    </div>
                  </div>
                );
              })}
            </Stack>
          ) : (
            <div data-manual-section={activeEntry.id} id={`manual-${activeEntry.id}`}>
              <Tile>
                <div className="rmm-docs-breadcrumb">
                  <button
                    type="button"
                    onClick={() => openPage('overview')}
                    style={{
                      background: 'none',
                      border: 0,
                      padding: 0,
                      color: 'var(--cds-link-primary)',
                      cursor: 'pointer',
                      fontSize: '0.75rem',
                    }}
                  >
                    User Manual
                  </button>
                  <span>/</span>
                  <span>{REAL_GROUPS.find((g) => g.key === activeEntry.group)?.label}</span>
                  <span>/</span>
                  <span style={{ color: 'var(--cds-text-primary)' }}>{activeEntry.title}</span>
                </div>

                <div
                  style={{
                    display: 'flex',
                    justifyContent: 'space-between',
                    alignItems: 'flex-start',
                    gap: '1rem',
                    flexWrap: 'wrap',
                    marginBottom: '1rem',
                  }}
                >
                  <div style={{ flex: 1, minWidth: '240px' }}>
                    <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
                      <h2 style={{ margin: 0, fontSize: '1.35rem', fontWeight: 500 }}>{activeEntry.title}</h2>
                      {fromPageLink === activeEntry.id && (
                        <Tag size="sm" type="blue">
                          Selected page
                        </Tag>
                      )}
                    </div>
                    <p
                      style={{
                        margin: '0.45rem 0 0',
                        fontSize: '0.9rem',
                        lineHeight: 1.55,
                        color: 'var(--cds-text-secondary)',
                      }}
                    >
                      {activeEntry.purpose}
                    </p>
                  </div>
                  <Button
                    kind="tertiary"
                    size="sm"
                    renderIcon={Launch}
                    onClick={() => setActiveView(activeEntry.id)}
                  >
                    Open this page
                  </Button>
                </div>

                <Tabs
                  key={activeEntry.id}
                  selectedIndex={clampedTabIdx}
                  onChange={({ selectedIndex }) => setSectionTabIdx(selectedIndex)}
                >
                  <TabList aria-label={`${activeEntry.title} manual sections`} contained>
                    {pageTabs.map((pt) => (
                      <Tab key={pt.key}>{pt.label}</Tab>
                    ))}
                  </TabList>
                  <TabPanels>
                    {pageTabs.map((pt) => (
                      <TabPanel key={pt.key} style={{ paddingLeft: 0, paddingRight: 0 }}>
                        {pt.key === 'guide' && (
                          <Stack gap={4}>
                            {activeEntry.prerequisites && activeEntry.prerequisites.length > 0 && (
                              <InlineNotification
                                kind="info"
                                lowContrast
                                hideCloseButton
                                title={t('docs.section.before')}
                                subtitle={activeEntry.prerequisites.join(' ')}
                              />
                            )}

                            {activeEntry.procedures.map((proc) => (
                              <div key={proc.title} className="rmm-docs-procedure-card">
                                <h3 style={{ margin: '0 0 0.5rem', fontSize: '0.975rem', fontWeight: 600 }}>
                                  {proc.title}
                                </h3>
                                <ol
                                  style={{
                                    margin: 0,
                                    paddingLeft: '1.35rem',
                                    fontSize: '0.875rem',
                                    lineHeight: 1.7,
                                  }}
                                >
                                  {proc.steps.map((step) => (
                                    <li key={step}>{step}</li>
                                  ))}
                                </ol>
                              </div>
                            ))}

                            {activeEntry.tips.length > 0 && (
                              <InlineNotification
                                kind="success"
                                lowContrast
                                hideCloseButton
                                title={t('docs.section.good_to_know')}
                                subtitle={activeEntry.tips.join(' ')}
                              />
                            )}
                          </Stack>
                        )}

                        {pt.key === 'reference' && (
                          <Stack gap={5}>
                            {(activeEntry.tables || []).map((tb) => (
                              <div key={tb.title}>
                                <h3 className="rmm-section-title" style={{ marginBottom: '0.5rem' }}>
                                  {tb.title}
                                </h3>
                                <div style={{ overflowX: 'auto' }}>
                                  <Table size="sm">
                                    <TableHead>
                                      <TableRow>
                                        {tb.headers.map((h) => (
                                          <TableHeader key={h}>{h}</TableHeader>
                                        ))}
                                      </TableRow>
                                    </TableHead>
                                    <TableBody>
                                      {tb.rows.map((row, rIdx) => (
                                        <TableRow key={`${tb.title}-${rIdx}`}>
                                          {row.map((cell, cIdx) => (
                                            <TableCell
                                              key={`${rIdx}-${cIdx}`}
                                              className={cIdx === 0 ? 'rmm-mono' : undefined}
                                              style={{ whiteSpace: 'normal', fontSize: '0.8125rem' }}
                                            >
                                              {cell}
                                            </TableCell>
                                          ))}
                                        </TableRow>
                                      ))}
                                    </TableBody>
                                  </Table>
                                </div>
                              </div>
                            ))}
                          </Stack>
                        )}

                        {pt.key === 'examples' && (
                          <Stack gap={3}>
                            <div className="rmm-row" style={{ gap: '0.35rem' }}>
                              {EXAMPLE_CATEGORIES.map((cat) => (
                                <Button
                                  key={cat}
                                  kind={exampleCategory === cat ? 'primary' : 'ghost'}
                                  size="sm"
                                  onClick={() => {
                                    setExampleCategory(cat);
                                    setSelectedExampleIdx(0);
                                  }}
                                >
                                  {cat}
                                </Button>
                              ))}
                            </div>

                            {filteredExamples.length === 0 ? (
                              <div style={{ fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                                No examples match the current filter.
                              </div>
                            ) : (
                              <div className="rmm-docs-example-grid">
                                <div className="rmm-docs-example-list" aria-label={t('docs.section.installer_examples')}>
                                  {filteredExamples.map((ex, idx) => {
                                    const shortName = ex.title.split('—')[0].trim();
                                    const isSel = currentExample?.title === ex.title;
                                    return (
                                      <button
                                        key={ex.title}
                                        type="button"
                                        className={`rmm-docs-example-btn ${isSel ? 'rmm-docs-example-btn--active' : ''}`}
                                        onClick={() => setSelectedExampleIdx(idx)}
                                      >
                                        <div className="rmm-mono" style={{ fontSize: '0.78rem' }}>
                                          {shortName}
                                        </div>
                                        <div style={{ fontSize: '0.7rem', color: 'var(--cds-text-secondary)', marginTop: '0.1rem' }}>
                                          {classifyExample(ex)}
                                        </div>
                                      </button>
                                    );
                                  })}
                                </div>

                                {currentExample && (
                                  <Stack gap={3}>
                                    <div>
                                      <h3 style={{ margin: 0, fontSize: '1rem', fontWeight: 600 }}>
                                        {currentExample.title}
                                      </h3>
                                      <p style={{ margin: '0.3rem 0 0', fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                                        {currentExample.description}
                                      </p>
                                    </div>
                                    <YamlCodeBlock
                                      code={currentExample.code}
                                      label={currentExample.title}
                                      onCopy={() => copyExample(currentExample.title, currentExample.code)}
                                    />
                                  </Stack>
                                )}
                              </div>
                            )}
                          </Stack>
                        )}

                        {pt.key === 'troubleshooting' && (
                          <Stack gap={3}>
                            {(activeEntry.troubleshooting || []).map((tr) => (
                              <div key={tr.problem} className="rmm-docs-procedure-card">
                                <div style={{ fontSize: '0.875rem', lineHeight: 1.6 }}>
                                  <strong>{t('docs.quick.problem')}</strong> {tr.problem}
                                </div>
                                <div style={{ fontSize: '0.875rem', lineHeight: 1.6, marginTop: '0.25rem' }}>
                                  <strong>{t('docs.quick.fix')}</strong> {tr.fix}
                                </div>
                              </div>
                            ))}
                          </Stack>
                        )}
                      </TabPanel>
                    ))}
                  </TabPanels>
                </Tabs>

                <div className="rmm-docs-pager">
                  {prevEntry ? (
                    <Button
                      kind="ghost"
                      size="sm"
                      renderIcon={ArrowLeft}
                      onClick={() => openPage(prevEntry.id)}
                    >
                      Previous: {prevEntry.title}
                    </Button>
                  ) : (
                    <Button
                      kind="ghost"
                      size="sm"
                      renderIcon={ArrowLeft}
                      onClick={() => openPage('overview')}
                    >
                      Back to Overview
                    </Button>
                  )}
                  {nextEntry && (
                    <Button
                      kind="ghost"
                      size="sm"
                      renderIcon={ArrowRight}
                      onClick={() => openPage(nextEntry.id)}
                    >
                      Next: {nextEntry.title}
                    </Button>
                  )}
                </div>
              </Tile>
            </div>
          )}
        </section>
      </div>
    </div>
  );
}
