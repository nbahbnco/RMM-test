import { useEffect, useMemo, useState } from 'react';
import {
  Button,
  FilterableMultiSelect,
  InlineNotification,
  NumberInput,
  Select,
  SelectItem,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableHeader,
  TableRow,
  Tag,
  TextArea,
  TextInput,
  Tile,
} from '@carbon/react';
import { Play, Save } from '@carbon/icons-react';
import { apiJSON } from '../api/client';
import type { DispatchScriptResponse, Script } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

interface TargetItem {
  id: string;
  text: string;
}

export function ScriptsView() {
  const {
    agents,
    orgs,
    groups,
    orgGroups,
    scripts,
    selectedAgentIds,
    openJobInDrawer,
    refreshAll,
    notify,
  } = useConsole();
  const { t } = useI18n();

  const [targetAgentIds, setTargetAgentIds] = useState<string[]>(() => [...selectedAgentIds]);
  const [targetOrgIds, setTargetOrgIds] = useState<string[]>([]);
  const [targetGroupIds, setTargetGroupIds] = useState<string[]>([]);
  const [targetOrgGroupIds, setTargetOrgGroupIds] = useState<string[]>([]);

  useEffect(() => {
    if (selectedAgentIds.length > 0) {
      setTargetAgentIds((prev) => {
        const merged = new Set([...prev, ...selectedAgentIds]);
        return Array.from(merged);
      });
    }
  }, [selectedAgentIds]);

  const agentItems = useMemo<TargetItem[]>(
    () =>
      agents.map((a) => ({
        id: a.id,
        text: `${a.hostname} (${a.online ? t('common.online') : t('common.offline')}${a.org_name ? ` · ${a.org_name}` : ''})`,
      })),
    [agents, t],
  );

  const orgItems = useMemo<TargetItem[]>(
    () => orgs.map((o) => ({ id: o.id, text: o.name })),
    [orgs],
  );

  const groupItems = useMemo<TargetItem[]>(
    () => groups.map((g) => ({ id: g.id, text: g.name })),
    [groups],
  );

  const orgGroupItems = useMemo<TargetItem[]>(
    () =>
      orgGroups.map((og) => {
        const orgName = orgs.find((o) => o.id === og.org_id)?.name;
        return { id: og.id, text: orgName ? `${og.name} (${orgName})` : og.name };
      }),
    [orgGroups, orgs],
  );

  const selectedAgentItems = useMemo(
    () => agentItems.filter((i) => targetAgentIds.includes(i.id)),
    [agentItems, targetAgentIds],
  );
  const selectedOrgItems = useMemo(
    () => orgItems.filter((i) => targetOrgIds.includes(i.id)),
    [orgItems, targetOrgIds],
  );
  const selectedGroupItems = useMemo(
    () => groupItems.filter((i) => targetGroupIds.includes(i.id)),
    [groupItems, targetGroupIds],
  );
  const selectedOrgGroupItems = useMemo(
    () => orgGroupItems.filter((i) => targetOrgGroupIds.includes(i.id)),
    [orgGroupItems, targetOrgGroupIds],
  );

  const totalTargetsSelected =
    targetAgentIds.length + targetOrgIds.length + targetGroupIds.length + targetOrgGroupIds.length;
  const hasTarget = totalTargetsSelected > 0;

  const [name, setName] = useState(() => t('scripts.default_name'));
  const [shell, setShell] = useState('powershell');
  const [runAs, setRunAs] = useState('system');
  const [timeoutSec, setTimeoutSec] = useState(300);
  const [body, setBody] = useState(
    'Get-ComputerInfo | Select-Object CsName, OsName, OsVersion, CsProcessors',
  );
  const [selectedScriptId, setSelectedScriptId] = useState<string>('');
  const [busy, setBusy] = useState(false);

  const loadScript = (sc: Script) => {
    setSelectedScriptId(sc.id);
    setName(sc.name);
    setShell(sc.shell);
    setRunAs(sc.run_as || 'system');
    setTimeoutSec(sc.timeout_seconds || 300);
    setBody(sc.body);
  };

  const handleSaveScript = async () => {
    if (!name.trim() || !body.trim()) {
      notify('warning', t('scripts.notify.missing_fields'), t('scripts.notify.missing_fields_desc'));
      return;
    }
    setBusy(true);
    try {
      const saved = await apiJSON<Script>('/api/v1/scripts', {
        method: 'POST',
        body: JSON.stringify({
          name: name.trim(),
          shell,
          run_as: runAs,
          timeout_seconds: timeoutSec,
          body,
        }),
      });
      setSelectedScriptId(saved.id);
      notify('success', t('scripts.notify.signed_saved'), t('scripts.notify.signed_saved_detail', { name: saved.name }));
      await refreshAll();
    } catch (ex) {
      notify('error', t('scripts.notify.save_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleRun = async () => {
    if (!hasTarget) {
      notify(
        'warning',
        t('scripts.notify.no_target'),
        t('scripts.notify.no_target_desc'),
      );
      return;
    }

    const payload: Record<string, unknown> = {
      name: name.trim() || t('scripts.default_run_name'),
      shell,
      run_as: runAs,
      body,
      timeout_seconds: timeoutSec,
    };

    if (targetAgentIds.length > 0) payload.agent_ids = targetAgentIds;
    if (targetOrgIds.length > 0) payload.org_ids = targetOrgIds;
    if (targetGroupIds.length > 0) payload.group_ids = targetGroupIds;
    if (targetOrgGroupIds.length > 0) payload.org_group_ids = targetOrgGroupIds;

    setBusy(true);
    try {
      const res = await apiJSON<DispatchScriptResponse>('/api/v1/jobs/script', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      if (res.approval_required) {
        notify(
          'warning',
          t('scripts.notify.four_eyes_required'),
          t('scripts.notify.four_eyes_detail', {
            id: res.approval_request?.id?.slice(0, 8) || t('scripts.pending'),
          }),
        );
      } else if (res.jobs && res.jobs.length > 0) {
        notify('success', t('scripts.notify.dispatched'), t('monitor.notify.jobs_queued', { count: res.jobs.length }));
        openJobInDrawer(res.jobs[0]);
      }
      await refreshAll();
    } catch (ex) {
      notify('error', t('scripts.notify.dispatch_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('scripts.title')}</h1>
            <PageHelpLink viewId="scripts" />
          </div>
          <p className="rmm-page-subtitle">{t('scripts.subtitle')}</p>
        </div>
      </div>

      <div className="rmm-grid-split">
        <Tile>
          <Stack gap={4}>
            <h2 className="rmm-section-title">{t('scripts.editor.title')}</h2>

            <InlineNotification
              kind={hasTarget ? 'info' : 'warning'}
              lowContrast
              hideCloseButton
              title={
                hasTarget
                  ? t('scripts.target.summary', {
                      list: [
                        targetAgentIds.length > 0
                          ? t('scripts.target.count_endpoints', { count: targetAgentIds.length })
                          : '',
                        targetOrgIds.length > 0
                          ? t('scripts.target.count_orgs', { count: targetOrgIds.length })
                          : '',
                        targetGroupIds.length > 0
                          ? t('scripts.target.count_global_groups', { count: targetGroupIds.length })
                          : '',
                        targetOrgGroupIds.length > 0
                          ? t('scripts.target.count_org_groups', { count: targetOrgGroupIds.length })
                          : '',
                      ]
                        .filter(Boolean)
                        .join(', '),
                    })
                  : t('scripts.target.required')
              }
            />

            <div className="rmm-grid-2">
              <FilterableMultiSelect
                id="script-target-agents"
                titleText={t('common.endpoints')}
                placeholder={t('scripts.target.ph_endpoints')}
                items={agentItems}
                itemToString={(item) => (item ? item.text : '')}
                selectedItems={selectedAgentItems}
                onChange={({ selectedItems }) =>
                  setTargetAgentIds((selectedItems || []).map((i) => i.id))
                }
              />

              <FilterableMultiSelect
                id="script-target-orgs"
                titleText={t('scripts.target.title_organizations')}
                placeholder={t('scripts.target.ph_organizations')}
                items={orgItems}
                itemToString={(item) => (item ? item.text : '')}
                selectedItems={selectedOrgItems}
                onChange={({ selectedItems }) =>
                  setTargetOrgIds((selectedItems || []).map((i) => i.id))
                }
              />

              <FilterableMultiSelect
                id="script-target-groups"
                titleText={t('scripts.target.title_global_groups')}
                placeholder={t('scripts.target.ph_global_groups')}
                items={groupItems}
                itemToString={(item) => (item ? item.text : '')}
                selectedItems={selectedGroupItems}
                onChange={({ selectedItems }) =>
                  setTargetGroupIds((selectedItems || []).map((i) => i.id))
                }
              />

              <FilterableMultiSelect
                id="script-target-org-groups"
                titleText={t('scripts.target.title_org_groups')}
                placeholder={t('scripts.target.ph_org_groups')}
                items={orgGroupItems}
                itemToString={(item) => (item ? item.text : '')}
                selectedItems={selectedOrgGroupItems}
                onChange={({ selectedItems }) =>
                  setTargetOrgGroupIds((selectedItems || []).map((i) => i.id))
                }
              />
            </div>

            {hasTarget && (
              <div className="rmm-row" style={{ gap: '0.375rem' }}>
                {selectedAgentItems.slice(0, 6).map((a) => (
                  <Tag
                    key={a.id}
                    size="sm"
                    type="blue"
                    filter
                    onClose={() => setTargetAgentIds((prev) => prev.filter((id) => id !== a.id))}
                  >
                    {a.text.split(' (')[0]}
                  </Tag>
                ))}
                {selectedAgentItems.length > 6 && (
                  <Tag size="sm" type="cool-gray">{t('scripts.tag.more', { count: selectedAgentItems.length - 6 })}</Tag>
                )}
                {selectedOrgItems.map((o) => (
                  <Tag
                    key={o.id}
                    size="sm"
                    type="teal"
                    filter
                    onClose={() => setTargetOrgIds((prev) => prev.filter((id) => id !== o.id))}
                  >
                    {t('scripts.tag.org', { name: o.text })}
                  </Tag>
                ))}
                {selectedGroupItems.map((g) => (
                  <Tag
                    key={g.id}
                    size="sm"
                    type="purple"
                    filter
                    onClose={() => setTargetGroupIds((prev) => prev.filter((id) => id !== g.id))}
                  >
                    {t('scripts.tag.group', { name: g.text })}
                  </Tag>
                ))}
                {selectedOrgGroupItems.map((og) => (
                  <Tag
                    key={og.id}
                    size="sm"
                    type="cyan"
                    filter
                    onClose={() => setTargetOrgGroupIds((prev) => prev.filter((id) => id !== og.id))}
                  >
                    {t('scripts.tag.org_group', { name: og.text })}
                  </Tag>
                ))}
                <Button
                  kind="ghost"
                  size="sm"
                  onClick={() => {
                    setTargetAgentIds([]);
                    setTargetOrgIds([]);
                    setTargetGroupIds([]);
                    setTargetOrgGroupIds([]);
                  }}
                >
                  {t('scripts.action.clear_targets')}
                </Button>
              </div>
            )}

            <TextInput
              id="script-name"
              labelText={t('scripts.form.script_name')}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />

            <div className="rmm-grid-2">
              <Select
                id="script-shell"
                labelText={t('scripts.form.shell')}
                value={shell}
                onChange={(e) => setShell(e.target.value)}
              >
                <SelectItem value="powershell" text="Windows PowerShell 5.1" />
                <SelectItem value="pwsh" text="PowerShell 7 (pwsh)" />
                <SelectItem value="cmd" text="Command Prompt (cmd.exe)" />
                <SelectItem value="bash" text="Linux / POSIX Bash" />
              </Select>

              <Select
                id="script-runas"
                labelText={t('scripts.form.execution_context')}
                value={runAs}
                onChange={(e) => setRunAs(e.target.value)}
              >
                <SelectItem value="system" text="NT AUTHORITY\SYSTEM (Elevated)" />
                <SelectItem value="active_user" text={t('scripts.context.active_user')} />
              </Select>
            </div>

            <NumberInput
              id="script-timeout"
              label={t('scripts.form.timeout')}
              min={10}
              max={3600}
              value={timeoutSec}
              onChange={(_, { value }) => setTimeoutSec(Number(value) || 300)}
            />

            <TextArea
              id="script-body"
              labelText={t('scripts.form.script_source')}
              rows={12}
              value={body}
              onChange={(e) => setBody(e.target.value)}
              className="rmm-mono"
            />

            <div className="rmm-row">
              <Button
                kind="primary"
                renderIcon={Play}
                disabled={busy || !hasTarget}
                onClick={() => void handleRun()}
              >
                {busy ? t('scripts.action.dispatching') : t('scripts.action.sign_execute')}
              </Button>
              <Button
                kind="secondary"
                renderIcon={Save}
                disabled={busy}
                onClick={() => void handleSaveScript()}
              >
                {t('scripts.action.save_library')}
              </Button>
            </div>
          </Stack>
        </Tile>

        <TableContainer
          title={t('scripts.library.title', { count: scripts.length })}
          description={t('scripts.library.hint')}
        >
          <Table size="md">
            <TableHead>
              <TableRow>
                <TableHeader>{t('common.name')}</TableHeader>
                <TableHeader>{t('scripts.form.shell')}</TableHeader>
                <TableHeader>{t('scripts.col.context')}</TableHeader>
                <TableHeader>{t('common.action')}</TableHeader>
              </TableRow>
            </TableHead>
            <TableBody>
              {scripts.length === 0 ? (
                <TableRow>
                  <TableCell colSpan={4}>{t('scripts.empty.saved')}</TableCell>
                </TableRow>
              ) : (
                scripts.map((sc) => (
                  <TableRow
                    key={sc.id}
                    style={
                      selectedScriptId === sc.id
                        ? { background: 'var(--cds-layer-selected-01)' }
                        : undefined
                    }
                  >
                    <TableCell style={{ fontWeight: 600 }}>{sc.name}</TableCell>
                    <TableCell>
                      <Tag size="sm" type="blue">
                        {sc.shell}
                      </Tag>
                    </TableCell>
                    <TableCell className="rmm-mono">{sc.run_as || 'system'}</TableCell>
                    <TableCell>
                      <Button kind="ghost" size="sm" onClick={() => loadScript(sc)}>
                        {t('scripts.action.load')}
                      </Button>
                    </TableCell>
                  </TableRow>
                ))
              )}
            </TableBody>
          </Table>
        </TableContainer>
      </div>
    </div>
  );
}
