import { useCallback, useEffect, useState } from 'react';
import {
  Button,
  Modal,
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
import { Add, CloudUpload, Code, Play, Renew, Save, TrashCan } from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import type { Job } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface RegistryOperation {
  action: 'set_value' | 'create_key' | 'delete_value' | 'delete_key';
  hive: 'HKLM' | 'HKCU' | 'HKCR' | 'HKU';
  key_path: string;
  value_name?: string;
  value_type?: 'REG_SZ' | 'REG_EXPAND_SZ' | 'REG_DWORD' | 'REG_QWORD' | 'REG_MULTI_SZ' | 'REG_BINARY';
  value?: string;
}

interface SavedRegPolicy {
  id: string;
  name: string;
  description: string;
  custom_ops?: RegistryOperation[];
  compiled_ops?: RegistryOperation[];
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

export function RegistryEditorView() {
  const { agents, orgs, groups, selectedAgentIds, openJobInDrawer, notify } = useConsole();
  const { t, tStatus } = useI18n();

  const [ops, setOps] = useState<RegistryOperation[]>([
    {
      action: 'set_value',
      hive: 'HKLM',
      key_path: 'SOFTWARE\\Policies\\Microsoft\\Windows\\System',
      value_name: 'EnableActivityFeed',
      value_type: 'REG_DWORD',
      value: '0',
    },
  ]);
  const [policyName, setPolicyName] = useState('');
  const [targetMode, setTargetMode] = useState<'selected' | 'org' | 'group'>('selected');
  const [targetOrgId, setTargetOrgId] = useState('');
  const [targetGroupId, setTargetGroupId] = useState('');
  const [previewReg, setPreviewReg] = useState('');

  const [savedPolicies, setSavedPolicies] = useState<SavedRegPolicy[]>([]);
  const [deployments, setDeployments] = useState<RegDeployment[]>([]);
  const [importOpen, setImportOpen] = useState(false);
  const [importContent, setImportContent] = useState('Windows Registry Editor Version 5.00\n\n');
  const [busy, setBusy] = useState(false);

  const loadAll = useCallback(async () => {
    setBusy(true);
    try {
      const [pols, deps] = await Promise.all([
        apiJSON<SavedRegPolicy[]>('/api/v1/registry/policies?module=registry').catch(() => []),
        apiJSON<RegDeployment[]>('/api/v1/registry/deployments?module=registry').catch(() => []),
      ]);
      setSavedPolicies(pols || []);
      setDeployments(deps || []);
    } finally {
      setBusy(false);
    }
  }, []);

  useEffect(() => {
    void loadAll();
  }, [loadAll]);

  const addOp = () => {
    setOps((prev) => [
      ...prev,
      { action: 'set_value', hive: 'HKLM', key_path: '', value_name: '', value_type: 'REG_DWORD', value: '1' },
    ]);
  };

  const updateOp = (idx: number, patch: Partial<RegistryOperation>) => {
    setOps((prev) => prev.map((o, i) => (i === idx ? { ...o, ...patch } : o)));
  };

  const removeOp = (idx: number) => {
    setOps((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleImportReg = async () => {
    try {
      const res = await apiJSON<{ operations: RegistryOperation[]; count: number }>('/api/v1/registry/import-reg', {
        method: 'POST',
        body: JSON.stringify({ content: importContent }),
      });
      setOps((prev) => [...prev, ...(res.operations || [])]);
      setImportOpen(false);
      notify('success', t('registry.notify.imported'), t('registry.notify.imported_desc', { count: res.count }));
    } catch (ex) {
      notify('error', t('registry.notify.import_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handlePreview = async () => {
    try {
      const res = await apiJSON<{ reg_file: string; count: number }>('/api/v1/registry/preview', {
        method: 'POST',
        body: JSON.stringify({ module: 'registry', custom_ops: ops }),
      });
      setPreviewReg(res.reg_file || '');
      notify('success', t('registry.notify.preview_compiled'), t('registry.notify.preview_count', { count: res.count }));
    } catch (ex) {
      notify('error', t('registry.notify.preview_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleSave = async () => {
    if (!policyName.trim() || ops.length === 0) return notify('warning', t('registry.notify.name_and_op'));
    try {
      await apiJSON('/api/v1/registry/policies', {
        method: 'POST',
        body: JSON.stringify({ module: 'registry', name: policyName.trim(), custom_ops: ops }),
      });
      notify('success', t('registry.notify.saved'), policyName);
      await loadAll();
    } catch (ex) {
      notify('error', t('registry.notify.save_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeploy = async (policyId?: string) => {
    const payload: Record<string, unknown> = { module: 'registry' };
    if (policyId) {
      payload.policy_id = policyId;
    } else {
      if (ops.length === 0) return notify('warning', t('registry.notify.add_op_required'));
      payload.label = policyName.trim() || t('registry.default_bundle_label', { count: ops.length });
      payload.custom_ops = ops;
    }
    if (targetMode === 'selected') {
      const ids =
        selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online).slice(0, 1).map((a) => a.id);
      if (ids.length === 0) return notify('warning', t('registry.notify.no_endpoints'));
      payload.agent_ids = ids;
    } else if (targetMode === 'org') {
      if (!targetOrgId) return notify('warning', t('registry.notify.select_org'));
      payload.org_ids = [targetOrgId];
    } else {
      if (!targetGroupId) return notify('warning', t('registry.notify.select_group'));
      payload.group_ids = [targetGroupId];
    }

    try {
      const res = await apiJSON<{ jobs: Job[]; deployments: RegDeployment[] }>('/api/v1/registry/deploy', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      notify('success', t('registry.notify.deployed'), t('registry.notify.deployed_desc', { count: res.deployments?.length ?? 0 }));
      if (res.jobs?.[0]) openJobInDrawer(res.jobs[0]);
      await loadAll();
    } catch (ex) {
      notify('error', t('registry.notify.deploy_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('registry.title')}</h1>
            <PageHelpLink viewId="registry" />
          </div>
          <p className="rmm-page-subtitle">{t('registry.subtitle')}</p>
        </div>
        <div className="rmm-row">
          <Button kind="secondary" size="md" renderIcon={CloudUpload} onClick={() => setImportOpen(true)}>
            {t('registry.action.import_reg')}
          </Button>
          <Button kind="ghost" size="md" renderIcon={Renew} disabled={busy} onClick={() => void loadAll()}>
            {t('common.refresh')}
          </Button>
        </div>
      </div>

      <Tabs>
        <TabList aria-label={t('registry.aria.tabs')}>
          <Tab>{t('registry.tab.operations', { count: ops.length })}</Tab>
          <Tab>{t('registry.tab.saved', { count: savedPolicies.length })}</Tab>
          <Tab>{t('registry.tab.deployments', { count: deployments.length })}</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <Tile style={{ marginBottom: '1rem' }}>
              <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                <TextInput id="reg-name" labelText={t('registry.form.policy_name')} placeholder={t('registry.form.policy_name_ph')} value={policyName} onChange={(e) => setPolicyName(e.target.value)} />
                <Select id="reg-tmode" labelText={t('registry.col.target')} value={targetMode} onChange={(e) => setTargetMode(e.target.value as 'selected' | 'org' | 'group')}>
                  <SelectItem value="selected" text={selectedAgentIds.length > 0 ? t('registry.target.selected', { count: selectedAgentIds.length }) : t('registry.target.first_online')} />
                  <SelectItem value="org" text={t('common.organization')} />
                  <SelectItem value="group" text={t('registry.target.computer_group')} />
                </Select>
                {targetMode === 'org' && (
                  <Select id="reg-org" labelText={t('common.org')} value={targetOrgId} onChange={(e) => setTargetOrgId(e.target.value)}>
                    <SelectItem value="" text={t('registry.target.choose')} />
                    {orgs.map((o) => <SelectItem key={o.id} value={o.id} text={o.name} />)}
                  </Select>
                )}
                {targetMode === 'group' && (
                  <Select id="reg-grp" labelText={t('common.group')} value={targetGroupId} onChange={(e) => setTargetGroupId(e.target.value)}>
                    <SelectItem value="" text={t('registry.target.choose')} />
                    {groups.map((g) => <SelectItem key={g.id} value={g.id} text={g.name} />)}
                  </Select>
                )}
                <Button kind="secondary" size="md" renderIcon={Add} onClick={addOp}>{t('registry.action.add_op')}</Button>
                <Button kind="secondary" size="md" renderIcon={Code} onClick={() => void handlePreview()}>{t('registry.action.preview')}</Button>
                <Button kind="tertiary" size="md" renderIcon={Save} onClick={() => void handleSave()}>{t('common.save')}</Button>
                <Button kind="primary" size="md" renderIcon={Play} onClick={() => void handleDeploy()}>{t('common.deploy')}</Button>
              </div>
            </Tile>

            <Stack gap={3}>
              {ops.map((op, i) => (
                <Tile key={i}>
                  <Stack gap={3}>
                    <div className="rmm-row" style={{ alignItems: 'flex-end', justifyContent: 'space-between' }}>
                      <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                        <Select id={`op-act-${i}`} labelText={t('common.action')} size="sm" style={{ minWidth: '9.5rem' }} value={op.action} onChange={(e) => updateOp(i, { action: e.target.value as RegistryOperation['action'] })}>
                          <SelectItem value="set_value" text={t('registry.op.set_value')} />
                          <SelectItem value="create_key" text={t('registry.op.create_key')} />
                          <SelectItem value="delete_value" text={t('registry.op.delete_value')} />
                          <SelectItem value="delete_key" text={t('registry.op.delete_key')} />
                        </Select>
                        <Select id={`op-hive-${i}`} labelText={t('registry.form.hive')} size="sm" style={{ minWidth: '8.5rem' }} value={op.hive} onChange={(e) => updateOp(i, { hive: e.target.value as RegistryOperation['hive'] })}>
                          <SelectItem value="HKLM" text="HKLM" />
                          <SelectItem value="HKCU" text="HKCU" />
                          <SelectItem value="HKCR" text="HKCR" />
                          <SelectItem value="HKU" text="HKU" />
                        </Select>
                        {op.action === 'set_value' && (
                          <Select id={`op-vt-${i}`} labelText={t('common.type')} size="sm" style={{ minWidth: '12rem' }} value={op.value_type || 'REG_SZ'} onChange={(e) => updateOp(i, { value_type: e.target.value as RegistryOperation['value_type'] })}>
                            <SelectItem value="REG_SZ" text="REG_SZ" />
                            <SelectItem value="REG_DWORD" text="REG_DWORD" />
                            <SelectItem value="REG_QWORD" text="REG_QWORD" />
                            <SelectItem value="REG_EXPAND_SZ" text="REG_EXPAND_SZ" />
                            <SelectItem value="REG_MULTI_SZ" text="REG_MULTI_SZ" />
                            <SelectItem value="REG_BINARY" text="REG_BINARY" />
                          </Select>
                        )}
                      </div>
                      <Button kind="danger--ghost" size="sm" renderIcon={TrashCan} hasIconOnly iconDescription={t('registry.action.remove')} onClick={() => removeOp(i)} />
                    </div>
                    <div
                      style={{
                        display: 'grid',
                        gridTemplateColumns:
                          op.action === 'set_value'
                            ? 'minmax(280px, 2fr) minmax(180px, 1fr) minmax(140px, 1fr)'
                            : op.action === 'delete_value'
                              ? 'minmax(280px, 2fr) minmax(180px, 1fr)'
                              : '1fr',
                        gap: '0.75rem',
                        alignItems: 'end',
                      }}
                    >
                      <TextInput id={`op-key-${i}`} size="sm" labelText={t('registry.col.key_path')} value={op.key_path} onChange={(e) => updateOp(i, { key_path: e.target.value })} className="rmm-mono" />
                      {op.action !== 'create_key' && op.action !== 'delete_key' && (
                        <TextInput id={`op-vn-${i}`} size="sm" labelText={t('registry.col.value_name')} value={op.value_name || ''} onChange={(e) => updateOp(i, { value_name: e.target.value })} className="rmm-mono" />
                      )}
                      {op.action === 'set_value' && (
                        <TextInput id={`op-val-${i}`} size="sm" labelText={t('registry.col.data')} value={op.value || ''} onChange={(e) => updateOp(i, { value: e.target.value })} className="rmm-mono" />
                      )}
                    </div>
                  </Stack>
                </Tile>
              ))}
            </Stack>

            {previewReg && (
              <Tile style={{ marginTop: '1rem' }}>
                <h3 className="rmm-section-title">{t('registry.preview.title')}</h3>
                <pre className="rmm-drawer-pre" style={{ background: '#161616', padding: '0.75rem' }}>{previewReg}</pre>
              </Tile>
            )}
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('registry.saved.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.name')}</TableHeader>
                    <TableHeader>{t('registry.col.operations')}</TableHeader>
                    <TableHeader>{t('common.updated')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {savedPolicies.length === 0 ? (
                    <TableRow><TableCell colSpan={4}>{t('registry.empty.saved')}</TableCell></TableRow>
                  ) : (
                    savedPolicies.map((p) => (
                      <TableRow key={p.id}>
                        <TableCell><strong>{p.name}</strong></TableCell>
                        <TableCell className="rmm-mono">{t('registry.count.ops', { count: (p.compiled_ops || p.custom_ops || []).length })}</TableCell>
                        <TableCell>{formatRelativeTime(p.updated_at)}</TableCell>
                        <TableCell>
                          <div className="rmm-row" style={{ gap: '0.25rem' }}>
                            <Button kind="ghost" size="sm" onClick={() => { setPolicyName(p.name); setOps(p.custom_ops || p.compiled_ops || []); }}>
                              {t('registry.action.load')}
                            </Button>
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
                              {t('common.delete')}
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
            <TableContainer title={t('registry.deploy.title')}>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.endpoint')}</TableHeader>
                    <TableHeader>{t('common.label')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('registry.col.applied_failed')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {deployments.length === 0 ? (
                    <TableRow><TableCell colSpan={5}>{t('registry.empty.deployments')}</TableCell></TableRow>
                  ) : (
                    deployments.map((d) => (
                      <TableRow key={d.id}>
                        <TableCell>{d.agent_hostname || d.id.slice(0, 8)}</TableCell>
                        <TableCell>{d.label}</TableCell>
                        <TableCell>
                          <Tag size="sm" type={d.status === 'applied' ? 'green' : d.status === 'failed' ? 'red' : 'blue'}>
                            {tStatus(d.status)}
                          </Tag>
                        </TableCell>
                        <TableCell className="rmm-mono">{d.applied_count} / {d.failed_count}</TableCell>
                        <TableCell>
                          <Button
                            kind="ghost"
                            size="sm"
                            renderIcon={Renew}
                            onClick={async () => {
                              await apiJSON(`/api/v1/registry/deployments/${encodeURIComponent(d.id)}/retry`, { method: 'POST' });
                              await loadAll();
                            }}
                          >
                            {t('registry.action.retry')}
                          </Button>
                        </TableCell>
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
        open={importOpen}
        modalHeading={t('registry.import.modal_title')}
        primaryButtonText={t('registry.import.parse_append')}
        secondaryButtonText={t('common.cancel')}
        onRequestClose={() => setImportOpen(false)}
        onRequestSubmit={() => void handleImportReg()}
      >
        <TextArea
          id="reg-import-text"
          labelText={t('registry.import.file_content')}
          rows={12}
          className="rmm-mono"
          value={importContent}
          onChange={(e) => setImportContent(e.target.value)}
        />
      </Modal>
    </div>
  );
}
