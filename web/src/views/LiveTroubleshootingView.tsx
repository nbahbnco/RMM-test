import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Button,
  ComposedModal,
  InlineNotification,
  ModalBody,
  ModalFooter,
  ModalHeader,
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
  TableToolbarSearch,
  Tag,
  TextInput,
  Tile,
} from '@carbon/react';
import {
  ArrowUp,
  Close,
  Copy,
  Download,
  Folder,
  FolderAdd,
  Launch,
  Play,
  Renew,
  StopFilledAlt,
  Terminal as TerminalIcon,
  TrashCan,
  Upload,
  View,
} from '@carbon/icons-react';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import { apiJSON, formatBytes } from '../api/client';
import type { FileEntry, ProcessInfo, RustDeskJITResponse, ServiceInfo } from '../api/types';
import { PageHelpLink } from '../components/PageHelpLink';
import { useConsole } from '../context/ConsoleContext';
import { useI18n } from '../i18n';

export function LiveTroubleshootingView() {
  const { agents, liveAgentId, setLiveAgentId, notify } = useConsole();
  const { t } = useI18n();

  const selectedAgent = useMemo(
    () => agents.find((a) => a.id === liveAgentId) || null,
    [agents, liveAgentId],
  );

  // RustDesk JIT
  const [rdPanel, setRdPanel] = useState<RustDeskJITResponse | null>(null);
  const [rdBusy, setRdBusy] = useState(false);
  const [rdScrubBusy, setRdScrubBusy] = useState(false);

  // Interactive ConPTY xterm.js state
  const [shell, setShell] = useState<string>('powershell');
  const [termStatus, setTermStatus] = useState<'disconnected' | 'connecting' | 'connected'>(
    'disconnected',
  );
  const termHostRef = useRef<HTMLDivElement | null>(null);
  const xtermRef = useRef<Terminal | null>(null);
  const fitRef = useRef<FitAddon | null>(null);
  const wsRef = useRef<WebSocket | null>(null);

  // Backstage: Processes
  const [processes, setProcesses] = useState<ProcessInfo[]>([]);
  const [procSearch, setProcSearch] = useState('');
  const [procLoading, setProcLoading] = useState(false);

  // Backstage: Services
  const [services, setServices] = useState<ServiceInfo[]>([]);
  const [svcSearch, setSvcSearch] = useState('');
  const [svcLoading, setSvcLoading] = useState(false);

  // Backstage: File Browser
  const [fsPath, setFsPath] = useState('');
  const [fsParent, setFsParent] = useState('');
  const [fsEntries, setFsEntries] = useState<FileEntry[]>([]);
  const [fsLoading, setFsLoading] = useState(false);
  const [mkdirOpen, setMkdirOpen] = useState(false);
  const [mkdirName, setMkdirName] = useState('');
  const [previewTitle, setPreviewTitle] = useState('');
  const [previewText, setPreviewText] = useState('');
  const [previewOpen, setPreviewOpen] = useState(false);
  const fileUploadRef = useRef<HTMLInputElement | null>(null);

  // Default shell to OS when switching agent
  useEffect(() => {
    if (selectedAgent) {
      setShell(selectedAgent.os === 'windows' ? 'powershell' : 'bash');
    }
  }, [selectedAgent]);

  // Initialize xterm.js once
  useEffect(() => {
    if (!termHostRef.current || xtermRef.current) return;
    const term = new Terminal({
      cursorBlink: true,
      fontFamily: '"Intel One Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace',
      fontSize: 13,
      lineHeight: 1.35,
      theme: {
        background: '#161616',
        foreground: '#f4f4f4',
        cursor: '#0f62fe',
        selectionBackground: '#002d9c',
        black: '#161616',
        red: '#fa4d56',
        green: '#42be65',
        yellow: '#f1c21b',
        blue: '#4589ff',
        magenta: '#be95ff',
        cyan: '#3ddbd9',
        white: '#f4f4f4',
      },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(termHostRef.current);
    fit.fit();
    term.writeln('\x1b[90mSelect an online endpoint and click "Connect Shell" to launch an interactive ConPTY/PTY session.\x1b[0m');

    term.onData((data) => {
      const ws = wsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'input', data }));
      }
    });

    const onResize = () => {
      fit.fit();
      const ws = wsRef.current;
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    };
    window.addEventListener('resize', onResize);

    xtermRef.current = term;
    fitRef.current = fit;

    return () => {
      window.removeEventListener('resize', onResize);
      wsRef.current?.close();
      wsRef.current = null;
      term.dispose();
      xtermRef.current = null;
      fitRef.current = null;
    };
  }, []);

  const disconnectTerminal = useCallback(() => {
    if (wsRef.current) {
      try {
        if (wsRef.current.readyState === WebSocket.OPEN) {
          wsRef.current.send(JSON.stringify({ type: 'close' }));
        }
        wsRef.current.close();
      } catch {
        // ignore
      }
      wsRef.current = null;
    }
    setTermStatus('disconnected');
  }, []);

  const connectTerminal = useCallback(() => {
    if (!selectedAgent || !selectedAgent.online) {
      notify('warning', t('live.notify.endpoint_offline'), 'Select an online endpoint before opening a terminal.');
      return;
    }
    disconnectTerminal();
    const term = xtermRef.current;
    const fit = fitRef.current;
    if (fit) fit.fit();
    const cols = term?.cols || 120;
    const rows = term?.rows || 34;

    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    const wsURL = `${proto}//${window.location.host}/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/terminal/ws?shell=${encodeURIComponent(shell)}&cols=${cols}&rows=${rows}`;

    setTermStatus('connecting');
    term?.clear();
    term?.writeln(`\x1b[36mConnecting ${shell} ConPTY to ${selectedAgent.hostname}…\x1b[0m`);

    const ws = new WebSocket(wsURL);
    wsRef.current = ws;

    ws.onmessage = (ev) => {
      try {
        const msg = JSON.parse(ev.data) as {
          type: string;
          data?: string;
          hostname?: string;
          shell?: string;
          exit_code?: number;
          error?: string;
        };
        if (msg.type === 'ready') {
          setTermStatus('connected');
          term?.writeln(
            `\x1b[32mConnected to ${msg.hostname || selectedAgent.hostname} (${msg.shell || shell})\x1b[0m\r\n`,
          );
          term?.focus();
          if (fit && term) {
            fit.fit();
            ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
          }
        } else if (msg.type === 'output' && msg.data) {
          term?.write(msg.data);
        } else if (msg.type === 'closed') {
          term?.writeln(
            `\r\n\x1b[33m[Session closed · exit ${msg.exit_code ?? 0}${msg.error ? ` · ${msg.error}` : ''}]\x1b[0m`,
          );
          setTermStatus('disconnected');
        }
      } catch {
        term?.write(String(ev.data));
      }
    };

    ws.onerror = () => {
      term?.writeln('\r\n\x1b[31m[WebSocket transport error]\x1b[0m');
      setTermStatus('disconnected');
    };

    ws.onclose = () => {
      setTermStatus('disconnected');
      if (wsRef.current === ws) wsRef.current = null;
    };
  }, [disconnectTerminal, notify, selectedAgent, shell]);

  const sendCtrl = (seq: string) => {
    if (wsRef.current && wsRef.current.readyState === WebSocket.OPEN) {
      wsRef.current.send(JSON.stringify({ type: 'input', data: seq }));
      xtermRef.current?.focus();
    }
  };

  // Disconnect if agent changes
  useEffect(() => {
    disconnectTerminal();
    setProcesses([]);
    setServices([]);
    setFsEntries([]);
    setFsPath('');
    setFsParent('');
    setRdPanel(null);
  }, [liveAgentId, disconnectTerminal]);

  const loadProcesses = async () => {
    if (!selectedAgent) return;
    setProcLoading(true);
    try {
      const res = await apiJSON<{ processes: ProcessInfo[] }>(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/processes`,
      );
      setProcesses(res.processes || []);
    } catch (ex) {
      notify('error', t('live.notify.list_processes_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setProcLoading(false);
    }
  };

  const killProcess = async (p: ProcessInfo) => {
    if (!selectedAgent) return;
    if (!window.confirm(`Terminate process ${p.name} (PID ${p.pid})?`)) return;
    try {
      await apiJSON(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/processes/${p.pid}/kill`,
        { method: 'POST' },
      );
      notify('success', t('live.notify.process_terminated'), `${p.name} (PID ${p.pid})`);
      await loadProcesses();
    } catch (ex) {
      notify('error', t('live.notify.kill_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const loadServices = async () => {
    if (!selectedAgent) return;
    setSvcLoading(true);
    try {
      const res = await apiJSON<{ services: ServiceInfo[] }>(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/services`,
      );
      setServices(res.services || []);
    } catch (ex) {
      notify('error', t('live.notify.list_services_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setSvcLoading(false);
    }
  };

  const serviceAction = async (svcName: string, action: 'start' | 'stop' | 'restart') => {
    if (!selectedAgent) return;
    try {
      await apiJSON(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/services/${encodeURIComponent(svcName)}/${action}`,
        { method: 'POST' },
      );
      notify('success', `Service ${action}`, svcName);
      await loadServices();
    } catch (ex) {
      notify('error', `Service ${action} failed`, ex instanceof Error ? ex.message : String(ex));
    }
  };

  const loadFiles = async (pathArg = '') => {
    if (!selectedAgent) return;
    setFsLoading(true);
    try {
      const q = pathArg ? `?path=${encodeURIComponent(pathArg)}` : '';
      const res = await apiJSON<{ path: string; parent_path?: string; entries: FileEntry[] }>(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/files${q}`,
      );
      setFsPath(res.path || '');
      setFsParent(res.parent_path || '');
      setFsEntries(res.entries || []);
    } catch (ex) {
      notify('error', t('live.notify.file_browser_error'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setFsLoading(false);
    }
  };

  const previewFile = async (entry: FileEntry) => {
    if (!selectedAgent) return;
    try {
      const res = await fetch(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/files/download?path=${encodeURIComponent(entry.path)}&preview=1`,
        { credentials: 'same-origin' },
      );
      const text = await res.text();
      if (!res.ok) throw new Error(text || `HTTP ${res.status}`);
      setPreviewTitle(entry.path);
      setPreviewText(text);
      setPreviewOpen(true);
    } catch (ex) {
      notify('error', t('live.notify.preview_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleMkdir = async () => {
    if (!selectedAgent || !mkdirName.trim()) return;
    const sep = selectedAgent.os === 'windows' ? '\\' : '/';
    const full = fsPath ? `${fsPath.replace(/[\\/]+$/, '')}${sep}${mkdirName.trim()}` : mkdirName.trim();
    try {
      await apiJSON(`/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/files/mkdir`, {
        method: 'POST',
        body: JSON.stringify({ path: full }),
      });
      setMkdirName('');
      setMkdirOpen(false);
      notify('success', t('live.notify.dir_created'), full);
      await loadFiles(fsPath);
    } catch (ex) {
      notify('error', t('live.notify.create_dir_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file || !selectedAgent || !fsPath) return;
    const sep = selectedAgent.os === 'windows' ? '\\' : '/';
    const dest = `${fsPath.replace(/[\\/]+$/, '')}${sep}${file.name}`;
    const fd = new FormData();
    fd.append('path', dest);
    fd.append('file', file);
    try {
      await apiJSON(`/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/files/upload`, {
        method: 'POST',
        body: fd,
      });
      notify('success', t('live.notify.file_uploaded'), dest);
      await loadFiles(fsPath);
    } catch (ex) {
      notify('error', t('live.notify.upload_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const handleDeleteFile = async (entry: FileEntry) => {
    if (!selectedAgent) return;
    if (!window.confirm(`Delete "${entry.path}"?`)) return;
    try {
      await apiJSON(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/files?path=${encodeURIComponent(entry.path)}`,
        { method: 'DELETE' },
      );
      notify('success', t('live.notify.deleted'), entry.name);
      await loadFiles(fsPath);
    } catch (ex) {
      notify('error', t('live.notify.delete_failed'), ex instanceof Error ? ex.message : String(ex));
    }
  };

  const triggerRustDeskJIT = async () => {
    if (!selectedAgent) return;
    setRdBusy(true);
    try {
      const res = await apiJSON<RustDeskJITResponse>(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/rustdesk-jit`,
        { method: 'POST' },
      );
      setRdPanel(res);
      notify('success', t('live.notify.otp_rotated'), res.rustdesk_id ? `Peer ID ${res.rustdesk_id}` : `Job ${res.job_id.slice(0, 8)}`);
    } catch (ex) {
      notify('error', t('live.notify.rustdesk_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setRdBusy(false);
    }
  };

  const scrubRustDeskOTP = async () => {
    if (!selectedAgent) return;
    setRdScrubBusy(true);
    try {
      await apiJSON(
        `/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/rustdesk-jit/scrub`,
        { method: 'POST' },
      );
      setRdPanel(null);
      notify('success', t('live.notify.otp_scrubbed'), 'Replaced endpoint password with an unknown throwaway secret');
    } catch (ex) {
      notify('error', t('live.notify.otp_scrub_failed'), ex instanceof Error ? ex.message : String(ex));
    } finally {
      setRdScrubBusy(false);
    }
  };

  const filteredProcs = useMemo(() => {
    const q = procSearch.trim().toLowerCase();
    if (!q) return processes;
    return processes.filter(
      (p) =>
        p.name.toLowerCase().includes(q) ||
        String(p.pid).includes(q) ||
        (p.username || '').toLowerCase().includes(q) ||
        (p.exe_path || '').toLowerCase().includes(q),
    );
  }, [processes, procSearch]);

  const filteredSvcs = useMemo(() => {
    const q = svcSearch.trim().toLowerCase();
    if (!q) return services;
    return services.filter(
      (s) =>
        s.name.toLowerCase().includes(q) ||
        s.display_name.toLowerCase().includes(q) ||
        s.status.toLowerCase().includes(q),
    );
  }, [services, svcSearch]);

  return (
    <div>
      <div className="rmm-page-header">
        <div>
          <div style={{ display: 'flex', alignItems: 'center', gap: '0.5rem', flexWrap: 'wrap' }}>
            <h1 className="rmm-page-title">{t('live.title')}</h1>
            <PageHelpLink viewId="live" />
          </div>
          <p className="rmm-page-subtitle">{t('live.subtitle')}</p>
        </div>
      </div>

      <Tile style={{ marginBottom: '1rem' }}>
        <div
          style={{
            display: 'flex',
            justifyContent: 'space-between',
            alignItems: 'flex-end',
            gap: '1rem',
            flexWrap: 'wrap',
          }}
        >
          <div className="rmm-row" style={{ flex: 1, minWidth: '280px' }}>
            <Select
              id="live-agent-select"
              labelText={t('live.target_endpoint')}
              value={liveAgentId}
              onChange={(e) => setLiveAgentId(e.target.value)}
              style={{ minWidth: '280px' }}
            >
              {agents.length === 0 && <SelectItem value="" text={t('live.no_endpoints')} />}
              {agents.map((a) => (
                <SelectItem
                  key={a.id}
                  value={a.id}
                  text={`${a.hostname} (${a.online ? t('common.online') : t('common.offline')} · ${a.os}/${a.arch})`}
                />
              ))}
            </Select>
            {selectedAgent && (
              <Tag size="md" type={selectedAgent.online ? 'green' : 'red'}>
                {selectedAgent.online ? t('common.online') : t('common.offline')}
              </Tag>
            )}
          </div>

          <Button
            kind="tertiary"
            size="md"
            renderIcon={Launch}
            disabled={!selectedAgent?.online || rdBusy}
            onClick={() => void triggerRustDeskJIT()}
          >
            {rdBusy ? t('live.rustdesk_rotating') : t('live.rustdesk_jit')}
          </Button>
        </div>

        {rdPanel && (
          <div style={{ marginTop: '1rem' }}>
            <InlineNotification
              kind="info"
              lowContrast
              title={`RustDesk Ready · Peer ID: ${rdPanel.rustdesk_id || '(fetching…)'}${rdPanel.server_host ? ` · Relay: ${rdPanel.server_host}` : ''}`}
              subtitle={`One-Time Password: ${rdPanel.ephemeral_otp}${rdPanel.server_key ? ` · Key: ${rdPanel.server_key.slice(0, 18)}…` : ''}${rdPanel.expires_at ? ` · Auto-scrubs at ${new Date(rdPanel.expires_at).toLocaleTimeString()} (${rdPanel.ttl_minutes ?? 15}m)` : ''}`}
              onClose={() => setRdPanel(null)}
            />
            <div className="rmm-row" style={{ marginTop: '0.5rem', flexWrap: 'wrap' }}>
              {rdPanel.rustdesk_id && (
                <Button
                  as="a"
                  href={rdPanel.launch_uri || `rustdesk://${encodeURIComponent(rdPanel.rustdesk_id)}`}
                  kind="primary"
                  size="sm"
                  renderIcon={Launch}
                >
                  {rdPanel.server_host ? t('live.rustdesk_launch_direct') : t('live.rustdesk_open_uri')}
                </Button>
              )}
              {rdPanel.config_uri && (
                <Button
                  as="a"
                  href={rdPanel.config_uri}
                  kind="tertiary"
                  size="sm"
                  renderIcon={Launch}
                >
                  {t('live.rustdesk_configure_client')}
                </Button>
              )}
              <Button
                kind="secondary"
                size="sm"
                renderIcon={Copy}
                onClick={() => {
                  void navigator.clipboard.writeText(rdPanel.ephemeral_otp);
                  notify('success', t('live.notify.otp_copied'));
                }}
              >
                {t('live.rustdesk_copy_otp')}
              </Button>
              {rdPanel.server_key && (
                <Button
                  kind="ghost"
                  size="sm"
                  renderIcon={Copy}
                  onClick={() => {
                    void navigator.clipboard.writeText(rdPanel.server_key || '');
                    notify('success', t('live.notify.relay_key_copied'));
                  }}
                >
                  {t('live.rustdesk_copy_key')}
                </Button>
              )}
              {rdPanel.cli_command && (
                <Button
                  kind="ghost"
                  size="sm"
                  renderIcon={Copy}
                  onClick={() => {
                    void navigator.clipboard.writeText(rdPanel.cli_command || '');
                    notify('success', t('live.notify.cli_copied'));
                  }}
                >
                  {t('live.rustdesk_copy_cli')}
                </Button>
              )}
              <Button
                kind="danger--ghost"
                size="sm"
                disabled={rdScrubBusy}
                onClick={() => void scrubRustDeskOTP()}
              >
                {rdScrubBusy ? t('live.rustdesk_scrubbing') : t('live.rustdesk_scrub')}
              </Button>
            </div>
          </div>
        )}
      </Tile>

      <Tabs
        onChange={({ selectedIndex }) => {
          if (selectedIndex === 0) {
            window.setTimeout(() => fitRef.current?.fit(), 50);
          } else if (selectedIndex === 1 && processes.length === 0 && selectedAgent?.online) {
            void loadProcesses();
          } else if (selectedIndex === 2 && services.length === 0 && selectedAgent?.online) {
            void loadServices();
          } else if (selectedIndex === 3 && fsEntries.length === 0 && selectedAgent?.online) {
            void loadFiles('');
          }
        }}
      >
        <TabList aria-label={t('live.aria.tools')}>
          <Tab>{t('live.tab.terminal')}</Tab>
          <Tab>Task Manager ({processes.length})</Tab>
          <Tab>Services ({services.length})</Tab>
          <Tab>{t('live.tab.files')}</Tab>
        </TabList>

        <TabPanels>
          <TabPanel>
            <Tile>
              <div
                style={{
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  gap: '0.75rem',
                  flexWrap: 'wrap',
                  marginBottom: '0.75rem',
                }}
              >
                <div className="rmm-row">
                  <Select
                    id="live-shell-select"
                    labelText=""
                    hideLabel
                    size="sm"
                    value={shell}
                    onChange={(e) => setShell(e.target.value)}
                    style={{ minWidth: '185px' }}
                  >
                    <SelectItem value="powershell" text="Windows PowerShell 5.1" />
                    <SelectItem value="cmd" text="Command Prompt (cmd.exe)" />
                    <SelectItem value="pwsh" text="PowerShell 7 (pwsh)" />
                    <SelectItem value="bash" text="Linux / POSIX Bash" />
                  </Select>

                  {termStatus === 'disconnected' ? (
                    <Button
                      kind="primary"
                      size="sm"
                      renderIcon={TerminalIcon}
                      disabled={!selectedAgent?.online}
                      onClick={connectTerminal}
                    >
                      Connect Shell
                    </Button>
                  ) : (
                    <Button
                      kind="danger"
                      size="sm"
                      renderIcon={Close}
                      onClick={disconnectTerminal}
                    >
                      Disconnect
                    </Button>
                  )}

                  <Tag
                    size="sm"
                    type={
                      termStatus === 'connected'
                        ? 'green'
                        : termStatus === 'connecting'
                          ? 'blue'
                          : 'cool-gray'
                    }
                  >
                    {termStatus}
                  </Tag>
                </div>

                <div className="rmm-row">
                  <Button
                    kind="secondary"
                    size="sm"
                    disabled={termStatus !== 'connected'}
                    onClick={() => sendCtrl('\x03')}
                  >
                    Ctrl+C
                  </Button>
                  <Button
                    kind="secondary"
                    size="sm"
                    disabled={termStatus !== 'connected'}
                    onClick={() => sendCtrl('\x0c')}
                  >
                    Ctrl+L
                  </Button>
                  <Button
                    kind="ghost"
                    size="sm"
                    onClick={() => xtermRef.current?.clear()}
                  >
                    Clear
                  </Button>
                </div>
              </div>

              <div ref={termHostRef} className="rmm-xterm-shell" />
            </Tile>
          </TabPanel>

          <TabPanel>
            <TableContainer title={`Live Processes (${filteredProcs.length})`}>
              <TableToolbar>
                <TableToolbarContent>
                  <TableToolbarSearch
                    persistent
                    placeholder={t('live.filter.processes')}
                    value={procSearch}
                    onChange={(e) => setProcSearch(typeof e === 'string' ? e : e.target.value)}
                  />
                  <Button
                    kind="primary"
                    size="sm"
                    renderIcon={Renew}
                    disabled={!selectedAgent?.online || procLoading}
                    onClick={() => void loadProcesses()}
                  >
                    {procLoading ? 'Loading…' : 'Refresh'}
                  </Button>
                </TableToolbarContent>
              </TableToolbar>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>PID</TableHeader>
                    <TableHeader>{t('live.col.process')}</TableHeader>
                    <TableHeader>{t('live.col.user')}</TableHeader>
                    <TableHeader>{t('live.col.memory')}</TableHeader>
                    <TableHeader>{t('live.col.threads')}</TableHeader>
                    <TableHeader>{t('common.action')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {filteredProcs.map((p) => (
                    <TableRow key={p.pid}>
                      <TableCell className="rmm-mono">{p.pid}</TableCell>
                      <TableCell>
                        <div style={{ fontWeight: 600 }}>{p.name}</div>
                        {p.exe_path && (
                          <div className="rmm-mono" style={{ fontSize: '0.7rem', color: 'var(--cds-text-secondary)' }}>
                            {p.exe_path}
                          </div>
                        )}
                      </TableCell>
                      <TableCell className="rmm-mono">{p.username || '-'}</TableCell>
                      <TableCell className="rmm-mono">{p.memory_mb.toFixed(1)} MB</TableCell>
                      <TableCell className="rmm-mono">{p.threads}</TableCell>
                      <TableCell>
                        <Button
                          kind="danger--ghost"
                          size="sm"
                          disabled={p.pid <= 4 || p.name.toLowerCase() === 'rmm-agent.exe'}
                          onClick={() => void killProcess(p)}
                        >
                          End Task
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer title={`OS Services (${filteredSvcs.length})`}>
              <TableToolbar>
                <TableToolbarContent>
                  <TableToolbarSearch
                    persistent
                    placeholder={t('live.filter.services')}
                    value={svcSearch}
                    onChange={(e) => setSvcSearch(typeof e === 'string' ? e : e.target.value)}
                  />
                  <Button
                    kind="primary"
                    size="sm"
                    renderIcon={Renew}
                    disabled={!selectedAgent?.online || svcLoading}
                    onClick={() => void loadServices()}
                  >
                    {svcLoading ? 'Loading…' : 'Refresh'}
                  </Button>
                </TableToolbarContent>
              </TableToolbar>
              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('live.col.service')}</TableHeader>
                    <TableHeader>{t('common.status')}</TableHeader>
                    <TableHeader>{t('live.col.startup')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {filteredSvcs.map((s) => {
                    const isSelf = s.name.toLowerCase() === 'rmmagent';
                    return (
                      <TableRow key={s.name}>
                        <TableCell>
                          <div style={{ fontWeight: 600 }}>{s.display_name || s.name}</div>
                          <div className="rmm-mono" style={{ fontSize: '0.75rem', color: 'var(--cds-text-secondary)' }}>
                            {s.name}
                          </div>
                        </TableCell>
                        <TableCell>
                          <Tag size="sm" type={s.status === 'running' ? 'green' : 'cool-gray'}>
                            {s.status}
                          </Tag>
                        </TableCell>
                        <TableCell className="rmm-mono">{s.start_type}</TableCell>
                        <TableCell>
                          <div style={{ display: 'flex', gap: '0.25rem' }}>
                            <Button
                              kind="ghost"
                              size="sm"
                              hasIconOnly
                              renderIcon={Play}
                              iconDescription="Start"
                              disabled={s.status === 'running'}
                              onClick={() => void serviceAction(s.name, 'start')}
                            />
                            <Button
                              kind="ghost"
                              size="sm"
                              hasIconOnly
                              renderIcon={StopFilledAlt}
                              iconDescription="Stop"
                              disabled={isSelf || s.status !== 'running'}
                              onClick={() => void serviceAction(s.name, 'stop')}
                            />
                            <Button
                              kind="ghost"
                              size="sm"
                              hasIconOnly
                              renderIcon={Renew}
                              iconDescription="Restart"
                              disabled={isSelf}
                              onClick={() => void serviceAction(s.name, 'restart')}
                            />
                          </div>
                        </TableCell>
                      </TableRow>
                    );
                  })}
                </TableBody>
              </Table>
            </TableContainer>
          </TabPanel>

          <TabPanel>
            <TableContainer
              title={fsPath ? `Remote Files · ${fsPath}` : 'Remote File Browser (Drives / Root)'}
            >
              <TableToolbar>
                <TableToolbarContent>
                  <Button
                    kind="ghost"
                    size="sm"
                    renderIcon={ArrowUp}
                    disabled={!fsPath}
                    onClick={() => void loadFiles(fsParent)}
                  >
                    Up
                  </Button>
                  <Button
                    kind="ghost"
                    size="sm"
                    renderIcon={FolderAdd}
                    disabled={!fsPath}
                    onClick={() => setMkdirOpen(true)}
                  >
                    New Folder
                  </Button>
                  <Button
                    kind="ghost"
                    size="sm"
                    renderIcon={Upload}
                    disabled={!fsPath}
                    onClick={() => fileUploadRef.current?.click()}
                  >
                    Upload
                  </Button>
                  <input
                    ref={fileUploadRef}
                    type="file"
                    style={{ display: 'none' }}
                    onChange={(e) => void handleUpload(e)}
                  />
                  <Button
                    kind="primary"
                    size="sm"
                    renderIcon={Renew}
                    disabled={!selectedAgent?.online || fsLoading}
                    onClick={() => void loadFiles(fsPath)}
                  >
                    {fsLoading ? 'Loading…' : 'Refresh'}
                  </Button>
                </TableToolbarContent>
              </TableToolbar>

              <Table size="sm">
                <TableHead>
                  <TableRow>
                    <TableHeader>{t('common.name')}</TableHeader>
                    <TableHeader>{t('common.size')}</TableHeader>
                    <TableHeader>{t('common.actions')}</TableHeader>
                  </TableRow>
                </TableHead>
                <TableBody>
                  {fsEntries.map((fe) => (
                    <TableRow key={fe.path}>
                      <TableCell>
                        {fe.is_dir ? (
                          <Button
                            kind="ghost"
                            size="sm"
                            renderIcon={Folder}
                            onClick={() => void loadFiles(fe.path)}
                          >
                            {fe.name}
                          </Button>
                        ) : (
                          <span className="rmm-mono">{fe.name}</span>
                        )}
                      </TableCell>
                      <TableCell className="rmm-mono">
                        {fe.is_dir ? '<DIR>' : formatBytes(fe.size_bytes)}
                      </TableCell>
                      <TableCell>
                        <div style={{ display: 'flex', gap: '0.25rem' }}>
                          {!fe.is_dir && selectedAgent && (
                            <>
                              <Button
                                kind="ghost"
                                size="sm"
                                hasIconOnly
                                renderIcon={View}
                                iconDescription="Preview text"
                                onClick={() => void previewFile(fe)}
                              />
                              <Button
                                as="a"
                                href={`/api/v1/agents/${encodeURIComponent(selectedAgent.id)}/backstage/files/download?path=${encodeURIComponent(fe.path)}`}
                                kind="ghost"
                                size="sm"
                                hasIconOnly
                                renderIcon={Download}
                                iconDescription="Download file"
                              />
                            </>
                          )}
                          <Button
                            kind="danger--ghost"
                            size="sm"
                            hasIconOnly
                            renderIcon={TrashCan}
                            iconDescription="Delete"
                            onClick={() => void handleDeleteFile(fe)}
                          />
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

      <ComposedModal open={mkdirOpen} onClose={() => setMkdirOpen(false)} size="sm">
        <ModalHeader label="Remote Filesystem" title={t('live.action.create_dir')} />
        <ModalBody>
          <TextInput
            id="mkdir-name"
            labelText={t('live.form.folder_name')}
            value={mkdirName}
            onChange={(e) => setMkdirName(e.target.value)}
          />
        </ModalBody>
        <ModalFooter>
          <Button kind="secondary" onClick={() => setMkdirOpen(false)}>
            Cancel
          </Button>
          <Button kind="primary" onClick={() => void handleMkdir()}>
            Create
          </Button>
        </ModalFooter>
      </ComposedModal>

      <ComposedModal open={previewOpen} onClose={() => setPreviewOpen(false)} size="lg">
        <ModalHeader label="Remote File Preview" title={previewTitle} />
        <ModalBody>
          <Stack gap={3}>
            <pre
              className="rmm-mono"
              style={{
                background: '#161616',
                color: '#f4f4f4',
                padding: '1rem',
                maxHeight: '60vh',
                overflow: 'auto',
                fontSize: '0.75rem',
                margin: 0,
              }}
            >
              {previewText}
            </pre>
          </Stack>
        </ModalBody>
        <ModalFooter>
          <Button kind="primary" onClick={() => setPreviewOpen(false)}>
            Close
          </Button>
        </ModalFooter>
      </ComposedModal>
    </div>
  );
}
