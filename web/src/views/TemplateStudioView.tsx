import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  InlineNotification,
  Search,
  Select,
  SelectItem,
  Stack,
  Tag,
  Tile,
} from '@carbon/react';
import { Add, Checkmark, Play, Renew, Save, TrashCan } from '@carbon/icons-react';
import { apiJSON } from '../api/client';
import { PageHelpLink } from '../components/PageHelpLink';
import { YamlTemplateEditor } from '../components/YamlTemplateEditor';
import type { YamlDiagnostic } from '../components/yamlValidator';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface TemplateRec {
  slug: string;
  kind: string;
  extends?: string;
  inheritance_chain?: string[];
  builtin: boolean;
  read_only: boolean;
  name: string;
  version?: string;
  category?: string;
  description?: string;
  installer_type: string;
  silent_args?: string[];
  yaml: string;
}

const STARTER_BLANK_YAML = `slug: custom-app
name: Custom Application
version: "1.0.0"
category: Utilities
description: Custom software template
download_url: https://example.com/custom-app.exe
filename: custom-app.exe
timeout_seconds: 600
`;

const EXT_BY_INSTALLER_TYPE: Record<string, string> = {
  msi: '.msi',
  exe: '.exe',
  zip: '.zip',
  msix: '.msix',
  jar: '.jar',
  clickonce: '.exe',
};

// Build the starter YAML for the chosen template kind: "blank" (no
// inheritance) or any base installer slug (extends it). Winget packages
// identify by winget_id instead of a download URL/filename.
function starterYamlFor(baseSlug: string, templates: TemplateRec[]): string {
  if (baseSlug === 'blank') return STARTER_BLANK_YAML;
  const base = templates.find((tpl) => tpl.slug === baseSlug);
  const itype = base?.installer_type || 'exe';
  const baseName = base?.name || baseSlug;
  if (itype === 'winget') {
    return `slug: custom-app
extends: winget
name: Custom Application
version: "1.0.0"
category: Utilities
description: Custom Winget template
winget_id: Vendor.CustomApp
timeout_seconds: 900
`;
  }
  const ext = EXT_BY_INSTALLER_TYPE[itype] || '.exe';
  return `slug: custom-app
extends: ${baseSlug}
name: Custom Application
version: "1.0.0"
category: Utilities
description: Custom ${baseName} template
download_url: https://example.com/custom-app${ext}
filename: custom-app${ext}
timeout_seconds: 600
`;
}

export function TemplateStudioView() {
  const { notify } = useConsole();
  const { t } = useI18n();

  const [templates, setTemplates] = useState<TemplateRec[]>([]);
  const [kindFilter, setKindFilter] = useState('all');
  const [search, setSearch] = useState('');
  const [selectedSlug, setSelectedSlug] = useState<string>('');
  const [yamlText, setYamlText] = useState<string>(STARTER_BLANK_YAML);
  const [isNew, setIsNew] = useState(false);
  const [showStarterPicker, setShowStarterPicker] = useState(false);
  const [starterKind, setStarterKind] = useState('msi');
  const [preview, setPreview] = useState<TemplateRec | null>(null);
  const [upstreamInfo, setUpstreamInfo] = useState<string>('');
  const [yamlDiags, setYamlDiags] = useState<YamlDiagnostic[]>([]);
  const [busy, setBusy] = useState(false);

  const loadTemplates = useCallback(async () => {
    setBusy(true);
    try {
      const list = await apiJSON<TemplateRec[]>('/api/v1/templates').catch(() => []);
      setTemplates(list || []);
      if (!selectedSlug && list.length > 0) {
        setSelectedSlug(list[0].slug);
        setYamlText(list[0].yaml || '');
        setPreview(list[0]);
      }
    } finally {
      setBusy(false);
    }
  }, [selectedSlug]);

  useEffect(() => {
    void loadTemplates();
  }, [loadTemplates]);

  const selectTemplate = async (slug: string) => {
    setSelectedSlug(slug);
    setIsNew(false);
    setShowStarterPicker(false);
    setUpstreamInfo('');
    try {
      const rec = await apiJSON<TemplateRec>(`/api/v1/templates/${encodeURIComponent(slug)}`);
      setYamlText(rec.yaml || '');
      setPreview(rec);
    } catch (ex) {
      notify('error', t('studio.notify.load_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  // "New YAML Template" opens the starter-kind picker instead of dropping a
  // fixed skeleton into the editor.
  const handleNew = () => {
    setSelectedSlug('');
    setIsNew(true);
    setShowStarterPicker(true);
    setPreview(null);
    setUpstreamInfo('');
  };

  const createFromStarter = () => {
    setYamlText(starterYamlFor(starterKind, templates));
    setShowStarterPicker(false);
  };

  const handlePreview = async () => {
    try {
      const res = await apiJSON<TemplateRec>('/api/v1/templates/preview', {
        method: 'POST',
        body: JSON.stringify({ yaml: yamlText }),
      });
      setPreview(res);
      notify(
        'success',
        t('studio.notify.valid'),
        t('studio.notify.valid_detail', { slug: res.slug, type: res.installer_type }),
      );
    } catch (ex) {
      notify('error', t('studio.notify.invalid'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleSave = async () => {
    setBusy(true);
    try {
      const url = !isNew && selectedSlug
        ? `/api/v1/templates/${encodeURIComponent(selectedSlug)}`
        : '/api/v1/templates';
      const saved = await apiJSON<TemplateRec>(url, {
        method: !isNew && selectedSlug ? 'PUT' : 'POST',
        body: JSON.stringify({ yaml: yamlText }),
      });
      setSelectedSlug(saved.slug);
      setIsNew(false);
      setPreview(saved);
      notify('success', t('studio.notify.saved'), saved.slug);
      await loadTemplates();
    } catch (ex) {
      notify('error', t('studio.notify.save_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async () => {
    if (!selectedSlug) return;
    if (!window.confirm(t('studio.confirm.delete', { slug: selectedSlug }))) return;
    try {
      await apiJSON(`/api/v1/templates/${encodeURIComponent(selectedSlug)}`, { method: 'DELETE' });
      notify('success', t('studio.notify.deleted'), selectedSlug);
      setSelectedSlug('');
      await loadTemplates();
    } catch (ex) {
      notify('error', t('studio.notify.delete_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleCheckUpstream = async () => {
    if (!selectedSlug) return;
    setBusy(true);
    try {
      const res = await apiJSON<{ version: string; provider: string; download_url?: string; warning?: string }>(
        `/api/v1/templates/${encodeURIComponent(selectedSlug)}/upstream?refresh=true`,
      );
      let info = t('studio.upstream.line', { provider: res.provider, version: res.version });
      if (res.download_url) info += ` · ${res.download_url}`;
      if (res.warning) info += ` (${res.warning})`;
      setUpstreamInfo(info);
    } catch (ex) {
      setUpstreamInfo(t('studio.upstream.error', { error: ex instanceof Error ? ex.message : String(ex) }));
    } finally {
      setBusy(false);
    }
  };

  const handleInstantiate = async () => {
    if (!selectedSlug) return;
    setBusy(true);
    try {
      const pkg = await apiJSON<{ name: string; version: string }>(
        `/api/v1/templates/${encodeURIComponent(selectedSlug)}/instantiate`,
        { method: 'POST', body: JSON.stringify({ version_mode: 'latest' }) },
      );
      notify('success', t('studio.notify.instantiated'), `${pkg.name} v${pkg.version}`);
    } catch (ex) {
      notify('error', t('studio.notify.instantiate_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return templates.filter((tpl) => {
      if (kindFilter !== 'all' && tpl.kind !== kindFilter) return false;
      if (!q) return true;
      return (
        tpl.slug.toLowerCase().includes(q) ||
        tpl.name.toLowerCase().includes(q) ||
        (tpl.category || '').toLowerCase().includes(q)
      );
    });
  }, [templates, kindFilter, search]);

  const installerBases = useMemo(
    () =>
      templates
        .filter((tpl) => tpl.kind === 'installer')
        .sort((a, b) => a.name.localeCompare(b.name)),
    [templates],
  );

  const activeObj = templates.find((tpl) => tpl.slug === selectedSlug);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('studio.title')}</h1>
            <PageHelpLink viewId="studio" />
          </div>
          <p className="rmm-page-subtitle">{t('studio.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="primary" size="md" renderIcon={Add} onClick={handleNew}>
            {t('studio.action.new')}
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadTemplates()}>
            {t('common.refresh')}
          </Button>
        </div>
      </div>

      <div className="rmm-grid-studio">
        <Tile>
          <Stack gap={3}>
            <Stack gap={2}>
              <Search
                id="studio-search"
                size="sm"
                labelText={t('studio.filter.templates')}
                placeholder={t('studio.filter.ph')}
                value={search}
                onChange={(e) => setSearch(e.target.value)}
              />
              <Select
                id="studio-kind"
                labelText=""
                hideLabel
                size="sm"
                value={kindFilter}
                onChange={(e) => setKindFilter(e.target.value)}
              >
                <SelectItem value="all" text={t('studio.filter.all_kinds')} />
                <SelectItem value="package" text={t('studio.filter.packages')} />
                <SelectItem value="installer" text={t('studio.filter.base_installers')} />
              </Select>
            </Stack>

            <div style={{ maxHeight: '62vh', overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: '0.5rem' }}>
              {filtered.map((tpl) => (
                <button
                  key={tpl.slug}
                  type="button"
                  onClick={() => void selectTemplate(tpl.slug)}
                  style={{
                    textAlign: 'left',
                    padding: '0.65rem 0.75rem',
                    border:
                      selectedSlug === tpl.slug
                        ? '1px solid var(--cds-interactive)'
                        : '1px solid var(--cds-border-subtle-01)',
                    background:
                      selectedSlug === tpl.slug ? 'var(--cds-layer-selected-01)' : 'var(--cds-layer-02)',
                    color: 'var(--cds-text-primary)',
                    cursor: 'pointer',
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '0.5rem' }}>
                    <strong style={{ minWidth: 0 }}>{tpl.name}</strong>
                    <span style={{ flexShrink: 0, whiteSpace: 'nowrap' }}>
                      <Tag size="sm" type={tpl.builtin ? 'cool-gray' : 'purple'}>
                        {tpl.builtin ? t('studio.tag.builtin') : t('studio.tag.custom')}
                      </Tag>
                    </span>
                  </div>
                  <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginTop: '0.2rem' }}>
                    {tpl.slug} {tpl.extends ? `← ${tpl.extends}` : ''} · {tpl.kind}
                  </div>
                </button>
              ))}
            </div>
          </Stack>
        </Tile>

        <Tile>
          {showStarterPicker ? (
            <Stack gap={4}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                {t('studio.picker.title')}
              </h2>
              <InlineNotification
                kind="info"
                lowContrast
                hideCloseButton
                title={t('studio.picker.title')}
                subtitle={t('studio.picker.hint')}
              />
              <Select
                id="studio-starter"
                size="md"
                labelText={t('studio.picker.kind_label')}
                value={starterKind}
                onChange={(e) => setStarterKind(e.target.value)}
              >
                <SelectItem value="blank" text={t('studio.picker.blank')} />
                {installerBases.map((base) => (
                  <SelectItem key={base.slug} value={base.slug} text={base.name} />
                ))}
              </Select>
              <div className="rmm-row">
                <Button kind="primary" size="md" renderIcon={Add} onClick={createFromStarter}>
                  {t('studio.picker.create')}
                </Button>
                <Button
                  kind="ghost"
                  size="md"
                  onClick={() => {
                    setShowStarterPicker(false);
                    setIsNew(false);
                  }}
                >
                  {t('common.cancel')}
                </Button>
              </div>
            </Stack>
          ) : (
            <Stack gap={4}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '0.5rem' }}>
                <h2 className="rmm-section-title" style={{ margin: 0 }}>
                  {isNew ? t('studio.new_title') : selectedSlug || t('studio.editor_title')}
                </h2>
                <div className="rmm-row">
                  <Button kind="secondary" size="sm" renderIcon={Checkmark} onClick={() => void handlePreview()}>
                    {t('studio.action.validate')}
                  </Button>
                  <Button
                    kind="primary"
                    size="sm"
                    renderIcon={Save}
                    disabled={busy || Boolean(activeObj?.read_only && !isNew) || yamlDiags.some((d) => d.severity === 'error')}
                    onClick={() => void handleSave()}
                  >
                    {t('common.save')}
                  </Button>
                  {!isNew && selectedSlug && activeObj?.kind === 'package' && (
                    <>
                      <Button kind="tertiary" size="sm" renderIcon={Renew} disabled={busy} onClick={() => void handleCheckUpstream()}>
                        {t('studio.action.check_upstream')}
                      </Button>
                      <Button kind="tertiary" size="sm" renderIcon={Play} disabled={busy} onClick={() => void handleInstantiate()}>
                        {t('studio.action.instantiate')}
                      </Button>
                    </>
                  )}
                  {!isNew && selectedSlug && !activeObj?.read_only && (
                    <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} onClick={() => void handleDelete()}>
                      {t('common.delete')}
                    </Button>
                  )}
                </div>
              </div>

              {activeObj?.read_only && !isNew && (
                <InlineNotification
                  kind="info"
                  lowContrast
                  hideCloseButton
                  title={t('studio.builtin_readonly.title')}
                  subtitle={t('studio.builtin_readonly.subtitle')}
                />
              )}

              <YamlTemplateEditor
                value={yamlText}
                onChange={setYamlText}
                knownTemplates={templates}
                readOnly={Boolean(activeObj?.read_only && !isNew)}
                onDiagnosticsChange={setYamlDiags}
              />

              {upstreamInfo && (
                <InlineNotification kind="info" lowContrast hideCloseButton title={t('studio.upstream.title')} subtitle={upstreamInfo} />
              )}

              {preview && (
                <Tile style={{ background: 'var(--cds-layer-02)' }}>
                  <div style={{ fontSize: '0.8125rem', lineHeight: 1.6 }}>
                    <div><strong>{t('studio.preview.chain')}</strong> <span className="rmm-mono">{(preview.inheritance_chain || [preview.slug]).join(' → ')}</span></div>
                    <div><strong>{t('studio.preview.type')}</strong> <span className="rmm-mono">{preview.installer_type}</span></div>
                    <div><strong>{t('studio.preview.args')}</strong> <span className="rmm-mono">{(preview.silent_args || []).join(' ') || '(none)'}</span></div>
                  </div>
                </Tile>
              )}
            </Stack>
          )}
        </Tile>
      </div>
    </div>
  );
}