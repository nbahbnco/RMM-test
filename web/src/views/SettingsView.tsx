import { useEffect, useState } from 'react';
import {
  Button,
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
  TextInput,
  Tile,
} from '@carbon/react';
import { Copy, Download, Launch, Light, Moon } from '@carbon/icons-react';
import { apiJSON, formatBytes } from '../api/client';
import type { RustDeskRelayConfig } from '../api/types';
import { BrandingSection } from '../components/BrandingSection';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { LOCALE_LABELS, useI18n, type LocaleCode } from '../i18n';
import { MONO_FONTS, getMonoFontId, getMonoFontStack, setMonoFont } from '../monoFonts';

export function SettingsView() {
  const {
    mode,
    setMode,
    orgs,
    tokens,
    authStatus,
    builtinAgentMeta,
    setActiveView,
    notify,
  } = useConsole();

  const activeToken = tokens.find((t) => !t.revoked) || tokens[0];
  const releases = builtinAgentMeta?.releases ?? [];
  const [rdConfig, setRdConfig] = useState<RustDeskRelayConfig | null>(null);
  const [monoFontId, setMonoFontIdState] = useState(getMonoFontId);
  const { locale, enabledLocales, setLocale, t } = useI18n();

  useEffect(() => {
    void apiJSON<RustDeskRelayConfig>('/api/v1/rustdesk/config')
      .then(setRdConfig)
      .catch(() => setRdConfig(null));
  }, []);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('settings.title')}</h1>
            <PageHelpLink viewId="settings" />
          </div>
          <p className="rmm-page-subtitle">{t('settings.subtitle')}</p>
        </div>
      </div>

      <div className="rmm-grid-2" style={{ marginBottom: '1rem', alignItems: 'stretch' }}>
        <Tile style={{ height: '100%' }}>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                {t('settings.appearance.title')}
              </h2>
              <Tag size="sm" type="blue">
                IBM Carbon v11
              </Tag>
            </div>

            <div className="rmm-row">
              <Button
                kind={mode === 'light' ? 'primary' : 'secondary'}
                renderIcon={Light}
                onClick={() => setMode('light')}
              >
                {t('settings.appearance.light')}
              </Button>
              <Button
                kind={mode === 'dark' ? 'primary' : 'secondary'}
                renderIcon={Moon}
                onClick={() => setMode('dark')}
              >
                {t('settings.appearance.dark')}
              </Button>
            </div>

            <Select
              id="settings-locale-select"
              labelText={t('settings.appearance.language_label')}
              value={locale}
              onChange={(e) => {
                const next = e.target.value as LocaleCode;
                void setLocale(next).then(() => {
                  notify('success', t('app.language_switched', { label: LOCALE_LABELS[next] }));
                });
              }}
            >
              {enabledLocales.map((loc) => (
                <SelectItem key={loc} value={loc} text={`${LOCALE_LABELS[loc]} (${loc})`} />
              ))}
            </Select>

            <Select
              id="settings-mono-font"
              labelText={t('settings.appearance.mono_font_label')}
              value={monoFontId}
              onChange={(e) => {
                const next = e.target.value;
                setMonoFont(next);
                setMonoFontIdState(next);
                const label = MONO_FONTS.find((f) => f.id === next)?.label ?? next;
                notify('success', t('settings.appearance.mono_font_saved', { font: label }));
              }}
            >
              {MONO_FONTS.map((f) => (
                <SelectItem key={f.id} value={f.id} text={f.label} />
              ))}
            </Select>
            <div
              className="rmm-mono"
              style={{
                fontFamily: getMonoFontStack(monoFontId),
                fontSize: '0.8125rem',
                color: 'var(--cds-text-secondary)',
              }}
            >
              0O1lI · rmm-agent.exe --install
            </div>
          </Stack>
        </Tile>

        <div style={{ display: 'flex', flexDirection: 'column', gap: '1rem', height: '100%' }}>
          <Tile>
            <Stack gap={4}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <h2 className="rmm-section-title" style={{ margin: 0 }}>
                  {t('settings.auth.title')}
                </h2>
                <Button kind="ghost" size="sm" onClick={() => setActiveView('auth')}>
                  {t('settings.auth.open_btn')}
                </Button>
              </div>

              <div>
                <Tag size="sm" type={authStatus?.enforce_auth ? 'green' : 'warm-gray'}>
                  {authStatus?.enforce_auth
                    ? t('settings.auth.strict_rbac')
                    : t('settings.auth.open_mode')}
                </Tag>{' '}
                <Tag size="sm" type="blue">
                  {t('settings.auth.providers_count', {
                    count: authStatus?.enabled_providers?.length ?? 0,
                  })}
                </Tag>
              </div>

              <div style={{ fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
                {authStatus?.authenticated && authStatus.user
                  ? t('settings.auth.signed_in_as', {
                      email: authStatus.user.email,
                      role: authStatus.user.role,
                    })
                  : t('settings.auth.not_signed_in')}
              </div>
            </Stack>
          </Tile>

          <Tile style={{ flex: 1 }}>
            <Stack gap={4}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
                <h2 className="rmm-section-title" style={{ margin: 0 }}>
                  {t('settings.pki.title')}
                </h2>
                <Button kind="ghost" size="sm" onClick={() => setActiveView('orgs')}>
                  {t('settings.pki.manage_tokens')}
                </Button>
              </div>

              <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                <div style={{ flex: 1 }}>
                  <TextInput
                    id="settings-default-token"
                    labelText={t('settings.pki.default_token')}
                    readOnly
                    value={activeToken?.token || t('settings.pki.no_token')}
                    className="rmm-mono"
                  />
                </div>
                <Button
                  kind="secondary"
                  size="md"
                  renderIcon={Copy}
                  disabled={!activeToken}
                  onClick={() => {
                    if (activeToken) {
                      void navigator.clipboard.writeText(activeToken.token);
                      notify('success', t('app.token_copied'));
                    }
                  }}
                >
                  {t('common.copy')}
                </Button>
              </div>

              <div className="rmm-row" style={{ flexWrap: 'wrap', alignItems: 'center' }}>
                <Button
                  as="a"
                  href="/api/v1/ca.pem"
                  download="rmm-ca.pem"
                  kind="tertiary"
                  size="sm"
                  renderIcon={Download}
                >
                  Download Root CA (ca.pem)
                </Button>
                <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                  {orgs.length} organization(s) · {tokens.filter((t) => !t.revoked).length} active token(s)
                </span>
              </div>
            </Stack>
          </Tile>
        </div>
      </div>

      <TableContainer
        title={`Built-in Server Agent Binaries${builtinAgentMeta?.server_version ? ` (v${builtinAgentMeta.server_version})` : ''}`}
      >
        <Table size="sm">
          <TableHead>
            <TableRow>
              <TableHeader>{t('settings.col.platform')}</TableHeader>
              <TableHeader>{t('common.version')}</TableHeader>
              <TableHeader>{t('settings.col.sha_size')}</TableHeader>
              <TableHeader>{t('common.source')}</TableHeader>
              <TableHeader style={{ textAlign: 'right' }}>{t('settings.action.download')}</TableHeader>
            </TableRow>
          </TableHead>
          <TableBody>
            {releases.length === 0 && !builtinAgentMeta?.msi ? (
              <TableRow>
                <TableCell colSpan={5}>{t('settings.empty.binaries')}</TableCell>
              </TableRow>
            ) : (
              <>
                {builtinAgentMeta?.msi && (
                  <TableRow key="windows-amd64-msi">
                    <TableCell style={{ whiteSpace: 'nowrap' }}>
                      <strong>windows/amd64 MSI</strong>
                    </TableCell>
                    <TableCell style={{ whiteSpace: 'nowrap' }}>
                      <Tag size="sm" type="green">
                        WiX v{builtinAgentMeta.msi.version}
                      </Tag>
                    </TableCell>
                    <TableCell className="rmm-mono" style={{ whiteSpace: 'nowrap' }}>
                      {builtinAgentMeta.msi.sha256.slice(0, 14)}… · {formatBytes(builtinAgentMeta.msi.size_bytes)}
                    </TableCell>
                    <TableCell style={{ whiteSpace: 'nowrap' }}>
                      <Tag size="sm" type="cool-gray">
                        {builtinAgentMeta.msi.source}
                      </Tag>
                    </TableCell>
                    <TableCell style={{ whiteSpace: 'nowrap', textAlign: 'right' }}>
                      <Button
                        as="a"
                        href={builtinAgentMeta.msi.download_url || '/api/v1/agent-installer/windows/amd64'}
                        download={builtinAgentMeta.msi.filename}
                        kind="ghost"
                        size="sm"
                        renderIcon={Download}
                      >
                        Download MSI
                      </Button>
                    </TableCell>
                  </TableRow>
                )}
                {releases.map((b) => (
                  <TableRow key={`${b.os}-${b.arch}`}>
                    <TableCell style={{ whiteSpace: 'nowrap' }}>
                      <strong>
                        {b.os}/{b.arch}
                      </strong>
                    </TableCell>
                    <TableCell style={{ whiteSpace: 'nowrap' }}>
                      <Tag size="sm" type="blue">
                        v{b.version}
                      </Tag>
                    </TableCell>
                    <TableCell className="rmm-mono" style={{ whiteSpace: 'nowrap' }}>
                      {b.sha256.slice(0, 14)}… · {formatBytes(b.size_bytes)}
                    </TableCell>
                    <TableCell style={{ whiteSpace: 'nowrap' }}>
                      <Tag size="sm" type="cool-gray">
                        {b.source}
                      </Tag>
                    </TableCell>
                    <TableCell style={{ whiteSpace: 'nowrap', textAlign: 'right' }}>
                      <Button
                        as="a"
                        href={b.download_url || `/api/v1/agent-binary/${b.os}/${b.arch}`}
                        download={b.filename}
                        kind="ghost"
                        size="sm"
                        renderIcon={Download}
                      >
                        Download
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </>
            )}
          </TableBody>
        </Table>
      </TableContainer>

      <div style={{ marginTop: '1rem' }}>
        <BrandingSection />
      </div>

      <div style={{ marginTop: '1rem' }}>
        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', flexWrap: 'wrap', gap: '0.5rem' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                Self-Hosted RustDesk Relay (hbbs / hbbr) &amp; Bundled Installer
              </h2>
              <div className="rmm-row">
                <Tag size="sm" type={rdConfig?.enabled ? 'green' : 'cool-gray'}>
                  {rdConfig?.enabled ? `Self-Hosted · ${rdConfig.host}` : 'Relay Not Configured'}
                </Tag>
                <Tag size="sm" type={rdConfig?.installer_available ? (rdConfig.installer_sidecar ? 'purple' : 'blue') : 'warm-gray'}>
                  {rdConfig?.installer_available
                    ? rdConfig.installer_sidecar
                      ? 'Sidecar Fork MSI Bundled (RMMRustDesk)'
                      : 'Standard RustDesk MSI Bundled'
                    : 'No MSI Staged'}
                </Tag>
              </div>
            </div>

            <div className="rmm-grid-2">
              <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                <div style={{ flex: 1 }}>
                  <TextInput
                    id="settings-rd-key"
                    labelText={t('settings.rustdesk.relay_key')}
                    readOnly
                    value={rdConfig?.key || 'Waiting for hbbs keypair…'}
                    className="rmm-mono"
                  />
                </div>
                <Button
                  kind="secondary"
                  size="md"
                  renderIcon={Copy}
                  disabled={!rdConfig?.key}
                  onClick={() => {
                    if (rdConfig?.key) {
                      void navigator.clipboard.writeText(rdConfig.key);
                      notify('success', t('settings.notify.relay_key_copied'));
                    }
                  }}
                >
                  Copy Key
                </Button>
              </div>

              <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                <div style={{ flex: 1 }}>
                  <TextInput
                    id="settings-rd-cfg"
                    labelText={t('settings.rustdesk.config_string')}
                    readOnly
                    value={rdConfig?.config_string || 'Not configured'}
                    className="rmm-mono"
                  />
                </div>
                <Button
                  kind="secondary"
                  size="md"
                  renderIcon={Copy}
                  disabled={!rdConfig?.config_string}
                  onClick={() => {
                    if (rdConfig?.config_string) {
                      void navigator.clipboard.writeText(rdConfig.config_string);
                      notify('success', t('settings.notify.config_copied'));
                    }
                  }}
                >
                  Copy
                </Button>
              </div>
            </div>

            {rdConfig?.api && (
              <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
                <div style={{ flex: 1 }}>
                  <TextInput
                    id="settings-rd-api"
                    labelText={t('settings.rustdesk.api_url')}
                    readOnly
                    value={rdConfig.api}
                    className="rmm-mono"
                  />
                </div>
                <Button
                  kind="secondary"
                  size="md"
                  renderIcon={Copy}
                  onClick={() => {
                    if (rdConfig.api) {
                      void navigator.clipboard.writeText(rdConfig.api);
                      notify('success', t('settings.notify.api_url_copied'));
                    }
                  }}
                >
                  Copy URL
                </Button>
              </div>
            )}

            <div className="rmm-row" style={{ flexWrap: 'wrap' }}>
              {rdConfig?.config_uri && (
                <Button as="a" href={rdConfig.config_uri} kind="primary" size="sm" renderIcon={Launch}>
                  Configure Local RustDesk Client (rustdesk://config/…)
                </Button>
              )}
              {rdConfig?.installer_available && rdConfig.installer_url && (
                <Button
                  as="a"
                  href={rdConfig.installer_url}
                  download={rdConfig.installer_filename || 'rustdesk-windows-amd64.msi'}
                  kind="tertiary"
                  size="sm"
                  renderIcon={Download}
                >
                  Download Bundled Windows MSI ({rdConfig.installer_sha256?.slice(0, 12)}…)
                </Button>
              )}
              <span style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                Enrolled Windows agents automatically install &amp; configure the bundled MSI during{' '}
                <code>rmm-agent.exe install</code>.
              </span>
            </div>
          </Stack>
        </Tile>
      </div>
    </div>
  );
}
