import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Checkbox,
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
  TextInput,
  Tile,
  Toggle,
} from '@carbon/react';
import { Code, Play, Renew, Save, TrashCan } from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface BaselineRole {
  id: string;
  name: string;
  badge: string;
  summary: string;
  recommended_for: string;
  default_pillars: string[];
  default_exceptions: Record<string, boolean>;
}

interface BaselinePillar {
  id: string;
  name: string;
  impact: string;
  impact_label: string;
  summary: string;
  highlights: string[];
  controls: { title: string; detail: string }[];
}

interface BaselineException {
  id: string;
  label: string;
  short_impact: string;
  description: string;
  pillar_id: string;
}

interface BaselineCatalog {
  roles: BaselineRole[];
  pillars: BaselinePillar[];
  exceptions: BaselineException[];
}

interface BaselineCompileResult {
  role_name: string;
  enabled_pillar_count: number;
  active_exception_count: number;
  policy_count: number;
  operation_count: number;
  admx_selections: unknown[];
  operations: unknown[];
  reg_file: string;
}

interface SavedPolicy {
  id: string;
  name: string;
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
  updated_at: string;
}

export function SecurityBaselinesView() {
  const { agents, orgs, groups, selectedAgentIds, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [catalog, setCatalog] = useState<BaselineCatalog | null>(null);
  const [roleId, setRoleId] = useState('');
  const [enabledPillars, setEnabledPillars] = useState<string[]>([]);
  const [exceptions, setExceptions] = useState<Record<string, boolean>>({});
  const [compiled, setCompiled] = useState<BaselineCompileResult | null>(null);

  const [policyName, setPolicyName] = useState('');
  const [targetMode, setTargetMode] = useState<'selected' | 'org' | 'group'>('selected');
  const [targetOrgId, setTargetOrgId] = useState('');
  const [targetGroupId, setTargetGroupId] = useState('');

  const [savedPolicies, setSavedPolicies] = useState<SavedPolicy[]>([]);
  const [deployments, setDeployments] = useState<RegDeployment[]>([]);
  const [busy, setBusy] = useState(false);

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const [cat, pols, deps] = await Promise.all([
        apiJSON<BaselineCatalog>('/api/v1/baselines/catalog').catch(() => null),
        apiJSON<SavedPolicy[]>('/api/v1/registry/policies?module=baseline').catch(() => []),
        apiJSON<RegDeployment[]>('/api/v1/registry/deployments?module=baseline').catch(() => []),
      ]);
      if (cat) {
        setCatalog(cat);
        if (!roleId && cat.roles.length > 0) {
          const r = cat.roles[0];
          setRoleId(r.id);
          setEnabledPillars(r.default_pillars || []);
          setExceptions(r.default_exceptions || {});
          setPolicyName(`${r.name} Hardening Baseline`);
        }
      }
      setSavedPolicies(pols || []);
      setDeployments(deps || []);
    } finally {
      setBusy(false);
    }
  }, [roleId]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const applyRole = (r: BaselineRole) => {
    setRoleId(r.id);
    setEnabledPillars(r.default_pillars || []);
    setExceptions(r.default_exceptions || {});
    setPolicyName(`${r.name} Hardening Baseline`);
    setCompiled(null);
  };

  const togglePillar = (id: string, checked: boolean) => {
    setEnabledPillars((prev) => (checked ? Array.from(new Set([...prev, id])) : prev.filter((x) => x !== id)));
  };

  const compileBaseline = async (): Promise<BaselineCompileResult | null> => {
    if (!roleId) return null;
    try {
      const res = await apiJSON<BaselineCompileResult>('/api/v1/baselines/compile', {
        method: 'POST',
        body: JSON.stringify({ role_id: roleId, enabled_pillars: enabledPillars, exceptions }),
      });
      setCompiled(res);
      notify('success', t('baselines.notify.compiled'), `${res.policy_count} policies → ${res.operation_count} registry ops`);
      return res;
    } catch (ex) {
      notify('error', t('baselines.notify.compile_failed'), ex instanceof Error ? ex.message : String(ex));
      return null;
    }
  };

  const handleSave = async () => {
    const res = compiled || (await compileBaseline());
    if (!res) return;
    try {
      await apiJSON('/api/v1/registry/policies', {
        method: 'POST',
        body: JSON.stringify({
          module: 'baseline',
          name: policyName.trim() || `${res.role_name} Baseline`,
          config_json: { role_id: roleId, enabled_pillars: enabledPillars, exceptions },
          admx_selections: res.admx_selections,
        }),
      });
      notify('success', t('baselines.notify.saved'), policyName);
      await loadAll();
    } catch (ex) {
      notify('error', t('baselines.notify.save_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeploy = async (policyId?: string) => {
    const payload: Record<string, unknown> = { module: 'baseline' };
    if (policyId) {
      payload.policy_id = policyId;
    } else {
      const res = compiled || (await compileBaseline());
      if (!res) return;
      payload.label = policyName.trim() || `${res.role_name} Baseline`;
      payload.admx_selections = res.admx_selections;
    }

    if (targetMode === 'selected') {
      const ids =
        selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online).slice(0, 1).map((a) => a.id);
      if (ids.length === 0) return notify('warning', t('baselines.notify.no_endpoints'));
      payload.agent_ids = ids;
    } else if (targetMode === 'org') {
      if (!targetOrgId) return notify('warning', t('baselines.notify.select_org'));
      payload.org_ids = [targetOrgId];
    } else {
      if (!targetGroupId) return notify('warning', t('baselines.notify.select_group'));
      payload.group_ids = [targetGroupId];
    }

    try {
      const res = await apiJSON<{ jobs: Job[]; deployments: RegDeployment[] }>('/api/v1/registry/deploy', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      notify('success', t('baselines.notify.deployed'), `${res.deployments?.length ?? 0} endpoint(s)`);
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
      await loadAll();
    } catch (ex) {
      notify('error', t('baselines.notify.deploy_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('baselines.title')}</h1>
            <PageHelpLink viewId="baselines" />
          </div>
          <p className="rmm-page-subtitle">{t('baselines.subtitle')}</p>
        </div>
        <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
          Refresh
        </Button>
      </div>

      <Tabs>
        <TabList aria-label={t('baselines.aria.tabs')}>
          <Tab>{t('baselines.configurator.title')}</Tab>
          <Tab>Saved Baselines ({savedPolicies.length})</Tab>
          <Tab>Deployments ({deployments.length})</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <Stack gap={5}>
              <Tile>
                <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                  <div style={{ flex: 1, minWidth: '220px' }}>
                    <TextInput id="bl-name" labelText={t('baselines.form.policy_name')} value={policyName} onChange={(e) => setPolicyName(e.target.value)} />
                  </div>
                  <Select id="bl-tmode" labelText={t('common.target_scope')} value={targetMode} onChange={(e) => setTargetMode(e.target.value as 'selected' | 'org' | 'group')}>
                    <SelectItem value="selected" text={selectedAgentIds.length > 0 ? `Selected (${selectedAgentIds.length})` : 'First Online'} />
                    <SelectItem value="org" text="Organization" />
                    <SelectItem value="group" text="Computer Group" />
                  </Select>
                  {targetMode === 'org' && (
                    <Select id="bl-org" labelText={t('common.org')} value={targetOrgId} onChange={(e) => setTargetOrgId(e.target.value)}>
                      <SelectItem value="" text="Choose…" />
                      {orgs.map((o) => <SelectItem key={o.id} value={o.id} text={o.name} />)}
                    </Select>
                  )}
                  {targetMode === 'group' && (
                    <Select id="bl-grp" labelText={t('common.group')} value={targetGroupId} onChange={(e) => setTargetGroupId(e.target.value)}>
                      <SelectItem value="" text="Choose…" />
                      {groups.map((g) => <SelectItem key={g.id} value={g.id} text={g.name} />)}
                    </Select>
                  )}
                  <Button kind="secondary" size="md" renderIcon={Code} onClick={() => void compileBaseline()}>{t('baselines.action.compile')}</Button>
                  <Button kind="tertiary" size="md" renderIcon={Save} onClick={() => void handleSave()}>{t('common.save')}</Button>
                  <Button kind="primary" size="md" renderIcon={Play} onClick={() => void handleDeploy()}>{t('common.deploy')}</Button>
                </div>
              </Tile>

              <div>
                <h3 className="rmm-section-title">1. Target Role Profile</h3>
                <div className="rmm-kpi-grid">
                  {(catalog?.roles || []).map((r) => (
                    <Tile
                      key={r.id}
                      onClick={() => applyRole(r)}
                      style={{
                        cursor: 'pointer',
                        border: roleId === r.id ? '2px solid var(--cds-interactive)' : '1px solid var(--cds-border-subtle-01)',
                      }}
                    >
                      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                        <strong>{r.name}</strong>
                        <Tag size="sm" type="blue">{r.badge}</Tag>
                      </div>
                      <div style={{ fontSize: '0.8125rem', color: 'var(--cds-text-secondary)', marginTop: '0.5rem' }}>
                        {r.summary}
                      </div>
                    </Tile>
                  ))}
                </div>
              </div>

              <div className="rmm-grid-2">
                <Tile>
                  <h3 className="rmm-section-title">2. Hardening Pillars ({enabledPillars.length})</h3>
                  <Stack gap={3}>
                    {(catalog?.pillars || []).map((p) => {
                      const active = enabledPillars.includes(p.id);
                      return (
                        <div key={p.id} style={{ padding: '0.5rem', border: '1px solid var(--cds-border-subtle-01)' }}>
                          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                            <Checkbox
                              id={`pillar-${p.id}`}
                              labelText={`${p.name} (${p.controls.length} controls)`}
                              checked={active}
                              onChange={(_, { checked }) => togglePillar(p.id, checked)}
                            />
                            <Tag size="sm" type={p.impact === 'strict' ? 'red' : p.impact === 'balanced' ? 'blue' : 'green'}>
                              {p.impact_label || p.impact}
                            </Tag>
                          </div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginLeft: '1.5rem' }}>
                            {p.summary}
                          </div>
                        </div>
                      );
                    })}
                  </Stack>
                </Tile>

                <Tile>
                  <h3 className="rmm-section-title">3. Compatibility Exceptions</h3>
                  <Stack gap={3}>
                    {(catalog?.exceptions || []).map((ex) => (
                      <div key={ex.id} style={{ padding: '0.5rem', border: '1px solid var(--cds-border-subtle-01)' }}>
                        <Toggle
                          id={`exc-${ex.id}`}
                          size="sm"
                          labelText={ex.label}
                          toggled={Boolean(exceptions[ex.id])}
                          onToggle={(v) => setExceptions((prev) => ({ ...prev, [ex.id]: v }))}
                        />
                        <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginTop: '0.25rem' }}>
                          {ex.description}
                        </div>
                      </div>
                    ))}
                  </Stack>
                </Tile>
              </div>

              {compiled && (
                <Tile>
                  <h3 className="rmm-section-title">
                    Compiled Preview ({compiled.policy_count} policies · {compiled.operation_count} registry ops)
                  </h3>
                  <pre className="rmm-drawer-pre" style={{ background: '#161616', padding: '0.75rem' }}>
                    {compiled.reg_file}
                  </pre>
                </Tile>
              )}
            </Stack>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('baselines.saved.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.name')}</TableHeader>
                    <TableHeader>{t('baselines.col.compiled_ops')}</TableHeader>
                    <TableHeader>{t('common.updated')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {savedPolicies.length === 0 ? (
                    <TableRow><TableCell colSpan={4}>{t('baselines.empty.saved')}</TableCell></TableRow>
                  ) : (
                    savedPolicies.map((p) => (
                      <TableRow key={p.id}>
                        <TableCell><strong>{p.name}</strong></TableCell>
                        <TableCell className="rmm-mono">{p.compiled_ops?.length ?? 0}</TableCell>
                        <TableCell>{formatRelativeTime(p.updated_at)}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="primary" size="sm" renderIcon={Play} onClick={() => void handleDeploy(p.id)}>{t('common.deploy')}</Button>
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
            <TableContainer title={t('baselines.deploy.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.endpoint')}</TableHeader>
                    <TableHeader>{t('baselines.col.baseline')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('baselines.col.applied_failed')}</TableHeader>
                    <TableHeader>{t('common.updated')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {deployments.length === 0 ? (
                    <TableRow><TableCell colSpan={5}>{t('baselines.empty.deployments')}</TableCell></TableRow>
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
    </div>
  );
}
