import { useState } from 'react';
import {
  Button,
  ComposedModal,
  ModalBody,
  ModalFooter,
  ModalHeader,
  NumberInput,
  Select,
  SelectItem,
  Stack,
  Tab,
  TabList,
  TabPanel,
  TabPanels,
  Tabs,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableHeader,
  TableRow,
  TableToolbar,
  TableToolbarContent,
  Tag,
  TextInput,
} from '@carbon/react';
import { Add, Copy, TrashCan } from '@carbon/icons-react';
import { apiJSON, formatRelativeTime } from '../api/client';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

export function OrgsGroupsView() {
  const { orgs, groups, orgGroups, tokens, refreshAll, notify } = useConsole();
  const { t } = useI18n();

  const [orgModal, setOrgModal] = useState(false);
  const [orgName, setOrgName] = useState('');
  const [orgEmail, setOrgEmail] = useState('');
  const [orgDesc, setOrgDesc] = useState('');

  const [groupModal, setGroupModal] = useState(false);
  const [groupName, setGroupName] = useState('');
  const [groupDesc, setGroupDesc] = useState('');

  const [tokenModal, setTokenModal] = useState(false);
  const [tokOrgId, setTokOrgId] = useState('');
  const [tokLabel, setTokLabel] = useState('');
  const [tokMaxUses, setTokMaxUses] = useState(0);

  const [busy, setBusy] = useState(false);

  const handleCreateOrg = async () => {
    if (!orgName.trim()) return;
    setBusy(true);
    try {
      await apiJSON('/api/v1/organizations', {
        method: 'POST',
        body: JSON.stringify({
          name: orgName.trim(),
          contact_email: orgEmail.trim(),
          description: orgDesc.trim(),
        }),
      });
      setOrgName('');
      setOrgEmail('');
      setOrgDesc('');
      setOrgModal(false);
      notify('success', t('orgs.notify.org_created'));
      await refreshAll();
    } catch (ex) {
      notify('error', t('orgs.notify.org_create_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteOrg = async (id: string, name: string) => {
    if (!window.confirm(t('orgs.confirm.delete_org', { name }))) return;
    try {
      await apiJSON(`/api/v1/organizations/${encodeURIComponent(id)}`, { method: 'DELETE' });
      notify('success', t('orgs.notify.org_deleted'), name);
      await refreshAll();
    } catch (ex) {
      notify('error', t('orgs.notify.delete_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleCreateGroup = async () => {
    if (!groupName.trim()) return;
    setBusy(true);
    try {
      await apiJSON('/api/v1/groups', {
        method: 'POST',
        body: JSON.stringify({ name: groupName.trim(), description: groupDesc.trim() }),
      });
      setGroupName('');
      setGroupDesc('');
      setGroupModal(false);
      notify('success', t('orgs.notify.group_created'));
      await refreshAll();
    } catch (ex) {
      notify('error', t('orgs.notify.group_create_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleCreateToken = async () => {
    setBusy(true);
    try {
      await apiJSON('/api/v1/tokens', {
        method: 'POST',
        body: JSON.stringify({
          org_id: tokOrgId || orgs[0]?.id || '',
          label: tokLabel.trim() || 'Enrollment Token',
          max_uses: tokMaxUses,
        }),
      });
      setTokLabel('');
      setTokMaxUses(0);
      setTokenModal(false);
      notify('success', t('orgs.notify.token_issued'));
      await refreshAll();
    } catch (ex) {
      notify('error', t('orgs.notify.token_create_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setBusy(false);
    }
  };

  const handleRevokeToken = async (id: string) => {
    try {
      await apiJSON(`/api/v1/tokens/${encodeURIComponent(id)}`, { method: 'DELETE' });
      notify('info', t('orgs.notify.token_revoked'));
      await refreshAll();
    } catch (ex) {
      notify('error', t('orgs.notify.revoke_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const copyToken = async (tok: string) => {
    try {
      await navigator.clipboard.writeText(tok);
      notify('success', t('orgs.notify.token_copied'));
    } catch {
      notify('info', t('orgs.tokens.label'), tok);
    }
  };

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('orgs.title')}</h1>
            <PageHelpLink viewId="orgs" />
          </div>
          <p className="rmm-page-subtitle">{t('orgs.subtitle')}</p>
        </div>
      </div>

      <Tabs>
        <TabList aria-label={t('orgs.aria.sections')}>
          <Tab>{t('orgs.tab.orgs')} ({orgs.length})</Tab>
          <Tab>{t('orgs.tab.global_groups')} ({groups.length})</Tab>
          <Tab>{t('orgs.tab.org_groups')} ({orgGroups.length})</Tab>
          <Tab>{t('orgs.tab.tokens')} ({tokens.length})</Tab>
        </TabList>
        <TabPanels>
          <TabPanel>
            <TableContainer title={t('orgs.tab.orgs')}>
              <TableToolbar>
                <TableToolbarContent>
                  <Button renderIcon={Add} onClick={() => setOrgModal(true)}>
                    {t('orgs.action.new_org')}
                  </Button>
                </TableToolbarContent>
              </TableToolbar>
              <Table size="md">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.name')}</TableHeader>
                    <TableHeader>{t('common.slug')}</TableHeader>
                    <TableHeader>{t('orgs.col.contact')}</TableHeader>
                    <TableHeader>{t('common.description')}</TableHeader>
                    <TableHeader>{t('common.created')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {orgs.map((o) => (
                    <TableRow key={o.id}>
                      <TableCell style={{ fontWeight: 600 }}>{o.name}</TableCell>
                      <TableCell className="rmm-mono">{o.slug}</TableCell>
                      <TableCell>{o.contact_email || '-'}</TableCell>
                      <TableCell>{o.description || '-'}</TableCell>
                      <TableCell className="rmm-tabular">{formatRelativeTime(o.created_at)}</TableCell>
                      <TableCell>
                        <Button
                          kind="danger--ghost"
                          size="sm"
                          hasIconOnly
                          renderIcon={TrashCan}
                          iconDescription={t('common.delete')}
                          onClick={() => void handleDeleteOrg(o.id, o.name)}
                        />
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('orgs.tab.global_groups')}>
              <TableToolbar>
                <TableToolbarContent>
                  <Button renderIcon={Add} onClick={() => setGroupModal(true)}>
                    {t('orgs.action.new_global_group')}
                  </Button>
                </TableToolbarContent>
              </TableToolbar>
              <Table size="md">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.name')}</TableHeader>
                    <TableHeader>{t('common.slug')}</TableHeader>
                    <TableHeader>{t('common.description')}</TableHeader>
                    <TableHeader>{t('common.endpoints')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {groups.map((g) => (
                    <TableRow key={g.id}>
                      <TableCell style={{ fontWeight: 600 }}>{g.name}</TableCell>
                      <TableCell className="rmm-mono">{g.slug}</TableCell>
                      <TableCell>{g.description || '-'}</TableCell>
                      <TableCell className="rmm-tabular">
                        <Tag size="sm" type="blue">
                          {g.agent_count}
                        </Tag>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('orgs.tab.org_groups')}>
              <Table size="md">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.organization')}</TableHeader>
                    <TableHeader>{t('orgs.form.group_name')}</TableHeader>
                    <TableHeader>{t('common.slug')}</TableHeader>
                    <TableHeader>{t('common.endpoints')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {orgGroups.length === 0 ? (
                    <TableRow>
                      <TableCell colSpan={4}>{t('orgs.empty.org_groups')}</TableCell>
                    </TableRow>
                  ) : (
                    orgGroups.map((og) => (
                      <TableRow key={og.id}>
                        <TableCell>{og.org_name || og.org_id}</TableCell>
                        <TableCell style={{ fontWeight: 600 }}>{og.name}</TableCell>
                        <TableCell className="rmm-mono">{og.slug}</TableCell>
                        <TableCell className="rmm-tabular">{og.agent_count}</TableCell>
                      </TableRow>
                    ))
                  )}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title={t('orgs.tokens.title')}>
              <TableToolbar>
                <TableToolbarContent>
                  <Button
                    renderIcon={Add}
                    onClick={() => {
                      setTokOrgId(orgs[0]?.id || '');
                      setTokenModal(true);
                    }}
                  >
                    {t('orgs.action.create_token')}
                  </Button>
                </TableToolbarContent>
              </TableToolbar>
              <Table size="md">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.label')}</TableHeader>
                    <TableHeader>{t('common.organization')}</TableHeader>
                    <TableHeader>{t('orgs.col.token')}</TableHeader>
                    <TableHeader>{t('orgs.col.usage')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {tokens.map((tok) => (
                    <TableRow key={tok.id}>
                      <TableCell style={{ fontWeight: 600 }}>{tok.label}</TableCell>
                      <TableCell>{tok.org_name || tok.org_id.slice(0, 8)}</TableCell>
                      <TableCell className="rmm-mono">{tok.token}</TableCell>
                      <TableCell className="rmm-tabular">
                        {tok.used_count} / {tok.max_uses > 0 ? tok.max_uses : '∞'}
                      </TableCell>
                      <TableCell>
                        <Tag size="sm" type={tok.revoked ? 'red' : 'green'}>
                          {tok.revoked ? t('orgs.status.revoked') : t('orgs.status.active')}
                        </Tag>
                      </TableCell>
                      <TableCell>
                        <div style={{ display: 'flex', gap: '0.25rem' }}>
                          <Button
                            kind="ghost"
                            size="sm"
                            hasIconOnly
                            renderIcon={Copy}
                            iconDescription={t('orgs.action.copy_token')}
                            onClick={() => void copyToken(tok.token)}
                          />
                          {!tok.revoked && (
                            <Button
                              kind="danger--ghost"
                              size="sm"
                              hasIconOnly
                              renderIcon={TrashCan}
                              iconDescription={t('orgs.action.revoke_token')}
                              onClick={() => void handleRevokeToken(tok.id)}
                            />
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>
        </TabPanels>
      </Tabs>

      <ComposedModal open={orgModal} onClose={() => setOrgModal(false)} size="sm">
        <ModalHeader label={t('orgs.modal.tenancy')} title={t('orgs.action.create_org')} />
        <ModalBody>
          <Stack gap={4}>
            <TextInput
              id="new-org-name"
              labelText={t('orgs.form.org_name')}
              value={orgName}
              onChange={(e) => setOrgName(e.target.value)}
            />
            <TextInput
              id="new-org-email"
              labelText={t('orgs.form.contact_email')}
              value={orgEmail}
              onChange={(e) => setOrgEmail(e.target.value)}
            />
            <TextInput
              id="new-org-desc"
              labelText={t('common.description')}
              value={orgDesc}
              onChange={(e) => setOrgDesc(e.target.value)}
            />
          </Stack>
        </ModalBody>
        <ModalFooter>
          <Button kind="secondary" onClick={() => setOrgModal(false)}>
            {t('common.cancel')}
          </Button>
          <Button kind="primary" disabled={busy} onClick={() => void handleCreateOrg()}>
            {t('common.create')}
          </Button>
        </ModalFooter>
      </ComposedModal>

      <ComposedModal open={groupModal} onClose={() => setGroupModal(false)} size="sm">
        <ModalHeader label={t('orgs.modal.fleet_classification')} title={t('orgs.action.create_global_group')} />
        <ModalBody>
          <Stack gap={4}>
            <TextInput
              id="new-grp-name"
              labelText={t('orgs.form.group_name')}
              value={groupName}
              onChange={(e) => setGroupName(e.target.value)}
            />
            <TextInput
              id="new-grp-desc"
              labelText={t('common.description')}
              value={groupDesc}
              onChange={(e) => setGroupDesc(e.target.value)}
            />
          </Stack>
        </ModalBody>
        <ModalFooter>
          <Button kind="secondary" onClick={() => setGroupModal(false)}>
            {t('common.cancel')}
          </Button>
          <Button kind="primary" disabled={busy} onClick={() => void handleCreateGroup()}>
            {t('common.create')}
          </Button>
        </ModalFooter>
      </ComposedModal>

      <ComposedModal open={tokenModal} onClose={() => setTokenModal(false)} size="sm">
        <ModalHeader label={t('orgs.modal.agent_provisioning')} title={t('orgs.action.issue_token')} />
        <ModalBody>
          <Stack gap={4}>
            <Select
              id="new-tok-org"
              labelText={t('common.organization')}
              value={tokOrgId}
              onChange={(e) => setTokOrgId(e.target.value)}
            >
              {orgs.map((o) => (
                <SelectItem key={o.id} value={o.id} text={o.name} />
              ))}
            </Select>
            <TextInput
              id="new-tok-label"
              labelText={t('common.label')}
              placeholder={t('orgs.form.group_name_ph')}
              value={tokLabel}
              onChange={(e) => setTokLabel(e.target.value)}
            />
            <NumberInput
              id="new-tok-uses"
              label={t('orgs.form.max_uses')}
              min={0}
              value={tokMaxUses}
              onChange={(_, { value }) => setTokMaxUses(Number(value) || 0)}
            />
          </Stack>
        </ModalBody>
        <ModalFooter>
          <Button kind="secondary" onClick={() => setTokenModal(false)}>
            {t('common.cancel')}
          </Button>
          <Button kind="primary" disabled={busy} onClick={() => void handleCreateToken()}>
            {t('orgs.action.issue_token')}
          </Button>
        </ModalFooter>
      </ComposedModal>
    </div>
  );
}
