import React, { useState } from 'react';
import {
  Header,
  HeaderGlobalAction,
  HeaderGlobalBar,
  HeaderMenuButton,
  HeaderName,
  SideNav,
  SideNavDivider,
  SideNavItems,
  SideNavLink,
  Theme,
  ToastNotification,
} from '@carbon/react';
import {
  Activity,
  Application,
  ChartColumn,
  Code,
  Copy,
  Document,
  Enterprise,
  Laptop,
  Light,
  Locked,
  Logout,
  Moon,
  Renew,
  Security,
  Settings,
  SettingsAdjust,
  Terminal,
  UpdateNow,
  UserAdmin,
  UserMultiple,
  type CarbonIconType,
} from '@carbon/icons-react';
import type { ViewId } from '../api/types';
import { useConsole } from '../context/ConsoleContext';
import { AuthModal } from './AuthModal';
import { LiveOutputDrawer } from './LiveOutputDrawer';

interface NavEntry {
  id: ViewId;
  label: string;
  icon: CarbonIconType;
  badge?: string | number;
  badgeTone?: 'online' | 'accent';
}

export function CarbonShell({
  children,
  flushContent = false,
}: {
  children: React.ReactNode;
  flushContent?: boolean;
}) {
  const {
    mode,
    carbonTheme,
    toggleMode,
    activeView,
    setActiveView,
    selectedAgentIds,
    clearSelectedAgents,
    agents,
    orgs,
    jobs,
    tokens,
    authStatus,
    setAuthModalOpen,
    logout,
    refreshAll,
    loading,
    drawerOpen,
    setDrawerOpen,
    toast,
    notify,
    clearToast,
  } = useConsole();

  const [mobileNavOpen, setMobileNavOpen] = useState(false);

  const onlineCount = agents.filter((a) => a.online).length;
  const activeToken = tokens.find((t) => !t.revoked) || tokens[0];

  const navGroups: { title: string; items: NavEntry[] }[] = [
    {
      title: 'Fleet & Tenancy',
      items: [
        {
          id: 'endpoints',
          label: 'Endpoints & Fleet',
          icon: Laptop,
          badge: `${onlineCount}/${agents.length}`,
          badgeTone: onlineCount > 0 ? 'online' : undefined,
        },
        { id: 'orgs', label: 'Organizations & Groups', icon: Enterprise, badge: orgs.length },
      ],
    },
    {
      title: 'Automation & Policies',
      items: [
        { id: 'scripts', label: 'Remote Scripting', icon: Code },
        { id: 'apps', label: 'Software & Deployments', icon: Application },
        { id: 'studio', label: 'YAML Template Studio', icon: Document },
        { id: 'admx', label: 'ADMX Templates', icon: SettingsAdjust },
        { id: 'registry', label: 'Registry Editor', icon: SettingsAdjust },
      ],
    },
    {
      title: 'Security & Compliance',
      items: [
        { id: 'baselines', label: 'Security Baselines', icon: Security },
        { id: 'updates', label: 'Windows Updates', icon: UpdateNow },
        { id: 'jitad', label: 'Active Directory & JIT', icon: UserMultiple },
        { id: 'secad', label: 'Endpoint Security & AD', icon: Security },
      ],
    },
    {
      title: 'Remote Support & Observability',
      items: [
        {
          id: 'live',
          label: 'Live Troubleshooting',
          icon: Terminal,
          badge: onlineCount,
          badgeTone: onlineCount > 0 ? 'accent' : undefined,
        },
        { id: 'monitor', label: 'Inventory & Monitoring', icon: ChartColumn },
        { id: 'jobs', label: 'Jobs & Activity', icon: Activity, badge: jobs.length },
      ],
    },
    {
      title: 'Configuration',
      items: [
        { id: 'auth', label: 'OIDC & Authentication', icon: Locked },
        { id: 'settings', label: 'Console & Server Settings', icon: Settings },
      ],
    },
  ];

  const handleCopyToken = async () => {
    if (!activeToken?.token) return;
    try {
      await navigator.clipboard.writeText(activeToken.token);
      notify('success', 'Enrollment token copied', activeToken.label || activeToken.token);
    } catch {
      notify('info', 'Enrollment token', activeToken.token);
    }
  };

  return (
    <Theme theme={carbonTheme}>
      <Theme theme="g100">
        <Header aria-label="RMM Console">
          <HeaderMenuButton
            aria-label={mobileNavOpen ? 'Close navigation' : 'Open navigation'}
            onClick={() => setMobileNavOpen((prev) => !prev)}
            isActive={mobileNavOpen}
          />
          <HeaderName
            href="#endpoints"
            prefix="RMM"
            onClick={(e) => {
              e.preventDefault();
              setActiveView('endpoints');
            }}
          >
            Console
          </HeaderName>

          <HeaderGlobalBar>
            {selectedAgentIds.length > 0 && (
              <div className="rmm-header-pill rmm-header-pill--active">
                <span>{selectedAgentIds.length} selected</span>
                <button
                  type="button"
                  className="rmm-header-pill-btn"
                  style={{ height: 'auto', padding: '0 0.35rem', textDecoration: 'underline' }}
                  onClick={clearSelectedAgents}
                >
                  Clear
                </button>
              </div>
            )}

            {activeToken && (
              <button
                type="button"
                className="rmm-header-pill rmm-header-pill-btn rmm-mono"
                onClick={() => void handleCopyToken()}
                title={`Copy enrollment token: ${activeToken.token}`}
              >
                <Copy size={14} />
                <span>{activeToken.token.slice(0, 14)}…</span>
              </button>
            )}

            {authStatus?.authenticated && authStatus.user ? (
              <div className="rmm-header-pill" title={`${authStatus.user.email} (${authStatus.user.role})`}>
                <UserAdmin size={14} />
                <span>{authStatus.user.display_name || authStatus.user.email}</span>
                <span style={{ color: '#8d8d8d' }}>({authStatus.user.role})</span>
              </div>
            ) : (
              <button
                type="button"
                className="rmm-header-pill rmm-header-pill-btn"
                onClick={() => setAuthModalOpen(true)}
              >
                <Locked size={14} />
                <span>{authStatus?.enforce_auth ? 'Sign In' : 'Open Mode · Sign In'}</span>
              </button>
            )}

            {authStatus?.authenticated && (
              <HeaderGlobalAction
                aria-label="Sign out"
                tooltipAlignment="end"
                onClick={() => void logout()}
              >
                <Logout size={18} />
              </HeaderGlobalAction>
            )}

            <HeaderGlobalAction
              aria-label={mode === 'dark' ? 'Switch to Carbon g10 Light' : 'Switch to Carbon g100 Dark'}
              tooltipAlignment="end"
              onClick={toggleMode}
            >
              {mode === 'dark' ? <Light size={18} /> : <Moon size={18} />}
            </HeaderGlobalAction>

            <HeaderGlobalAction
              aria-label="Toggle Live Output Drawer"
              tooltipAlignment="end"
              isActive={drawerOpen}
              onClick={() => setDrawerOpen(!drawerOpen)}
            >
              <Terminal size={18} />
            </HeaderGlobalAction>

            <HeaderGlobalAction
              aria-label="Refresh console data"
              tooltipAlignment="end"
              onClick={() => void refreshAll()}
            >
              <Renew size={18} className={loading ? 'rmm-spin' : undefined} />
            </HeaderGlobalAction>
          </HeaderGlobalBar>

          <SideNav
            aria-label="Side navigation"
            expanded={mobileNavOpen}
            isPersistent
            onOverlayClick={() => setMobileNavOpen(false)}
          >
            <SideNavItems>
              {navGroups.map((group, gi) => (
                <React.Fragment key={group.title}>
                  {gi > 0 && <SideNavDivider />}
                  <div className="rmm-nav-section">{group.title}</div>
                  {group.items.map((item) => {
                    const Icon = item.icon;
                    return (
                      <SideNavLink
                        key={item.id}
                        renderIcon={Icon}
                        isActive={activeView === item.id}
                        href={`#${item.id}`}
                        onClick={(e: React.MouseEvent) => {
                          e.preventDefault();
                          setActiveView(item.id);
                          setMobileNavOpen(false);
                        }}
                      >
                        <span className="rmm-nav-item-content">
                          <span>{item.label}</span>
                          {item.badge !== undefined && (
                            <span
                              className={
                                item.badgeTone === 'online'
                                  ? 'rmm-nav-count rmm-nav-count--online'
                                  : item.badgeTone === 'accent'
                                    ? 'rmm-nav-count rmm-nav-count--accent'
                                    : 'rmm-nav-count'
                              }
                            >
                              {item.badge}
                            </span>
                          )}
                        </span>
                      </SideNavLink>
                    );
                  })}
                </React.Fragment>
              ))}
            </SideNavItems>
          </SideNav>
        </Header>
      </Theme>

      <main className={flushContent ? 'rmm-content rmm-content--flush' : 'rmm-content'}>
        {children}
      </main>

      {toast && (
        <div style={{ position: 'fixed', top: '3.75rem', right: '1.25rem', zIndex: 9000 }}>
          <ToastNotification
            kind={toast.kind}
            title={toast.title}
            subtitle={toast.subtitle}
            onClose={clearToast}
            lowContrast={false}
          />
        </div>
      )}

      <LiveOutputDrawer />
      <AuthModal />
    </Theme>
  );
}
