-- =============================================================================
-- RMM Platform — Relational / E/R PostgreSQL Schema
-- =============================================================================
-- Design principles:
--   1. Strict 1NF/3NF for relational links & memberships (junction tables with
--      composite tenant foreign keys instead of UUID arrays in JSONB).
--   2. Database-enforced multi-tenant boundaries via composite UNIQUE (id, org_id)
--      and composite FOREIGN KEY (..., org_id) constraints, with ON UPDATE CASCADE
--      from agents(id, org_id) to eliminate transitive org_id drift when moving
--      endpoints across organizations.
--   3. Shared MSP catalog entities (scripts, deployment_templates, packages,
--      admx_templates, registry_policies) use nullable org_id (NULL = MSP-global,
--      UUID = tenant-scoped) with ON DELETE SET NULL so deleting a tenant never
--      wipes shared MSP assets.
--   4. Exclusive-arc CHECK on jobs parent deployment references + domain CHECK
--      constraints on state machines and numeric bounds.
--   5. Deliberate JSONB usage restricted to immutable point-in-time execution
--      snapshots (jobs.payload, deployment specs/operations) and cohesive
--      document schemas (WUA scan reports, package parameter definitions, audit details).
-- =============================================================================

CREATE TABLE IF NOT EXISTS system_pki (
    id              INT PRIMARY KEY CHECK (id = 1),
    ca_cert_pem     TEXT NOT NULL,
    ca_key_pem      TEXT NOT NULL,
    server_cert_pem TEXT NOT NULL,
    server_key_pem  TEXT NOT NULL,
    script_priv_hex TEXT NOT NULL,
    script_pub_hex  TEXT NOT NULL,
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS organizations (
    id            UUID PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE,
    slug          TEXT NOT NULL DEFAULT '',
    description   TEXT NOT NULL DEFAULT '',
    contact_email TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

ALTER TABLE organizations ADD COLUMN IF NOT EXISTS slug TEXT NOT NULL DEFAULT '';
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS description TEXT NOT NULL DEFAULT '';
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS contact_email TEXT NOT NULL DEFAULT '';
ALTER TABLE organizations ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();

UPDATE organizations
SET slug = TRIM(BOTH '-' FROM LOWER(REGEXP_REPLACE(name, '[^a-zA-Z0-9]+', '-', 'g')))
WHERE slug = '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_organizations_slug ON organizations(slug) WHERE slug <> '';

CREATE TABLE IF NOT EXISTS computer_groups (
    id          UUID PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE,
    slug        TEXT NOT NULL UNIQUE,
    description TEXT NOT NULL DEFAULT '',
    color       TEXT NOT NULL DEFAULT '#2f81f7',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS org_groups (
    id          UUID PRIMARY KEY,
    org_id      UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    slug        TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    color       TEXT NOT NULL DEFAULT '#3fb950',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (org_id, name),
    UNIQUE (org_id, slug),
    CONSTRAINT uq_org_groups_id_org UNIQUE (id, org_id)
);

CREATE INDEX IF NOT EXISTS idx_org_groups_org ON org_groups(org_id);

CREATE TABLE IF NOT EXISTS enrollment_tokens (
    id         UUID PRIMARY KEY,
    org_id     UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    label      TEXT NOT NULL,
    token      TEXT NOT NULL UNIQUE,
    max_uses   INT NOT NULL DEFAULT 0,
    used_count INT NOT NULL DEFAULT 0,
    expires_at TIMESTAMPTZ,
    revoked    BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_enrollment_tokens_id_org UNIQUE (id, org_id),
    CONSTRAINT chk_enrollment_tokens_uses CHECK (max_uses >= 0 AND used_count >= 0)
);

CREATE INDEX IF NOT EXISTS idx_enrollment_tokens_org ON enrollment_tokens(org_id);

CREATE TABLE IF NOT EXISTS agents (
    id               UUID PRIMARY KEY,
    org_id           UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    hostname         TEXT NOT NULL,
    os               TEXT NOT NULL,
    arch             TEXT NOT NULL,
    os_version       TEXT NOT NULL DEFAULT '',
    agent_version    TEXT NOT NULL DEFAULT '',
    cpu_count        INT NOT NULL DEFAULT 0,
    total_ram_mb     BIGINT NOT NULL DEFAULT 0,
    active_user      TEXT NOT NULL DEFAULT '',
    rustdesk_id      TEXT NOT NULL DEFAULT '',
    cert_fingerprint TEXT NOT NULL,
    enrolled_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at     TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT uq_agents_id_org UNIQUE (id, org_id),
    CONSTRAINT chk_agents_hw_nonneg CHECK (cpu_count >= 0 AND total_ram_mb >= 0)
);

CREATE INDEX IF NOT EXISTS idx_agents_org ON agents(org_id);
CREATE UNIQUE INDEX IF NOT EXISTS uq_agents_cert_fingerprint ON agents(cert_fingerprint);

-- Ensure composite UNIQUE (id, org_id) keys exist on pre-existing databases BEFORE creating composite FKs.
DO $$
BEGIN
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_org_groups_id_org') THEN
        ALTER TABLE org_groups ADD CONSTRAINT uq_org_groups_id_org UNIQUE (id, org_id);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_enrollment_tokens_id_org') THEN
        ALTER TABLE enrollment_tokens ADD CONSTRAINT uq_enrollment_tokens_id_org UNIQUE (id, org_id);
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'uq_agents_id_org') THEN
        ALTER TABLE agents ADD CONSTRAINT uq_agents_id_org UNIQUE (id, org_id);
    END IF;
END $$;

-- 1NF Junction Tables for Enrollment Token Default Group & Org-Group Bindings
CREATE TABLE IF NOT EXISTS enrollment_token_groups (
    token_id   UUID NOT NULL REFERENCES enrollment_tokens(id) ON DELETE CASCADE,
    group_id   UUID NOT NULL REFERENCES computer_groups(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (token_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_enrollment_token_groups_group ON enrollment_token_groups(group_id);

CREATE TABLE IF NOT EXISTS enrollment_token_org_groups (
    token_id     UUID NOT NULL,
    org_id       UUID NOT NULL,
    org_group_id UUID NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (token_id, org_group_id),
    CONSTRAINT fk_etog_token_org FOREIGN KEY (token_id, org_id)
        REFERENCES enrollment_tokens(id, org_id) ON DELETE CASCADE,
    CONSTRAINT fk_etog_orggroup_org FOREIGN KEY (org_group_id, org_id)
        REFERENCES org_groups(id, org_id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_enrollment_token_org_groups_og ON enrollment_token_org_groups(org_group_id);

-- Migrate any legacy JSONB group arrays on enrollment_tokens into the normalized junction tables, then drop columns.
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'enrollment_tokens' AND column_name = 'default_group_ids'
    ) THEN
        INSERT INTO enrollment_token_groups (token_id, group_id)
        SELECT t.id, g.id
        FROM enrollment_tokens t
        CROSS JOIN LATERAL jsonb_array_elements_text(t.default_group_ids) AS raw_gid(val)
        JOIN computer_groups g ON g.id::text = raw_gid.val
        ON CONFLICT DO NOTHING;

        ALTER TABLE enrollment_tokens DROP COLUMN default_group_ids;
    END IF;

    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'enrollment_tokens' AND column_name = 'default_org_group_ids'
    ) THEN
        INSERT INTO enrollment_token_org_groups (token_id, org_id, org_group_id)
        SELECT t.id, t.org_id, og.id
        FROM enrollment_tokens t
        CROSS JOIN LATERAL jsonb_array_elements_text(t.default_org_group_ids) AS raw_ogid(val)
        JOIN org_groups og ON og.id::text = raw_ogid.val AND og.org_id = t.org_id
        ON CONFLICT DO NOTHING;

        ALTER TABLE enrollment_tokens DROP COLUMN default_org_group_ids;
    END IF;
END $$;

CREATE TABLE IF NOT EXISTS agent_group_memberships (
    agent_id   UUID NOT NULL REFERENCES agents(id) ON DELETE CASCADE,
    group_id   UUID NOT NULL REFERENCES computer_groups(id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (agent_id, group_id)
);

CREATE INDEX IF NOT EXISTS idx_agent_group_memberships_group ON agent_group_memberships(group_id);

CREATE TABLE IF NOT EXISTS agent_org_group_memberships (
    agent_id     UUID NOT NULL,
    org_id       UUID NOT NULL,
    org_group_id UUID NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (agent_id, org_group_id),
    CONSTRAINT fk_aogm_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON DELETE CASCADE,
    CONSTRAINT fk_aogm_orggroup_org FOREIGN KEY (org_group_id, org_id)
        REFERENCES org_groups(id, org_id) ON DELETE CASCADE
);

-- Upgrade pre-existing agent_org_group_memberships to enforce composite tenant FKs.
DO $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'agent_org_group_memberships' AND column_name = 'org_id'
    ) THEN
        ALTER TABLE agent_org_group_memberships ADD COLUMN org_id UUID;
        UPDATE agent_org_group_memberships m
        SET org_id = og.org_id
        FROM org_groups og
        WHERE og.id = m.org_group_id;

        DELETE FROM agent_org_group_memberships m
        USING agents a
        WHERE a.id = m.agent_id AND (m.org_id IS NULL OR m.org_id <> a.org_id);

        ALTER TABLE agent_org_group_memberships ALTER COLUMN org_id SET NOT NULL;
    END IF;

    ALTER TABLE agent_org_group_memberships DROP CONSTRAINT IF EXISTS agent_org_group_memberships_agent_id_fkey;
    ALTER TABLE agent_org_group_memberships DROP CONSTRAINT IF EXISTS agent_org_group_memberships_org_group_id_fkey;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_aogm_agent_org') THEN
        ALTER TABLE agent_org_group_memberships
            ADD CONSTRAINT fk_aogm_agent_org FOREIGN KEY (agent_id, org_id)
            REFERENCES agents(id, org_id) ON DELETE CASCADE;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_aogm_orggroup_org') THEN
        ALTER TABLE agent_org_group_memberships
            ADD CONSTRAINT fk_aogm_orggroup_org FOREIGN KEY (org_group_id, org_id)
            REFERENCES org_groups(id, org_id) ON DELETE CASCADE;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_agent_org_group_memberships_org_group ON agent_org_group_memberships(org_group_id);

-- Shared MSP Catalog Entities (org_id NULL = MSP-global, UUID = tenant-scoped; ON DELETE SET NULL)
CREATE TABLE IF NOT EXISTS scripts (
    id              UUID PRIMARY KEY,
    org_id          UUID REFERENCES organizations(id) ON DELETE SET NULL,
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    shell           TEXT NOT NULL,
    run_as          TEXT NOT NULL DEFAULT 'system',
    body            TEXT NOT NULL,
    timeout_seconds INT NOT NULL DEFAULT 300,
    version         INT NOT NULL DEFAULT 1,
    signature_hex   TEXT NOT NULL,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_scripts_domain CHECK (
        shell IN ('powershell', 'pwsh', 'cmd', 'bash', 'sh')
        AND run_as IN ('system', 'active_user')
        AND timeout_seconds > 0
        AND version >= 1
    )
);

CREATE INDEX IF NOT EXISTS idx_scripts_org ON scripts(org_id) WHERE org_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS deployment_templates (
    slug        TEXT PRIMARY KEY,
    org_id      UUID REFERENCES organizations(id) ON DELETE SET NULL,
    yaml_source TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM information_schema.columns
        WHERE table_name = 'deployment_templates' AND column_name = 'markdown'
    ) THEN
        DELETE FROM deployment_templates;
        ALTER TABLE deployment_templates RENAME COLUMN markdown TO yaml_source;
    END IF;
END $$;

CREATE INDEX IF NOT EXISTS idx_deployment_templates_org ON deployment_templates(org_id) WHERE org_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS packages (
    id                      UUID PRIMARY KEY,
    org_id                  UUID REFERENCES organizations(id) ON DELETE SET NULL,
    template_slug           TEXT NOT NULL DEFAULT '',
    name                    TEXT NOT NULL,
    version                 TEXT NOT NULL,
    version_mode            TEXT NOT NULL DEFAULT 'latest',
    pinned_version          TEXT NOT NULL DEFAULT '',
    source_url              TEXT NOT NULL DEFAULT '',
    upstream_latest_version TEXT NOT NULL DEFAULT '',
    upstream_checked_at     TIMESTAMPTZ,
    installer_type          TEXT NOT NULL,
    s3_key                  TEXT NOT NULL DEFAULT '',
    filename                TEXT NOT NULL DEFAULT '',
    size_bytes              BIGINT NOT NULL DEFAULT 0,
    sha256                  TEXT NOT NULL DEFAULT '',
    silent_args             JSONB NOT NULL DEFAULT '[]'::jsonb,
    parameters              JSONB NOT NULL DEFAULT '[]'::jsonb,
    winget_id               TEXT NOT NULL DEFAULT '',
    success_exit_codes      JSONB NOT NULL DEFAULT '[]'::jsonb,
    detection_rule          JSONB,
    timeout_seconds         INT NOT NULL DEFAULT 900,
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_packages_domain CHECK (
        installer_type IN ('msi', 'exe', 'zip', 'winget')
        AND size_bytes >= 0
        AND timeout_seconds > 0
    ),
    CONSTRAINT chk_packages_version_mode CHECK (
        version_mode IN ('latest', 'pinned')
    )
);

ALTER TABLE packages ADD COLUMN IF NOT EXISTS template_slug TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN IF NOT EXISTS parameters JSONB NOT NULL DEFAULT '[]'::jsonb;
ALTER TABLE packages ADD COLUMN IF NOT EXISTS version_mode TEXT NOT NULL DEFAULT 'latest';
ALTER TABLE packages ADD COLUMN IF NOT EXISTS pinned_version TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN IF NOT EXISTS source_url TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN IF NOT EXISTS upstream_latest_version TEXT NOT NULL DEFAULT '';
ALTER TABLE packages ADD COLUMN IF NOT EXISTS upstream_checked_at TIMESTAMPTZ;
ALTER TABLE packages ADD COLUMN IF NOT EXISTS updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
CREATE INDEX IF NOT EXISTS idx_packages_org ON packages(org_id) WHERE org_id IS NOT NULL;

-- Agent-Owned Execution & Stateful Desired-State Entities (Composite FK -> agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE)
CREATE TABLE IF NOT EXISTS jobs (
    id                 UUID PRIMARY KEY,
    org_id             UUID NOT NULL,
    agent_id           UUID NOT NULL,
    kind               TEXT NOT NULL,
    summary            TEXT NOT NULL DEFAULT '',
    status             TEXT NOT NULL DEFAULT 'queued',
    payload            JSONB NOT NULL,
    exit_code          BIGINT,
    reboot_required    BOOLEAN NOT NULL DEFAULT FALSE,
    already_installed  BOOLEAN NOT NULL DEFAULT FALSE,
    stdout             TEXT NOT NULL DEFAULT '',
    stderr             TEXT NOT NULL DEFAULT '',
    error_message      TEXT NOT NULL DEFAULT '',
    failure_log_s3_key TEXT NOT NULL DEFAULT '',
    duration_ms        BIGINT NOT NULL DEFAULT 0,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    started_at         TIMESTAMPTZ,
    completed_at       TIMESTAMPTZ,
    expires_at         TIMESTAMPTZ,
    CONSTRAINT fk_jobs_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_jobs_kind CHECK (kind IN ('script', 'app_deploy', 'win_update', 'registry_apply', 'inventory_scan', 'agent_update')),
    CONSTRAINT chk_jobs_status CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'timed_out', 'canceled'))
);

ALTER TABLE jobs ALTER COLUMN exit_code TYPE BIGINT;

CREATE INDEX IF NOT EXISTS idx_jobs_agent_status ON jobs(agent_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_jobs_org_created ON jobs(org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_jobs_created_at ON jobs(created_at DESC);

CREATE TABLE IF NOT EXISTS agent_deployments (
    id                UUID PRIMARY KEY,
    org_id            UUID NOT NULL,
    agent_id          UUID NOT NULL,
    package_id        UUID NOT NULL REFERENCES packages(id) ON DELETE CASCADE,
    target_version    TEXT NOT NULL DEFAULT '',
    installed_version TEXT NOT NULL DEFAULT '',
    params            JSONB NOT NULL DEFAULT '{}'::jsonb,
    force_install     BOOLEAN NOT NULL DEFAULT FALSE,
    status            TEXT NOT NULL DEFAULT 'pending',
    attempts          INT NOT NULL DEFAULT 0,
    max_attempts      INT NOT NULL DEFAULT 3,
    active_job_id     UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_job_id       UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_error        TEXT NOT NULL DEFAULT '',
    reboot_required   BOOLEAN NOT NULL DEFAULT FALSE,
    next_retry_at     TIMESTAMPTZ,
    installed_at      TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (agent_id, package_id),
    CONSTRAINT fk_agent_deployments_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_agent_deployments_state CHECK (
        status IN ('pending', 'in_progress', 'installed', 'failed')
        AND attempts >= 0
        AND max_attempts >= 1
    )
);

ALTER TABLE agent_deployments ADD COLUMN IF NOT EXISTS target_version TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_deployments ADD COLUMN IF NOT EXISTS installed_version TEXT NOT NULL DEFAULT '';

UPDATE agent_deployments d
SET target_version = p.version
FROM packages p
WHERE p.id = d.package_id AND d.target_version = '';

UPDATE agent_deployments d
SET installed_version = p.version
FROM packages p
WHERE p.id = d.package_id AND d.status = 'installed' AND d.installed_version = '';

CREATE INDEX IF NOT EXISTS idx_agent_deployments_agent_status ON agent_deployments(agent_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_agent_deployments_org ON agent_deployments(org_id);
CREATE INDEX IF NOT EXISTS idx_agent_deployments_package ON agent_deployments(package_id);
CREATE INDEX IF NOT EXISTS idx_agent_deployments_active_job ON agent_deployments(active_job_id) WHERE active_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_deployments_last_job ON agent_deployments(last_job_id) WHERE last_job_id IS NOT NULL;

ALTER TABLE jobs ADD COLUMN IF NOT EXISTS deployment_id UUID REFERENCES agent_deployments(id) ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS agent_update_states (
    agent_id          UUID PRIMARY KEY,
    org_id            UUID NOT NULL,
    scanned_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    compliance_status TEXT NOT NULL DEFAULT 'compliant',
    reboot_pending    BOOLEAN NOT NULL DEFAULT FALSE,
    pending_reasons   JSONB NOT NULL DEFAULT '[]'::jsonb,
    wu_service_status TEXT NOT NULL DEFAULT '',
    au_options        TEXT NOT NULL DEFAULT '',
    last_install_at   TIMESTAMPTZ,
    pending_count     INT NOT NULL DEFAULT 0,
    security_count    INT NOT NULL DEFAULT 0,
    critical_count    INT NOT NULL DEFAULT 0,
    driver_count      INT NOT NULL DEFAULT 0,
    pending_updates   JSONB NOT NULL DEFAULT '[]'::jsonb,
    recent_history    JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_scan_job_id  UUID REFERENCES jobs(id) ON DELETE SET NULL,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_agent_update_states_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_agent_update_states_compliance CHECK (
        compliance_status IN ('compliant', 'updates_available', 'security_pending', 'reboot_required')
        AND pending_count >= 0 AND security_count >= 0 AND critical_count >= 0 AND driver_count >= 0
    )
);

CREATE INDEX IF NOT EXISTS idx_agent_update_states_org ON agent_update_states(org_id);
CREATE INDEX IF NOT EXISTS idx_agent_update_states_scan_job ON agent_update_states(last_scan_job_id) WHERE last_scan_job_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS windows_update_deployments (
    id              UUID PRIMARY KEY,
    org_id          UUID NOT NULL,
    agent_id        UUID NOT NULL,
    label           TEXT NOT NULL DEFAULT '',
    spec            JSONB NOT NULL DEFAULT '{}'::jsonb,
    status          TEXT NOT NULL DEFAULT 'pending',
    attempts        INT NOT NULL DEFAULT 0,
    max_attempts    INT NOT NULL DEFAULT 3,
    installed_count INT NOT NULL DEFAULT 0,
    failed_count    INT NOT NULL DEFAULT 0,
    reboot_required BOOLEAN NOT NULL DEFAULT FALSE,
    active_job_id   UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_job_id     UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_error      TEXT NOT NULL DEFAULT '',
    next_retry_at   TIMESTAMPTZ,
    completed_at    TIMESTAMPTZ,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_wu_deployments_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_wu_deployments_state CHECK (
        status IN ('pending', 'in_progress', 'completed', 'failed')
        AND attempts >= 0
        AND max_attempts >= 1
    )
);

CREATE INDEX IF NOT EXISTS idx_wu_deployments_agent_status ON windows_update_deployments(agent_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_wu_deployments_org ON windows_update_deployments(org_id);
CREATE INDEX IF NOT EXISTS idx_wu_deployments_active_job ON windows_update_deployments(active_job_id) WHERE active_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_wu_deployments_last_job ON windows_update_deployments(last_job_id) WHERE last_job_id IS NOT NULL;

ALTER TABLE jobs ADD COLUMN IF NOT EXISTS wu_deployment_id UUID REFERENCES windows_update_deployments(id) ON DELETE SET NULL;

CREATE TABLE IF NOT EXISTS admx_templates (
    slug       TEXT PRIMARY KEY,
    org_id     UUID REFERENCES organizations(id) ON DELETE SET NULL,
    name       TEXT NOT NULL,
    vendor     TEXT NOT NULL DEFAULT '',
    admx_xml   TEXT NOT NULL,
    adml_xml   TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_admx_templates_org ON admx_templates(org_id) WHERE org_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS registry_policies (
    id              UUID PRIMARY KEY,
    org_id          UUID REFERENCES organizations(id) ON DELETE SET NULL,
    module          TEXT NOT NULL DEFAULT 'admx',
    name            TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    config_json     JSONB NOT NULL DEFAULT '{}'::jsonb,
    admx_selections JSONB NOT NULL DEFAULT '[]'::jsonb,
    custom_ops      JSONB NOT NULL DEFAULT '[]'::jsonb,
    compiled_ops    JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_registry_policies_module CHECK (module IN ('baseline', 'admx', 'registry'))
);

ALTER TABLE registry_policies ADD COLUMN IF NOT EXISTS module TEXT NOT NULL DEFAULT 'admx';
ALTER TABLE registry_policies ADD COLUMN IF NOT EXISTS config_json JSONB NOT NULL DEFAULT '{}'::jsonb;
UPDATE registry_policies
SET module = CASE
    WHEN jsonb_array_length(admx_selections) = 0 AND jsonb_array_length(custom_ops) > 0 THEN 'registry'
    WHEN LOWER(name) LIKE '%baseline%' THEN 'baseline'
    ELSE 'admx'
END
WHERE module = 'admx' AND config_json = '{}'::jsonb AND (jsonb_array_length(admx_selections) = 0 OR LOWER(name) LIKE '%baseline%');

CREATE INDEX IF NOT EXISTS idx_registry_policies_org ON registry_policies(org_id) WHERE org_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_registry_policies_module ON registry_policies(module);

CREATE TABLE IF NOT EXISTS registry_deployments (
    id            UUID PRIMARY KEY,
    org_id        UUID NOT NULL,
    agent_id      UUID NOT NULL,
    policy_id     UUID REFERENCES registry_policies(id) ON DELETE SET NULL,
    module        TEXT NOT NULL DEFAULT 'admx',
    label         TEXT NOT NULL DEFAULT '',
    operations    JSONB NOT NULL DEFAULT '[]'::jsonb,
    status        TEXT NOT NULL DEFAULT 'pending',
    attempts      INT NOT NULL DEFAULT 0,
    max_attempts  INT NOT NULL DEFAULT 3,
    applied_count INT NOT NULL DEFAULT 0,
    failed_count  INT NOT NULL DEFAULT 0,
    active_job_id UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_job_id   UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_error    TEXT NOT NULL DEFAULT '',
    next_retry_at TIMESTAMPTZ,
    applied_at    TIMESTAMPTZ,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_reg_deployments_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_reg_deployments_state CHECK (
        status IN ('pending', 'in_progress', 'applied', 'failed')
        AND attempts >= 0
        AND max_attempts >= 1
    ),
    CONSTRAINT chk_reg_deployments_module CHECK (module IN ('baseline', 'admx', 'registry'))
);

ALTER TABLE registry_deployments ADD COLUMN IF NOT EXISTS module TEXT NOT NULL DEFAULT 'admx';
UPDATE registry_deployments d
SET module = p.module
FROM registry_policies p
WHERE d.policy_id = p.id AND d.module = 'admx' AND p.module <> 'admx';
UPDATE registry_deployments
SET module = CASE
    WHEN LOWER(label) LIKE '%baseline%' THEN 'baseline'
    WHEN LOWER(label) LIKE '%custom registry%' OR LOWER(label) LIKE '%registry key%' THEN 'registry'
    ELSE module
END
WHERE module = 'admx' AND policy_id IS NULL;

CREATE INDEX IF NOT EXISTS idx_reg_deployments_module ON registry_deployments(module);

CREATE INDEX IF NOT EXISTS idx_reg_deployments_agent_status ON registry_deployments(agent_id, status, created_at);
CREATE INDEX IF NOT EXISTS idx_reg_deployments_org ON registry_deployments(org_id);
CREATE INDEX IF NOT EXISTS idx_reg_deployments_policy ON registry_deployments(policy_id) WHERE policy_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_reg_deployments_active_job ON registry_deployments(active_job_id) WHERE active_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_reg_deployments_last_job ON registry_deployments(last_job_id) WHERE last_job_id IS NOT NULL;

ALTER TABLE jobs ADD COLUMN IF NOT EXISTS reg_deployment_id UUID REFERENCES registry_deployments(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS idx_jobs_deployment ON jobs(deployment_id) WHERE deployment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_jobs_wu_deployment ON jobs(wu_deployment_id) WHERE wu_deployment_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_jobs_reg_deployment ON jobs(reg_deployment_id) WHERE reg_deployment_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS audit_logs (
    id          UUID PRIMARY KEY,
    org_id      UUID REFERENCES organizations(id) ON DELETE SET NULL,
    actor       TEXT NOT NULL,
    action      TEXT NOT NULL,
    target_type TEXT NOT NULL,
    target_id   TEXT NOT NULL,
    details     JSONB NOT NULL DEFAULT '{}'::jsonb,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_audit_logs_org_created ON audit_logs(org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_audit_logs_created ON audit_logs(created_at DESC);

-- Idempotent relational & constraint upgrades for pre-existing databases.
DO $$
BEGIN
    -- 1. Shared MSP catalog tables: allow NULL org_id (MSP-global) and ON DELETE SET NULL instead of ON DELETE CASCADE.
    ALTER TABLE scripts ALTER COLUMN org_id DROP NOT NULL;
    ALTER TABLE deployment_templates ALTER COLUMN org_id DROP NOT NULL;
    ALTER TABLE packages ALTER COLUMN org_id DROP NOT NULL;
    ALTER TABLE admx_templates ALTER COLUMN org_id DROP NOT NULL;
    ALTER TABLE registry_policies ALTER COLUMN org_id DROP NOT NULL;

    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'scripts_org_id_fkey') THEN
        ALTER TABLE scripts DROP CONSTRAINT scripts_org_id_fkey;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_scripts_org') THEN
        ALTER TABLE scripts ADD CONSTRAINT fk_scripts_org FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE SET NULL;
    END IF;

    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'deployment_templates_org_id_fkey') THEN
        ALTER TABLE deployment_templates DROP CONSTRAINT deployment_templates_org_id_fkey;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_deployment_templates_org') THEN
        ALTER TABLE deployment_templates ADD CONSTRAINT fk_deployment_templates_org FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE SET NULL;
    END IF;

    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'packages_org_id_fkey') THEN
        ALTER TABLE packages DROP CONSTRAINT packages_org_id_fkey;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_packages_org') THEN
        ALTER TABLE packages ADD CONSTRAINT fk_packages_org FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE SET NULL;
    END IF;

    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'admx_templates_org_id_fkey') THEN
        ALTER TABLE admx_templates DROP CONSTRAINT admx_templates_org_id_fkey;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_admx_templates_org') THEN
        ALTER TABLE admx_templates ADD CONSTRAINT fk_admx_templates_org FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE SET NULL;
    END IF;

    IF EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'registry_policies_org_id_fkey') THEN
        ALTER TABLE registry_policies DROP CONSTRAINT registry_policies_org_id_fkey;
    END IF;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_registry_policies_org') THEN
        ALTER TABLE registry_policies ADD CONSTRAINT fk_registry_policies_org FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE SET NULL;
    END IF;

    -- 2. Agent-owned tables: synchronize org_id with agents.org_id, drop diamond FKs, and enforce composite FK (agent_id, org_id) ON UPDATE CASCADE ON DELETE CASCADE.
    UPDATE jobs t SET org_id = a.org_id FROM agents a WHERE t.agent_id = a.id AND t.org_id <> a.org_id;
    UPDATE agent_deployments t SET org_id = a.org_id FROM agents a WHERE t.agent_id = a.id AND t.org_id <> a.org_id;
    UPDATE agent_update_states t SET org_id = a.org_id FROM agents a WHERE t.agent_id = a.id AND t.org_id <> a.org_id;
    UPDATE windows_update_deployments t SET org_id = a.org_id FROM agents a WHERE t.agent_id = a.id AND t.org_id <> a.org_id;
    UPDATE registry_deployments t SET org_id = a.org_id FROM agents a WHERE t.agent_id = a.id AND t.org_id <> a.org_id;

    ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_org_id_fkey;
    ALTER TABLE jobs DROP CONSTRAINT IF EXISTS jobs_agent_id_fkey;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_jobs_agent_org') THEN
        ALTER TABLE jobs ADD CONSTRAINT fk_jobs_agent_org
            FOREIGN KEY (agent_id, org_id) REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE;
    END IF;

    ALTER TABLE agent_deployments DROP CONSTRAINT IF EXISTS agent_deployments_org_id_fkey;
    ALTER TABLE agent_deployments DROP CONSTRAINT IF EXISTS agent_deployments_agent_id_fkey;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_agent_deployments_agent_org') THEN
        ALTER TABLE agent_deployments ADD CONSTRAINT fk_agent_deployments_agent_org
            FOREIGN KEY (agent_id, org_id) REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE;
    END IF;

    ALTER TABLE agent_update_states DROP CONSTRAINT IF EXISTS agent_update_states_org_id_fkey;
    ALTER TABLE agent_update_states DROP CONSTRAINT IF EXISTS agent_update_states_agent_id_fkey;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_agent_update_states_agent_org') THEN
        ALTER TABLE agent_update_states ADD CONSTRAINT fk_agent_update_states_agent_org
            FOREIGN KEY (agent_id, org_id) REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE;
    END IF;

    ALTER TABLE windows_update_deployments DROP CONSTRAINT IF EXISTS windows_update_deployments_org_id_fkey;
    ALTER TABLE windows_update_deployments DROP CONSTRAINT IF EXISTS windows_update_deployments_agent_id_fkey;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_wu_deployments_agent_org') THEN
        ALTER TABLE windows_update_deployments ADD CONSTRAINT fk_wu_deployments_agent_org
            FOREIGN KEY (agent_id, org_id) REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE;
    END IF;

    ALTER TABLE registry_deployments DROP CONSTRAINT IF EXISTS registry_deployments_org_id_fkey;
    ALTER TABLE registry_deployments DROP CONSTRAINT IF EXISTS registry_deployments_agent_id_fkey;
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_reg_deployments_agent_org') THEN
        ALTER TABLE registry_deployments ADD CONSTRAINT fk_reg_deployments_agent_org
            FOREIGN KEY (agent_id, org_id) REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE;
    END IF;

    -- 3. Audit logs foreign key (clean up any historical orphan org_ids first).
    UPDATE audit_logs SET org_id = NULL
    WHERE org_id IS NOT NULL AND NOT EXISTS (SELECT 1 FROM organizations o WHERE o.id = audit_logs.org_id);

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'fk_audit_logs_org')
       AND NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'audit_logs_org_id_fkey') THEN
        ALTER TABLE audit_logs ADD CONSTRAINT fk_audit_logs_org
            FOREIGN KEY (org_id) REFERENCES organizations(id) ON DELETE SET NULL;
    END IF;

    -- 4. Exclusive-arc & domain CHECK constraints on pre-existing tables.
    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_enrollment_tokens_uses') THEN
        ALTER TABLE enrollment_tokens ADD CONSTRAINT chk_enrollment_tokens_uses
            CHECK (max_uses >= 0 AND used_count >= 0);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_agents_hw_nonneg') THEN
        ALTER TABLE agents ADD CONSTRAINT chk_agents_hw_nonneg
            CHECK (cpu_count >= 0 AND total_ram_mb >= 0);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_scripts_domain') THEN
        ALTER TABLE scripts ADD CONSTRAINT chk_scripts_domain CHECK (
            shell IN ('powershell', 'pwsh', 'cmd', 'bash', 'sh')
            AND run_as IN ('system', 'active_user')
            AND timeout_seconds > 0
            AND version >= 1
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_packages_domain') THEN
        ALTER TABLE packages ADD CONSTRAINT chk_packages_domain CHECK (
            installer_type IN ('msi', 'exe', 'zip', 'winget')
            AND size_bytes >= 0
            AND timeout_seconds > 0
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_packages_version_mode') THEN
        ALTER TABLE packages ADD CONSTRAINT chk_packages_version_mode CHECK (
            version_mode IN ('latest', 'pinned')
        );
    END IF;

    ALTER TABLE jobs DROP CONSTRAINT IF EXISTS chk_jobs_kind;
    ALTER TABLE jobs ADD CONSTRAINT chk_jobs_kind
        CHECK (kind IN ('script', 'app_deploy', 'win_update', 'registry_apply', 'inventory_scan', 'agent_update'));

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_jobs_status') THEN
        ALTER TABLE jobs ADD CONSTRAINT chk_jobs_status
            CHECK (status IN ('queued', 'running', 'succeeded', 'failed', 'timed_out', 'canceled'));
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_jobs_single_parent_deployment') THEN
        ALTER TABLE jobs ADD CONSTRAINT chk_jobs_single_parent_deployment
            CHECK (num_nonnulls(deployment_id, wu_deployment_id, reg_deployment_id) <= 1);
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_agent_deployments_state') THEN
        ALTER TABLE agent_deployments ADD CONSTRAINT chk_agent_deployments_state CHECK (
            status IN ('pending', 'in_progress', 'installed', 'failed')
            AND attempts >= 0
            AND max_attempts >= 1
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_agent_update_states_compliance') THEN
        ALTER TABLE agent_update_states ADD CONSTRAINT chk_agent_update_states_compliance CHECK (
            compliance_status IN ('compliant', 'updates_available', 'security_pending', 'reboot_required')
            AND pending_count >= 0 AND security_count >= 0 AND critical_count >= 0 AND driver_count >= 0
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_wu_deployments_state') THEN
        ALTER TABLE windows_update_deployments ADD CONSTRAINT chk_wu_deployments_state CHECK (
            status IN ('pending', 'in_progress', 'completed', 'failed')
            AND attempts >= 0
            AND max_attempts >= 1
        );
    END IF;

    IF NOT EXISTS (SELECT 1 FROM pg_constraint WHERE conname = 'chk_reg_deployments_state') THEN
        ALTER TABLE registry_deployments ADD CONSTRAINT chk_reg_deployments_state CHECK (
            status IN ('pending', 'in_progress', 'applied', 'failed')
            AND attempts >= 0
            AND max_attempts >= 1
        );
    END IF;
END $$;

-- =============================================================================
-- Phase 2: Asset Inventory, Live Telemetry Monitoring & Alert Auto-Remediation
-- =============================================================================

CREATE TABLE IF NOT EXISTS agent_inventories (
    agent_id             UUID PRIMARY KEY,
    org_id               UUID NOT NULL,
    manufacturer         TEXT NOT NULL DEFAULT '',
    model                TEXT NOT NULL DEFAULT '',
    serial_number        TEXT NOT NULL DEFAULT '',
    domain_name          TEXT NOT NULL DEFAULT '',
    domain_joined        BOOLEAN NOT NULL DEFAULT FALSE,
    entra_joined         BOOLEAN NOT NULL DEFAULT FALSE,
    defender_enabled     BOOLEAN NOT NULL DEFAULT FALSE,
    realtime_protection  BOOLEAN NOT NULL DEFAULT FALSE,
    bitlocker_os_status  TEXT NOT NULL DEFAULT '',
    bitlocker_encrypted  BOOLEAN NOT NULL DEFAULT FALSE,
    tpm_ready            BOOLEAN NOT NULL DEFAULT FALSE,
    secure_boot          BOOLEAN NOT NULL DEFAULT FALSE,
    software_count       INT NOT NULL DEFAULT 0,
    disk_count           INT NOT NULL DEFAULT 0,
    lowest_disk_free_pct DOUBLE PRECISION NOT NULL DEFAULT 100,
    local_admin_count    INT NOT NULL DEFAULT 0,
    hardware             JSONB NOT NULL DEFAULT '{}'::jsonb,
    disks                JSONB NOT NULL DEFAULT '[]'::jsonb,
    security             JSONB NOT NULL DEFAULT '{}'::jsonb,
    software             JSONB NOT NULL DEFAULT '[]'::jsonb,
    services             JSONB NOT NULL DEFAULT '[]'::jsonb,
    recent_events        JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_scan_job_id     UUID REFERENCES jobs(id) ON DELETE SET NULL,
    collected_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT fk_agent_inventories_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_agent_inventories_counts CHECK (
        software_count >= 0 AND disk_count >= 0 AND local_admin_count >= 0
    )
);

CREATE INDEX IF NOT EXISTS idx_agent_inventories_org ON agent_inventories(org_id);
CREATE INDEX IF NOT EXISTS idx_agent_inventories_scan_job ON agent_inventories(last_scan_job_id) WHERE last_scan_job_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS monitor_rules (
    id                      UUID PRIMARY KEY,
    org_id                  UUID REFERENCES organizations(id) ON DELETE SET NULL,
    group_id                UUID REFERENCES computer_groups(id) ON DELETE SET NULL,
    org_group_id            UUID REFERENCES org_groups(id) ON DELETE SET NULL,
    name                    TEXT NOT NULL,
    description             TEXT NOT NULL DEFAULT '',
    enabled                 BOOLEAN NOT NULL DEFAULT TRUE,
    metric_type             TEXT NOT NULL,
    operator                TEXT NOT NULL DEFAULT 'gt',
    threshold               DOUBLE PRECISION NOT NULL DEFAULT 0,
    target_match            TEXT NOT NULL DEFAULT '',
    severity                TEXT NOT NULL DEFAULT 'warning',
    cooldown_seconds        INT NOT NULL DEFAULT 300,
    remediation_type        TEXT NOT NULL DEFAULT 'none',
    remediation_script_id   UUID REFERENCES scripts(id) ON DELETE SET NULL,
    remediation_package_id  UUID REFERENCES packages(id) ON DELETE SET NULL,
    remediation_script_body TEXT NOT NULL DEFAULT '',
    remediation_shell       TEXT NOT NULL DEFAULT 'powershell',
    remediation_target      TEXT NOT NULL DEFAULT '',
    created_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at              TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_monitor_rules_domain CHECK (
        metric_type IN ('cpu_pct', 'memory_pct', 'disk_free_pct', 'service_stopped', 'event_log', 'defender_disabled', 'bitlocker_disabled')
        AND operator IN ('gt', 'lt', 'eq', 'contains')
        AND severity IN ('info', 'warning', 'critical')
        AND cooldown_seconds >= 0
        AND remediation_type IN ('none', 'script', 'restart_service', 'package')
        AND remediation_shell IN ('powershell', 'pwsh', 'cmd', 'bash', 'sh')
    )
);

CREATE INDEX IF NOT EXISTS idx_monitor_rules_enabled ON monitor_rules(enabled) WHERE enabled = TRUE;
CREATE INDEX IF NOT EXISTS idx_monitor_rules_org ON monitor_rules(org_id) WHERE org_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS monitor_alerts (
    id                 UUID PRIMARY KEY,
    org_id             UUID NOT NULL,
    agent_id           UUID NOT NULL,
    rule_id            UUID REFERENCES monitor_rules(id) ON DELETE SET NULL,
    rule_name          TEXT NOT NULL,
    severity           TEXT NOT NULL DEFAULT 'warning',
    status             TEXT NOT NULL DEFAULT 'open',
    metric_type        TEXT NOT NULL,
    metric_value       TEXT NOT NULL DEFAULT '',
    message            TEXT NOT NULL DEFAULT '',
    details            JSONB NOT NULL DEFAULT '{}'::jsonb,
    remediation_status TEXT NOT NULL DEFAULT 'none',
    remediation_job_id UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_remediated_at TIMESTAMPTZ,
    triggered_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    acknowledged_at    TIMESTAMPTZ,
    resolved_at        TIMESTAMPTZ,
    CONSTRAINT fk_monitor_alerts_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_monitor_alerts_domain CHECK (
        severity IN ('info', 'warning', 'critical')
        AND status IN ('open', 'acknowledged', 'resolved')
        AND remediation_status IN ('none', 'dispatched', 'succeeded', 'failed')
    )
);

CREATE INDEX IF NOT EXISTS idx_monitor_alerts_agent_status ON monitor_alerts(agent_id, status, triggered_at DESC);
CREATE INDEX IF NOT EXISTS idx_monitor_alerts_org_status ON monitor_alerts(org_id, status, triggered_at DESC);
CREATE INDEX IF NOT EXISTS idx_monitor_alerts_rule_open ON monitor_alerts(agent_id, rule_id) WHERE status IN ('open', 'acknowledged');
CREATE INDEX IF NOT EXISTS idx_monitor_alerts_rem_job ON monitor_alerts(remediation_job_id) WHERE remediation_job_id IS NOT NULL;

-- ============================================================================
-- Phase 0: Signed Agent Releases & Stateful A/B Self-Update Rollouts
-- ============================================================================

ALTER TABLE jobs DROP CONSTRAINT IF EXISTS chk_jobs_kind;
ALTER TABLE jobs ADD CONSTRAINT chk_jobs_kind
    CHECK (kind IN ('script', 'app_deploy', 'win_update', 'registry_apply', 'inventory_scan', 'agent_update'));

CREATE TABLE IF NOT EXISTS agent_releases (
    id            UUID PRIMARY KEY,
    version       TEXT NOT NULL,
    os            TEXT NOT NULL DEFAULT 'windows',
    arch          TEXT NOT NULL DEFAULT 'amd64',
    filename      TEXT NOT NULL,
    s3_key        TEXT NOT NULL,
    sha256        TEXT NOT NULL,
    size_bytes    BIGINT NOT NULL DEFAULT 0,
    signature_hex TEXT NOT NULL,
    release_notes TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (version, os, arch)
);

CREATE TABLE IF NOT EXISTS agent_update_deployments (
    id                UUID PRIMARY KEY,
    org_id            UUID NOT NULL,
    agent_id          UUID NOT NULL,
    release_id        UUID NOT NULL REFERENCES agent_releases(id) ON DELETE CASCADE,
    target_version    TEXT NOT NULL,
    previous_version  TEXT NOT NULL DEFAULT '',
    status            TEXT NOT NULL DEFAULT 'pending',
    attempts          INT NOT NULL DEFAULT 0,
    max_attempts      INT NOT NULL DEFAULT 3,
    active_job_id     UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_job_id       UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_error        TEXT NOT NULL DEFAULT '',
    next_retry_at     TIMESTAMPTZ,
    completed_at      TIMESTAMPTZ,
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (agent_id, release_id),
    CONSTRAINT fk_agent_update_deployments_agent_org FOREIGN KEY (agent_id, org_id)
        REFERENCES agents(id, org_id) ON UPDATE CASCADE ON DELETE CASCADE,
    CONSTRAINT chk_agent_update_deployments_state CHECK (
        status IN ('pending', 'in_progress', 'awaiting_reconnect', 'updated', 'failed')
        AND attempts >= 0
        AND max_attempts >= 1
    )
);

CREATE INDEX IF NOT EXISTS idx_agent_update_deployments_agent ON agent_update_deployments(agent_id, status);
CREATE INDEX IF NOT EXISTS idx_agent_update_deployments_release ON agent_update_deployments(release_id);

-- ============================================================================
-- Phase 5: Enterprise OIDC / SSO, RBAC, Two-Person Script Approvals & Governance
-- ============================================================================

CREATE TABLE IF NOT EXISTS auth_settings (
    id                          INT PRIMARY KEY CHECK (id = 1),
    enforce_auth                BOOLEAN NOT NULL DEFAULT FALSE,
    allow_local_login           BOOLEAN NOT NULL DEFAULT TRUE,
    require_script_approval     BOOLEAN NOT NULL DEFAULT FALSE,
    script_approval_min_targets INT NOT NULL DEFAULT 2 CHECK (script_approval_min_targets >= 1),
    session_ttl_hours           INT NOT NULL DEFAULT 12 CHECK (session_ttl_hours >= 1 AND session_ttl_hours <= 720),
    updated_at                  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO auth_settings (id) VALUES (1) ON CONFLICT (id) DO NOTHING;

CREATE TABLE IF NOT EXISTS oidc_providers (
    id              UUID PRIMARY KEY,
    name            TEXT NOT NULL,
    slug            TEXT NOT NULL UNIQUE,
    issuer_url      TEXT NOT NULL,
    client_id       TEXT NOT NULL,
    client_secret   TEXT NOT NULL DEFAULT '',
    redirect_url    TEXT NOT NULL DEFAULT '',
    scopes          TEXT NOT NULL DEFAULT 'openid profile email groups',
    group_claim     TEXT NOT NULL DEFAULT 'groups',
    admin_groups    JSONB NOT NULL DEFAULT '[]'::jsonb,
    operator_groups JSONB NOT NULL DEFAULT '[]'::jsonb,
    viewer_groups   JSONB NOT NULL DEFAULT '[]'::jsonb,
    default_role    TEXT NOT NULL DEFAULT 'viewer',
    auto_provision  BOOLEAN NOT NULL DEFAULT TRUE,
    enabled         BOOLEAN NOT NULL DEFAULT TRUE,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_oidc_default_role CHECK (default_role IN ('admin', 'operator', 'viewer', 'deny'))
);

CREATE TABLE IF NOT EXISTS users (
    id               UUID PRIMARY KEY,
    email            TEXT NOT NULL,
    display_name     TEXT NOT NULL DEFAULT '',
    role             TEXT NOT NULL DEFAULT 'viewer',
    auth_source      TEXT NOT NULL DEFAULT 'local',
    oidc_provider_id UUID REFERENCES oidc_providers(id) ON DELETE SET NULL,
    oidc_subject     TEXT NOT NULL DEFAULT '',
    password_hash    TEXT NOT NULL DEFAULT '',
    allowed_org_ids  JSONB NOT NULL DEFAULT '[]'::jsonb,
    enabled          BOOLEAN NOT NULL DEFAULT TRUE,
    locale           TEXT NOT NULL DEFAULT '',
    last_login_at    TIMESTAMPTZ,
    created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_users_domain CHECK (
        role IN ('admin', 'operator', 'viewer')
        AND auth_source IN ('local', 'oidc')
    )
);

ALTER TABLE users ADD COLUMN IF NOT EXISTS locale TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_lower ON users (LOWER(email));
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_oidc_sub ON users (oidc_provider_id, oidc_subject)
    WHERE oidc_provider_id IS NOT NULL AND oidc_subject <> '';

CREATE TABLE IF NOT EXISTS script_approval_requests (
    id                 UUID PRIMARY KEY,
    org_id             UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    requester_id       TEXT NOT NULL DEFAULT '',
    requester_actor    TEXT NOT NULL,
    reviewer_id        TEXT NOT NULL DEFAULT '',
    reviewer_actor     TEXT NOT NULL DEFAULT '',
    status             TEXT NOT NULL DEFAULT 'pending',
    decision_note      TEXT NOT NULL DEFAULT '',
    script_name        TEXT NOT NULL,
    shell              TEXT NOT NULL,
    run_as             TEXT NOT NULL DEFAULT 'system',
    script_body        TEXT NOT NULL,
    script_sha256      TEXT NOT NULL,
    args               JSONB NOT NULL DEFAULT '[]'::jsonb,
    env_json           JSONB NOT NULL DEFAULT '{}'::jsonb,
    timeout_seconds    INT NOT NULL DEFAULT 300,
    ttl_minutes        INT NOT NULL DEFAULT 0,
    target_selector    JSONB NOT NULL DEFAULT '{}'::jsonb,
    target_agent_ids   JSONB NOT NULL DEFAULT '[]'::jsonb,
    target_summary     TEXT NOT NULL DEFAULT '',
    dispatched_job_ids JSONB NOT NULL DEFAULT '[]'::jsonb,
    created_at         TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    reviewed_at        TIMESTAMPTZ,
    CONSTRAINT chk_script_approval_status CHECK (status IN ('pending', 'approved', 'rejected'))
);

CREATE INDEX IF NOT EXISTS idx_script_approvals_status ON script_approval_requests(status, created_at DESC);

-- ============================================================================
-- Phase 5B: Tenant Active Directory Integration & JIT AD User Provisioning
-- ============================================================================

ALTER TABLE agent_inventories ADD COLUMN IF NOT EXISTS domain_role TEXT NOT NULL DEFAULT '';
ALTER TABLE agent_inventories ADD COLUMN IF NOT EXISTS is_domain_controller BOOLEAN NOT NULL DEFAULT FALSE;
CREATE INDEX IF NOT EXISTS idx_agent_inventories_dc ON agent_inventories(org_id, is_domain_controller) WHERE is_domain_controller = TRUE;

CREATE TABLE IF NOT EXISTS tenant_ad_configs (
    org_id                UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    connector_agent_id    UUID REFERENCES agents(id) ON DELETE SET NULL,
    enabled               BOOLEAN NOT NULL DEFAULT TRUE,
    ad_status             TEXT NOT NULL DEFAULT 'not_detected',
    domain_name           TEXT NOT NULL DEFAULT '',
    forest_name           TEXT NOT NULL DEFAULT '',
    domain_dn             TEXT NOT NULL DEFAULT '',
    site_name             TEXT NOT NULL DEFAULT '',
    jit_ou_dn             TEXT NOT NULL DEFAULT '',
    account_prefix        TEXT NOT NULL DEFAULT 'rmm-jit-',
    default_ttl_minutes   INT NOT NULL DEFAULT 60 CHECK (default_ttl_minutes >= 5 AND default_ttl_minutes <= 1440),
    max_ttl_minutes       INT NOT NULL DEFAULT 480 CHECK (max_ttl_minutes >= 15 AND max_ttl_minutes <= 1440),
    expiry_action         TEXT NOT NULL DEFAULT 'delete',
    require_tier0_approval BOOLEAN NOT NULL DEFAULT TRUE,
    restrict_workstations BOOLEAN NOT NULL DEFAULT FALSE,
    allowed_groups        JSONB NOT NULL DEFAULT '[]'::jsonb,
    discovered_dcs        JSONB NOT NULL DEFAULT '[]'::jsonb,
    discovered_ous        JSONB NOT NULL DEFAULT '[]'::jsonb,
    discovered_groups     JSONB NOT NULL DEFAULT '[]'::jsonb,
    last_discovery_job_id UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_discovery_error  TEXT NOT NULL DEFAULT '',
    last_discovered_at    TIMESTAMPTZ,
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_tenant_ad_domain CHECK (
        ad_status IN ('not_detected', 'detected', 'connected', 'error')
        AND expiry_action IN ('delete', 'disable')
    )
);

CREATE TABLE IF NOT EXISTS jit_ad_sessions (
    id                    UUID PRIMARY KEY,
    org_id                UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    connector_agent_id    UUID REFERENCES agents(id) ON DELETE SET NULL,
    requester_id          TEXT NOT NULL DEFAULT '',
    requester_actor       TEXT NOT NULL,
    approver_id           TEXT NOT NULL DEFAULT '',
    approver_actor        TEXT NOT NULL DEFAULT '',
    revoked_by            TEXT NOT NULL DEFAULT '',
    reason                TEXT NOT NULL DEFAULT '',
    sam_account_name      TEXT NOT NULL,
    user_principal_name   TEXT NOT NULL DEFAULT '',
    domain_name           TEXT NOT NULL DEFAULT '',
    ou_dn                 TEXT NOT NULL DEFAULT '',
    ad_distinguished_name TEXT NOT NULL DEFAULT '',
    ad_object_guid        TEXT NOT NULL DEFAULT '',
    ad_sid                TEXT NOT NULL DEFAULT '',
    role_preset           TEXT NOT NULL DEFAULT '',
    groups                JSONB NOT NULL DEFAULT '[]'::jsonb,
    is_tier0              BOOLEAN NOT NULL DEFAULT FALSE,
    target_agent_ids      JSONB NOT NULL DEFAULT '[]'::jsonb,
    target_workstations   JSONB NOT NULL DEFAULT '[]'::jsonb,
    restrict_workstations BOOLEAN NOT NULL DEFAULT FALSE,
    expiry_action         TEXT NOT NULL DEFAULT 'delete',
    status                TEXT NOT NULL DEFAULT 'provisioning',
    ttl_minutes           INT NOT NULL DEFAULT 60,
    expires_at            TIMESTAMPTZ NOT NULL,
    provision_job_id      UUID REFERENCES jobs(id) ON DELETE SET NULL,
    revoke_job_id         UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_error            TEXT NOT NULL DEFAULT '',
    created_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    provisioned_at        TIMESTAMPTZ,
    revoked_at            TIMESTAMPTZ,
    updated_at            TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_jit_ad_sessions_domain CHECK (
        status IN ('pending_approval', 'provisioning', 'active', 'revoking', 'revoked', 'expired', 'failed', 'rejected')
        AND expiry_action IN ('delete', 'disable')
        AND ttl_minutes >= 5
    )
);

CREATE INDEX IF NOT EXISTS idx_jit_ad_sessions_org_status ON jit_ad_sessions(org_id, status, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_jit_ad_sessions_active_exp ON jit_ad_sessions(status, expires_at) WHERE status = 'active';
CREATE INDEX IF NOT EXISTS idx_jit_ad_sessions_prov_job ON jit_ad_sessions(provision_job_id) WHERE provision_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_jit_ad_sessions_rev_job ON jit_ad_sessions(revoke_job_id) WHERE revoke_job_id IS NOT NULL;

-- ============================================================================
-- Phase 5C: Local Endpoint User & LAPS Management (Separate from Active Directory)
-- ============================================================================

CREATE TABLE IF NOT EXISTS agent_local_user_snapshots (
    agent_id          UUID PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
    org_id            UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    computer_name     TEXT NOT NULL DEFAULT '',
    domain_joined     BOOLEAN NOT NULL DEFAULT FALSE,
    users_json        JSONB NOT NULL DEFAULT '[]'::jsonb,
    groups_json       JSONB NOT NULL DEFAULT '[]'::jsonb,
    user_count        INT NOT NULL DEFAULT 0,
    admin_count       INT NOT NULL DEFAULT 0,
    last_scan_job_id  UUID REFERENCES jobs(id) ON DELETE SET NULL,
    scan_status       TEXT NOT NULL DEFAULT 'idle',
    last_error        TEXT NOT NULL DEFAULT '',
    scanned_at        TIMESTAMPTZ,
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_local_user_scan_status CHECK (scan_status IN ('idle', 'scanning', 'ready', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_local_user_snapshots_org ON agent_local_user_snapshots(org_id);
CREATE INDEX IF NOT EXISTS idx_local_user_snapshots_job ON agent_local_user_snapshots(last_scan_job_id) WHERE last_scan_job_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS local_laps_policies (
    org_id              UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    enabled             BOOLEAN NOT NULL DEFAULT FALSE,
    managed_username    TEXT NOT NULL DEFAULT 'rmm-laps-admin',
    create_if_missing   BOOLEAN NOT NULL DEFAULT TRUE,
    password_length     INT NOT NULL DEFAULT 20,
    rotation_days       INT NOT NULL DEFAULT 30,
    auto_rotate         BOOLEAN NOT NULL DEFAULT FALSE,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at          TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_local_laps_policy CHECK (
        password_length >= 14 AND password_length <= 64
        AND rotation_days >= 1 AND rotation_days <= 365
    )
);

CREATE TABLE IF NOT EXISTS agent_local_laps (
    agent_id             UUID PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
    org_id               UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    managed_username     TEXT NOT NULL DEFAULT 'rmm-laps-admin',
    account_sid          TEXT NOT NULL DEFAULT '',
    status               TEXT NOT NULL DEFAULT 'never_rotated',
    password_enc         TEXT NOT NULL DEFAULT '',
    pending_password_enc TEXT NOT NULL DEFAULT '',
    pending_username     TEXT NOT NULL DEFAULT '',
    last_job_id          UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_rotated_by      TEXT NOT NULL DEFAULT '',
    last_rotated_at      TIMESTAMPTZ,
    expires_at           TIMESTAMPTZ,
    reveal_count         INT NOT NULL DEFAULT 0,
    last_revealed_by     TEXT NOT NULL DEFAULT '',
    last_revealed_at     TIMESTAMPTZ,
    last_error           TEXT NOT NULL DEFAULT '',
    updated_at           TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_agent_local_laps_status CHECK (
        status IN ('never_rotated', 'rotating', 'active', 'failed')
    )
);

CREATE INDEX IF NOT EXISTS idx_agent_local_laps_org ON agent_local_laps(org_id, status);
CREATE INDEX IF NOT EXISTS idx_agent_local_laps_job ON agent_local_laps(last_job_id) WHERE last_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_agent_local_laps_exp ON agent_local_laps(expires_at) WHERE status = 'active';

-- ============================================================================
-- Phase 6: Active Directory Management Module & BitLocker AD Integration
-- ============================================================================

CREATE TABLE IF NOT EXISTS agent_bitlocker_states (
    agent_id                   UUID PRIMARY KEY REFERENCES agents(id) ON DELETE CASCADE,
    org_id                     UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    domain_joined              BOOLEAN NOT NULL DEFAULT FALSE,
    domain_name                TEXT NOT NULL DEFAULT '',
    tpm_present                BOOLEAN NOT NULL DEFAULT FALSE,
    tpm_ready                  BOOLEAN NOT NULL DEFAULT FALSE,
    tpm_enabled                BOOLEAN NOT NULL DEFAULT FALSE,
    tpm_activated              BOOLEAN NOT NULL DEFAULT FALSE,
    ad_backup_policy_compliant BOOLEAN NOT NULL DEFAULT FALSE,
    fve_policy_json            JSONB NOT NULL DEFAULT '{}'::jsonb,
    volumes_json               JSONB NOT NULL DEFAULT '[]'::jsonb,
    os_encrypted               BOOLEAN NOT NULL DEFAULT FALSE,
    os_protection_on           BOOLEAN NOT NULL DEFAULT FALSE,
    has_recovery_protector     BOOLEAN NOT NULL DEFAULT FALSE,
    last_job_id                UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_action                TEXT NOT NULL DEFAULT '',
    action_note                TEXT NOT NULL DEFAULT '',
    scan_status                TEXT NOT NULL DEFAULT 'idle',
    last_error                 TEXT NOT NULL DEFAULT '',
    scanned_at                 TIMESTAMPTZ,
    updated_at                 TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_agent_bitlocker_status CHECK (scan_status IN ('idle', 'running', 'ready', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_agent_bitlocker_org ON agent_bitlocker_states(org_id);
CREATE INDEX IF NOT EXISTS idx_agent_bitlocker_job ON agent_bitlocker_states(last_job_id) WHERE last_job_id IS NOT NULL;

-- Non-secret metadata synced from AD msFVE-RecoveryInformation child objects.
-- Plaintext msFVE-RecoveryPassword is NEVER stored in PostgreSQL (live DC fetch -> Valkey ephemeral reveal only).
CREATE TABLE IF NOT EXISTS ad_bitlocker_escrow (
    id              UUID PRIMARY KEY,
    org_id          UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    object_guid     TEXT NOT NULL,
    computer_name   TEXT NOT NULL,
    computer_dn     TEXT NOT NULL,
    recovery_key_id TEXT NOT NULL DEFAULT '',
    volume_guid     TEXT NOT NULL DEFAULT '',
    created_at_ad   TEXT NOT NULL DEFAULT '',
    synced_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (org_id, object_guid)
);

CREATE INDEX IF NOT EXISTS idx_ad_bitlocker_escrow_org_comp ON ad_bitlocker_escrow(org_id, lower(computer_name));

CREATE TABLE IF NOT EXISTS ad_directory_snapshots (
    org_id                   UUID PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    domain_name              TEXT NOT NULL DEFAULT '',
    forest_name              TEXT NOT NULL DEFAULT '',
    domain_dn                TEXT NOT NULL DEFAULT '',
    users_json               JSONB NOT NULL DEFAULT '[]'::jsonb,
    groups_json              JSONB NOT NULL DEFAULT '[]'::jsonb,
    ous_json                 JSONB NOT NULL DEFAULT '[]'::jsonb,
    computers_json           JSONB NOT NULL DEFAULT '[]'::jsonb,
    gpos_json                JSONB NOT NULL DEFAULT '[]'::jsonb,
    health_json              JSONB NOT NULL DEFAULT '{}'::jsonb,
    recycle_bin_json         JSONB NOT NULL DEFAULT '[]'::jsonb,
    privileged_baseline_json JSONB NOT NULL DEFAULT '{}'::jsonb,
    last_sync_job_id         UUID REFERENCES jobs(id) ON DELETE SET NULL,
    last_bl_sync_job_id      UUID REFERENCES jobs(id) ON DELETE SET NULL,
    sync_status              TEXT NOT NULL DEFAULT 'idle',
    last_error               TEXT NOT NULL DEFAULT '',
    synced_at                TIMESTAMPTZ,
    bitlocker_synced_at      TIMESTAMPTZ,
    updated_at               TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_ad_dir_sync_status CHECK (sync_status IN ('idle', 'syncing', 'ready', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_ad_dir_snapshots_sync_job ON ad_directory_snapshots(last_sync_job_id) WHERE last_sync_job_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_ad_dir_snapshots_bl_job ON ad_directory_snapshots(last_bl_sync_job_id) WHERE last_bl_sync_job_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS ad_gpo_backups (
    id           UUID PRIMARY KEY,
    org_id       UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    gpo_guid     TEXT NOT NULL,
    gpo_name     TEXT NOT NULL DEFAULT '',
    s3_key       TEXT NOT NULL,
    size_bytes   BIGINT NOT NULL DEFAULT 0,
    sha256       TEXT NOT NULL DEFAULT '',
    backed_up_by TEXT NOT NULL DEFAULT '',
    job_id       UUID REFERENCES jobs(id) ON DELETE SET NULL,
    status       TEXT NOT NULL DEFAULT 'pending',
    last_error   TEXT NOT NULL DEFAULT '',
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    CONSTRAINT chk_ad_gpo_backup_status CHECK (status IN ('pending', 'completed', 'failed'))
);

CREATE INDEX IF NOT EXISTS idx_ad_gpo_backups_org ON ad_gpo_backups(org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_ad_gpo_backups_job ON ad_gpo_backups(job_id) WHERE job_id IS NOT NULL;

-- =============================================================================
-- External Asset Inventory Ingestion (GLPI-Agent JSON & OCS-Inventory XML)
-- =============================================================================

CREATE TABLE IF NOT EXISTS external_inventory_assets (
    id                UUID PRIMARY KEY,
    org_id            UUID NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    agent_id          UUID REFERENCES agents(id) ON DELETE SET NULL,
    source            TEXT NOT NULL,
    device_id         TEXT NOT NULL,
    hostname          TEXT NOT NULL DEFAULT '',
    domain            TEXT NOT NULL DEFAULT '',
    user_name         TEXT NOT NULL DEFAULT '',
    agent_version     TEXT NOT NULL DEFAULT '',
    manufacturer      TEXT NOT NULL DEFAULT '',
    model             TEXT NOT NULL DEFAULT '',
    serial_number     TEXT NOT NULL DEFAULT '',
    asset_tag         TEXT NOT NULL DEFAULT '',
    uuid              TEXT NOT NULL DEFAULT '',
    bios_version      TEXT NOT NULL DEFAULT '',
    bios_date         TEXT NOT NULL DEFAULT '',
    chassis_type      TEXT NOT NULL DEFAULT '',
    os_name           TEXT NOT NULL DEFAULT '',
    os_version        TEXT NOT NULL DEFAULT '',
    os_build          TEXT NOT NULL DEFAULT '',
    os_arch           TEXT NOT NULL DEFAULT '',
    cpu_name          TEXT NOT NULL DEFAULT '',
    cpu_cores         INT NOT NULL DEFAULT 0,
    cpu_logical       INT NOT NULL DEFAULT 0,
    ram_mb            BIGINT NOT NULL DEFAULT 0,
    ip_addresses      JSONB NOT NULL DEFAULT '[]'::jsonb,
    mac_addresses     JSONB NOT NULL DEFAULT '[]'::jsonb,
    monitor_count     INT NOT NULL DEFAULT 0,
    memory_count      INT NOT NULL DEFAULT 0,
    storage_count     INT NOT NULL DEFAULT 0,
    drive_count       INT NOT NULL DEFAULT 0,
    network_count     INT NOT NULL DEFAULT 0,
    printer_count     INT NOT NULL DEFAULT 0,
    battery_count     INT NOT NULL DEFAULT 0,
    usb_count         INT NOT NULL DEFAULT 0,
    video_count       INT NOT NULL DEFAULT 0,
    vm_count          INT NOT NULL DEFAULT 0,
    software_count    INT NOT NULL DEFAULT 0,
    details           JSONB NOT NULL DEFAULT '{}'::jsonb,
    collected_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at        TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    UNIQUE (org_id, source, device_id),
    CONSTRAINT chk_external_inv_source CHECK (source IN ('glpi', 'ocs'))
);

CREATE INDEX IF NOT EXISTS idx_ext_inv_org ON external_inventory_assets(org_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_ext_inv_agent ON external_inventory_assets(agent_id) WHERE agent_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS idx_ext_inv_serial ON external_inventory_assets(org_id, LOWER(serial_number)) WHERE serial_number <> '';
