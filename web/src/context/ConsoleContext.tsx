import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { apiJSON, registerAuthRequiredHandler } from '../api/client';
import type {
  Agent,
  AuthStatus,
  BuiltinAgentMeta,
  CarbonMode,
  ComputerGroup,
  EnrollmentToken,
  Job,
  Organization,
  OrgGroup,
  Script,
  UIBranding,
  ViewId,
} from '../api/types';
import { applyBrandingToDOM, DEFAULT_BRANDING } from '../components/brandingTheme';

export interface ToastMessage {
  id: number;
  kind: 'success' | 'error' | 'info' | 'warning';
  title: string;
  subtitle?: string;
}

interface ConsoleContextValue {
  mode: CarbonMode;
  carbonTheme: 'g10' | 'g100';
  setMode: (m: CarbonMode) => void;
  toggleMode: () => void;

  activeView: ViewId;
  setActiveView: (v: ViewId) => void;
  docTarget: Exclude<ViewId, 'docs'> | null;
  openDocsFor: (viewId: Exclude<ViewId, 'docs'>) => void;
  clearDocTarget: () => void;
  liveAgentId: string;
  setLiveAgentId: (id: string) => void;
  openLiveForAgent: (agentId: string) => void;

  selectedAgentIds: string[];
  setSelectedAgentIds: React.Dispatch<React.SetStateAction<string[]>>;
  toggleAgentSelection: (id: string) => void;
  selectAllAgents: (ids: string[]) => void;
  clearSelectedAgents: () => void;

  agents: Agent[];
  orgs: Organization[];
  groups: ComputerGroup[];
  orgGroups: OrgGroup[];
  tokens: EnrollmentToken[];
  scripts: Script[];
  jobs: Job[];
  authStatus: AuthStatus | null;
  builtinAgentMeta: BuiltinAgentMeta | null;
  branding: UIBranding;
  setBranding: (b: UIBranding) => void;
  refreshBranding: () => Promise<void>;
  loading: boolean;
  refreshAll: () => Promise<void>;

  authModalOpen: boolean;
  setAuthModalOpen: (open: boolean) => void;
  logout: () => Promise<void>;

  drawerOpen: boolean;
  setDrawerOpen: (open: boolean) => void;
  drawerJob: Job | null;
  drawerOutput: string;
  drawerStreaming: boolean;
  openJobInDrawer: (job: Job) => void;
  clearDrawer: () => void;

  toast: ToastMessage | null;
  notify: (kind: ToastMessage['kind'], title: string, subtitle?: string) => void;
  clearToast: () => void;
}

const ConsoleContext = createContext<ConsoleContextValue | null>(null);

function resolveInitialMode(): CarbonMode {
  try {
    const qs = new URLSearchParams(window.location.search);
    const q = qs.get('mode');
    if (q === 'light' || q === 'dark') return q;
    const saved = localStorage.getItem('rmm_ui_mode');
    if (saved === 'light' || saved === 'dark') return saved;
    if (window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
      return 'dark';
    }
  } catch {
    // ignore storage errors
  }
  return 'light';
}

const VALID_VIEWS = new Set<ViewId>([
  'endpoints',
  'orgs',
  'scripts',
  'apps',
  'studio',
  'admx',
  'registry',
  'baselines',
  'updates',
  'jitad',
  'secad',
  'live',
  'monitor',
  'jobs',
  'users',
  'auth',
  'settings',
  'docs',
]);

function resolveInitialView(): ViewId {
  try {
    const qs = new URLSearchParams(window.location.search);
    const v = qs.get('view') as ViewId | null;
    if (v && VALID_VIEWS.has(v)) return v;
  } catch {
    // ignore URL parsing errors
  }
  return 'endpoints';
}

function writeViewURL(view: ViewId, doc?: string) {
  try {
    const url = new URL(window.location.href);
    url.searchParams.set('view', view);
    if (view === 'docs') {
      if (doc) {
        url.searchParams.set('doc', doc);
        url.searchParams.delete('tab');
        url.searchParams.delete('cat');
        url.searchParams.delete('ex');
      }
    } else {
      url.searchParams.delete('doc');
      url.searchParams.delete('tab');
      url.searchParams.delete('cat');
      url.searchParams.delete('ex');
    }
    window.history.replaceState(null, '', `${url.pathname}${url.search}${url.hash}`);
  } catch {
    // ignore history errors
  }
}

export function ConsoleProvider({ children }: { children: React.ReactNode }) {
  const [mode, setModeState] = useState<CarbonMode>(resolveInitialMode);
  const [activeView, setActiveViewState] = useState<ViewId>(resolveInitialView);
  const [docTarget, setDocTarget] = useState<Exclude<ViewId, 'docs'> | null>(null);
  const [liveAgentId, setLiveAgentId] = useState<string>('');
  const [selectedAgentIds, setSelectedAgentIds] = useState<string[]>([]);

  const [agents, setAgents] = useState<Agent[]>([]);
  const [orgs, setOrgs] = useState<Organization[]>([]);
  const [groups, setGroups] = useState<ComputerGroup[]>([]);
  const [orgGroups, setOrgGroups] = useState<OrgGroup[]>([]);
  const [tokens, setTokens] = useState<EnrollmentToken[]>([]);
  const [scripts, setScripts] = useState<Script[]>([]);
  const [jobs, setJobs] = useState<Job[]>([]);
  const [authStatus, setAuthStatus] = useState<AuthStatus | null>(null);
  const [builtinAgentMeta, setBuiltinAgentMeta] = useState<BuiltinAgentMeta | null>(null);
  const [branding, setBrandingState] = useState<UIBranding>(DEFAULT_BRANDING);
  const [loading, setLoading] = useState<boolean>(false);

  const [authModalOpen, setAuthModalOpen] = useState<boolean>(false);

  const [drawerOpen, setDrawerOpen] = useState<boolean>(false);
  const [drawerJob, setDrawerJob] = useState<Job | null>(null);
  const [drawerOutput, setDrawerOutput] = useState<string>('');
  const [drawerStreaming, setDrawerStreaming] = useState<boolean>(false);
  const sseRef = useRef<EventSource | null>(null);

  const [toast, setToast] = useState<ToastMessage | null>(null);
  const toastTimerRef = useRef<number | null>(null);

  const carbonTheme: 'g10' | 'g100' = mode === 'dark' ? 'g100' : 'g10';

  const setMode = useCallback((m: CarbonMode) => {
    setModeState(m);
    try {
      localStorage.setItem('rmm_ui_mode', m);
    } catch {
      // ignore
    }
  }, []);

  const toggleMode = useCallback(() => {
    setModeState((prev) => {
      const next: CarbonMode = prev === 'dark' ? 'light' : 'dark';
      try {
        localStorage.setItem('rmm_ui_mode', next);
      } catch {
        // ignore
      }
      return next;
    });
  }, []);

  useEffect(() => {
    applyBrandingToDOM(branding);
  }, [branding]);

  const setBranding = useCallback((b: UIBranding) => {
    setBrandingState(b);
  }, []);

  const refreshBranding = useCallback(async () => {
    try {
      const b = await apiJSON<UIBranding>('/api/v1/ui/branding');
      if (b) setBrandingState(b);
    } catch {
      // keep defaults if unavailable
    }
  }, []);

  useEffect(() => {
    void refreshBranding();
  }, [refreshBranding]);

  useEffect(() => {
    document.documentElement.dataset.carbonTheme = carbonTheme;
    document.documentElement.dataset.mode = mode;
    document.documentElement.classList.remove('cds--g10', 'cds--g100');
    document.documentElement.classList.add(carbonTheme === 'g100' ? 'cds--g100' : 'cds--g10');
  }, [carbonTheme, mode]);

  const setActiveView = useCallback((v: ViewId) => {
    setActiveViewState(v);
    writeViewURL(v);
  }, []);

  useEffect(() => {
    const onPopState = () => {
      setActiveViewState(resolveInitialView());
    };
    window.addEventListener('popstate', onPopState);
    return () => window.removeEventListener('popstate', onPopState);
  }, []);

  // Expose window.switchView so automation harnesses (e.g. .lab/run-lab.mjs) work seamlessly
  useEffect(() => {
    (window as unknown as { switchView?: (v: ViewId) => void }).switchView = (v: ViewId) => {
      setActiveView(v);
    };
    return () => {
      delete (window as unknown as { switchView?: (v: ViewId) => void }).switchView;
    };
  }, [setActiveView]);

  const openDocsFor = useCallback((viewId: Exclude<ViewId, 'docs'>) => {
    setDocTarget(viewId);
    setActiveViewState('docs');
    writeViewURL('docs', viewId);
  }, []);

  const clearDocTarget = useCallback(() => {
    setDocTarget(null);
  }, []);

  const notify = useCallback((kind: ToastMessage['kind'], title: string, subtitle?: string) => {
    if (toastTimerRef.current) {
      window.clearTimeout(toastTimerRef.current);
    }
    setToast({ id: Date.now(), kind, title, subtitle });
    toastTimerRef.current = window.setTimeout(() => {
      setToast(null);
    }, 5500);
  }, []);

  const clearToast = useCallback(() => {
    if (toastTimerRef.current) window.clearTimeout(toastTimerRef.current);
    setToast(null);
  }, []);

  useEffect(() => {
    registerAuthRequiredHandler(() => {
      setAuthModalOpen(true);
    });
    return () => registerAuthRequiredHandler(null);
  }, []);

  const refreshAll = useCallback(async () => {
    setLoading(true);
    try {
      const st = await apiJSON<AuthStatus>('/api/v1/auth/status').catch(() => null);
      if (st) {
        setAuthStatus(st);
        if (st.enforce_auth && !st.authenticated) {
          setAuthModalOpen(true);
          setLoading(false);
          return;
        }
      }

      const [
        agentsRes,
        orgsRes,
        groupsRes,
        orgGroupsRes,
        tokensRes,
        scriptsRes,
        jobsRes,
        builtinRes,
      ] = await Promise.all([
        apiJSON<Agent[]>('/api/v1/agents').catch(() => null),
        apiJSON<Organization[]>('/api/v1/organizations').catch(() => null),
        apiJSON<ComputerGroup[]>('/api/v1/groups').catch(() => null),
        apiJSON<OrgGroup[]>('/api/v1/org-groups').catch(() => null),
        apiJSON<EnrollmentToken[]>('/api/v1/tokens').catch(() => null),
        apiJSON<Script[]>('/api/v1/scripts').catch(() => null),
        apiJSON<Job[]>('/api/v1/jobs?limit=100').catch(() => null),
        apiJSON<BuiltinAgentMeta>('/api/v1/agent-releases/builtin').catch(() => null),
      ]);

      if (agentsRes) {
        setAgents(agentsRes);
        setLiveAgentId((prev) => {
          if (prev && agentsRes.some((a) => a.id === prev)) return prev;
          const online = agentsRes.find((a) => a.online);
          return online ? online.id : agentsRes[0]?.id || '';
        });
      }
      if (orgsRes) setOrgs(orgsRes);
      if (groupsRes) setGroups(groupsRes);
      if (orgGroupsRes) setOrgGroups(orgGroupsRes);
      if (tokensRes) setTokens(tokensRes);
      if (scriptsRes) setScripts(scriptsRes);
      if (jobsRes) setJobs(jobsRes);
      if (builtinRes) setBuiltinAgentMeta(builtinRes);
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void refreshAll();
    const id = window.setInterval(() => {
      void refreshAll();
    }, 6000);
    return () => window.clearInterval(id);
  }, [refreshAll]);

  const logout = useCallback(async () => {
    try {
      await apiJSON('/api/v1/auth/logout', { method: 'POST' });
    } catch {
      // ignore
    }
    notify('info', 'Signed out', 'Your technician session has been closed.');
    await refreshAll();
  }, [notify, refreshAll]);

  const toggleAgentSelection = useCallback((id: string) => {
    setSelectedAgentIds((prev) =>
      prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id],
    );
  }, []);

  const selectAllAgents = useCallback((ids: string[]) => {
    setSelectedAgentIds(Array.from(new Set(ids)));
  }, []);

  const clearSelectedAgents = useCallback(() => {
    setSelectedAgentIds([]);
  }, []);

  const openLiveForAgent = useCallback((agentId: string) => {
    setLiveAgentId(agentId);
    setActiveView('live');
  }, []);

  const closeSSE = useCallback(() => {
    if (sseRef.current) {
      sseRef.current.close();
      sseRef.current = null;
    }
    setDrawerStreaming(false);
  }, []);

  const openJobInDrawer = useCallback(
    (job: Job) => {
      closeSSE();
      setDrawerJob(job);
      setDrawerOpen(true);

      const terminal =
        job.status === 'succeeded' || job.status === 'failed' || job.status === 'timed_out';
      if (terminal) {
        const combined = [
          job.stdout || '',
          job.stderr ? `\n[stderr]\n${job.stderr}` : '',
          job.error_message ? `\n[error] ${job.error_message}` : '',
        ]
          .filter(Boolean)
          .join('');
        setDrawerOutput(combined || '(no output)');
        return;
      }

      setDrawerOutput('');
      setDrawerStreaming(true);
      const es = new EventSource(`/api/v1/jobs/${encodeURIComponent(job.id)}/stream`);
      sseRef.current = es;
      es.onmessage = (ev) => {
        try {
          const msg = JSON.parse(ev.data) as {
            done?: boolean;
            stream?: string;
            data?: string;
          };
          if (msg.done) {
            es.close();
            sseRef.current = null;
            setDrawerStreaming(false);
            void apiJSON<Job>(`/api/v1/jobs/${encodeURIComponent(job.id)}`)
              .then((updated) => setDrawerJob(updated))
              .catch(() => undefined);
            return;
          }
          if (msg.data) {
            const prefix = msg.stream === 'stderr' ? '[stderr] ' : '';
            setDrawerOutput((prev) => prev + prefix + msg.data);
          }
        } catch {
          setDrawerOutput((prev) => prev + ev.data);
        }
      };
      es.onerror = () => {
        es.close();
        sseRef.current = null;
        setDrawerStreaming(false);
      };
    },
    [closeSSE],
  );

  const clearDrawer = useCallback(() => {
    closeSSE();
    setDrawerJob(null);
    setDrawerOutput('');
  }, [closeSSE]);

  useEffect(() => closeSSE, [closeSSE]);

  return (
    <ConsoleContext.Provider
      value={{
        mode,
        carbonTheme,
        setMode,
        toggleMode,
        activeView,
        setActiveView,
        docTarget,
        openDocsFor,
        clearDocTarget,
        liveAgentId,
        setLiveAgentId,
        openLiveForAgent,
        selectedAgentIds,
        setSelectedAgentIds,
        toggleAgentSelection,
        selectAllAgents,
        clearSelectedAgents,
        agents,
        orgs,
        groups,
        orgGroups,
        tokens,
        scripts,
        jobs,
        authStatus,
        builtinAgentMeta,
        branding,
        setBranding,
        refreshBranding,
        loading,
        refreshAll,
        authModalOpen,
        setAuthModalOpen,
        logout,
        drawerOpen,
        setDrawerOpen,
        drawerJob,
        drawerOutput,
        drawerStreaming,
        openJobInDrawer,
        clearDrawer,
        toast,
        notify,
        clearToast,
      }}
    >
      {children}
    </ConsoleContext.Provider>
  );
}

export function useConsole(): ConsoleContextValue {
  const ctx = useContext(ConsoleContext);
  if (!ctx) throw new Error('useConsole must be used inside ConsoleProvider');
  return ctx;
}
