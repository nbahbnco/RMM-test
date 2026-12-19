import { useState } from 'react';
import {
  Button,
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

export function ScriptsView() {
  const {
    agents,
    orgs,
    groups,
    scripts,
    selectedAgentIds,
    openJobInDrawer,
    refreshAll,
    notify,
  } = useConsole();
  const { t } = useI18n();

  const [targetMode, setTargetMode] = useState<'selected' | 'org' | 'group'>('selected');
  const [targetOrgId, setTargetOrgId] = useState('');
  const [targetGroupId, setTargetGroupId] = useState('');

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
    const payload: Record<string, unknown> = {
      name: name.trim() || 'Ad-hoc Script',
      shell,
      run_as: runAs,
      body,
      timeout_seconds: timeoutSec,
    };

    if (targetMode === 'selected') {
      const ids =
        selectedAgentIds.length > 0
          ? selectedAgentIds
          : agents.filter((a) => a.online).slice(0, 1).map((a) => a.id);
      if (ids.length === 0) {
        notify('warning', t('scripts.notify.no_target'), 'Select at least one endpoint in Endpoints & Fleet.');
        return;
      }
      payload.agent_ids = ids;
    } else if (targetMode === 'org') {
      if (!targetOrgId) {
        notify('warning', t('scripts.notify.choose_org'));
        return;
      }
      payload.org_ids = [targetOrgId];
    } else if (targetMode === 'group') {
      if (!targetGroupId) {
        notify('warning', t('scripts.notify.choose_group'));
        return;
      }
      payload.group_ids = [targetGroupId];
    }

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
              kind="info"
              lowContrast
              hideCloseButton
              title={
                targetMode === 'selected'
                  ? selectedAgentIds.length > 0
                    ? `Targeting ${selectedAgentIds.length} selected endpoint(s)`
                    : 'No endpoints selected — will default to first online endpoint or pick an Org/Group below.'
                  : `Bulk targeting active (${targetMode})`
              }
            />

            <div className="rmm-grid-2">
              <Select
                id="script-target-mode"
                labelText={t('common.target_scope')}
                value={targetMode}
                onChange={(e) => setTargetMode(e.target.value as 'selected' | 'org' | 'group')}
              >
                <SelectItem value="selected" text={`Selected Endpoints (${selectedAgentIds.length})`} />
                <SelectItem value="org" text="Organization" />
                <SelectItem value="group" text="Global Computer Group" />
              </Select>

              {targetMode === 'org' && (
                <Select
                  id="script-target-org"
                  labelText={t('common.organization')}
                  value={targetOrgId}
                  onChange={(e) => setTargetOrgId(e.target.value)}
                >
                  <SelectItem value="" text="Choose organization..." />
                  {orgs.map((o) => (
                    <SelectItem key={o.id} value={o.id} text={o.name} />
                  ))}
                </Select>
              )}

              {targetMode === 'group' && (
                <Select
                  id="script-target-group"
                  labelText={t('scripts.filter.global_group')}
                  value={targetGroupId}
                  onChange={(e) => setTargetGroupId(e.target.value)}
                >
                  <SelectItem value="" text="Choose group..." />
                  {groups.map((g) => (
                    <SelectItem key={g.id} value={g.id} text={g.name} />
                  ))}
                </Select>
              )}
            </div>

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
              <Button kind="primary" renderIcon={Play} disabled={busy} onClick={() => void handleRun()}>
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
