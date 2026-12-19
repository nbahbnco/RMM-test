import { useCallback, useEffect, useMemo, useState } from 'react';
import {
  Button,
  Checkbox,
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
  TextInput,
  Tile,
} from '@carbon/react';
import { Add, CloudUpload, Play, Renew, TrashCan, Upgrade } from '@carbon/icons-react';
import { apiJSON, formatBytes, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface PackageParam {
  key: string;
  label: string;
  description?: string;
  default?: string;
  required?: boolean;
  options?: string[];
}

interface PackageRec {
  id: string;
  template_slug?: string;
  name: string;
  version: string;
  version_mode: string;
  upstream_latest_version?: string;
  update_available: boolean;
  installer_type: string;
  filename: string;
  size_bytes: number;
  sha256: string;
  parameters?: PackageParam[];
  winget_id?: string;
  created_at: string;
}

interface AgentDeployment {
  id: string;
  agent_id: string;
  agent_hostname?: string;
  agent_online: boolean;
  package_id: string;
  package_name?: string;
  package_version?: string;
  target_version?: string;
  installed_version?: string;
  status: string;
  attempts: number;
  max_attempts: number;
  last_error?: string;
  reboot_required: boolean;
  updated_at: string;
}

interface CatalogTemplate {
  slug: string;
  kind: string;
  name: string;
  version?: string;
  category?: string;
  description?: string;
  installer_type: string;
}

export function SoftwareDeploymentsView() {
  const { agents, orgs, groups, selectedAgentIds, openJobInDrawer, notify } = useConsole();
  const { t } = useI18n();

  const [packages, setPackages] = useState<PackageRec[]>([]);
  const [deployments, setDeployments] = useState<AgentDeployment[]>([]);
  const [templates, setTemplates] = useState<CatalogTemplate[]>([]);
  const [busy, setBusy] = useState(false);
  const [pkgSearch, setPkgSearch] = useState('');
  const [depStatusFilter, setDepStatusFilter] = useState('all');

  // Deploy modal
  const [deployPkg, setDeployPkg] = useState<PackageRec | null>(null);
  const [targetMode, setTargetMode] = useState<'selected' | 'org' | 'group'>('selected');
  const [targetOrgId, setTargetOrgId] = useState('');
  const [targetGroupId, setTargetGroupId] = useState('');
  const [forceInstall, setForceInstall] = useState(false);
  const [paramValues, setParamValues] = useState<Record<string, string>>({});

  // Custom package upload modal
  const [uploadOpen, setUploadOpen] = useState(false);
  const [upName, setUpName] = useState('');
  const [upVersion, setUpVersion] = useState('1.0.0');
  const [upType, setUpType] = useState('msi');
  const [upWinget, setUpWinget] = useState('');
  const [upArgs, setUpArgs] = useState('/qn /norestart');
  const [upFile, setUpFile] = useState<File | null>(null);

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const dqs = depStatusFilter !== 'all' ? `?status=${encodeURIComponent(depStatusFilter)}` : '';
      const [pkgs, deps, tmpls] = await Promise.all([
        apiJSON<PackageRec[]>('/api/v1/packages').catch(() => []),
        apiJSON<AgentDeployment[]>(`/api/v1/deployments${dqs}`).catch(() => []),
        apiJSON<CatalogTemplate[]>('/api/v1/templates?kind=package').catch(() => []),
      ]);
      setPackages(pkgs || []);
      setDeployments(deps || []);
      setTemplates(tmpls || []);
    } finally {
      setBusy(false);
    }
  }, [depStatusFilter]);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const openDeployModal = (pkg: PackageRec) => {
    setDeployPkg(pkg);
    setForceInstall(false);
    const defaults: Record<string, string> = {};
    for (const p of pkg.parameters || []) {
      defaults[p.key] = p.default || '';
    }
    setParamValues(defaults);
  };

  const handleAssignDeploy = async () => {
    if (!deployPkg) return;
    const payload: Record<string, unknown> = {
      package_id: deployPkg.id,
      params: paramValues,
      force_install: forceInstall,
      max_attempts: 3,
    };
    if (targetMode === 'selected') {
      const ids =
        selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online).slice(0, 1).map((a) => a.id);
      if (ids.length === 0) {
        notify('warning', t('apps.notify.no_endpoints'), 'Select endpoints in Endpoints & Fleet or target an Org/Group.');
        return;
      }
      payload.agent_ids = ids;
    } else if (targetMode === 'org') {
      if (!targetOrgId) return notify('warning', t('apps.notify.select_org'));
      payload.org_ids = [targetOrgId];
    } else {
      if (!targetGroupId) return notify('warning', t('apps.notify.select_group'));
      payload.group_ids = [targetGroupId];
    }

    try {
      const res = await apiJSON<{ deployments: AgentDeployment[]; jobs: Job[] }>('/api/v1/deployments', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      notify(
        'success',
        t('apps.notify.assigned'),
        `${deployPkg.name} queued on ${res.deployments?.length ?? 0} endpoint(s)`,
      );
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
      setDeployPkg(null);
      await loadAll();
    } catch (ex) {
      notify('error', t('apps.notify.deploy_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleCheckUpdates = async () => {
    setBusy(true);
    try {
      const res = await apiJSON<{ checked_count: number; updates_available_count: number }>(
        '/api/v1/packages/check-updates',
        { method: 'POST' },
      );
      notify(
        'info',
        t('apps.notify.upstream_done'),
        `Checked ${res.checked_count} package(s); ${res.updates_available_count} update(s) available.`,
      );
      await loadAll();
    } catch (ex) {
      notify('error', t('apps.notify.upstream_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleUpgradePkg = async (pkg: PackageRec) => {
    setBusy(true);
    try {
      const res = await apiJSON<{ package: PackageRec; deployments: AgentDeployment[] }>(
        `/api/v1/packages/${encodeURIComponent(pkg.id)}/upgrade`,
        { method: 'POST', body: JSON.stringify({ version_mode: 'latest', deploy_to_existing: true }) },
      );
      notify(
        'success',
        `Upgraded ${res.package.name}`,
        `Now v${res.package.version} (${res.deployments?.length ?? 0} deployment(s) updated)`,
      );
      await loadAll();
    } catch (ex) {
      notify('error', t('apps.notify.upgrade_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleInstantiateTemplate = async (slug: string) => {
    setBusy(true);
    try {
      const pkg = await apiJSON<PackageRec>(`/api/v1/templates/${encodeURIComponent(slug)}/instantiate`, {
        method: 'POST',
        body: JSON.stringify({ version_mode: 'latest' }),
      });
      notify('success', t('apps.notify.instantiated'), `${pkg.name} v${pkg.version}`);
      await loadAll();
    } catch (ex) {
      notify('error', t('apps.notify.instantiate_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleCreateCustomPackage = async () => {
    if (!upName.trim()) return notify('warning', t('apps.notify.package_name_required'));
    const fd = new FormData();
    fd.append('name', upName.trim());
    fd.append('version', upVersion.trim() || '1.0.0');
    fd.append('installer_type', upType);
    if (upWinget.trim()) fd.append('winget_id', upWinget.trim());
    const args = upArgs
      .split(/\s+/)
      .map((s) => s.trim())
      .filter(Boolean);
    fd.append('silent_args', JSON.stringify(args));
    if (upFile) fd.append('file', upFile);

    setBusy(true);
    try {
      const pkg = await apiJSON<PackageRec>('/api/v1/packages', { method: 'POST', body: fd });
      notify('success', t('apps.notify.uploaded'), `${pkg.name} v${pkg.version}`);
      setUploadOpen(false);
      setUpName('');
      setUpFile(null);
      await loadAll();
    } catch (ex) {
      notify('error', t('apps.notify.upload_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleRetryDep = async (dep: AgentDeployment) => {
    try {
      const res = await apiJSON<{ job?: Job }>(`/api/v1/deployments/${encodeURIComponent(dep.id)}/retry`, {
        method: 'POST',
        body: JSON.stringify({ force_install: true }),
      });
      notify('success', t('apps.notify.retry_queued'), dep.package_name || dep.id);
      if (res.job) openJobInDrawer(res.job);
      await loadAll();
    } catch (ex) {
      notify('error', t('apps.notify.retry_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeleteDep = async (dep: AgentDeployment) => {
    try {
      await apiJSON(`/api/v1/deployments/${encodeURIComponent(dep.id)}`, { method: 'DELETE' });
      notify('success', t('apps.notify.removed'));
      await loadAll();
    } catch (ex) {
      notify('error', t('apps.notify.delete_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const filteredPackages = useMemo(() => {
    const q = pkgSearch.trim().toLowerCase();
    if (!q) return packages;
    return packages.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        (p.template_slug || '').toLowerCase().includes(q) ||
        p.installer_type.toLowerCase().includes(q),
    );
  }, [packages, pkgSearch]);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('apps.title')}</h1>
            <PageHelpLink viewId="apps" />
          </div>
          <p className="rmm-page-subtitle">{t('apps.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="primary" size="md" renderIcon={CloudUpload} onClick={() => setUploadOpen(true)}>
            Upload Package
          </Button>
          <Button kind="secondary" size="md" renderIcon={Upgrade} disabled={busy} onClick={() => void handleCheckUpdates()}>
            Check Upstream Updates
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            Refresh
          </Button>
        </div>
      </div>

      <Tabs>
        <TabList aria-label={t('apps.aria.sections')}>
          <Tab>Packages ({packages.length})</Tab>
          <Tab>Deployments ({deployments.length})</Tab>
          <Tab>Built-in Catalog ({templates.length})</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <TableContainer title={t('apps.repo.title')}>
              <div style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Search
                  id="pkg-search"
                  size="sm"
                  labelText={t('apps.filter.packages')}
                  placeholder={t('apps.filter.packages_ph')}
                  value={pkgSearch}
                  onChange={(e) => setPkgSearch(e.target.value)}
                />
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.package')}</TableHeader>
                    <TableHeader>{t('common.version')}</TableHeader>
                    <TableHeader>{t('apps.col.type_size')}</TableHeader>
                    <TableHeader>SHA-256</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {filteredPackages.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={5}>
                        No packages in repository yet. Instantiate one from the Built-in Catalog tab or upload a custom MSI/EXE.
                      </TableCell>
                    </TableRow>
                  ) : (
                    filteredPackages.map((p) => (
                      <TableRow key={p.id}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{p.name}</div>
                          <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {p.filename || p.winget_id || p.template_slug || '-'}
                          </div>
                        </TableCell>
                        <TableCell className="rmm-mono">
                          v{p.version}{' '}
                          {p.update_available && (
                            <Tag size="sm" type="purple">
                              Update: v{p.upstream_latest_version}
                            </Tag>
                          )}
                        </TableCell>
                        <TableCell>
                          <Tag size="sm" type="blue">{p.installer_type}</Tag> {formatBytes(p.size_bytes)}
                        </TableCell>
                        <TableCell className="rmm-mono">{p.sha256 ? `${p.sha256.slice(0, 14)}…` : '-'}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="primary" size="sm" renderIcon={Play} onClick={() => openDeployModal(p)}>
                              Deploy
                            </Button>
                            {p.update_available && (
                              <Button kind="tertiary" size="sm" renderIcon={Upgrade} onClick={() => void handleUpgradePkg(p)}>
                                Upgrade
                              </Button>
                            )}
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
            <TableContainer title={t('apps.deploy.title')}>
              <div className="rmm-row" style={{ padding: '0.75rem 1rem', borderBottom: '1px solid var(--cds-border-subtle-01)' }}>
                <Select
                  id="dep-status"
                  labelText={t('apps.filter.status')}
                  size="sm"
                  value={depStatusFilter}
                  onChange={(e) => setDepStatusFilter(e.target.value)}
                >
                  <SelectItem value="all" text="All Deployments" />
                  <SelectItem value="pending" text="Pending" />
                  <SelectItem value="in_progress" text="In Progress" />
                  <SelectItem value="installed" text="Installed" />
                  <SelectItem value="failed" text="Failed" />
                </Select>
              </div>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.endpoint')}</TableHeader>
                    <TableHeader>{t('common.package')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('apps.col.attempts')}</TableHeader>
                    <TableHeader>{t('common.updated')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {deployments.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={6}>{t('apps.empty.deployments')}</TableCell>
                    </TableRow>
                  ) : (
                    deployments.map((d) => (
                      <TableRow key={d.id}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{d.agent_hostname || d.agent_id.slice(0, 8)}</div>
                          <Tag size="sm" type={d.agent_online ? 'green' : 'cool-gray'}>
                            {d.agent_online ? 'Online' : 'Offline'}
                          </Tag>
                        </TableCell>
                        <TableCell>
                          <div>{d.package_name || d.package_id}</div>
                          <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            Target: v{d.target_version || d.package_version || '-'} · Installed: {d.installed_version || '-'}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Tag
                            size="sm"
                            type={
                              d.status === 'installed'
                                ? 'green'
                                : d.status === 'failed'
                                  ? 'red'
                                  : d.status === 'in_progress'
                                    ? 'blue'
                                    : 'warm-gray'
                            }
                          >
                            {d.status}
                          </Tag>
                          {d.last_error && (
                            <div style={{ fontSize: '0.75rem', color: 'var(--cds-support-error)', maxWidth: '280px' }}>
                              {d.last_error}
                            </div>
                          )}
                        </TableCell>
                        <TableCell className="rmm-mono">
                          {d.attempts}/{d.max_attempts}
                        </TableCell>
                        <TableCell>{formatRelativeTime(d.updated_at)}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="ghost" size="sm" renderIcon={Renew} onClick={() => void handleRetryDep(d)}>
                              Retry
                            </Button>
                            <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} onClick={() => void handleDeleteDep(d)}>
                              Remove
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
            <div className="rmm-grid-2">
              {templates.map((t) => (
                <Tile key={t.slug}>
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'flex-start', gap: '0.75rem' }}>
                    <div>
                      <div style={{ fontWeight: 600, fontSize: '1rem' }}>{t.name}</div>
                      <div style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)', marginTop: '0.25rem' }}>
                        {t.description || t.slug}
                      </div>
                      <div className="rmm-row" style={{ marginTop: '0.5rem' }}>
                        <Tag size="sm" type="blue">{t.installer_type}</Tag>
                        {t.category && <Tag size="sm" type="cool-gray">{t.category}</Tag>}
                        {t.version && <span className="rmm-mono" style={{ fontSize: '0.75rem' }}>v{t.version}</span>}
                      </div>
                    </div>
                    <Button
                      kind="tertiary"
                      size="sm"
                      renderIcon={Add}
                      disabled={busy}
                      onClick={() => void handleInstantiateTemplate(t.slug)}
                    >
                      Add to Repo
                    </Button>
                  </div>
                </Tile>
              ))}
            </div>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <Modal
        open={Boolean(deployPkg)}
        modalHeading={`Deploy ${deployPkg?.name || ''}`}
        primaryButtonText="Assign Deployment"
        secondaryButtonText="Cancel"
        onRequestClose={() => setDeployPkg(null)}
        onRequestSubmit={() => void handleAssignDeploy()}
      >
        <Stack gap={4}>
          <Select
            id="dep-target-mode"
            labelText={t('common.target_scope')}
            value={targetMode}
            onChange={(e) => setTargetMode(e.target.value as 'selected' | 'org' | 'group')}
          >
            <SelectItem
              value="selected"
              text={
                selectedAgentIds.length > 0
                  ? `Selected Endpoints (${selectedAgentIds.length})`
                  : 'First Online Endpoint'
              }
            />
            <SelectItem value="org" text="Entire Organization" />
            <SelectItem value="group" text="Global Computer Group" />
          </Select>
          {targetMode === 'org' && (
            <Select id="dep-org" labelText={t('common.organization')} value={targetOrgId} onChange={(e) => setTargetOrgId(e.target.value)}>
              <SelectItem value="" text="Choose organization…" />
              {orgs.map((o) => (
                <SelectItem key={o.id} value={o.id} text={o.name} />
              ))}
            </Select>
          )}
          {targetMode === 'group' && (
            <Select id="dep-grp" labelText={t('apps.filter.computer_group')} value={targetGroupId} onChange={(e) => setTargetGroupId(e.target.value)}>
              <SelectItem value="" text="Choose group…" />
              {groups.map((g) => (
                <SelectItem key={g.id} value={g.id} text={g.name} />
              ))}
            </Select>
          )}
          {(deployPkg?.parameters || []).map((param) => (
            <TextInput
              key={param.key}
              id={`dep-param-${param.key}`}
              labelText={param.label || param.key}
              helperText={param.description}
              value={paramValues[param.key] || ''}
              onChange={(e) => setParamValues({ ...paramValues, [param.key]: e.target.value })}
            />
          ))}
          <Checkbox
            id="dep-force"
            labelText={t('apps.form.force_reinstall')}
            checked={forceInstall}
            onChange={(_, { checked }) => setForceInstall(checked)}
          />
        </Stack>
      </Modal>

      <Modal
        open={uploadOpen}
        modalHeading="Upload Custom Software Package"
        primaryButtonText="Upload to SeaweedFS"
        secondaryButtonText="Cancel"
        onRequestClose={() => setUploadOpen(false)}
        onRequestSubmit={() => void handleCreateCustomPackage()}
      >
        <Stack gap={4}>
          <TextInput id="up-name" labelText={t('apps.form.package_name')} value={upName} onChange={(e) => setUpName(e.target.value)} />
          <div className="rmm-grid-2">
            <TextInput id="up-ver" labelText={t('common.version')} value={upVersion} onChange={(e) => setUpVersion(e.target.value)} />
            <Select id="up-type" labelText={t('apps.form.installer_type')} value={upType} onChange={(e) => setUpType(e.target.value)}>
              <SelectItem value="msi" text="Windows MSI (.msi)" />
              <SelectItem value="exe" text="Executable (.exe)" />
              <SelectItem value="inno" text="Inno Setup (.exe)" />
              <SelectItem value="nsis" text="NSIS (.exe)" />
              <SelectItem value="winget" text="WinGet ID" />
            </Select>
          </div>
          {upType === 'winget' ? (
            <TextInput id="up-winget" labelText={t('apps.form.winget_id')} value={upWinget} onChange={(e) => setUpWinget(e.target.value)} />
          ) : (
            <div>
              <label style={{ display: 'block', fontSize: '0.75rem', marginBottom: '0.25rem' }}>{t('apps.col.installer_binary')}</label>
              <input type="file" onChange={(e) => setUpFile(e.target.files?.[0] || null)} />
            </div>
          )}
          <TextInput id="up-args" labelText={t('apps.form.silent_args')} value={upArgs} onChange={(e) => setUpArgs(e.target.value)} />
        </Stack>
      </Modal>
    </div>
  );
}
