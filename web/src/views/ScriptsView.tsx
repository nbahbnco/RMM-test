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
        text: `${a.hostname} (${a.online ? 'Online' : 'Offline'}${a.org_name ? ` · ${a.org_name}` : ''})`,
      })),
    [agents],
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

  const [name, setName] = useState('Ad-hoc Diagnostic');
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
      notify('warning', t('scripts.notify.missing_fields'), 'Script name and body are required.');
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
      notify('success', t('scripts.notify.signed_saved'), `${saved.name} (Ed25519 signed)`);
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
        'Select at least one endpoint, organization, or group before executing.',
      );
      return;
    }

    const payload: Record<string, unknown> = {
      name: name.trim() || 'Ad-hoc Script',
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
          `Held for peer review (${res.approval_request?.id?.slice(0, 8) || 'pending'}).`,
        );
      } else if (res.jobs && res.jobs.length > 0) {
        notify('success', t('scripts.notify.dispatched'), `${res.jobs.length} job(s) queued.`);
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
                  ? `Targeting ${[
                      targetAgentIds.length > 0 ? `${targetAgentIds.length} endpoint(s)` : '',
                      targetOrgIds.length > 0 ? `${targetOrgIds.length} org(s)` : '',
                      targetGroupIds.length > 0 ? `${targetGroupIds.length} global group(s)` : '',
                      targetOrgGroupIds.length > 0 ? `${targetOrgGroupIds.length} org group(s)` : '',
                    ]
                      .filter(Boolean)
                      .join(', ')}`
                  : 'Select at least one endpoint, organization, or group (required)'
              }
            />

            <div className="rmm-grid-2">
              <FilterableMultiSelect
                id="script-target-agents"
                titleText="Endpoints"
                placeholder="Search & pick endpoints…"
                items={agentItems}
                itemToString={(item) => (item ? item.text : '')}
                selectedItems={selectedAgentItems}
                onChange={({ selectedItems }) =>
                  setTargetAgentIds((selectedItems || []).map((i) => i.id))
                }
              />

              <FilterableMultiSelect
                id="script-target-orgs"
                titleText="Organizations"
                placeholder="Search & pick organizations…"
                items={orgItems}
                itemToString={(item) => (item ? item.text : '')}
                selectedItems={selectedOrgItems}
                onChange={({ selectedItems }) =>
                  setTargetOrgIds((selectedItems || []).map((i) => i.id))
                }
              />

              <FilterableMultiSelect
                id="script-target-groups"
                titleText="Global Computer Groups"
                placeholder="Search & pick global groups…"
                items={groupItems}
                itemToString={(item) => (item ? item.text : '')}
                selectedItems={selectedGroupItems}
                onChange={({ selectedItems }) =>
                  setTargetGroupIds((selectedItems || []).map((i) => i.id))
                }
              />

              <FilterableMultiSelect
                id="script-target-org-groups"
                titleText="Organization Groups"
                placeholder="Search & pick org groups…"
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
                  <Tag size="sm" type="cool-gray">+{selectedAgentItems.length - 6} more</Tag>
                )}
                {selectedOrgItems.map((o) => (
                  <Tag
                    key={o.id}
                    size="sm"
                    type="teal"
                    filter
                    onClose={() => setTargetOrgIds((prev) => prev.filter((id) => id !== o.id))}
                  >
                    Org: {o.text}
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
                    Group: {g.text}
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
                    Org Group: {og.text}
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
                  Clear targets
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
                labelText="Shell"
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
                <SelectItem value="active_user" text="Active Desktop User" />
              </Select>
            </div>

            <NumberInput
              id="script-timeout"
              label="Timeout (seconds)"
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
                {busy ? 'Dispatching…' : 'Sign & Execute'}
              </Button>
              <Button
                kind="secondary"
                renderIcon={Save}
                disabled={busy}
                onClick={() => void handleSaveScript()}
              >
                Save to Library
              </Button>
            </div>
          </Stack>
        </Tile>

        <TableContainer
          title={`Signed Script Library (${scripts.length})`}
          description="Click a saved script to load it into the editor."
        >
          <Table size="md">
            <TableHead>
              <TableRow>
                <TableHeader>{t('common.name')}</TableHeader>
                <TableHeader>Shell</TableHeader>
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
                        Load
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
