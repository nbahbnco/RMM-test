import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Modal,
  Search,
  Select,
  SelectItem,
  Stack,
  Tab,
  TabList,
  TabPanel,
  TabPanels,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableHeader,
  TableRow,
  Tabs,
  Tag,
  TextArea,
  TextInput,
  Tile,
} from '@carbon/react';
import { CloudUpload, Code, Play, Renew, Save, TrashCan } from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface AdmxTemplateSummary {
  slug: string;
  name: string;
  description?: string;
  vendor?: string;
  group?: string;
  read_only: boolean;
  policy_count: number;
}

interface AdmxElement {
  id: string;
  type: string;
  label: string;
  default_value?: string;
  options?: { index: number; label: string }[];
}

interface AdmxPolicy {
  name: string;
  class: string;
  display_name: string;
  explain_text?: string;
  category_path?: string;
  key: string;
  elements?: AdmxElement[];
}

interface AdmxTemplateDetail extends AdmxTemplateSummary {
  policies: AdmxPolicy[];
}

// windows-security-baseline stays embedded as the internal compile backend for
// the Security Baselines section (CompileBaseline resolves it directly), but it
// is not listed in the ADMX template browser: Windows hardening is configured
// there, and anyone wanting Microsoft's official bundle can upload it from
// Microsoft as a custom template.
const HIDDEN_TEMPLATE_SLUGS = new Set(['windows-security-baseline']);

interface PolicySelection {
  template_slug: string;
  policy_name: string;
  scope?: string;
  state: 'enabled' | 'disabled' | 'not_configured';
  elements?: Record<string, unknown>;
}

interface SavedPolicy {
  id: string;
  name: string;
  description: string;
  admx_selections?: PolicySelection[];
  compiled_ops?: unknown[];
  updated_at: string;
}

interface RegDeployment {
  id: string;
  agent_hostname?: string;
  label: string;
  status: string;
  applied_count: number;
  failed_count: number;
  last_error?: string;
  updated_at: string;
}

export function AdmxTemplatesView() {
  const { agents, orgs, groups, selectedAgentIds, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [templates, setTemplates] = useState<AdmxTemplateSummary[]>([]);
  const [activeSlug, setActiveSlug] = useState('');
  const [detail, setDetail] = useState<AdmxTemplateDetail | null>(null);
  const [policySearch, setPolicySearch] = useState('');
  const [groupFilter, setGroupFilter] = useState<'all' | 'browser' | 'windows' | 'custom'>('all');
  const [selections, setSelections] = useState<Record<string, PolicySelection>>({});
  const [savedPolicies, setSavedPolicies] = useState<SavedPolicy[]>([]);
  const [deployments, setDeployments] = useState<RegDeployment[]>([]);

  const [policyName, setPolicyName] = useState('');
  const [targetMode, setTargetMode] = useState<'selected' | 'org' | 'group'>('selected');
  const [targetOrgId, setTargetOrgId] = useState('');
  const [targetGroupId, setTargetGroupId] = useState('');
  const [previewReg, setPreviewReg] = useState('');
  const [busy, setBusy] = useState(false);

  // Upload ADMX modal
  const [uploadOpen, setUploadOpen] = useState(false);
  const [upSlug, setUpSlug] = useState('');
  const [upName, setUpName] = useState('');
  const [upVendor, setUpVendor] = useState('Custom');
  const [upAdmx, setUpAdmx] = useState('');
  const [upAdml, setUpAdml] = useState('');

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const [tmpls, pols, deps] = await Promise.all([
        apiJSON<AdmxTemplateSummary[]>('/api/v1/admx/templates').catch(() => []),
        apiJSON<SavedPolicy[]>('/api/v1/registry/policies?module=admx').catch(() => []),
        apiJSON<RegDeployment[]>('/api/v1/registry/deployments?module=admx').catch(() => []),
      ]);
      const visible = (tmpls || []).filter((x) => !HIDDEN_TEMPLATE_SLUGS.has(x.slug));
      setTemplates(visible);
      setSavedPolicies(pols || []);
      setDeployments(deps || []);
      if (!activeSlug && visible.length > 0) {
        setActiveSlug(visible[0].slug);
      }
    } finally {
      setBusy(false);
    }
  }, [activeSlug]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  useEffect(() => {
    if (!activeSlug) return;
    void apiJSON<AdmxTemplateDetail>(`/api/v1/admx/templates/${encodeURIComponent(activeSlug)}`)
      .then(setDetail)
      .catch(() => setDetail(null));
  }, [activeSlug]);

  const activeSelections = useMemo(
    () => Object.values(selections).filter((s) => s.state !== 'not_configured'),
    [selections],
  );

  const setPolicyState = (pol: AdmxPolicy, state: 'enabled' | 'disabled' | 'not_configured') => {
    const key = `${activeSlug}::${pol.name}`;
    setSelections((prev) => {
      if (state === 'not_configured') {
        const next = { ...prev };
        delete next[key];
        return next;
      }
      const existing = prev[key];
      return {
        ...prev,
        [key]: {
          template_slug: activeSlug,
          policy_name: pol.name,
          scope: pol.class === 'User' ? 'User' : 'Machine',
          state,
          elements: existing?.elements || {},
        },
      };
    });
  };

  const setElementValue = (pol: AdmxPolicy, elemId: string, val: unknown) => {
    const key = `${activeSlug}::${pol.name}`;
    setSelections((prev) => {
      const existing = prev[key] || {
        template_slug: activeSlug,
        policy_name: pol.name,
        scope: pol.class === 'User' ? 'User' : 'Machine',
        state: 'enabled' as const,
        elements: {},
      };
      return {
        ...prev,
        [key]: {
          ...existing,
          elements: { ...(existing.elements || {}), [elemId]: val },
        },
      };
    });
  };

  const handlePreview = async () => {
    if (activeSelections.length === 0) return notify('warning', t('admx.notify.select_policy'));
    try {
      const res = await apiJSON<{ count: number; reg_file: string }>('/api/v1/registry/preview', {
        method: 'POST',
        body: JSON.stringify({ module: 'admx', admx_selections: activeSelections }),
      });
      setPreviewReg(res.reg_file || '');
      notify('success', t('admx.notify.compiled'), `${res.count} registry operation(s)`);
    } catch (ex) {
      notify('error', t('admx.notify.compile_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleSavePolicy = async () => {
    if (!policyName.trim() || activeSelections.length === 0) {
      return notify('warning', t('admx.notify.name_and_setting'));
    }
    try {
      await apiJSON('/api/v1/registry/policies', {
        method: 'POST',
        body: JSON.stringify({
          module: 'admx',
          name: policyName.trim(),
          admx_selections: activeSelections,
        }),
      });
      notify('success', t('admx.notify.saved'), policyName);
      await loadAll();
    } catch (ex) {
      notify('error', t('admx.notify.save_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeploy = async (policyId?: string) => {
    const payload: Record<string, unknown> = { module: 'admx' };
    if (policyId) {
      payload.policy_id = policyId;
    } else {
      if (activeSelections.length === 0) return notify('warning', t('admx.notify.select_setting'));
      payload.label = policyName.trim() || `ADMX Policy (${activeSelections.length} settings)`;
      payload.admx_selections = activeSelections;
    }

    if (targetMode === 'selected') {
      const ids =
        selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online).slice(0, 1).map((a) => a.id);
      if (ids.length === 0) return notify('warning', t('admx.notify.no_endpoints'));
      payload.agent_ids = ids;
    } else if (targetMode === 'org') {
      if (!targetOrgId) return notify('warning', t('admx.notify.select_org'));
      payload.org_ids = [targetOrgId];
    } else {
      if (!targetGroupId) return notify('warning', t('admx.notify.select_group'));
      payload.group_ids = [targetGroupId];
    }

    try {
      const res = await apiJSON<{ jobs: Job[]; deployments: RegDeployment[] }>('/api/v1/registry/deploy', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      notify('success', t('admx.notify.deployed'), `${res.deployments?.length ?? 0} endpoint(s)`);
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
      await loadAll();
    } catch (ex) {
      notify('error', t('admx.notify.deploy_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleUploadAdmx = async () => {
    if (!upAdmx.trim()) return notify('warning', t('admx.notify.admx_required'));
    try {
      const res = await apiJSON<AdmxTemplateDetail>('/api/v1/admx/templates', {
        method: 'POST',
        body: JSON.stringify({
          slug: upSlug.trim(),
          name: upName.trim(),
          vendor: upVendor.trim(),
          admx_xml: upAdmx,
          adml_xml: upAdml,
        }),
      });
      notify('success', t('admx.notify.imported'), `${res.name} (${res.policy_count} policies)`);
      setUploadOpen(false);
      setActiveSlug(res.slug);
      await loadAll();
    } catch (ex) {
      notify('error', t('admx.notify.import_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const visibleTemplates = useMemo(() => {
    if (groupFilter === 'all') return templates;
    return templates.filter((x) => (x.group || 'custom') === groupFilter);
  }, [templates, groupFilter]);

  // Only offer filter chips for groups that actually have visible templates.
  const visibleGroups = useMemo(() => {
    const present = new Set(templates.map((x) => x.group || 'custom'));
    return (['browser', 'windows', 'custom'] as const).filter((g) => present.has(g));
  }, [templates]);

  const filteredPolicies = useMemo(() => {
    const list = detail?.policies ?? [];
    const q = policySearch.trim().toLowerCase();
    if (!q) return list;
    return list.filter(
      (p) =>
        p.display_name.toLowerCase().includes(q) ||
        p.name.toLowerCase().includes(q) ||
        (p.category_path || '').toLowerCase().includes(q) ||
        (p.key || '').toLowerCase().includes(q),
    );
  }, [detail, policySearch]);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('admx.title')}</h1>
            <PageHelpLink viewId="admx" />
          </div>
          <p className="rmm-page-subtitle">{t('admx.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="secondary" size="md" renderIcon={CloudUpload} onClick={() => setUploadOpen(true)}>
            Import ADMX/ADML
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            Refresh
          </Button>
        </div>
      </div>

      <Tabs>
        <TabList aria-label={t('admx.aria.sections')}>
          <Tab>ADMX Policy Builder ({activeSelections.length} configured)</Tab>
          <Tab>Saved Policies ({savedPolicies.length})</Tab>
          <Tab>Deployments ({deployments.length})</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <Tile style={{ marginBottom: '1rem' }}>
              <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                <TextInput
                  id="admx-pol-name"
                  labelText={t('admx.form.policy_name')}
                  placeholder={t('admx.form.policy_name_ph')}
                  value={policyName}
                  onChange={(e) => setPolicyName(e.target.value)}
                />
                <Select
                  id="admx-target-mode"
                  labelText={t('admx.form.deploy_target')}
                  value={targetMode}
                  onChange={(e) => setTargetMode(e.target.value as 'selected' | 'org' | 'group')}
                >
                  <SelectItem value="selected" text={selectedAgentIds.length > 0 ? `Selected (${selectedAgentIds.length})` : 'First Online'} />
                  <SelectItem value="org" text="Organization" />
                  <SelectItem value="group" text="Computer Group" />
                </Select>
                {targetMode === 'org' && (
                  <Select id="admx-org" labelText={t('common.organization')} value={targetOrgId} onChange={(e) => setTargetOrgId(e.target.value)}>
                    <SelectItem value="" text="Choose…" />
                    {orgs.map((o) => <SelectItem key={o.id} value={o.id} text={o.name} />)}
                  </Select>
                )}
                {targetMode === 'group' && (
                  <Select id="admx-grp" labelText={t('common.group')} value={targetGroupId} onChange={(e) => setTargetGroupId(e.target.value)}>
                    <SelectItem value="" text="Choose…" />
                    {groups.map((g) => <SelectItem key={g.id} value={g.id} text={g.name} />)}
                  </Select>
                )}
                <Button kind="secondary" size="md" renderIcon={Code} onClick={() => void handlePreview()}>
                  Preview .reg
                </Button>
                <Button kind="tertiary" size="md" renderIcon={Save} onClick={() => void handleSavePolicy()}>
                  Save Policy
                </Button>
                <Button kind="primary" size="md" renderIcon={Play} onClick={() => void handleDeploy()}>
                  Deploy ({activeSelections.length})
                </Button>
              </div>
            </Tile>

            <div className="rmm-grid-split">
              <Tile>
                <h3 className="rmm-section-title">{t('admx.templates_title')} ({visibleTemplates.length})</h3>
                <div style={{ display: 'flex', gap: '0.25rem', marginBottom: '0.5rem', flexWrap: 'wrap' }}>
                  {(['all', ...visibleGroups] as readonly ('all' | 'browser' | 'windows' | 'custom')[]).map((g) => (
                    <Button
                      key={g}
                      kind="ghost"
                      size="sm"
                      style={
                        groupFilter === g
                          ? { background: 'var(--cds-layer-selected-01)', color: 'var(--cds-text-primary)' }
                          : undefined
                      }
                      onClick={() => setGroupFilter(g)}
                    >
                      {g === 'all'
                        ? t('admx.filter.all')
                        : g === 'browser'
                          ? t('admx.filter.browser')
                          : g === 'windows'
                            ? t('admx.filter.windows')
                            : t('admx.filter.custom')}
                    </Button>
                  ))}
                </div>
                <Stack gap={2}>
                  {visibleTemplates.map((tpl) => {
                    const tag =
                      tpl.slug === 'common-browser-baseline'
                        ? { type: 'purple' as const, label: t('admx.tag.global') }
                        : tpl.group === 'browser'
                          ? { type: 'blue' as const, label: t('admx.tag.browser') }
                          : tpl.group === 'windows'
                            ? { type: 'teal' as const, label: t('admx.tag.windows') }
                            : { type: 'gray' as const, label: t('admx.tag.custom') };
                    return (
                      <button
                        key={tpl.slug}
                        type="button"
                        onClick={() => setActiveSlug(tpl.slug)}
                        style={{
                          textAlign: 'left',
                          padding: '0.65rem 0.75rem',
                          border: activeSlug === tpl.slug ? '1px solid var(--cds-interactive)' : '1px solid var(--cds-border-subtle-01)',
                          background: activeSlug === tpl.slug ? 'var(--cds-layer-selected-01)' : 'var(--cds-layer-02)',
                          color: 'var(--cds-text-primary)',
                          cursor: 'pointer',
                        }}
                      >
                        <div style={{ display: 'flex', justifyContent: 'space-between', gap: '0.5rem' }}>
                          <strong>{tpl.name}</strong>
                          <span style={{ display: 'inline-flex', gap: '0.25rem' }}>
                            <Tag size="sm" type={tag.type}>{tag.label}</Tag>
                            <Tag size="sm" type="blue">{tpl.policy_count}</Tag>
                          </span>
                        </div>
                        <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                          {tpl.vendor || 'Built-in'} · {tpl.slug}
                        </div>
                      </button>
                    );
                  })}
                </Stack>
              </Tile>

              <Tile>
                <Search
                  id="admx-pol-search"
                  size="sm"
                  labelText={t('admx.filter.policies')}
                  placeholder={t('admx.filter.policies_ph')}
                  value={policySearch}
                  onChange={(e) => setPolicySearch(e.target.value)}
                  style={{ marginBottom: '0.75rem' }}
                />
                <div style={{ maxHeight: '58vh', overflowY: 'auto', display: 'flex', flexDirection: 'column', gap: '0.75rem' }}>
                  {filteredPolicies.map((pol) => {
                    const key = `${activeSlug}::${pol.name}`;
                    const cur = selections[key];
                    const st = cur?.state || 'not_configured';
                    return (
                      <div
                        key={pol.name}
                        style={{
                          padding: '0.75rem',
                          border: st !== 'not_configured' ? '1px solid var(--cds-interactive)' : '1px solid var(--cds-border-subtle-01)',
                          background: 'var(--cds-layer-02)',
                        }}
                      >
                        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '0.75rem' }}>
                          <div style={{ flex: 1, minWidth: 0 }}>
                            <strong>{pol.display_name}</strong>
                            <div className="rmm-mono" style={{ fontSize: '0.7rem', color: 'var(--cds-text-secondary)', wordBreak: 'break-all', lineHeight: 1.5 }}>
                              {pol.category_path || pol.class} · {pol.key}
                            </div>
                            {pol.explain_text && (
                              <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginTop: '0.25rem' }}>
                                {pol.explain_text.slice(0, 220)}
                              </div>
                            )}
                          </div>
                          <div style={{ flexShrink: 0, width: '11rem' }}>
                            <Select
                              id={`pol-${pol.name}`}
                              labelText=""
                              hideLabel
                              size="sm"
                              style={{ width: '100%' }}
                              value={st}
                              onChange={(e) =>
                                setPolicyState(pol, e.target.value as 'enabled' | 'disabled' | 'not_configured')
                              }
                            >
                              <SelectItem value="not_configured" text="Not Configured" />
                              <SelectItem value="enabled" text="Enabled" />
                              <SelectItem value="disabled" text="Disabled" />
                            </Select>
                          </div>
                        </div>

                        {st === 'enabled' && (pol.elements || []).length > 0 && (
                          <div style={{ marginTop: '0.75rem', display: 'flex', flexDirection: 'column', gap: '0.5rem' }}>
                            {(pol.elements || []).map((el) => (
                              <TextInput
                                key={el.id}
                                id={`el-${pol.name}-${el.id}`}
                                size="sm"
                                labelText={`${el.label || el.id} (${el.type})`}
                                value={String(cur?.elements?.[el.id] ?? el.default_value ?? '')}
                                onChange={(e) => setElementValue(pol, el.id, e.target.value)}
                              />
                            ))}
                          </div>
                        )}
                      </div>
                    );
                  })}
                </div>
              </Tile>
            </div>

            {previewReg && (
              <Tile style={{ marginTop: '1rem' }}>
                <h3 className="rmm-section-title">{t('admx.preview.title')}</h3>
                <pre className="rmm-drawer-pre" style={{ background: '#161616', padding: '0.75rem' }}>
                  {previewReg}
                </pre>
              </Tile>
            )}
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('admx.saved.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.name')}</TableHeader>
                    <TableHeader>{t('admx.tab.settings')}</TableHeader>
                    <TableHeader>{t('common.updated')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {savedPolicies.length === 0 ? (
                    <TableRow><TableCell colSpan={4}>{t('admx.empty.saved')}</TableCell></TableRow>
                  ) : (
                    savedPolicies.map((p) => (
                      <TableRow key={p.id}>
                        <TableCell><strong>{p.name}</strong></TableCell>
                        <TableCell className="rmm-mono">{p.admx_selections?.length ?? 0} policies · {p.compiled_ops?.length ?? 0} reg ops</TableCell>
                        <TableCell>{formatRelativeTime(p.updated_at)}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="primary" size="sm" renderIcon={Play} onClick={() => void handleDeploy(p.id)}>
                              Deploy
                            </Button>
                            <Button
                              kind="danger--ghost"
                              size="sm"
                              renderIcon={TrashCan}
                              onClick={async () => {
                                await apiJSON(`/api/v1/registry/policies/${encodeURIComponent(p.id)}`, { method: 'DELETE' });
                                await loadAll();
                              }}
                            >
                              Delete
                            </Button>
                          </div>
                        </TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('admx.deploy.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.endpoint')}</TableHeader>
                    <TableHeader>{t('common.label')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('admx.col.applied_failed')}</TableHeader>
                    <TableHeader>{t('common.updated')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {deployments.length === 0 ? (
                    <TableRow><TableCell colSpan={5}>{t('admx.empty.deployments')}</TableCell></TableRow>
                  ) : (
                    deployments.map((d) => (
                      <TableRow key={d.id}>
                        <TableCell>{d.agent_hostname || d.id.slice(0, 8)}</TableCell>
                        <TableCell>{d.label}</TableCell>
                        <TableCell>
                          <Tag size="sm" type={d.status === 'applied' ? 'green' : d.status === 'failed' ? 'red' : 'blue'}>
                            {d.status}
                          </Tag>
                        </TableCell>
                        <TableCell className="rmm-mono">{d.applied_count} / {d.failed_count}</TableCell>
                        <TableCell>{formatRelativeTime(d.updated_at)}</TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <Modal
        open={uploadOpen}
        modalHeading="Import Custom ADMX / ADML Template"
        primaryButtonText="Import"
        secondaryButtonText="Cancel"
        onRequestClose={() => setUploadOpen(false)}
        onRequestSubmit={() => void handleUploadAdmx()}
      >
        <Stack gap={4}>
          <div className="rmm-grid-2">
            <TextInput id="up-admx-slug" labelText={t('common.slug')} value={upSlug} onChange={(e) => setUpSlug(e.target.value)} />
            <TextInput id="up-admx-name" labelText={t('common.display_name')} value={upName} onChange={(e) => setUpName(e.target.value)} />
          </div>
          <TextInput id="up-admx-vendor" labelText={t('admx.col.vendor')} value={upVendor} onChange={(e) => setUpVendor(e.target.value)} />
          <TextArea id="up-admx-xml" labelText="ADMX XML" rows={6} value={upAdmx} onChange={(e) => setUpAdmx(e.target.value)} />
          <TextArea id="up-adml-xml" labelText={t('admx.import.adml')} rows={4} value={upAdml} onChange={(e) => setUpAdml(e.target.value)} />
        </Stack>
      </Modal>
    </div>
  );
}
