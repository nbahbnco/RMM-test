export type ViewId =
  | 'endpoints'
  | 'orgs'
  | 'scripts'
  | 'apps'
  | 'studio'
  | 'admx'
  | 'registry'
  | 'baselines'
  | 'updates'
  | 'jitad'
  | 'secad'
  | 'live'
  | 'monitor'
  | 'jobs'
  | 'users'
  | 'auth'
  | 'settings'
  | 'docs';

export type CarbonMode = 'light' | 'dark';

export interface UIBranding {
  light_primary: string;
  light_secondary: string;
  dark_primary: string;
  dark_secondary: string;
  has_icon: boolean;
  icon_url?: string;
  has_favicon: boolean;
  favicon_url?: string;
  updated_at?: string;
}

export interface GroupBadge {
  id: string;
  name: string;
  slug: string;
  color: string;
}

export interface OrgGroupBadge {
  id: string;
  org_id: string;
  name: string;
  slug: string;
  color: string;
}

export interface Agent {
  id: string;
  org_id: string;
  org_name: string;
  groups: GroupBadge[];
  org_groups: OrgGroupBadge[];
  hostname: string;
  os: string;
  arch: string;
  os_version: string;
  agent_version: string;
  cpu_count: number;
  total_ram_mb: number;
  active_user: string;
  rustdesk_id: string;
  cert_fingerprint: string;
  online: boolean;
  enrolled_at: string;
  last_seen_at: string;
}

export interface Organization {
  id: string;
  name: string;
  slug: string;
  description: string;
  contact_email: string;
  agent_count?: number;
  created_at: string;
  updated_at?: string;
}

export interface ComputerGroup {
  id: string;
  name: string;
  slug: string;
  description: string;
  color: string;
  agent_count: number;
  created_at: string;
  updated_at: string;
}

export interface OrgGroup {
  id: string;
  org_id: string;
  org_name?: string;
  name: string;
  slug: string;
  description: string;
  color: string;
  agent_count: number;
  created_at: string;
  updated_at: string;
}

export interface EnrollmentToken {
  id: string;
  org_id: string;
  org_name?: string;
  label: string;
  token: string;
  max_uses: number;
  used_count: number;
  default_group_ids: string[];
  default_org_group_ids: string[];
  expires_at?: string;
  revoked: boolean;
  created_at: string;
}

export interface Script {
  id: string;
  org_id?: string;
  name: string;
  description: string;
  shell: string;
  run_as: string;
  body: string;
  timeout_seconds: number;
  version: number;
  signature_hex: string;
  created_at: string;
  updated_at: string;
}

export interface Job {
  id: string;
  org_id: string;
  agent_id: string;
  agent_hostname?: string;
  kind: string;
  summary: string;
  status: string;
  exit_code?: number;
  reboot_required: boolean;
  already_installed: boolean;
  stdout: string;
  stderr: string;
  error_message?: string;
  failure_log_s3_key?: string;
  duration_ms: number;
  created_at: string;
  started_at?: string;
  completed_at?: string;
}

export interface AuthUser {
  user_id?: string;
  email: string;
  display_name?: string;
  role: 'admin' | 'operator' | 'viewer' | string;
  auth_source?: string;
}

export interface OIDCProviderPublic {
  id: string;
  name: string;
  slug: string;
  issuer_url: string;
}

export interface AuthStatus {
  enforce_auth: boolean;
  allow_local_login: boolean;
  require_script_approval: boolean;
  script_approval_min_targets: number;
  session_ttl_hours: number;
  authenticated: boolean;
  default_redirect_url?: string;
  enabled_providers: OIDCProviderPublic[];
  user?: AuthUser;
}

export interface BuiltinAgentRelease {
  version: string;
  os: string;
  arch: string;
  filename: string;
  sha256: string;
  size_bytes: number;
  source?: string;
  download_url?: string;
}

export interface BuiltinAgentMeta {
  server_version: string;
  enroll_url?: string;
  releases: BuiltinAgentRelease[];
  msi?: BuiltinAgentRelease;
}

export interface ProcessInfo {
  pid: number;
  ppid: number;
  name: string;
  threads: number;
  session_id: number;
  memory_mb: number;
  exe_path?: string;
  username?: string;
}

export interface ServiceInfo {
  name: string;
  display_name: string;
  status: string;
  start_type: string;
}

export interface FileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size_bytes: number;
  mod_time?: string;
  mode?: string;
}

export interface RustDeskJITResponse {
  job_id: string;
  ephemeral_otp: string;
  rustdesk_id: string;
  launch_uri?: string;
  server_host?: string;
  server_relay?: string;
  server_key?: string;
  config_string?: string;
  config_uri?: string;
  cli_command?: string;
  ttl_minutes?: number;
  auto_scrub?: boolean;
  expires_at?: string;
}

export interface RustDeskRelayConfig {
  enabled: boolean;
  host?: string;
  relay?: string;
  key?: string;
  api?: string;
  config_string?: string;
  config_uri?: string;
  installer_available?: boolean;
  installer_filename?: string;
  installer_sha256?: string;
  installer_sidecar?: boolean;
  installer_url?: string;
}

export interface DispatchScriptResponse {
  jobs?: Job[];
  approval_required?: boolean;
  approval_request?: {
    id: string;
    script_sha256?: string;
    target_count?: number;
  };
}
