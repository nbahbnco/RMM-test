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
  Book,
  ChartColumn,
  Code,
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
import { LOCALE_LABELS, translateForLocale, useI18n, type LocaleCode } from '../i18n';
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
    branding,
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

  const { locale, enabledLocales, setLocale, t } = useI18n();
  const [mobileNavOpen, setMobileNavOpen] = useState(false);

  const onlineCount = agents.filter((a) => a.online).length;
  const activeToken = tokens.find((t) => !t.revoked) || tokens[0];
  const nextLocale: LocaleCode =
    enabledLocales.length > 1
      ? enabledLocales[(enabledLocales.indexOf(locale) + 1) % enabledLocales.length]
      : locale;

  const navGroups: { key: string; title: string; items: NavEntry[] }[] = [
    {
      key: 'fleet',
      title: t('nav.group.fleet'),
      items: [
        {
          id: 'endpoints',
          label: t('nav.endpoints'),
          icon: Laptop,
          badge: `${onlineCount}/${agents.length}`,
          badgeTone: onlineCount > 0 ? 'online' : undefined,
        },
        { id: 'orgs', label: t('nav.orgs'), icon: Enterprise, badge: orgs.length },
      ],
    },
    {
      key: 'automation',
      title: t('nav.group.automation'),
      items: [
        { id: 'scripts', label: t('nav.scripts'), icon: Code },
        { id: 'apps', label: t('nav.apps'), icon: Application },
        { id: 'studio', label: t('nav.studio'), icon: Document },
        { id: 'admx', label: t('nav.admx'), icon: SettingsAdjust },
        { id: 'registry', label: t('nav.registry'), icon: SettingsAdjust },
      ],
    },
    {
      key: 'security',
      title: t('nav.group.security'),
      items: [
        { id: 'baselines', label: t('nav.baselines'), icon: Security },
        { id: 'updates', label: t('nav.updates'), icon: UpdateNow },
        { id: 'jitad', label: t('nav.jitad'), icon: UserMultiple },
        { id: 'secad', label: t('nav.secad'), icon: Security },
      ],
    },
    {
      key: 'support',
      title: t('nav.group.support'),
      items: [
        {
          id: 'live',
          label: t('nav.live'),
          icon: Terminal,
          badge: onlineCount,
          badgeTone: onlineCount > 0 ? 'accent' : undefined,
        },
        { id: 'monitor', label: t('nav.monitor'), icon: ChartColumn },
        { id: 'jobs', label: t('nav.jobs'), icon: Activity, badge: jobs.length },
      ],
    },
    {
      key: 'config',
      title: t('nav.group.config'),
      items: [
        { id: 'users', label: t('nav.users'), icon: UserAdmin },
        { id: 'auth', label: t('nav.auth'), icon: Locked },
        { id: 'settings', label: t('nav.settings'), icon: Settings },
        { id: 'docs', label: t('nav.docs'), icon: Book },
      ],
    },
  ];

  const handleCopyToken = async () => {
    if (!activeToken?.token) return;
    try {
      await navigator.clipboard.writeText(activeToken.token);
      notify('success', t('app.token_copied'), activeToken.label || activeToken.token);
    } catch {
      notify('info', t('app.token_label'), activeToken.token);
    }
  };

  const handleCycleLocale = async () => {
    if (nextLocale === locale) return;
    await setLocale(nextLocale);
    notify('info', translateForLocale(nextLocale, 'app.language_switched', { label: LOCALE_LABELS[nextLocale] }));
  };

  return (
    <Theme theme={carbonTheme}>
      <Theme theme="g100">
        <Header aria-label={t('app.aria.header')}>
          <HeaderMenuButton
            aria-label={mobileNavOpen ? t('app.aria.close_nav') : t('app.aria.open_nav')}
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
            {branding.has_icon && branding.icon_url && (
              <img
                src={branding.icon_url}
                alt=""
                data-testid="brand-header-icon"
                style={{
                  width: '20px',
                  height: '20px',
                  objectFit: 'contain',
                  marginRight: '0.45rem',
                  verticalAlign: 'middle',
                }}
              />
            )}
            {t('app.name')}
          </HeaderName>

          <HeaderGlobalBar>
            {selectedAgentIds.length > 0 && (
              <div className="rmm-header-pill rmm-header-pill--active">
                <span>{t('app.selected_count', { count: selectedAgentIds.length })}</span>
                <button
                  type="button"
                  className="rmm-header-pill-btn"
                  style={{ height: 'auto', padding: '0 0.35rem', textDecoration: 'underline' }}
                  onClick={clearSelectedAgents}
                >
                  {t('app.clear')}
                </button>
              </div>
            )}

            {activeToken && (
              <button
                type="button"
                className="rmm-header-pill rmm-header-pill-btn"
                onClick={() => void handleCopyToken()}
                title={t('app.copy_token_title', { token: activeToken.token })}
                aria-label={t('app.copy_token_title', { token: activeToken.token })}
              >
                {/* Clean key pictogram (ring + shaft + two teeth); Carbon's
                    Key/ApiKey icons render the word "KEY" or add a cross. */}
                <svg
                  focusable="false"
                  aria-hidden="true"
                  width={16}
                  height={16}
                  viewBox="0 0 32 32"
                  fill="currentColor"
                  xmlns="http://www.w3.org/2000/svg"
                >
                  <path d="M8 9.5 A6.5 6.5 0 0 1 8 22.5 A6.5 6.5 0 0 1 8 9.5 Z M8 13 A3 3 0 0 0 8 19 A3 3 0 0 0 8 13 Z M13 14.5 H28.5 V22 H25.75 V17.5 H23.25 V20.75 H20.75 V17.5 H13 Z" />
                </svg>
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
                <span>{authStatus?.enforce_auth ? t('app.sign_in') : t('app.open_mode_sign_in')}</span>
              </button>
            )}

            {enabledLocales.length > 1 && (
              <button
                type="button"
                data-testid="locale-switcher"
                className="rmm-header-pill rmm-header-pill-btn rmm-mono"
                onClick={() => void handleCycleLocale()}
                aria-label={t('app.switch_language', { locale: nextLocale.toUpperCase() })}
                title={t('app.switch_language', { locale: LOCALE_LABELS[nextLocale] })}
              >
                <span>{locale.toUpperCase()}</span>
              </button>
            )}

            {authStatus?.authenticated && (
              <HeaderGlobalAction
                aria-label={t('app.sign_out')}
                tooltipAlignment="end"
                onClick={() => void logout()}
              >
                <Logout size={18} />
              </HeaderGlobalAction>
            )}

            <HeaderGlobalAction
              aria-label={mode === 'dark' ? t('app.theme_to_light') : t('app.theme_to_dark')}
              tooltipAlignment="end"
              onClick={toggleMode}
            >
              {mode === 'dark' ? <Light size={18} /> : <Moon size={18} />}
            </HeaderGlobalAction>

            <HeaderGlobalAction
              aria-label={t('app.toggle_drawer')}
              tooltipAlignment="end"
              isActive={drawerOpen}
              onClick={() => setDrawerOpen(!drawerOpen)}
            >
              <Terminal size={18} />
            </HeaderGlobalAction>

            <HeaderGlobalAction
              aria-label={t('app.refresh')}
              tooltipAlignment="end"
              onClick={() => void refreshAll()}
            >
              <Renew size={18} className={loading ? 'rmm-spin' : undefined} />
            </HeaderGlobalAction>
          </HeaderGlobalBar>

          <SideNav
            aria-label={t('app.aria.sidenav')}
            expanded={mobileNavOpen}
            isPersistent
            onOverlayClick={() => setMobileNavOpen(false)}
          >
            <SideNavItems>
              {navGroups.map((group, gi) => (
                <React.Fragment key={group.key}>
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
                          <span className="rmm-nav-label">{item.label}</span>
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
