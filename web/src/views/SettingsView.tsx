import { useEffect, useState } from 'react';
import {
  Button,
  InlineNotification,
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
import { useConsole } from '../context/ConsoleContext';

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

  useEffect(() => {
    void apiJSON<RustDeskRelayConfig>('/api/v1/rustdesk/config')
      .then(setRdConfig)
      .catch(() => setRdConfig(null));
  }, []);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <h1 className="rmm-page-title">Console &amp; Server Settings</h1>
          <p className="rmm-page-subtitle">
            IBM Carbon v11 appearance, authentication summary, PKI enrollment, and embedded agent binaries
          </p>
        </div>
      </div>

      <div className="rmm-grid-2" style={{ marginBottom: '1rem' }}>
        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                Console Appearance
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
                Gray 10 (Light)
              </Button>
              <Button
                kind={mode === 'dark' ? 'primary' : 'secondary'}
                renderIcon={Moon}
                onClick={() => setMode('dark')}
              >
                Gray 100 (Dark)
              </Button>
            </div>

            <InlineNotification
              kind="info"
              lowContrast
              hideCloseButton
              title="IBM Carbon Design System (@carbon/react)"
              subtitle="Powered by official Carbon v11 components, self-hosted IBM Plex fonts, and @xterm/xterm ConPTY."
            />
          </Stack>
        </Tile>

        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                Authentication &amp; Governance
              </h2>
              <Button kind="ghost" size="sm" onClick={() => setActiveView('auth')}>
                Open OIDC &amp; Auth
              </Button>
            </div>

            <div>
              <Tag size="sm" type={authStatus?.enforce_auth ? 'green' : 'warm-gray'}>
                {authStatus?.enforce_auth ? 'Strict RBAC Enforced' : 'Open Mode'}
              </Tag>{' '}
              <Tag size="sm" type="blue">
                {authStatus?.enabled_providers?.length ?? 0} OIDC Provider(s)
              </Tag>
            </div>

            <div style={{ fontSize: '0.875rem', color: 'var(--cds-text-secondary)' }}>
              {authStatus?.authenticated && authStatus.user
                ? `Signed in as ${authStatus.user.email} (${authStatus.user.role})`
                : 'Not currently signed in.'}
            </div>
          </Stack>
        </Tile>
      </div>

      <div className="rmm-grid-2">
        <Tile>
          <Stack gap={4}>
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
              <h2 className="rmm-section-title" style={{ margin: 0 }}>
                Server PKI &amp; Enrollment
              </h2>
              <Button kind="ghost" size="sm" onClick={() => setActiveView('orgs')}>
                Manage Tokens
              </Button>
            </div>

            <div className="rmm-row" style={{ alignItems: 'flex-end' }}>
              <div style={{ flex: 1 }}>
                <TextInput
                  id="settings-default-token"
                  labelText="Default Active Enrollment Token"
                  readOnly
                  value={activeToken?.token || 'No active enrollment token'}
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
                    notify('success', 'Enrollment token copied');
                  }
                }}
              >
                Copy
              </Button>
            </div>

            <div className="rmm-row">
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

        <TableContainer
          title={`Built-in Server Agent Binaries${builtinAgentMeta?.server_version ? ` (v${builtinAgentMeta.server_version})` : ''}`}
        >
          <Table size="sm">
            <TableHead>
              <TableRow>
                <TableHeader>Platform</TableHeader>
                <TableHeader>SHA-256 / Size</TableHeader>
                <TableHeader>Download</TableHeader>
              </TableRow>
            </TableHead>
            <TableBody>
              {releases.length === 0 && !builtinAgentMeta?.msi ? (
                <TableRow>
                  <TableCell colSpan={3}>No bundled agent binaries detected.</TableCell>
                </TableRow>
              ) : (
                <>
                  {builtinAgentMeta?.msi && (
                    <TableRow key="windows-amd64-msi">
                      <TableCell>
                        <strong>windows/amd64 MSI</strong>{' '}
                        <Tag size="sm" type="green">
                          WiX v{builtinAgentMeta.msi.version}
                        </Tag>
                      </TableCell>
                      <TableCell className="rmm-mono">
                        {builtinAgentMeta.msi.sha256.slice(0, 14)}… · {formatBytes(builtinAgentMeta.msi.size_bytes)}
                      </TableCell>
                      <TableCell>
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
                      <TableCell>
                        <strong>
                          {b.os}/{b.arch}
                        </strong>{' '}
                        <Tag size="sm" type="blue">
                          v{b.version}
                        </Tag>
                      </TableCell>
                      <TableCell className="rmm-mono">
                        {b.sha256.slice(0, 14)}… · {formatBytes(b.size_bytes)}
                      </TableCell>
                      <TableCell>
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
                    labelText="Relay Public Key (id_ed25519.pub)"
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
                      notify('success', 'RustDesk relay public key copied');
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
                    labelText="Encoded Client Config (--config string)"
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
                      notify('success', 'RustDesk --config string copied');
                    }
                  }}
                >
                  Copy
                </Button>
              </div>
            </div>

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
