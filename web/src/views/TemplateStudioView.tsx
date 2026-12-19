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

const NEW_TEMPLATE_YAML = `slug: custom-app
extends: msi
name: Custom Application
version: "1.0.0"
category: Utilities
description: Custom Windows MSI template
download_url: https://example.com/custom-app.msi
filename: custom-app.msi
timeout_seconds: 600
`;

export function TemplateStudioView() {
  const { notify } = useConsole();
  const { t } = useI18n();

  const [templates, setTemplates] = useState<TemplateRec[]>([]);
  const [kindFilter, setKindFilter] = useState('all');
  const [search, setSearch] = useState('');
  const [selectedSlug, setSelectedSlug] = useState<string>('');
  const [yamlText, setYamlText] = useState<string>(NEW_TEMPLATE_YAML);
  const [isNew, setIsNew] = useState(false);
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
    setUpstreamInfo('');
    try {
      const t = await apiJSON<TemplateRec>(`/api/v1/templates/${encodeURIComponent(slug)}`);
      setYamlText(t.yaml || '');
      setPreview(t);
    } catch (ex) {
      notify('error', 'Failed to load template', ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleNew = () => {
    setSelectedSlug('');
    setIsNew(true);
    setYamlText(NEW_TEMPLATE_YAML);
    setPreview(null);
    setUpstreamInfo('');
  };

  const handlePreview = async () => {
    try {
      const res = await apiJSON<TemplateRec>('/api/v1/templates/preview', {
        method: 'POST',
        body: JSON.stringify({ yaml: yamlText }),
      });
      setPreview(res);
      notify('success', 'YAML valid', `Resolved ${res.slug} (${res.installer_type})`);
    } catch (ex) {
      notify('error', 'YAML validation error', ex instanceof Error ? ex.message : String(ex));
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
      notify('success', 'Template saved', saved.slug);
      await loadTemplates();
    } catch (ex) {
      notify('error', 'Save failed', ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleDelete = async () => {
    if (!selectedSlug) return;
    if (!window.confirm(`Delete custom template "${selectedSlug}"?`)) return;
    try {
      await apiJSON(`/api/v1/templates/${encodeURIComponent(selectedSlug)}`, { method: 'DELETE' });
      notify('success', 'Template deleted', selectedSlug);
      setSelectedSlug('');
      await loadTemplates();
    } catch (ex) {
      notify('error', 'Delete failed', ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleCheckUpstream = async () => {
    if (!selectedSlug) return;
    setBusy(true);
    try {
      const res = await apiJSON<{ version: string; provider: string; download_url?: string; warning?: string }>(
        `/api/v1/templates/${encodeURIComponent(selectedSlug)}/upstream?refresh=true`,
      );
      setUpstreamInfo(
        `Provider: ${res.provider} · Latest: v${res.version}${res.download_url ? ` · ${res.download_url}` : ''}${res.warning ? ` (${res.warning})` : ''}`,
      );
    } catch (ex) {
      setUpstreamInfo(`Error: ${ex instanceof Error ? ex.message : String(ex)}`);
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
      notify('success', 'Instantiated into Software Repository', `${pkg.name} v${pkg.version}`);
    } catch (ex) {
      notify('error', 'Instantiate failed', ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    return templates.filter((t) => {
      if (kindFilter !== 'all' && t.kind !== kindFilter) return false;
      if (!q) return true;
      return (
        t.slug.toLowerCase().includes(q) ||
        t.name.toLowerCase().includes(q) ||
        (t.category || '').toLowerCase().includes(q)
      );
    });
  }, [templates, kindFilter, search]);

  const activeObj = templates.find((t) => t.slug === selectedSlug);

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
            New YAML Template
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadTemplates()}>
            Refresh
          </Button>
        </div>
      </div>

      <div className="rmm-grid-split">
        <Tile>
          <Stack gap={3}>
            <div className="rmm-row">
              <div style={{ flex: 1 }}>
                <Search
                  id="studio-search"
                  size="sm"
                  labelText="Search templates"
                  placeholder="Filter templates…"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </div>
              <Select
                id="studio-kind"
                labelText=""
                hideLabel
                size="sm"
                value={kindFilter}
                onChange={(e) => setKindFilter(e.target.value)}
              >
                <SelectItem value="all" text="All Kinds" />
                <SelectItem value="package" text="Packages" />
                <SelectItem value="installer" text="Base Installers" />
              </Select>
            </div>

            <div style={{ maxHeight: '62vh', overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: '0.5rem' }}>
              {filtered.map((t) => (
                <button
                  key={t.slug}
                  type="button"
                  onClick={() => void selectTemplate(t.slug)}
                  style={{
                    textAlign: 'left',
                    padding: '0.65rem 0.75rem',
                    border:
                      selectedSlug === t.slug
                        ? '1px solid var(--cds-interactive)'
                        : '1px solid var(--cds-border-subtle-01)',
                    background:
                      selectedSlug === t.slug ? 'var(--cds-layer-selected-01)' : 'var(--cds-layer-02)',
                    color: 'var(--cds-text-primary)',
                    cursor: 'pointer',
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '0.5rem' }}>
                    <strong>{t.name}</strong>
                    <Tag size="sm" type={t.builtin ? 'cool-gray' : 'purple'}>
                      {t.builtin ? 'Built-in' : 'Custom'}
                    </Tag>
                  </div>
                  <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginTop: '0.2rem' }}>
                    {t.slug} {t.extends ? `← ${t.extends}` : ''} · {t.kind}
                  </div>
                </button>
              ))}
            </div>
          </Stack>
        </Tile>

        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '0.5rem' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                {isNew ? 'New Custom Template' : selectedSlug || 'YAML Editor'}
              </h2>
              <div className="rmm-row">
                <Button kind="secondary" size="sm" renderIcon={Checkmark} onClick={() => void handlePreview()}>
                  Validate
                </Button>
                <Button
                  kind="primary"
                  size="sm"
                  renderIcon={Save}
                  disabled={busy || Boolean(activeObj?.read_only && !isNew) || yamlDiags.some((d) => d.severity === 'error')}
                  onClick={() => void handleSave()}
                >
                  Save
                </Button>
                {!isNew && selectedSlug && activeObj?.kind === 'package' && (
                  <>
                    <Button kind="tertiary" size="sm" renderIcon={Renew} disabled={busy} onClick={() => void handleCheckUpstream()}>
                      Check Upstream
                    </Button>
                    <Button kind="tertiary" size="sm" renderIcon={Play} disabled={busy} onClick={() => void handleInstantiate()}>
                      Instantiate
                    </Button>
                  </>
                )}
                {!isNew && selectedSlug && !activeObj?.read_only && (
                  <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} onClick={() => void handleDelete()}>
                    Delete
                  </Button>
                )}
              </div>
            </div>

            {activeObj?.read_only && !isNew && (
              <InlineNotification
                kind="info"
                lowContrast
                hideCloseButton
                title="Built-in template (read-only)"
                subtitle="Click 'New YAML Template' to extend or override with your own custom slug."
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
              <InlineNotification kind="info" lowContrast hideCloseButton title="Upstream Resolution" subtitle={upstreamInfo} />
            )}

            {preview && (
              <Tile style={{ background: 'var(--cds-layer-02)' }}>
                <div style={{ fontSize: '0.8125rem', lineHeight: 1.6 }}>
                  <div><strong>Resolved Chain:</strong> <span className="rmm-mono">{(preview.inheritance_chain || [preview.slug]).join(' → ')}</span></div>
                  <div><strong>Installer Type:</strong> <span className="rmm-mono">{preview.installer_type}</span></div>
                  <div><strong>Silent Args:</strong> <span className="rmm-mono">{(preview.silent_args || []).join(' ') || '(none)'}</span></div>
                </div>
              </Tile>
            )}
          </Stack>
        </Tile>
      </div>
    </div>
  );
}
