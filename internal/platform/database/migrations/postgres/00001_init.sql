-- +goose Up
-- 00001_init.sql：PostgreSQL 唯一基线表结构（103 张业务表 + 1 张 schema_meta 元数据表）。
-- 约定：不硬编码 public schema，依赖当前连接 search_path；禁止数据库外键约束（逻辑引用由业务事务维护）。

-- ============================================================================
-- platform/database（迁移基线指纹元数据）
-- ============================================================================
CREATE TABLE schema_meta (
    key character varying(64) NOT NULL,
    value text NOT NULL,
    updated_at timestamp with time zone NOT NULL,
    CONSTRAINT schema_meta_pkey PRIMARY KEY (key)
);

-- ============================================================================
-- platform/audit（管理审计）
-- ============================================================================

CREATE TABLE admin_audit_events (
    id text NOT NULL,
    actor_user_id character varying(64),
    action character varying(64),
    target_type character varying(32),
    target_id character varying(256),
    summary character varying(500),
    metadata_json text,
    created_at character varying(64)
);
ALTER TABLE ONLY admin_audit_events
    ADD CONSTRAINT admin_audit_events_pkey PRIMARY KEY (id);
CREATE INDEX idx_admin_audit_events_action ON admin_audit_events USING btree (action);
CREATE INDEX idx_admin_audit_events_actor_user_id ON admin_audit_events USING btree (actor_user_id);
CREATE INDEX idx_admin_audit_events_created_at ON admin_audit_events USING btree (created_at);
CREATE INDEX idx_admin_audit_events_target_created ON admin_audit_events USING btree (target_type, target_id, created_at);
CREATE INDEX idx_admin_audit_events_target_id ON admin_audit_events USING btree (target_id);
CREATE INDEX idx_admin_audit_events_target_type ON admin_audit_events USING btree (target_type);

-- ============================================================================
-- settings（系统设置与公告）
-- ============================================================================

CREATE TABLE settings (
    key text NOT NULL,
    value text,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY settings
    ADD CONSTRAINT settings_pkey PRIMARY KEY (key);

CREATE TABLE banner_announcements (
    id character varying(64) NOT NULL,
    title character varying(120),
    title_runs text,
    notice_type character varying(24),
    link character varying(500),
    status character varying(24),
    sort_order bigint,
    starts_at timestamp with time zone,
    ends_at timestamp with time zone,
    created_by character varying(64),
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY banner_announcements
    ADD CONSTRAINT banner_announcements_pkey PRIMARY KEY (id);
CREATE INDEX idx_banner_announcements_ends_at ON banner_announcements USING btree (ends_at);
CREATE INDEX idx_banner_announcements_sort_order ON banner_announcements USING btree (sort_order);
CREATE INDEX idx_banner_announcements_starts_at ON banner_announcements USING btree (starts_at);
CREATE INDEX idx_banner_announcements_status ON banner_announcements USING btree (status);

-- ============================================================================
-- logs（API 调用日志与客户端诊断报告）
-- ============================================================================

CREATE TABLE api_call_logs (
    protocol_plugin_id text,
    protocol_plugin_name text,
    protocol_plugin_version text,
    protocol_provider_id text,
    id character varying(64) NOT NULL,
    user_id character varying(64),
    trace_id character varying(96) DEFAULT ''::character varying NOT NULL,
    request_id character varying(96) DEFAULT ''::character varying NOT NULL,
    channel_id character varying(64),
    channel_key_id character varying(64) DEFAULT ''::character varying NOT NULL,
    channel_key_masked character varying(40) DEFAULT ''::character varying NOT NULL,
    task_id character varying(64),
    billing_order_id character varying(64),
    source character varying(64),
    capability character varying(32),
    operation character varying(64),
    request_kind character varying(24),
    billable boolean,
    api_format character varying(24),
    method character varying(16),
    path text,
    model character varying(120),
    status character varying(24),
    status_code bigint,
    duration_ms bigint,
    first_token_ms bigint DEFAULT 0 NOT NULL,
    poll_count bigint,
    provider_status character varying(32),
    input_tokens bigint,
    output_tokens bigint,
    cached_tokens bigint,
    cache_write_tokens bigint DEFAULT 0 NOT NULL,
    usage_available boolean,
    media_count bigint,
    video_seconds bigint,
    provider_request_id character varying(160),
    route_run bigint,
    estimated_cost_micros bigint,
    cost_available boolean,
    currency character varying(16),
    error_code character varying(80),
    error text,
    concurrency_limit bigint,
    upstream_url text,
    request_content_type character varying(160),
    request_body text,
    response_body text,
    generation_content_json text,
    started_at timestamp with time zone,
    created_at timestamp with time zone,
    created_at_epoch bigint,
    storage_bytes bigint DEFAULT 0 NOT NULL
);
ALTER TABLE ONLY api_call_logs
    ADD CONSTRAINT api_call_logs_pkey PRIMARY KEY (id);
CREATE INDEX idx_api_call_logs_billing_order_id ON api_call_logs USING btree (billing_order_id);
CREATE INDEX idx_api_call_logs_capability ON api_call_logs USING btree (capability);
CREATE INDEX idx_api_call_logs_created_at ON api_call_logs USING btree (created_at);
CREATE INDEX idx_api_call_logs_error_code ON api_call_logs USING btree (error_code);
CREATE INDEX idx_api_call_logs_provider_request_id ON api_call_logs USING btree (provider_request_id);
CREATE INDEX idx_api_call_logs_request_id ON api_call_logs USING btree (request_id);
CREATE INDEX idx_api_call_logs_route_run ON api_call_logs USING btree (route_run);
CREATE INDEX idx_api_call_logs_source ON api_call_logs USING btree (source);
CREATE INDEX idx_api_call_logs_task_id ON api_call_logs USING btree (task_id);
CREATE INDEX idx_api_call_logs_trace_id ON api_call_logs USING btree (trace_id);
CREATE INDEX idx_api_call_logs_health_7d ON api_call_logs USING btree (request_kind, status, channel_id, model, created_at);
CREATE INDEX idx_api_logs_channel_created ON api_call_logs USING btree (channel_id, created_at);
CREATE INDEX idx_api_logs_created_epoch ON api_call_logs USING btree (created_at_epoch);
CREATE INDEX idx_api_logs_kind_status_created ON api_call_logs USING btree (request_kind, status, created_at);
CREATE INDEX idx_api_logs_model_created ON api_call_logs USING btree (model, created_at);
CREATE INDEX idx_api_logs_status_created ON api_call_logs USING btree (status, created_at);
CREATE INDEX idx_api_logs_user_created ON api_call_logs USING btree (user_id, created_at);
CREATE INDEX idx_api_logs_user_storage ON api_call_logs USING btree (user_id, storage_bytes);

CREATE TABLE client_diagnostic_reports (
    id character varying(64) NOT NULL,
    user_id character varying(64) DEFAULT ''::character varying NOT NULL,
    username character varying(128) DEFAULT ''::character varying NOT NULL,
    project_id character varying(64) DEFAULT ''::character varying NOT NULL,
    route character varying(255) DEFAULT ''::character varying NOT NULL,
    fingerprint character varying(64) DEFAULT ''::character varying NOT NULL,
    summary character varying(255) DEFAULT ''::character varying NOT NULL,
    error_count integer DEFAULT 0 NOT NULL,
    user_agent character varying(512) DEFAULT ''::character varying NOT NULL,
    payload_json text DEFAULT '{}'::text NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
ALTER TABLE ONLY client_diagnostic_reports
    ADD CONSTRAINT client_diagnostic_reports_pkey PRIMARY KEY (id);
CREATE INDEX idx_client_diagnostic_reports_created_at ON client_diagnostic_reports USING btree (created_at DESC);
CREATE INDEX idx_client_diagnostic_reports_user_created ON client_diagnostic_reports USING btree (user_id, created_at DESC);
CREATE INDEX idx_client_diagnostic_reports_project_created ON client_diagnostic_reports USING btree (project_id, created_at DESC);
CREATE INDEX idx_client_diagnostic_reports_fingerprint_created ON client_diagnostic_reports USING btree (fingerprint, created_at DESC);

-- ============================================================================
-- users（用户、分组、素材与技能）
-- ============================================================================

CREATE TABLE users (
    id text NOT NULL,
    username character varying(64),
    display_name character varying(64) DEFAULT ''::character varying NOT NULL,
    password character varying(60),
    phone character varying(32),
    avatar_url text,
    role character varying(32),
    user_group character varying(40),
    membership_until character varying(64),
    wechat_id character varying(191),
    status character varying(32),
    last_login_at character varying(64),
    password_updated_at character varying(64),
    extra text,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY users
    ADD CONSTRAINT users_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_users_phone_unique ON users USING btree (phone) WHERE (phone <> ''::text);
CREATE INDEX idx_users_user_group ON users USING btree (user_group);
CREATE UNIQUE INDEX idx_users_username ON users USING btree (username);

CREATE TABLE user_groups (
    id text NOT NULL,
    code character varying(40),
    name character varying(80),
    description character varying(500),
    badge_label character varying(16),
    badge_style character varying(16),
    sort_order bigint,
    ratio_basis_points bigint,
    points_per_usd_microcredits bigint,
    points_per_cny_microcredits bigint,
    all_channels boolean,
    max_character_cards integer DEFAULT 0 NOT NULL,
    max_product_cards integer DEFAULT 0 NOT NULL,
    model_overrides_json text,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY user_groups
    ADD CONSTRAINT user_groups_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_user_groups_code ON user_groups USING btree (code);

CREATE TABLE user_group_channels (
    group_id character varying(64) NOT NULL,
    channel_id character varying(64) NOT NULL
);
ALTER TABLE ONLY user_group_channels
    ADD CONSTRAINT user_group_channels_pkey PRIMARY KEY (group_id, channel_id);

CREATE TABLE user_configs (
    user_id text NOT NULL,
    model_config text,
    storage_provider text,
    image_history text,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY user_configs
    ADD CONSTRAINT user_configs_pkey PRIMARY KEY (user_id);

CREATE TABLE user_voices (
    id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    name character varying(120) NOT NULL,
    provider character varying(64) DEFAULT ''::character varying NOT NULL,
    voice_id character varying(191) DEFAULT ''::character varying NOT NULL,
    source_type character varying(32) NOT NULL,
    description text,
    preview_text text,
    sample_resource_key character varying(255) DEFAULT ''::character varying NOT NULL,
    sample_url text,
    is_favorite boolean DEFAULT false NOT NULL,
    created_at character varying(64) NOT NULL,
    updated_at character varying(64) NOT NULL
);
ALTER TABLE ONLY user_voices
    ADD CONSTRAINT user_voices_pkey PRIMARY KEY (id);
CREATE INDEX idx_user_voices_user_updated ON user_voices USING btree (user_id, updated_at);

CREATE TABLE character_cards (
    id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    name character varying(120) NOT NULL,
    role character varying(120) DEFAULT ''::character varying NOT NULL,
    cover_resource_key character varying(255) DEFAULT ''::character varying NOT NULL,
    selected_outfit_id character varying(80) DEFAULT ''::character varying NOT NULL,
    voice_id character varying(80) DEFAULT ''::character varying NOT NULL,
    definition_json text DEFAULT '{}'::text NOT NULL,
    revision integer DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
ALTER TABLE ONLY character_cards
    ADD CONSTRAINT character_cards_pkey PRIMARY KEY (id);
CREATE INDEX idx_character_cards_user_updated ON character_cards USING btree (user_id, updated_at);
COMMENT ON TABLE character_cards IS '用户跨画布角色/模特档案卡库（逻辑关联 user_voices，含乐观锁 revision）';

CREATE TABLE product_cards (
    id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    name character varying(120) NOT NULL,
    cover_resource_key character varying(255) DEFAULT ''::character varying NOT NULL,
    definition_json text DEFAULT '{}'::text NOT NULL,
    revision integer DEFAULT 1 NOT NULL,
    created_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL,
    updated_at timestamp with time zone DEFAULT CURRENT_TIMESTAMP NOT NULL
);
ALTER TABLE ONLY product_cards
    ADD CONSTRAINT product_cards_pkey PRIMARY KEY (id);
CREATE INDEX idx_product_cards_user_updated ON product_cards USING btree (user_id, updated_at);
COMMENT ON TABLE product_cards IS '用户跨画布商品/SKU 事实卡库（含透明抠图槽位、外观锚点与乐观锁 revision）';

CREATE TABLE assets (
    id character varying(80) NOT NULL,
    user_id character varying(64),
    folder_id character varying(64),
    kind character varying(32),
    title character varying(191),
    cover_url text,
    category character varying(191),
    status character varying(24),
    tags text,
    payload text,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY assets
    ADD CONSTRAINT assets_pkey PRIMARY KEY (id);
CREATE INDEX idx_assets_category ON assets USING btree (category);
CREATE INDEX idx_assets_folder_id ON assets USING btree (folder_id);
CREATE INDEX idx_assets_kind ON assets USING btree (kind);
CREATE INDEX idx_assets_status ON assets USING btree (status);
CREATE INDEX idx_assets_user_updated ON assets USING btree (user_id, updated_at);

CREATE TABLE asset_folders (
    id character varying(64) NOT NULL,
    user_id character varying(64),
    name character varying(80),
    name_key character varying(80),
    "position" bigint,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY asset_folders
    ADD CONSTRAINT asset_folders_pkey PRIMARY KEY (id);
CREATE INDEX idx_asset_folders_position ON asset_folders USING btree ("position");
CREATE UNIQUE INDEX idx_asset_folders_user_name ON asset_folders USING btree (user_id, name_key);

CREATE TABLE official_assets (
    id text NOT NULL,
    title character varying(191),
    type character varying(32),
    cover_url text,
    tags text,
    category character varying(191),
    description text,
    content text,
    url text,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY official_assets
    ADD CONSTRAINT official_assets_pkey PRIMARY KEY (id);

CREATE TABLE agent_skills (
    id text NOT NULL,
    owner_user_id text,
    source text,
    name character varying(191),
    description text,
    cover_url text,
    cover_storage_key character varying(1024),
    content text,
    enabled boolean,
    sort bigint,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY agent_skills
    ADD CONSTRAINT agent_skills_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_skills_enabled ON agent_skills USING btree (enabled);
CREATE INDEX idx_agent_skills_owner_user_id ON agent_skills USING btree (owner_user_id);
CREATE INDEX idx_agent_skills_source ON agent_skills USING btree (source);

CREATE TABLE agent_skill_files (
    skill_id text NOT NULL,
    path text NOT NULL,
    kind character varying(16),
    content text,
    sort bigint,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY agent_skill_files
    ADD CONSTRAINT agent_skill_files_pkey PRIMARY KEY (skill_id, path);

-- ============================================================================
-- auth（会话、风控与短信）
-- ============================================================================

CREATE TABLE user_sessions (
    id text NOT NULL,
    user_id text,
    jti character varying(64),
    refresh_token_hash character varying(64),
    device_id character varying(128),
    device_name character varying(191),
    ip character varying(64),
    user_agent character varying(512),
    created_at character varying(64),
    last_seen_at character varying(64),
    expires_at character varying(64),
    revoked_at character varying(64),
    previous_refresh_hash character varying(64),
    rotated_at character varying(64)
);
ALTER TABLE ONLY user_sessions
    ADD CONSTRAINT user_sessions_pkey PRIMARY KEY (id);
CREATE INDEX idx_user_sessions_device_id ON user_sessions USING btree (device_id);
CREATE INDEX idx_user_sessions_jti ON user_sessions USING btree (jti);
CREATE INDEX idx_user_sessions_previous_refresh_hash ON user_sessions USING btree (previous_refresh_hash);
CREATE INDEX idx_user_sessions_refresh_token_hash ON user_sessions USING btree (refresh_token_hash);
CREATE INDEX idx_user_sessions_user_id ON user_sessions USING btree (user_id);

CREATE TABLE login_logs (
    id text NOT NULL,
    user_id character varying(64),
    username character varying(64),
    method character varying(32),
    result character varying(32),
    reason character varying(191),
    ip character varying(64),
    user_agent character varying(512),
    created_at character varying(64)
);
ALTER TABLE ONLY login_logs
    ADD CONSTRAINT login_logs_pkey PRIMARY KEY (id);
CREATE INDEX idx_login_logs_created_at ON login_logs USING btree (created_at);
CREATE INDEX idx_login_logs_ip ON login_logs USING btree (ip);
CREATE INDEX idx_login_logs_method ON login_logs USING btree (method);
CREATE INDEX idx_login_logs_result ON login_logs USING btree (result);
CREATE INDEX idx_login_logs_user_id ON login_logs USING btree (user_id);

CREATE TABLE risk_events (
    id text NOT NULL,
    type character varying(64),
    phone_masked character varying(32),
    ip character varying(64),
    device_id character varying(128),
    scene character varying(32),
    detail character varying(512),
    created_at character varying(64)
);
ALTER TABLE ONLY risk_events
    ADD CONSTRAINT risk_events_pkey PRIMARY KEY (id);
CREATE INDEX idx_risk_events_created_at ON risk_events USING btree (created_at);
CREATE INDEX idx_risk_events_ip ON risk_events USING btree (ip);
CREATE INDEX idx_risk_events_type ON risk_events USING btree (type);

CREATE TABLE sms_send_records (
    id text NOT NULL,
    request_id character varying(64),
    user_id character varying(64),
    phone_masked character varying(32),
    phone_cipher text,
    scene character varying(32),
    provider character varying(32),
    template_id character varying(64),
    status character varying(32),
    attempts bigint,
    last_error_code character varying(64),
    last_error character varying(512),
    latency_ms bigint,
    ip character varying(64),
    device_id character varying(128),
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY sms_send_records
    ADD CONSTRAINT sms_send_records_pkey PRIMARY KEY (id);
CREATE INDEX idx_sms_send_records_created_at ON sms_send_records USING btree (created_at);
CREATE INDEX idx_sms_send_records_ip ON sms_send_records USING btree (ip);
CREATE INDEX idx_sms_send_records_scene ON sms_send_records USING btree (scene);
CREATE INDEX idx_sms_send_records_status ON sms_send_records USING btree (status);
CREATE INDEX idx_sms_send_records_user_id ON sms_send_records USING btree (user_id);
CREATE UNIQUE INDEX idx_sms_send_records_request_id ON sms_send_records USING btree (request_id);

-- ============================================================================
-- storage（资源、配额与存储调度）
-- ============================================================================

CREATE TABLE storage_settings (
    id character varying(32) NOT NULL,
    value_json text,
    updated_at character varying(64)
);
ALTER TABLE ONLY storage_settings
    ADD CONSTRAINT storage_settings_pkey PRIMARY KEY (id);

CREATE TABLE storage_locations (
    id character varying(64) NOT NULL,
    scope character varying(16),
    owner_id character varying(64),
    provider character varying(24),
    location_digest character varying(64),
    value_json text,
    active boolean,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY storage_locations
    ADD CONSTRAINT storage_locations_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_storage_locations_identity ON storage_locations USING btree (scope, owner_id, provider, location_digest);

CREATE TABLE resources (
    id character varying(64) NOT NULL,
    user_id character varying(64),
    kind character varying(24),
    status character varying(24),
    provider character varying(24),
    endpoint text,
    bucket character varying(160),
    storage_setting_id character varying(64),
    object_key text,
    mime_type character varying(120),
    size bigint,
    width bigint,
    height bigint,
    duration_ms bigint,
    e_tag character varying(160),
    playback_status character varying(24),
    playback_object_key text,
    playback_error text,
    thumbnail_status character varying(24),
    thumbnail_mime_type character varying(120),
    thumbnail_size bigint,
    thumbnail_width bigint,
    thumbnail_height bigint,
    upload_key character varying(64),
    error text,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY resources
    ADD CONSTRAINT resources_pkey PRIMARY KEY (id);
CREATE INDEX idx_resources_kind ON resources USING btree (kind);
CREATE INDEX idx_resources_object_key ON resources USING btree (object_key);
CREATE INDEX idx_resources_playback_status ON resources USING btree (playback_status);
CREATE INDEX idx_resources_status ON resources USING btree (status);
CREATE INDEX idx_resources_storage_setting_id ON resources USING btree (storage_setting_id);
CREATE INDEX idx_resources_user_created ON resources USING btree (user_id, created_at);
CREATE UNIQUE INDEX idx_resources_user_upload_key ON resources USING btree (user_id, upload_key);

CREATE TABLE resource_references (
    id character varying(64) NOT NULL,
    resource_id character varying(64) NOT NULL,
    owner_type character varying(32) NOT NULL,
    owner_id character varying(80) NOT NULL,
    user_id character varying(64) DEFAULT ''::character varying NOT NULL,
    created_at timestamp with time zone NOT NULL
);
ALTER TABLE ONLY resource_references
    ADD CONSTRAINT resource_references_pkey PRIMARY KEY (id);
CREATE INDEX idx_resource_references_resource_user ON resource_references USING btree (resource_id, user_id);
CREATE UNIQUE INDEX ux_resource_references_owner_resource ON resource_references USING btree (owner_type, owner_id, resource_id);

CREATE TABLE user_storage_grants (
    id text NOT NULL,
    user_id character varying(64),
    source character varying(32),
    bytes bigint,
    duration_days bigint,
    starts_at character varying(64),
    expires_at character varying(64),
    note text,
    created_by character varying(64),
    created_at character varying(64),
    revoked_at character varying(64),
    revoked_by character varying(64),
    revoke_reason text,
    payment_order_id character varying(64),
    product_id character varying(64),
    product_name character varying(191),
    reference_key character varying(191)
);
ALTER TABLE ONLY user_storage_grants
    ADD CONSTRAINT user_storage_grants_pkey PRIMARY KEY (id);
CREATE INDEX idx_user_storage_grants_payment_order_id ON user_storage_grants USING btree (payment_order_id);
CREATE INDEX idx_user_storage_grants_source ON user_storage_grants USING btree (source);
CREATE INDEX idx_user_storage_grants_user_id ON user_storage_grants USING btree (user_id);
CREATE UNIQUE INDEX idx_user_storage_grants_reference_key ON user_storage_grants USING btree (reference_key);

CREATE TABLE user_storage_states (
    user_id character varying(64) NOT NULL,
    over_limit_since character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY user_storage_states
    ADD CONSTRAINT user_storage_states_pkey PRIMARY KEY (user_id);

CREATE TABLE user_daily_upload_usages (
    user_id character varying(64) NOT NULL,
    day character varying(16) NOT NULL,
    bytes bigint,
    updated_at character varying(64)
);
ALTER TABLE ONLY user_daily_upload_usages
    ADD CONSTRAINT user_daily_upload_usages_pkey PRIMARY KEY (user_id, day);

CREATE TABLE upload_reservations (
    id text NOT NULL,
    user_id character varying(64),
    size bigint,
    reserved_bytes bigint,
    day character varying(16),
    kind character varying(16),
    status character varying(16),
    expires_at character varying(64),
    consumed_at character varying(64),
    resource_id character varying(64),
    storage_location_id character varying(64),
    object_key text,
    multipart_upload_id character varying(256),
    parts_json text,
    created_at character varying(64)
);
ALTER TABLE ONLY upload_reservations
    ADD CONSTRAINT upload_reservations_pkey PRIMARY KEY (id);
CREATE INDEX idx_upload_reservations_expires_at ON upload_reservations USING btree (expires_at);
CREATE INDEX idx_upload_reservations_status ON upload_reservations USING btree (status);
CREATE INDEX idx_upload_reservations_user_id ON upload_reservations USING btree (user_id);

CREATE TABLE resource_offload_jobs (
    id character varying(64) NOT NULL,
    user_id character varying(64),
    resource_id character varying(64),
    task_id character varying(64),
    size bigint,
    local_object_key text,
    origin_instance_id character varying(128) DEFAULT ''::character varying NOT NULL,
    target_provider character varying(64),
    target_endpoint text,
    target_bucket character varying(160),
    target_storage_setting_id character varying(64),
    target_object_key text,
    status character varying(24),
    attempts bigint,
    last_error_code character varying(80),
    last_error text,
    next_attempt_at timestamp with time zone,
    lease_owner character varying(120),
    lease_expires_at timestamp with time zone,
    local_playback_key text,
    local_delete_after timestamp with time zone,
    local_deleted_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY resource_offload_jobs
    ADD CONSTRAINT resource_offload_jobs_pkey PRIMARY KEY (id);
CREATE INDEX idx_resource_offload_jobs_due ON resource_offload_jobs USING btree (status, next_attempt_at);
CREATE INDEX idx_resource_offload_jobs_local_delete_after ON resource_offload_jobs USING btree (local_delete_after);
CREATE INDEX idx_resource_offload_jobs_origin ON resource_offload_jobs USING btree (status, origin_instance_id, next_attempt_at);
CREATE INDEX idx_resource_offload_jobs_task_id ON resource_offload_jobs USING btree (task_id);
CREATE INDEX idx_resource_offload_jobs_user_id ON resource_offload_jobs USING btree (user_id);
CREATE UNIQUE INDEX idx_resource_offload_jobs_resource_id ON resource_offload_jobs USING btree (resource_id);

CREATE TABLE resource_deletion_jobs (
    id character varying(64) NOT NULL,
    user_id character varying(64),
    resource_id character varying(64),
    provider character varying(24),
    endpoint text,
    bucket character varying(160),
    storage_setting_id character varying(64),
    object_key text,
    status character varying(24),
    attempts bigint,
    last_error text,
    next_attempt_at timestamp with time zone,
    lease_owner character varying(120),
    lease_expires_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY resource_deletion_jobs
    ADD CONSTRAINT resource_deletion_jobs_pkey PRIMARY KEY (id);
CREATE INDEX idx_resource_deletion_jobs_due ON resource_deletion_jobs USING btree (status, next_attempt_at);
CREATE INDEX idx_resource_deletion_jobs_lease_expires_at ON resource_deletion_jobs USING btree (lease_expires_at);
CREATE INDEX idx_resource_deletion_jobs_lease_owner ON resource_deletion_jobs USING btree (lease_owner);
CREATE INDEX idx_resource_deletion_jobs_object_key ON resource_deletion_jobs USING btree (object_key);
CREATE INDEX idx_resource_deletion_jobs_resource_id ON resource_deletion_jobs USING btree (resource_id);
CREATE INDEX idx_resource_deletion_jobs_storage_setting_id ON resource_deletion_jobs USING btree (storage_setting_id);
CREATE INDEX idx_resource_deletion_jobs_user_id ON resource_deletion_jobs USING btree (user_id);

-- ============================================================================
-- billing（算力账户、账单与权益）
-- ============================================================================

CREATE TABLE credit_accounts (
    id text NOT NULL,
    kind character varying(24),
    user_id character varying(64),
    team_id character varying(64),
    membership_id character varying(64),
    available_microcredits bigint,
    reserved_microcredits bigint,
    image_available_microcredits bigint,
    image_reserved_microcredits bigint,
    video_available_microcredits bigint,
    video_reserved_microcredits bigint,
    version bigint,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY credit_accounts
    ADD CONSTRAINT credit_accounts_pkey PRIMARY KEY (id);
CREATE INDEX idx_credit_accounts_kind ON credit_accounts USING btree (kind);
CREATE INDEX idx_credit_accounts_membership_id ON credit_accounts USING btree (membership_id);
CREATE INDEX idx_credit_accounts_team_id ON credit_accounts USING btree (team_id);
CREATE INDEX idx_credit_accounts_user_id ON credit_accounts USING btree (user_id);

CREATE TABLE credit_ledger_entries (
    id character varying(64) NOT NULL,
    account_id character varying(80),
    user_id character varying(64),
    team_id character varying(64),
    membership_id character varying(64),
    transfer_id character varying(64),
    type character varying(32),
    amount_microcredits bigint,
    available_delta_microcredits bigint,
    reserved_delta_microcredits bigint,
    available_after_microcredits bigint,
    reserved_after_microcredits bigint,
    billing_order_id character varying(64),
    payment_order_id character varying(64),
    redeem_code_id character varying(64),
    actor_user_id character varying(64),
    model character varying(120),
    channel_id character varying(64),
    scene character varying(80),
    pool character varying(16),
    reference_key character varying(180),
    note character varying(500),
    created_at character varying(64)
);
ALTER TABLE ONLY credit_ledger_entries
    ADD CONSTRAINT credit_ledger_entries_pkey PRIMARY KEY (id);
CREATE INDEX idx_credit_ledger_entries_account_created ON credit_ledger_entries USING btree (account_id, created_at, id);
CREATE INDEX idx_credit_ledger_entries_actor_user_id ON credit_ledger_entries USING btree (actor_user_id);
CREATE INDEX idx_credit_ledger_entries_billing_order_id ON credit_ledger_entries USING btree (billing_order_id);
CREATE INDEX idx_credit_ledger_entries_channel_id ON credit_ledger_entries USING btree (channel_id);
CREATE INDEX idx_credit_ledger_entries_membership_id ON credit_ledger_entries USING btree (membership_id);
CREATE INDEX idx_credit_ledger_entries_model ON credit_ledger_entries USING btree (model);
CREATE INDEX idx_credit_ledger_entries_payment_order_id ON credit_ledger_entries USING btree (payment_order_id);
CREATE INDEX idx_credit_ledger_entries_redeem_code_id ON credit_ledger_entries USING btree (redeem_code_id);
CREATE INDEX idx_credit_ledger_entries_scene ON credit_ledger_entries USING btree (scene);
CREATE INDEX idx_credit_ledger_entries_team_id ON credit_ledger_entries USING btree (team_id);
CREATE INDEX idx_credit_ledger_entries_transfer_id ON credit_ledger_entries USING btree (transfer_id);
CREATE INDEX idx_credit_ledger_entries_type ON credit_ledger_entries USING btree (type);
CREATE INDEX idx_credit_ledger_user_created ON credit_ledger_entries USING btree (user_id, created_at);
CREATE INDEX idx_credit_ledger_user_type ON credit_ledger_entries USING btree (user_id, type);
CREATE UNIQUE INDEX idx_credit_ledger_entries_reference_key ON credit_ledger_entries USING btree (reference_key);

CREATE TABLE billing_orders (
    id character varying(64) NOT NULL,
    user_id character varying(64) NOT NULL,
    request_hash character varying(64),
    billing_account_id character varying(80),
    idempotency_key character varying(190) NOT NULL,
    model_key character varying(160),
    channel_id character varying(64),
    tier_id character varying(64),
    price_version bigint,
    group_code character varying(40),
    capability character varying(32),
    pool character varying(16),
    price_policy character varying(24) DEFAULT ''::character varying NOT NULL,
    billing_mode character varying(32),
    price_currency character varying(16),
    reference_video_billed boolean DEFAULT false NOT NULL,
    business_quantity bigint DEFAULT 0 NOT NULL,
    reference_video_seconds bigint DEFAULT 0 NOT NULL,
    unit_price_microcredits bigint,
    input_token_price_microcredits bigint,
    output_token_price_microcredits bigint,
    multiplier_basis_points bigint,
    quantity bigint,
    reserved_amount_microcredits bigint,
    actual_amount_microcredits bigint,
    refunded_amount_microcredits bigint,
    amount_microcredits bigint,
    status character varying(24),
    from_preferred_micro bigint,
    from_general_micro bigint,
    team_id character varying(64),
    membership_id character varying(64),
    task_id character varying(64),
    agent_turn_id character varying(64),
    charge_limit_set boolean DEFAULT false NOT NULL,
    charge_limit_microcredits bigint,
    authorized_hold_limit_microcredits bigint DEFAULT 0 NOT NULL,
    uncapped_amount_microcredits bigint,
    cached_token_price_microcredits bigint,
    cache_write_token_price_microcredits bigint,
    token_price_rules_json text,
    token_price_rule bigint,
    input_tokens bigint,
    output_tokens bigint,
    cached_tokens bigint,
    cache_write_tokens bigint,
    video_formula_tokens bigint,
    image_input_images bigint,
    image_max_output_images bigint,
    usage_source character varying(32),
    usage_available boolean,
    error_text character varying(1000),
    provider_request_id character varying(190),
    image_pricing_json text,
    image_usage_json text,
    note character varying(500),
    scene character varying(80),
    price_selector_json text,
    currency_rate_microcredits bigint DEFAULT 0 NOT NULL,
    resolved_by character varying(64),
    resolution_note character varying(500),
    refunded_at character varying(64),
    created_at character varying(64),
    updated_at character varying(64),
    settled_at character varying(64),
    cost_image_pricing text,
    cost_configured boolean DEFAULT false NOT NULL,
    cost_unit_price_microcredits bigint DEFAULT 0 NOT NULL,
    cost_input_token_price_microcredits bigint DEFAULT 0 NOT NULL,
    cost_output_token_price_microcredits bigint DEFAULT 0 NOT NULL,
    cost_cached_token_price_microcredits bigint DEFAULT 0 NOT NULL,
    cost_cache_write_token_price_microcredits bigint DEFAULT 0 CONSTRAINT billing_orders_cost_cache_write_token_price_microcredi_not_null NOT NULL,
    cost_reference_video_unit_price_microcredits bigint DEFAULT 0 CONSTRAINT billing_orders_cost_reference_video_unit_price_microcr_not_null NOT NULL,
    cost_reference_video_output_token_price_microcredits bigint DEFAULT 0 CONSTRAINT billing_orders_cost_reference_video_output_token_price_not_null NOT NULL,
    cost_billing_mode character varying(32) DEFAULT ''::character varying NOT NULL,
    cost_quantity bigint DEFAULT 0 NOT NULL,
    cost_amount_microcredits bigint DEFAULT 0 NOT NULL
);
ALTER TABLE ONLY billing_orders
    ADD CONSTRAINT billing_orders_pkey PRIMARY KEY (id);
CREATE INDEX idx_billing_orders_account_created ON billing_orders USING btree (billing_account_id, created_at);
CREATE INDEX idx_billing_orders_agent_turn ON billing_orders USING btree (agent_turn_id);
CREATE INDEX idx_billing_orders_channel_id ON billing_orders USING btree (channel_id);
CREATE INDEX idx_billing_orders_created_at ON billing_orders USING btree (created_at);
CREATE INDEX idx_billing_orders_membership_id ON billing_orders USING btree (membership_id);
CREATE INDEX idx_billing_orders_model_key ON billing_orders USING btree (model_key);
CREATE INDEX idx_billing_orders_resolved_by ON billing_orders USING btree (resolved_by);
CREATE INDEX idx_billing_orders_scene ON billing_orders USING btree (scene);
CREATE INDEX idx_billing_orders_settled_perf ON billing_orders USING btree (settled_at, channel_id, model_key) WHERE (status = 'settled'::text);
CREATE INDEX idx_billing_orders_status_updated ON billing_orders USING btree (status, updated_at);
CREATE INDEX idx_billing_orders_task_id ON billing_orders USING btree (task_id);
CREATE INDEX idx_billing_orders_team_id ON billing_orders USING btree (team_id);
CREATE UNIQUE INDEX ux_billing_user_idempotency ON billing_orders USING btree (user_id, idempotency_key);

CREATE TABLE topup_products (
    id character varying(64) NOT NULL,
    name character varying(120),
    description character varying(500),
    kind character varying(24),
    amount_fen bigint,
    currency character varying(8),
    credits_microcredits bigint,
    storage_bytes bigint,
    storage_duration_days bigint,
    membership_group character varying(40),
    membership_days bigint,
    enabled boolean,
    sort_order bigint,
    sale_strategy character varying(24),
    period_days bigint,
    period_purchase_limit bigint,
    stock_total bigint,
    stock_remaining bigint,
    sale_start_at timestamp with time zone,
    sale_end_at timestamp with time zone,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY topup_products
    ADD CONSTRAINT topup_products_pkey PRIMARY KEY (id);
CREATE INDEX idx_topup_products_enabled ON topup_products USING btree (enabled);
CREATE INDEX idx_topup_products_kind ON topup_products USING btree (kind);

CREATE TABLE membership_periods (
    id text NOT NULL,
    user_id character varying(64),
    group_code character varying(40),
    starts_at character varying(64),
    ends_at character varying(64),
    source character varying(32),
    order_id character varying(64),
    created_at character varying(64)
);
ALTER TABLE ONLY membership_periods
    ADD CONSTRAINT membership_periods_pkey PRIMARY KEY (id);
CREATE INDEX idx_membership_periods_order_id ON membership_periods USING btree (order_id);
CREATE INDEX idx_membership_user_end ON membership_periods USING btree (user_id, ends_at);

CREATE TABLE redeem_batches (
    id text NOT NULL,
    amount_microcredits bigint,
    count bigint,
    note character varying(500),
    one_per_user boolean,
    allowed_capability character varying(16),
    created_by character varying(64),
    codes_cipher text,
    expires_at character varying(64),
    created_at character varying(64)
);
ALTER TABLE ONLY redeem_batches
    ADD CONSTRAINT redeem_batches_pkey PRIMARY KEY (id);

CREATE TABLE redeem_codes (
    id text NOT NULL,
    batch_id character varying(64),
    code_hash character varying(64),
    code_suffix character varying(8),
    amount_microcredits bigint,
    status character varying(16),
    redeemed_by character varying(64),
    redeemed_at character varying(64),
    redeemed_ip character varying(64),
    expires_at character varying(64),
    created_at character varying(64)
);
ALTER TABLE ONLY redeem_codes
    ADD CONSTRAINT redeem_codes_pkey PRIMARY KEY (id);
CREATE INDEX idx_redeem_codes_batch_id ON redeem_codes USING btree (batch_id);
CREATE INDEX idx_redeem_codes_redeemed_by ON redeem_codes USING btree (redeemed_by);
CREATE INDEX idx_redeem_codes_status ON redeem_codes USING btree (status);
CREATE UNIQUE INDEX idx_redeem_codes_code_hash ON redeem_codes USING btree (code_hash);

-- ============================================================================
-- billing/team（团队钱包扩展骨架）
-- ============================================================================

CREATE TABLE teams (
    id character varying(64) NOT NULL,
    name character varying(120),
    owner_user_id character varying(64),
    status character varying(24),
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY teams
    ADD CONSTRAINT teams_pkey PRIMARY KEY (id);
CREATE INDEX idx_teams_owner_user_id ON teams USING btree (owner_user_id);
CREATE INDEX idx_teams_status ON teams USING btree (status);

CREATE TABLE team_memberships (
    id character varying(64) NOT NULL,
    team_id character varying(64),
    user_id character varying(64),
    role character varying(24),
    status character varying(24),
    created_at character varying(64)
);
ALTER TABLE ONLY team_memberships
    ADD CONSTRAINT team_memberships_pkey PRIMARY KEY (id);
CREATE INDEX idx_team_memberships_status ON team_memberships USING btree (status);
CREATE INDEX idx_team_memberships_user_id ON team_memberships USING btree (user_id);
CREATE UNIQUE INDEX idx_team_member ON team_memberships USING btree (team_id, user_id);

CREATE TABLE credit_transfers (
    id character varying(64) NOT NULL,
    team_id character varying(64),
    actor_user_id character varying(64),
    operation character varying(32),
    source_account_id character varying(80),
    target_account_id character varying(80),
    amount_microcredits bigint,
    idempotency_key character varying(160),
    request_hash character varying(64),
    created_at character varying(64)
);
ALTER TABLE ONLY credit_transfers
    ADD CONSTRAINT credit_transfers_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_team_transfer_key ON credit_transfers USING btree (team_id, actor_user_id, idempotency_key);

-- ============================================================================
-- channels（渠道、价档与逻辑模型）
-- ============================================================================

CREATE TABLE model_channels (
    id character varying(64) NOT NULL,
    api_format character varying(24),
    name character varying(160),
    base_url character varying(512),
    key_selection_mode character varying(24) DEFAULT 'round_robin'::character varying NOT NULL,
    models text,
    timeout bigint,
    enabled boolean,
    remark character varying(500),
    upload_api_key text,
    bridge_id character varying(64),
    media_transport_json text,
    sort_order bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone
);
ALTER TABLE ONLY model_channels
    ADD CONSTRAINT model_channels_pkey PRIMARY KEY (id);
CREATE INDEX idx_model_channels_deleted_at ON model_channels USING btree (deleted_at);
CREATE INDEX idx_model_channels_enabled ON model_channels USING btree (enabled);

CREATE TABLE channel_api_keys (
    id character varying(64) NOT NULL,
    channel_id character varying(64) NOT NULL,
    name character varying(80) DEFAULT ''::character varying NOT NULL,
    masked_key character varying(40) DEFAULT ''::character varying NOT NULL,
    api_key_cipher text NOT NULL,
    status character varying(24) DEFAULT 'active'::character varying NOT NULL,
    disabled_code character varying(32) DEFAULT ''::character varying NOT NULL,
    disabled_reason character varying(500) DEFAULT ''::character varying NOT NULL,
    disabled_at timestamp with time zone,
    last_checked_at timestamp with time zone,
    last_probe_ok boolean DEFAULT false NOT NULL,
    last_probe_latency_ms bigint DEFAULT 0 NOT NULL,
    last_error character varying(500) DEFAULT ''::character varying NOT NULL,
    sort_order bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);
ALTER TABLE ONLY channel_api_keys
    ADD CONSTRAINT channel_api_keys_pkey PRIMARY KEY (id);
CREATE INDEX idx_channel_api_keys_channel_sort ON channel_api_keys USING btree (channel_id, sort_order, created_at);
CREATE INDEX idx_channel_api_keys_status ON channel_api_keys USING btree (status);

CREATE TABLE channel_catalog_snapshots (
    channel_id character varying(64) NOT NULL,
    source_digest character varying(64),
    models_json text,
    read_at timestamp with time zone
);
ALTER TABLE ONLY channel_catalog_snapshots
    ADD CONSTRAINT channel_catalog_snapshots_pkey PRIMARY KEY (channel_id);

CREATE TABLE channel_models (
    id character varying(64) NOT NULL,
    channel_id character varying(64),
    model_key character varying(120),
    provider_model_key character varying(120),
    display_name character varying(160),
    channel_label character varying(80) DEFAULT ''::character varying NOT NULL,
    tags text,
    description character varying(500) DEFAULT ''::character varying NOT NULL,
    sort_order bigint DEFAULT 0 NOT NULL,
    icon character varying(80),
    capability character varying(32),
    protocol character varying(64),
    protocol_release character varying(64),
    enabled boolean,
    price_configured boolean,
    price_currency character varying(16) DEFAULT 'credits'::character varying NOT NULL,
    billing_mode character varying(32),
    price_version bigint,
    capability_version bigint,
    capability_config_json text,
    catalog_model_key character varying(120) DEFAULT ''::character varying NOT NULL,
    reference_video_billing boolean DEFAULT false NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone
);
ALTER TABLE ONLY channel_models
    ADD CONSTRAINT channel_models_pkey PRIMARY KEY (id);
CREATE INDEX idx_channel_models_capability ON channel_models USING btree (capability);
CREATE INDEX idx_channel_models_deleted_at ON channel_models USING btree (deleted_at);
CREATE INDEX idx_channel_models_enabled ON channel_models USING btree (enabled);
CREATE INDEX idx_channel_models_price_configured ON channel_models USING btree (price_configured);
CREATE INDEX idx_channel_models_protocol ON channel_models USING btree (protocol);
CREATE UNIQUE INDEX idx_channel_model_key_active ON channel_models USING btree (channel_id, model_key) WHERE (deleted_at IS NULL);

CREATE TABLE channel_model_price_tiers (
    image_pricing text,
    cost_image_pricing text,
    cost_configured boolean DEFAULT false NOT NULL,
    cost_unit_price_microcredits bigint DEFAULT 0 NOT NULL,
    cost_input_token_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_cost_input_token_price_micro_not_null NOT NULL,
    cost_output_token_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_cost_output_token_price_micr_not_null NOT NULL,
    cost_cached_token_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_cost_cached_token_price_micr_not_null NOT NULL,
    cost_cache_write_token_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_cost_cache_write_token_price_not_null NOT NULL,
    cost_reference_video_unit_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_cost_reference_video_unit_pr_not_null NOT NULL,
    cost_reference_video_output_token_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_cost_reference_video_output__not_null NOT NULL,
    id character varying(64) NOT NULL,
    channel_model_id character varying(64),
    selector_key character varying(500) DEFAULT '{}'::character varying NOT NULL,
    selector_json text DEFAULT '{}'::text NOT NULL,
    name character varying(120),
    resolution character varying(24) DEFAULT '*'::character varying NOT NULL,
    video_seconds bigint DEFAULT 0 NOT NULL,
    provider_model_key character varying(120),
    billing_mode character varying(32),
    unit_price_microcredits bigint,
    input_token_price_microcredits bigint,
    output_token_price_microcredits bigint,
    cached_token_price_microcredits bigint,
    cache_write_token_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_cache_write_token_price_micr_not_null NOT NULL,
    reference_video_unit_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_reference_video_unit_price_m_not_null NOT NULL,
    reference_video_output_token_price_microcredits bigint DEFAULT 0 CONSTRAINT channel_model_price_tiers_reference_video_output_token_not_null NOT NULL,
    token_price_rules_enabled boolean DEFAULT false NOT NULL,
    token_price_rules text DEFAULT '[]'::text NOT NULL,
    price_configured boolean,
    enabled boolean,
    price_version bigint,
    sort_order bigint,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone
);
ALTER TABLE ONLY channel_model_price_tiers
    ADD CONSTRAINT channel_model_price_tiers_pkey PRIMARY KEY (id);
CREATE INDEX idx_channel_model_price_tiers_channel_model_id ON channel_model_price_tiers USING btree (channel_model_id);
CREATE INDEX idx_channel_model_price_tiers_deleted_at ON channel_model_price_tiers USING btree (deleted_at);
CREATE INDEX idx_channel_model_price_tiers_enabled ON channel_model_price_tiers USING btree (enabled);
CREATE INDEX idx_channel_model_price_tiers_price_configured ON channel_model_price_tiers USING btree (price_configured);
CREATE UNIQUE INDEX idx_channel_model_price_tier_active ON channel_model_price_tiers USING btree (channel_model_id, selector_key) WHERE (deleted_at IS NULL);

CREATE TABLE model_capability_templates (
    id character varying(64) NOT NULL,
    name character varying(120) NOT NULL,
    capability character varying(32) NOT NULL,
    capability_config_json text NOT NULL,
    created_by character varying(64),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    deleted_at timestamp with time zone
);
ALTER TABLE ONLY model_capability_templates
    ADD CONSTRAINT model_capability_templates_pkey PRIMARY KEY (id);
CREATE INDEX idx_model_capability_templates_capability ON model_capability_templates USING btree (capability);
CREATE INDEX idx_model_capability_templates_created_by ON model_capability_templates USING btree (created_by);
CREATE INDEX idx_model_capability_templates_deleted_at ON model_capability_templates USING btree (deleted_at);

CREATE TABLE channel_protocol_selections (
    id bigint NOT NULL,
    channel_id character varying(64),
    provider_model_key character varying(120),
    capability character varying(32),
    protocol character varying(64),
    channel_model_id character varying(64),
    actor_id character varying(64),
    selected_at timestamp with time zone
);
CREATE SEQUENCE channel_protocol_selections_id_seq
    START WITH 1
    INCREMENT BY 1
    NO MINVALUE
    NO MAXVALUE
    CACHE 1;
ALTER SEQUENCE channel_protocol_selections_id_seq OWNED BY channel_protocol_selections.id;
ALTER TABLE ONLY channel_protocol_selections ALTER COLUMN id SET DEFAULT nextval('channel_protocol_selections_id_seq'::regclass);
ALTER TABLE ONLY channel_protocol_selections
    ADD CONSTRAINT channel_protocol_selections_pkey PRIMARY KEY (id);
CREATE INDEX idx_channel_protocol_selection ON channel_protocol_selections USING btree (channel_id, provider_model_key, capability);

CREATE TABLE channel_route_policies (
    id character varying(32) NOT NULL,
    policy_json text NOT NULL,
    updated_by character varying(64) DEFAULT ''::character varying NOT NULL,
    last_monitor_run_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY channel_route_policies
    ADD CONSTRAINT channel_route_policies_pkey PRIMARY KEY (id);

CREATE TABLE logical_models (
    image_pricing text,
    id character varying(64) NOT NULL,
    code character varying(80),
    name character varying(120),
    icon character varying(80),
    description character varying(500),
    capability character varying(32),
    enabled boolean,
    sort_order bigint,
    revision_sequence bigint DEFAULT 0 NOT NULL,
    active_revision_id character varying(64),
    source_channel_model_id character varying(64),
    price_policy character varying(24) DEFAULT 'unified'::character varying,
    billing_mode character varying(32),
    unit_price_microcredits bigint,
    input_price_microcredits bigint,
    output_price_microcredits bigint,
    cached_price_microcredits bigint,
    cache_write_price_microcredits bigint DEFAULT 0 NOT NULL,
    reference_video_billing boolean DEFAULT false NOT NULL,
    reference_video_unit_price_microcredits bigint DEFAULT 0 NOT NULL,
    reference_video_output_token_price_microcredits bigint DEFAULT 0 CONSTRAINT logical_models_reference_video_output_token_price_micr_not_null NOT NULL,
    archived_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY logical_models
    ADD CONSTRAINT logical_models_pkey PRIMARY KEY (id);
CREATE INDEX idx_logical_models_active_revision_id ON logical_models USING btree (active_revision_id);
CREATE INDEX idx_logical_models_archived_at ON logical_models USING btree (archived_at);
CREATE INDEX idx_logical_models_capability ON logical_models USING btree (capability);
CREATE INDEX idx_logical_models_enabled ON logical_models USING btree (enabled);
CREATE INDEX idx_logical_models_sort_order ON logical_models USING btree (sort_order);
CREATE INDEX idx_logical_models_source_channel_model_id ON logical_models USING btree (source_channel_model_id);
CREATE UNIQUE INDEX idx_logical_models_code ON logical_models USING btree (code) WHERE (archived_at IS NULL);

CREATE TABLE logical_model_revisions (
    id character varying(64) NOT NULL,
    logical_model_id character varying(64),
    version bigint,
    capability_spec_json text,
    default_options_json text,
    created_by character varying(64),
    created_at timestamp with time zone
);
ALTER TABLE ONLY logical_model_revisions
    ADD CONSTRAINT logical_model_revisions_pkey PRIMARY KEY (id);
CREATE INDEX idx_logical_model_revisions_created_by ON logical_model_revisions USING btree (created_by);
CREATE UNIQUE INDEX idx_logical_revision_version ON logical_model_revisions USING btree (logical_model_id, version);

CREATE TABLE logical_model_routes (
    id character varying(64) NOT NULL,
    logical_model_revision_id character varying(64),
    channel_model_id character varying(64),
    enabled boolean,
    priority bigint,
    weight bigint,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY logical_model_routes
    ADD CONSTRAINT logical_model_routes_pkey PRIMARY KEY (id);
CREATE INDEX idx_logical_model_routes_channel_model_id ON logical_model_routes USING btree (channel_model_id);
CREATE INDEX idx_logical_model_routes_enabled ON logical_model_routes USING btree (enabled);
CREATE INDEX idx_logical_model_routes_priority ON logical_model_routes USING btree (priority);
CREATE UNIQUE INDEX idx_logical_route_member ON logical_model_routes USING btree (logical_model_revision_id, channel_model_id);

-- ============================================================================
-- payment（支付订单、异常与对账）
-- ============================================================================

CREATE TABLE payment_provider_configs (
    id character varying(64) NOT NULL,
    provider_id character varying(80),
    plugin_id character varying(120),
    plugin_version character varying(40),
    version bigint,
    enabled boolean,
    close_after_minutes bigint,
    config_digest character varying(64),
    config_cipher text,
    created_at character varying(64)
);
ALTER TABLE ONLY payment_provider_configs
    ADD CONSTRAINT payment_provider_configs_pkey PRIMARY KEY (id);
CREATE INDEX idx_payment_provider_configs_config_digest ON payment_provider_configs USING btree (config_digest);
CREATE INDEX idx_payment_provider_configs_created_at ON payment_provider_configs USING btree (created_at);
CREATE UNIQUE INDEX idx_payment_provider_version ON payment_provider_configs USING btree (provider_id, version);

CREATE TABLE payment_orders (
    id text NOT NULL,
    user_id text,
    idempotency_key character varying(120),
    product_id text,
    product_name character varying(191),
    product_kind character varying(32),
    product_snapshot_at character varying(64),
    credits_microcredits bigint,
    storage_bytes bigint,
    storage_duration_days bigint,
    membership_days bigint,
    membership_group character varying(40),
    membership_starts_at character varying(64),
    membership_ends_at character varying(64),
    amount_fen bigint,
    currency character varying(16),
    charge_amount_fen bigint,
    charge_currency character varying(8),
    exchange_rate_micros bigint,
    payment_method character varying(40),
    status character varying(32),
    provider_id character varying(80),
    plugin_id character varying(120),
    plugin_version character varying(40),
    config_version character varying(64),
    provider_config_id character varying(64),
    provider_config_version bigint,
    checkout_mode character varying(24),
    checkout_value text,
    checkout_expires_at character varying(64),
    expires_at character varying(64),
    stock_reserved boolean DEFAULT false NOT NULL,
    merchant_order_no character varying(64),
    provider_trade_no character varying(96),
    provider_status character varying(40),
    notify_raw text,
    paid_at character varying(64),
    credited_at character varying(64),
    closed_at character varying(64),
    last_queried_at character varying(64),
    last_error character varying(1000),
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY payment_orders
    ADD CONSTRAINT payment_orders_pkey PRIMARY KEY (id);
CREATE INDEX idx_payment_orders_expires_at ON payment_orders USING btree (expires_at);
CREATE INDEX idx_payment_orders_product_id ON payment_orders USING btree (product_id);
CREATE INDEX idx_payment_orders_product_kind ON payment_orders USING btree (product_kind);
CREATE INDEX idx_payment_orders_provider_config_id ON payment_orders USING btree (provider_config_id);
CREATE INDEX idx_payment_orders_provider_id ON payment_orders USING btree (provider_id);
CREATE INDEX idx_payment_orders_status_expires ON payment_orders USING btree (status, expires_at);
CREATE INDEX idx_payment_orders_user_created ON payment_orders USING btree (user_id, created_at);
CREATE UNIQUE INDEX idx_payment_orders_merchant_order_no ON payment_orders USING btree (merchant_order_no);
CREATE UNIQUE INDEX idx_payment_user_idempotency ON payment_orders USING btree (user_id, idempotency_key);
CREATE UNIQUE INDEX ux_payment_provider_trade_no ON payment_orders USING btree (provider_trade_no) WHERE ((provider_trade_no)::text <> ''::text);

CREATE TABLE payment_notifications (
    id character varying(64) NOT NULL,
    provider_id character varying(80),
    provider_event_id character varying(160),
    provider_config_id character varying(64),
    merchant_order_no character varying(64),
    payment_order_id character varying(64),
    payload_digest character varying(64),
    payload_cipher text,
    normalized_json text,
    status character varying(24),
    attempts bigint,
    last_error character varying(1000),
    next_attempt_at character varying(64),
    processed_at character varying(64),
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY payment_notifications
    ADD CONSTRAINT payment_notifications_pkey PRIMARY KEY (id);
CREATE INDEX idx_payment_notifications_created_at ON payment_notifications USING btree (created_at);
CREATE INDEX idx_payment_notifications_merchant_order_no ON payment_notifications USING btree (merchant_order_no);
CREATE INDEX idx_payment_notifications_next_attempt_at ON payment_notifications USING btree (next_attempt_at);
CREATE INDEX idx_payment_notifications_payment_order_id ON payment_notifications USING btree (payment_order_id);
CREATE INDEX idx_payment_notifications_provider_config_id ON payment_notifications USING btree (provider_config_id);
CREATE INDEX idx_payment_notifications_status ON payment_notifications USING btree (status);
CREATE UNIQUE INDEX idx_payment_provider_event ON payment_notifications USING btree (provider_id, provider_event_id);

CREATE TABLE payment_anomalies (
    id character varying(64) NOT NULL,
    provider_id character varying(80),
    config_id character varying(64),
    order_id character varying(64),
    kind character varying(48),
    provider_trade_no character varying(96),
    amount_fen bigint,
    currency character varying(8),
    status character varying(24),
    resolution character varying(32),
    resolution_note character varying(1000),
    external_refund_no character varying(128),
    resolved_by character varying(64),
    resolved_at character varying(64),
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY payment_anomalies
    ADD CONSTRAINT payment_anomalies_pkey PRIMARY KEY (id);
CREATE INDEX idx_payment_anomalies_created_at ON payment_anomalies USING btree (created_at);
CREATE INDEX idx_payment_anomalies_provider_id ON payment_anomalies USING btree (provider_id);
CREATE INDEX idx_payment_anomalies_status ON payment_anomalies USING btree (status);
CREATE UNIQUE INDEX idx_payment_anomaly_order_kind ON payment_anomalies USING btree (order_id, kind);

CREATE TABLE payment_reconciliation_runs (
    id character varying(64) NOT NULL,
    provider_id character varying(80),
    config_id character varying(64),
    bill_date character varying(10),
    kind character varying(24),
    status character varying(24),
    scanned bigint,
    paid bigint,
    closed bigint,
    failed bigint,
    match_items bigint,
    recovered_items bigint,
    error character varying(1000),
    started_at character varying(64),
    completed_at character varying(64),
    created_at character varying(64)
);
ALTER TABLE ONLY payment_reconciliation_runs
    ADD CONSTRAINT payment_reconciliation_runs_pkey PRIMARY KEY (id);
CREATE INDEX idx_payment_reconciliation_runs_bill_date ON payment_reconciliation_runs USING btree (bill_date);
CREATE INDEX idx_payment_reconciliation_runs_config_id ON payment_reconciliation_runs USING btree (config_id);
CREATE INDEX idx_payment_reconciliation_runs_created_at ON payment_reconciliation_runs USING btree (created_at);
CREATE INDEX idx_payment_reconciliation_runs_kind ON payment_reconciliation_runs USING btree (kind);
CREATE INDEX idx_payment_reconciliation_runs_provider_id ON payment_reconciliation_runs USING btree (provider_id);
CREATE INDEX idx_payment_reconciliation_runs_status ON payment_reconciliation_runs USING btree (status);
CREATE UNIQUE INDEX idx_payment_reconciliation_running_unique ON payment_reconciliation_runs USING btree (provider_id, bill_date) WHERE ((status)::text = 'running'::text);

CREATE TABLE payment_reconciliation_items (
    id character varying(64) NOT NULL,
    run_id character varying(64),
    payment_order_id character varying(64),
    merchant_order_no character varying(64),
    provider_id character varying(80),
    provider_trade_no character varying(128) DEFAULT ''::character varying NOT NULL,
    amount_fen bigint DEFAULT 0 NOT NULL,
    currency character varying(16) DEFAULT ''::character varying NOT NULL,
    result character varying(48),
    detail character varying(1000),
    created_at character varying(64)
);
ALTER TABLE ONLY payment_reconciliation_items
    ADD CONSTRAINT payment_reconciliation_items_pkey PRIMARY KEY (id);
CREATE INDEX idx_payment_reconciliation_items_merchant_order_no ON payment_reconciliation_items USING btree (merchant_order_no);
CREATE INDEX idx_payment_reconciliation_items_payment_order_id ON payment_reconciliation_items USING btree (payment_order_id);
CREATE INDEX idx_payment_reconciliation_items_result ON payment_reconciliation_items USING btree (result);
CREATE INDEX idx_payment_reconciliation_items_run_id ON payment_reconciliation_items USING btree (run_id);

-- ============================================================================
-- generation（任务、切线尝试、执行计划与媒体日志）
-- ============================================================================

CREATE TABLE tasks (
    execution_diagnostic_json text,
    cancellation_source character varying(40),
    cancellation_actor_id character varying(64),
    cancellation_requested_at timestamp with time zone,
    id character varying(64) NOT NULL,
    trace_id character varying(96),
    request_id character varying(96),
    user_id character varying(64),
    idempotency_key character varying(190) NOT NULL,
    request_hash character varying(64) NOT NULL,
    client_task_id character varying(80),
    execution_kind character varying(24) NOT NULL,
    user_hidden_at timestamp with time zone,
    content_expires_at timestamp with time zone,
    content_purged_at timestamp with time zone,
    provider_submit_key character varying(80),
    provider_dispatch_state character varying(32),
    project_id character varying(80),
    source character varying(64),
    type character varying(64),
    status character varying(24),
    stage character varying(80),
    progress bigint,
    prompt text,
    operation character varying(64),
    agent_turn_id character varying(80),
    video_seconds bigint DEFAULT 0 NOT NULL,
    provider character varying(64),
    model character varying(120),
    logical_model_id character varying(64),
    logical_model_revision_id character varying(64),
    route_id character varying(64),
    channel_model_id character varying(64),
    channel_key_id character varying(64) DEFAULT ''::character varying NOT NULL,
    protocol_binding_json text,
    workflow_plan_json text,
    route_run bigint,
    billing_order_id character varying(64),
    provider_request_id character varying(160),
    provider_cancel_status character varying(24),
    provider_cancel_error text,
    provider_cancel_attempts bigint,
    provider_cancel_requested_at timestamp with time zone,
    provider_cancelled_at timestamp with time zone,
    provider_cancel_next_check_at timestamp with time zone,
    poll_stage character varying(32),
    next_poll_at timestamp with time zone,
    lease_owner character varying(120),
    lease_expires_at timestamp with time zone,
    input_json text,
    result_json text,
    media_recovery_json text,
    settlement_evidence_json text,
    media_stage character varying(24),
    text_draft text,
    error text,
    attempts bigint,
    started_at timestamp with time zone,
    completed_at timestamp with time zone,
    created_at timestamp with time zone,
    created_at_epoch bigint,
    updated_at timestamp with time zone,
    storage_bytes bigint DEFAULT 0 NOT NULL
);
ALTER TABLE ONLY tasks
    ADD CONSTRAINT tasks_pkey PRIMARY KEY (id);
CREATE INDEX idx_tasks_agent_turn_id ON tasks USING btree (agent_turn_id);
CREATE INDEX idx_tasks_billing_order_id ON tasks USING btree (billing_order_id);
CREATE INDEX idx_tasks_channel_model_id ON tasks USING btree (channel_model_id);
CREATE INDEX idx_tasks_claim ON tasks USING btree (status, lease_expires_at, created_at) WHERE (((status)::text = 'queued'::text) OR ((status)::text = 'running'::text));
CREATE INDEX idx_tasks_content_expiry ON tasks USING btree (content_expires_at, created_at);
CREATE INDEX idx_tasks_created_epoch ON tasks USING btree (created_at_epoch);
CREATE INDEX idx_tasks_execution_claim ON tasks USING btree (execution_kind, status);
CREATE INDEX idx_tasks_lease_expires_at ON tasks USING btree (lease_expires_at);
CREATE INDEX idx_tasks_lease_owner ON tasks USING btree (lease_owner);
CREATE INDEX idx_tasks_logical_model_id ON tasks USING btree (logical_model_id);
CREATE INDEX idx_tasks_logical_model_revision_id ON tasks USING btree (logical_model_revision_id);
CREATE INDEX idx_tasks_next_poll_at ON tasks USING btree (next_poll_at) WHERE (next_poll_at IS NOT NULL);
CREATE INDEX idx_tasks_project_id ON tasks USING btree (project_id);
CREATE INDEX idx_tasks_provider_cancel ON tasks USING btree (status, provider_cancel_status, provider_cancel_next_check_at);
CREATE INDEX idx_tasks_provider_request_id ON tasks USING btree (provider_request_id);
CREATE INDEX idx_tasks_request_id ON tasks USING btree (request_id);
CREATE INDEX idx_tasks_route_id ON tasks USING btree (route_id);
CREATE INDEX idx_tasks_route_run ON tasks USING btree (route_run);
CREATE INDEX idx_tasks_status_created ON tasks USING btree (status, created_at);
CREATE INDEX idx_tasks_trace_id ON tasks USING btree (trace_id);
CREATE INDEX idx_tasks_user_client ON tasks USING btree (user_id, client_task_id);
CREATE INDEX idx_tasks_user_created ON tasks USING btree (user_id, created_at);
CREATE INDEX idx_tasks_user_drafts ON tasks USING btree (user_id, execution_kind, completed_at);
CREATE INDEX idx_tasks_user_project_created ON tasks USING btree (user_id, project_id, created_at);
CREATE INDEX idx_tasks_user_status_created ON tasks USING btree (user_id, status, created_at);
CREATE INDEX idx_tasks_user_storage ON tasks USING btree (user_id, storage_bytes);
CREATE INDEX idx_tasks_user_visible ON tasks USING btree (user_id, user_hidden_at, created_at);
CREATE UNIQUE INDEX ux_tasks_user_idempotency ON tasks USING btree (user_id, idempotency_key);

CREATE TABLE route_attempts (
    id character varying(64) NOT NULL,
    task_id character varying(64),
    route_run bigint,
    attempt_number bigint,
    route_id character varying(64),
    channel_model_id character varying(64),
    channel_id character varying(64),
    channel_key_id character varying(64) DEFAULT ''::character varying NOT NULL,
    status character varying(32),
    dispatch_state character varying(32),
    provider_request_id character varying(160),
    protocol_binding_json text,
    failure_code character varying(80),
    failure_message character varying(1000),
    started_at timestamp with time zone,
    completed_at timestamp with time zone
);
ALTER TABLE ONLY route_attempts
    ADD CONSTRAINT route_attempts_pkey PRIMARY KEY (id);
CREATE INDEX idx_route_attempts_channel_id ON route_attempts USING btree (channel_id);
CREATE INDEX idx_route_attempts_channel_model_id ON route_attempts USING btree (channel_model_id);
CREATE INDEX idx_route_attempts_dispatch_state ON route_attempts USING btree (dispatch_state);
CREATE INDEX idx_route_attempts_provider_request_id ON route_attempts USING btree (provider_request_id);
CREATE INDEX idx_route_attempts_route_id ON route_attempts USING btree (route_id);
CREATE INDEX idx_route_attempts_route_run ON route_attempts USING btree (route_run);
CREATE INDEX idx_route_attempts_status ON route_attempts USING btree (status);
CREATE UNIQUE INDEX idx_route_attempt_run_number ON route_attempts USING btree (task_id, route_run, attempt_number);

CREATE TABLE task_text_delta (
    id character varying(64) NOT NULL,
    user_id character varying(191),
    task_id character varying(191),
    sequence bigint,
    kind character varying(16) DEFAULT 'text'::character varying NOT NULL,
    content text,
    byte_count bigint,
    created_at timestamp with time zone,
    expires_at timestamp with time zone
);
ALTER TABLE ONLY task_text_delta
    ADD CONSTRAINT task_text_delta_pkey PRIMARY KEY (id);
CREATE INDEX idx_task_text_delta_expires_at ON task_text_delta USING btree (expires_at);
CREATE INDEX idx_task_text_deltas_user_created ON task_text_delta USING btree (user_id, created_at);
CREATE UNIQUE INDEX idx_task_text_deltas_sequence ON task_text_delta USING btree (task_id, sequence);

CREATE TABLE video_generation_logs (
    id text NOT NULL,
    user_id text,
    task_id text,
    video_id text,
    status text,
    payload_json text,
    created_at text,
    updated_at text,
    deleted_at text,
    storage_bytes bigint DEFAULT 0 NOT NULL
);
ALTER TABLE ONLY video_generation_logs
    ADD CONSTRAINT video_generation_logs_pkey PRIMARY KEY (id);
CREATE INDEX idx_video_generation_logs_created_at ON video_generation_logs USING btree (created_at);
CREATE INDEX idx_video_generation_logs_deleted_at ON video_generation_logs USING btree (deleted_at);
CREATE INDEX idx_video_generation_logs_status ON video_generation_logs USING btree (status);
CREATE INDEX idx_video_generation_logs_task_id ON video_generation_logs USING btree (task_id);
CREATE INDEX idx_video_generation_logs_updated_at ON video_generation_logs USING btree (updated_at);
CREATE INDEX idx_video_generation_logs_user_deleted_created ON video_generation_logs USING btree (user_id, deleted_at, created_at);
CREATE INDEX idx_video_generation_logs_user_storage ON video_generation_logs USING btree (user_id, storage_bytes);
CREATE INDEX idx_video_generation_logs_video_id ON video_generation_logs USING btree (video_id);

CREATE TABLE image_generation_logs (
    id text NOT NULL,
    user_id text,
    task_id text,
    image_id text,
    status text,
    payload_json text,
    created_at text,
    updated_at text,
    deleted_at text,
    storage_bytes bigint DEFAULT 0 NOT NULL
);
ALTER TABLE ONLY image_generation_logs
    ADD CONSTRAINT image_generation_logs_pkey PRIMARY KEY (id);
CREATE INDEX idx_image_generation_logs_created_at ON image_generation_logs USING btree (created_at);
CREATE INDEX idx_image_generation_logs_deleted_at ON image_generation_logs USING btree (deleted_at);
CREATE INDEX idx_image_generation_logs_image_id ON image_generation_logs USING btree (image_id);
CREATE INDEX idx_image_generation_logs_status ON image_generation_logs USING btree (status);
CREATE INDEX idx_image_generation_logs_task_id ON image_generation_logs USING btree (task_id);
CREATE INDEX idx_image_generation_logs_updated_at ON image_generation_logs USING btree (updated_at);
CREATE INDEX idx_image_generation_logs_user_deleted_created ON image_generation_logs USING btree (user_id, deleted_at, created_at);
CREATE INDEX idx_image_generation_logs_user_storage ON image_generation_logs USING btree (user_id, storage_bytes);

CREATE TABLE generation_policies (
    id character varying(32) NOT NULL,
    policy_json text NOT NULL,
    updated_by character varying(64) DEFAULT ''::character varying NOT NULL,
    updated_at timestamp with time zone NOT NULL
);
ALTER TABLE ONLY generation_policies
    ADD CONSTRAINT generation_policies_pkey PRIMARY KEY (id);
COMMENT ON TABLE generation_policies IS '生成前置内容合规审核与参考图内存压缩策略配置';

-- ============================================================================
-- canvas（画布项目、租约、分享与媒体版本）
-- ============================================================================

CREATE TABLE canvas_projects (
    owner_key character varying(80) NOT NULL,
    id text NOT NULL,
    project_data text,
    title character varying(200) DEFAULT ''::character varying NOT NULL,
    node_count integer DEFAULT 0 NOT NULL,
    thumbnail_url text DEFAULT ''::text NOT NULL,
    preview_thumbnails_json text DEFAULT '[]'::text NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    created_at character varying(64),
    updated_at text
);
ALTER TABLE ONLY canvas_projects
    ADD CONSTRAINT canvas_projects_pkey PRIMARY KEY (owner_key, id);
CREATE INDEX idx_canvas_projects_owner_nodes ON canvas_projects USING btree (owner_key, node_count);
CREATE INDEX idx_canvas_projects_owner_title ON canvas_projects USING btree (owner_key, title);
CREATE INDEX idx_canvas_projects_owner_updated ON canvas_projects USING btree (owner_key, updated_at);

CREATE TABLE canvas_edit_leases (
    owner_key character varying(80) NOT NULL,
    canvas_id character varying(80) NOT NULL,
    node_id character varying(160) NOT NULL,
    session_id character varying(160),
    token character varying(80),
    expires_at timestamp with time zone
);
ALTER TABLE ONLY canvas_edit_leases
    ADD CONSTRAINT canvas_edit_leases_pkey PRIMARY KEY (owner_key, canvas_id, node_id);
CREATE INDEX idx_canvas_edit_leases_expires_at ON canvas_edit_leases USING btree (expires_at);

CREATE TABLE canvas_shares (
    id character varying(64) NOT NULL,
    owner_key character varying(80),
    project_id character varying(80),
    token_hash character varying(64),
    token_cipher text,
    enabled boolean,
    expires_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY canvas_shares
    ADD CONSTRAINT canvas_shares_pkey PRIMARY KEY (id);
CREATE INDEX idx_canvas_shares_enabled ON canvas_shares USING btree (enabled);
CREATE INDEX idx_canvas_shares_expires_at ON canvas_shares USING btree (expires_at);
CREATE INDEX idx_canvas_shares_project_id ON canvas_shares USING btree (project_id);
CREATE UNIQUE INDEX idx_canvas_share_owner_project ON canvas_shares USING btree (owner_key, project_id);
CREATE UNIQUE INDEX idx_canvas_shares_token_hash ON canvas_shares USING btree (token_hash);

CREATE TABLE canvas_mutation_receipts (
    id character varying(80) NOT NULL,
    owner_key character varying(80),
    canvas_id character varying(80),
    mutation_id character varying(160),
    payload_digest character varying(64),
    result_json text,
    revision bigint,
    created_at timestamp with time zone
);
ALTER TABLE ONLY canvas_mutation_receipts
    ADD CONSTRAINT canvas_mutation_receipts_pkey PRIMARY KEY (id);
CREATE INDEX idx_canvas_mutation_receipts_canvas_id ON canvas_mutation_receipts USING btree (canvas_id);
CREATE UNIQUE INDEX idx_canvas_mutation_receipt_identity ON canvas_mutation_receipts USING btree (owner_key, canvas_id, mutation_id);

CREATE TABLE canvas_media_versions (
    id character varying(80) NOT NULL,
    owner_key character varying(80) NOT NULL,
    canvas_id character varying(80) NOT NULL,
    node_id character varying(160) NOT NULL,
    version_number bigint NOT NULL,
    parent_version_id character varying(80),
    source character varying(24) NOT NULL,
    dedup_key character varying(190) NOT NULL,
    media_fingerprint character varying(64) NOT NULL,
    media_json text,
    candidates_json text,
    generation_json text,
    input_snapshot_json text,
    receipt_json text,
    created_at timestamp with time zone
);
ALTER TABLE ONLY canvas_media_versions
    ADD CONSTRAINT canvas_media_versions_pkey PRIMARY KEY (id);
CREATE INDEX idx_canvas_versions_owner_canvas_node ON canvas_media_versions USING btree (owner_key, canvas_id, node_id, created_at);
CREATE INDEX idx_canvas_versions_parent ON canvas_media_versions USING btree (parent_version_id);
CREATE UNIQUE INDEX ux_canvas_versions_dedup ON canvas_media_versions USING btree (owner_key, canvas_id, node_id, dedup_key);
CREATE UNIQUE INDEX ux_canvas_versions_node_number ON canvas_media_versions USING btree (owner_key, canvas_id, node_id, version_number);

CREATE TABLE canvas_media_version_counters (
    owner_key character varying(80) NOT NULL,
    canvas_id character varying(80) NOT NULL,
    node_id character varying(160) NOT NULL,
    last_number bigint NOT NULL
);
ALTER TABLE ONLY canvas_media_version_counters
    ADD CONSTRAINT canvas_media_version_counters_pkey PRIMARY KEY (owner_key, canvas_id, node_id);

CREATE TABLE canvas_snapshots (
    id character varying(64) NOT NULL,
    owner_key character varying(128) NOT NULL,
    canvas_id character varying(64) NOT NULL,
    revision bigint DEFAULT 0 NOT NULL,
    reason character varying(32) DEFAULT 'auto' NOT NULL,
    title character varying(255) DEFAULT ''::character varying NOT NULL,
    node_count integer DEFAULT 0 NOT NULL,
    payload_json text NOT NULL,
    storage_bytes bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone NOT NULL
);
ALTER TABLE ONLY canvas_snapshots
    ADD CONSTRAINT canvas_snapshots_pkey PRIMARY KEY (id);
CREATE INDEX idx_canvas_snapshots_owner_canvas_created ON canvas_snapshots USING btree (owner_key, canvas_id, created_at DESC);

-- ============================================================================
-- workflows（创作工作流与 ComfyBridge）
-- ============================================================================

CREATE TABLE creative_workflows (
    id text NOT NULL,
    owner_user_id text,
    catalog text,
    publish_status text,
    publish_note text,
    submitted_at character varying(64),
    reviewed_at character varying(64),
    published_workflow_id text,
    source_workflow_id text,
    source_personal_workflow_id text,
    enabled boolean,
    sort bigint,
    name text,
    category text,
    description text,
    data text,
    created_at character varying(64),
    updated_at character varying(64),
    last_run_at character varying(64)
);
ALTER TABLE ONLY creative_workflows
    ADD CONSTRAINT creative_workflows_pkey PRIMARY KEY (id);
CREATE INDEX idx_creative_workflows_catalog ON creative_workflows USING btree (catalog);
CREATE INDEX idx_creative_workflows_category ON creative_workflows USING btree (category);
CREATE INDEX idx_creative_workflows_enabled ON creative_workflows USING btree (enabled);
CREATE INDEX idx_creative_workflows_name ON creative_workflows USING btree (name);
CREATE INDEX idx_creative_workflows_owner_user_id ON creative_workflows USING btree (owner_user_id);
CREATE INDEX idx_creative_workflows_publish_status ON creative_workflows USING btree (publish_status);
CREATE INDEX idx_creative_workflows_published_workflow_id ON creative_workflows USING btree (published_workflow_id);
CREATE INDEX idx_creative_workflows_source_personal_workflow_id ON creative_workflows USING btree (source_personal_workflow_id);
CREATE INDEX idx_creative_workflows_source_workflow_id ON creative_workflows USING btree (source_workflow_id);

CREATE TABLE comfy_bridges (
    id character varying(64) NOT NULL,
    owner_scope character varying(16),
    owner_id character varying(64),
    name character varying(80),
    token_hash character varying(64),
    enabled boolean,
    last_seen_at timestamp with time zone,
    capabilities_json text,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY comfy_bridges
    ADD CONSTRAINT comfy_bridges_pkey PRIMARY KEY (id);
CREATE INDEX idx_comfy_bridges_owner ON comfy_bridges USING btree (owner_scope, owner_id);
CREATE UNIQUE INDEX idx_comfy_bridges_token_hash ON comfy_bridges USING btree (token_hash);

CREATE TABLE comfy_bridge_requests (
    id character varying(64) NOT NULL,
    bridge_id character varying(64),
    owner_scope character varying(16),
    owner_id character varying(64),
    task_id character varying(64),
    kind character varying(32),
    status character varying(24),
    payload_json text,
    result_json text,
    error text,
    claimed_at timestamp with time zone,
    lease_token character varying(64),
    lease_expires_at timestamp with time zone,
    checkpoint_json text,
    completed_at timestamp with time zone,
    cleanup_ready_at timestamp with time zone,
    expires_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY comfy_bridge_requests
    ADD CONSTRAINT comfy_bridge_requests_pkey PRIMARY KEY (id);
CREATE INDEX idx_comfy_bridge_queue ON comfy_bridge_requests USING btree (bridge_id, status);
CREATE INDEX idx_comfy_bridge_requests_cleanup_ready_at ON comfy_bridge_requests USING btree (cleanup_ready_at);
CREATE INDEX idx_comfy_bridge_requests_expires_at ON comfy_bridge_requests USING btree (expires_at);
CREATE INDEX idx_comfy_bridge_requests_lease_expires_at ON comfy_bridge_requests USING btree (lease_expires_at);
CREATE INDEX idx_comfy_bridge_requests_task_id ON comfy_bridge_requests USING btree (task_id);

-- ============================================================================
-- agent（API Agent Run、记忆、权限与意图状态机）
-- ============================================================================

CREATE TABLE agent_runs (
    id character varying(64) NOT NULL,
    user_id character varying(64) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    status character varying(24) NOT NULL,
    idempotency_key character varying(190) NOT NULL,
    request_hash character varying(64) NOT NULL,
    model_selection_json text,
    thinking_level character varying(24),
    agent_turn_id character varying(80),
    max_credits numeric DEFAULT 0 NOT NULL,
    max_steps bigint DEFAULT 0 NOT NULL,
    max_generation_tasks bigint DEFAULT 0 NOT NULL,
    max_video_seconds bigint DEFAULT 0 NOT NULL,
    budget_version bigint DEFAULT 1 NOT NULL,
    budget_permission_version bigint DEFAULT 0 NOT NULL,
    budget_expires_at timestamp with time zone,
    state_json text,
    revision bigint DEFAULT 1 NOT NULL,
    active_task_id character varying(80),
    error_code character varying(80),
    error text,
    lease_owner character varying(120),
    lease_epoch bigint DEFAULT 0 NOT NULL,
    lease_expires_at timestamp with time zone,
    heartbeat_at timestamp with time zone,
    owner_started_at timestamp with time zone,
    waiting_call_id character varying(64),
    resume_waiting_call_id character varying(64),
    resume_epoch bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    completed_at timestamp with time zone
);
ALTER TABLE ONLY agent_runs
    ADD CONSTRAINT agent_runs_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_runs_agent_turn_id ON agent_runs USING btree (agent_turn_id);
CREATE INDEX idx_agent_runs_budget_expires_at ON agent_runs USING btree (budget_expires_at);
CREATE INDEX idx_agent_runs_conversation_id ON agent_runs USING btree (conversation_id);
CREATE INDEX idx_agent_runs_created_at ON agent_runs USING btree (created_at);
CREATE INDEX idx_agent_runs_lease_expires_at ON agent_runs USING btree (lease_expires_at);
CREATE INDEX idx_agent_runs_lease_owner ON agent_runs USING btree (lease_owner);
CREATE INDEX idx_agent_runs_project_id ON agent_runs USING btree (project_id);
CREATE INDEX idx_agent_runs_status ON agent_runs USING btree (status);
CREATE INDEX idx_agent_runs_user_conv_created ON agent_runs USING btree (user_id, conversation_id, created_at);
CREATE INDEX idx_agent_runs_waiting_call_id ON agent_runs USING btree (waiting_call_id);
CREATE UNIQUE INDEX ux_agent_runs_user_idempotency ON agent_runs USING btree (user_id, idempotency_key);

CREATE TABLE agent_run_events (
    run_id character varying(64) NOT NULL,
    sequence bigint NOT NULL,
    kind character varying(64) NOT NULL,
    payload_json text,
    created_at timestamp with time zone
);
ALTER TABLE ONLY agent_run_events
    ADD CONSTRAINT agent_run_events_pkey PRIMARY KEY (run_id, sequence);
CREATE INDEX idx_agent_run_events_kind ON agent_run_events USING btree (kind);

CREATE TABLE agent_pi_sessions (
    id character varying(64) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    run_id character varying(64) NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    session_jsonl text,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_pi_sessions
    ADD CONSTRAINT agent_pi_sessions_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_pi_sessions_conversation_id ON agent_pi_sessions USING btree (conversation_id);
CREATE UNIQUE INDEX ux_agent_pi_sessions_run_revision ON agent_pi_sessions USING btree (run_id, revision);

CREATE TABLE agent_tool_calls (
    id character varying(64) NOT NULL,
    run_id character varying(64) NOT NULL,
    call_id character varying(128) NOT NULL,
    tool_name character varying(80) NOT NULL,
    arguments_json text,
    result_json text,
    status character varying(24) NOT NULL,
    outcome character varying(32),
    error_class character varying(32),
    group_id character varying(80),
    attempt bigint DEFAULT 0 NOT NULL,
    max_attempts bigint DEFAULT 0 NOT NULL,
    waiting_call_id character varying(64),
    lease_epoch bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_tool_calls
    ADD CONSTRAINT agent_tool_calls_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX ux_agent_tool_calls_run_call ON agent_tool_calls USING btree (run_id, call_id);

CREATE TABLE agent_memory_documents (
    user_id character varying(64) NOT NULL,
    entries_json text,
    next_entry_seq bigint DEFAULT 0 NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    hash character varying(64),
    char_count bigint DEFAULT 0 NOT NULL,
    mode character varying(16) DEFAULT 'auto'::character varying NOT NULL,
    capacity bigint DEFAULT 5000 NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_memory_documents
    ADD CONSTRAINT agent_memory_documents_pkey PRIMARY KEY (user_id);

CREATE TABLE agent_memory_revisions (
    id character varying(64) NOT NULL,
    user_id character varying(64) NOT NULL,
    base_revision bigint DEFAULT 0 NOT NULL,
    revision bigint DEFAULT 0 NOT NULL,
    actor character varying(16) NOT NULL,
    run_id character varying(64),
    call_id character varying(128),
    status character varying(16) NOT NULL,
    summary character varying(500),
    ops_json text,
    before_json text,
    after_json text,
    changes_json text,
    created_at timestamp with time zone,
    decided_at timestamp with time zone,
    restored_at timestamp with time zone
);
ALTER TABLE ONLY agent_memory_revisions
    ADD CONSTRAINT agent_memory_revisions_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_memory_revisions_owner_created ON agent_memory_revisions USING btree (user_id, created_at);
CREATE INDEX idx_agent_memory_revisions_run_call ON agent_memory_revisions USING btree (run_id, call_id);
CREATE INDEX idx_agent_memory_revisions_status ON agent_memory_revisions USING btree (status);

CREATE TABLE agent_profiles (
    id character varying(64) NOT NULL,
    user_id character varying(64) NOT NULL,
    scope character varying(16) NOT NULL,
    canvas_id character varying(80) DEFAULT ''::character varying NOT NULL,
    content text,
    revision bigint DEFAULT 1 NOT NULL,
    hash character varying(64),
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_profiles
    ADD CONSTRAINT agent_profiles_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX ux_agent_profiles_owner_scope ON agent_profiles USING btree (user_id, scope, canvas_id);

CREATE TABLE agent_canvas_memory_settings (
    id character varying(64) NOT NULL,
    user_id character varying(64) NOT NULL,
    canvas_id character varying(80) NOT NULL,
    candidate_cards_enabled boolean DEFAULT true NOT NULL,
    canvas_profile_enabled boolean DEFAULT true NOT NULL,
    cross_canvas_recall_enabled boolean DEFAULT true NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_canvas_memory_settings
    ADD CONSTRAINT agent_canvas_memory_settings_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX ux_agent_canvas_memory_settings_owner_canvas ON agent_canvas_memory_settings USING btree (user_id, canvas_id);

CREATE TABLE agent_memory_candidates (
    id character varying(64) NOT NULL,
    user_id character varying(64) NOT NULL,
    canvas_id character varying(80) NOT NULL,
    conversation_id character varying(80) DEFAULT ''::character varying NOT NULL,
    run_id character varying(64) DEFAULT ''::character varying NOT NULL,
    scope character varying(16) DEFAULT 'canvas'::character varying NOT NULL,
    section character varying(16) DEFAULT 'notes'::character varying NOT NULL,
    text text NOT NULL,
    fingerprint character varying(128) NOT NULL,
    reason character varying(300) DEFAULT ''::character varying NOT NULL,
    status character varying(16) DEFAULT 'pending'::character varying NOT NULL,
    created_at timestamp with time zone,
    decided_at timestamp with time zone
);
ALTER TABLE ONLY agent_memory_candidates
    ADD CONSTRAINT agent_memory_candidates_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_memory_candidates_owner_canvas_status ON agent_memory_candidates USING btree (user_id, canvas_id, status, created_at);
CREATE UNIQUE INDEX ux_agent_memory_candidates_pending_fp ON agent_memory_candidates USING btree (user_id, canvas_id, fingerprint) WHERE ((status)::text = 'pending'::text);

CREATE TABLE agent_run_contexts (
    run_id character varying(64) NOT NULL,
    memory_mode character varying(16) DEFAULT 'auto'::character varying NOT NULL,
    memory_json text,
    work_recall_json text,
    profile_json text,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_run_contexts
    ADD CONSTRAINT agent_run_contexts_pkey PRIMARY KEY (run_id);

CREATE TABLE agent_conversation_deletions (
    id character varying(64) NOT NULL,
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    state character varying(24) NOT NULL,
    claim_owner character varying(80) DEFAULT ''::character varying NOT NULL,
    claim_expires_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_conversation_deletions
    ADD CONSTRAINT agent_conversation_deletions_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX ux_agent_conversation_deletions_scope ON agent_conversation_deletions USING btree (user_id, project_id, conversation_id);

CREATE TABLE agent_action_intents (
    step_id character varying(100),
    step_version bigint NOT NULL,
    permission_version bigint NOT NULL,
    input_hash character varying(64),
    id character varying(64) NOT NULL,
    action_key character varying(64) NOT NULL,
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    runtime character varying(12) NOT NULL,
    run_id character varying(80) NOT NULL,
    call_id character varying(190) NOT NULL,
    tool character varying(80) NOT NULL,
    stage character varying(24) NOT NULL,
    version bigint NOT NULL,
    revision bigint NOT NULL,
    policy_revision bigint NOT NULL,
    command text NOT NULL,
    digest character varying(64) NOT NULL,
    followup_owner character varying(120),
    followup_epoch bigint DEFAULT 0 NOT NULL,
    followup_expires_at timestamp with time zone,
    created_at timestamp with time zone
);
ALTER TABLE ONLY agent_action_intents
    ADD CONSTRAINT agent_action_intents_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_action_intents_run_id ON agent_action_intents USING btree (run_id);
CREATE INDEX idx_intent_scope ON agent_action_intents USING btree (user_id, project_id, conversation_id);
CREATE UNIQUE INDEX idx_agent_action_intents_action_key ON agent_action_intents USING btree (action_key);

CREATE TABLE agent_session_permissions (
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    mode character varying(24) NOT NULL,
    version bigint NOT NULL,
    max_credits_microcredits bigint DEFAULT 0 NOT NULL,
    max_generation_tasks bigint DEFAULT 0 NOT NULL,
    max_video_seconds bigint DEFAULT 0 NOT NULL
);
ALTER TABLE ONLY agent_session_permissions
    ADD CONSTRAINT agent_session_permissions_pkey PRIMARY KEY (user_id, project_id, conversation_id);

CREATE TABLE agent_conversation_work (
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    version bigint NOT NULL,
    payload text NOT NULL
);
ALTER TABLE ONLY agent_conversation_work
    ADD CONSTRAINT agent_conversation_work_pkey PRIMARY KEY (user_id, project_id, conversation_id);

CREATE TABLE agent_approvals (
    id character varying(64) NOT NULL,
    intent_id character varying(64) NOT NULL,
    state character varying(24) NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    decided_at timestamp with time zone,
    actor character varying(80),
    decision_key character varying(100),
    reason text,
    source character varying(16)
);
ALTER TABLE ONLY agent_approvals
    ADD CONSTRAINT agent_approvals_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_agent_approvals_intent_id ON agent_approvals USING btree (intent_id);

CREATE TABLE agent_execution_attempts (
    step_id character varying(100),
    step_version bigint NOT NULL,
    id character varying(64) NOT NULL,
    intent_id character varying(64) NOT NULL,
    state character varying(24) NOT NULL,
    receipt text,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_execution_attempts
    ADD CONSTRAINT agent_execution_attempts_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_agent_execution_attempts_intent_id ON agent_execution_attempts USING btree (intent_id);

CREATE TABLE agent_waiting_calls (
    id character varying(64) NOT NULL,
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    runtime character varying(12) NOT NULL,
    kind character varying(24) DEFAULT 'form'::character varying NOT NULL,
    run_id character varying(80) NOT NULL,
    call_id character varying(190) NOT NULL,
    tool_name character varying(80) NOT NULL,
    form_id character varying(64) NOT NULL,
    form_version bigint NOT NULL,
    task_id character varying(80) DEFAULT ''::character varying NOT NULL,
    batch_id character varying(64) DEFAULT ''::character varying NOT NULL,
    status character varying(24) NOT NULL,
    arguments_json text,
    resume_json text,
    resume_epoch bigint DEFAULT 0 NOT NULL,
    injected_at timestamp with time zone,
    injected_session_revision bigint DEFAULT 0 NOT NULL,
    consumed_at timestamp with time zone,
    close_reason character varying(120),
    expires_at timestamp with time zone,
    resolved_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_waiting_calls
    ADD CONSTRAINT agent_waiting_calls_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_waiting_calls_injected_at ON agent_waiting_calls USING btree (injected_at);
CREATE INDEX idx_agent_waiting_calls_kind_status ON agent_waiting_calls USING btree (kind, status);
CREATE INDEX idx_agent_waiting_calls_status_updated ON agent_waiting_calls USING btree (status, updated_at);
CREATE INDEX idx_agent_waiting_scope ON agent_waiting_calls USING btree (user_id, project_id, conversation_id);
CREATE UNIQUE INDEX idx_agent_waiting_calls_form_id ON agent_waiting_calls USING btree (form_id);
CREATE UNIQUE INDEX ux_agent_waiting_run_call ON agent_waiting_calls USING btree (run_id, call_id);

CREATE TABLE agent_media_batches (
    id character varying(64) NOT NULL,
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    run_id character varying(80) NOT NULL,
    call_id character varying(190) NOT NULL,
    approval_id character varying(64) DEFAULT ''::character varying NOT NULL,
    mode character varying(24) NOT NULL,
    model_name character varying(160) DEFAULT ''::character varying NOT NULL,
    phase character varying(24) NOT NULL,
    concurrency bigint DEFAULT 3 NOT NULL,
    canary boolean DEFAULT false NOT NULL,
    max_retries bigint DEFAULT 1 NOT NULL,
    cap_microcredits bigint DEFAULT 0 NOT NULL,
    total_items bigint DEFAULT 0 NOT NULL,
    items_json text NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    lease_owner character varying(120) DEFAULT ''::character varying NOT NULL,
    lease_expires_at timestamp with time zone,
    created_at timestamp with time zone NOT NULL,
    updated_at timestamp with time zone NOT NULL
);
ALTER TABLE ONLY agent_media_batches
    ADD CONSTRAINT agent_media_batches_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_media_batches_approval ON agent_media_batches USING btree (approval_id);
CREATE INDEX idx_agent_media_batches_phase_updated ON agent_media_batches USING btree (phase, updated_at);
CREATE INDEX idx_agent_media_batches_run_updated ON agent_media_batches USING btree (run_id, updated_at);

CREATE TABLE agent_project_checkpoints (
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    hash character varying(64),
    payload_json text,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_project_checkpoints
    ADD CONSTRAINT agent_project_checkpoints_pkey PRIMARY KEY (user_id, project_id, conversation_id);

CREATE TABLE agent_turn_budgets (
    scope_key character varying(200) NOT NULL,
    user_id character varying(80) NOT NULL,
    project_id character varying(80) NOT NULL,
    conversation_id character varying(80) NOT NULL,
    runtime character varying(12) NOT NULL,
    execution_id character varying(120) NOT NULL,
    run_id character varying(80) NOT NULL,
    agent_turn_id character varying(80) NOT NULL,
    permission_version bigint DEFAULT 0 NOT NULL,
    version bigint DEFAULT 1 NOT NULL,
    source character varying(24) NOT NULL,
    max_credits_microcredits bigint DEFAULT 0 NOT NULL,
    max_generation_tasks bigint DEFAULT 0 NOT NULL,
    max_video_seconds bigint DEFAULT 0 NOT NULL,
    expires_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY agent_turn_budgets
    ADD CONSTRAINT agent_turn_budgets_pkey PRIMARY KEY (scope_key);
CREATE INDEX idx_agent_turn_budgets_agent_turn_id ON agent_turn_budgets USING btree (agent_turn_id);
CREATE INDEX idx_agent_turn_budgets_conversation_id ON agent_turn_budgets USING btree (conversation_id);
CREATE INDEX idx_agent_turn_budgets_expires_at ON agent_turn_budgets USING btree (expires_at);
CREATE INDEX idx_agent_turn_budgets_project_id ON agent_turn_budgets USING btree (project_id);
CREATE INDEX idx_agent_turn_budgets_run_id ON agent_turn_budgets USING btree (run_id);
CREATE INDEX idx_agent_turn_budgets_user_id ON agent_turn_budgets USING btree (user_id);

CREATE TABLE agent_canvas_mutations (
    id character varying(64) NOT NULL,
    run_id character varying(64) NOT NULL,
    conversation_id character varying(64) NOT NULL,
    user_id character varying(64) NOT NULL,
    canvas_id character varying(64) NOT NULL,
    step_id character varying(128) NOT NULL,
    tool_name character varying(64) NOT NULL,
    before_snapshot_hash character varying(64) NOT NULL,
    after_snapshot_hash character varying(64) NOT NULL,
    undone_snapshot_hash character varying(64) DEFAULT ''::character varying NOT NULL,
    before_semantic_json text NOT NULL,
    has_submitted_task boolean DEFAULT false NOT NULL,
    status character varying(24) NOT NULL,
    created_at timestamp with time zone NOT NULL,
    undone_at timestamp with time zone
);
ALTER TABLE ONLY agent_canvas_mutations
    ADD CONSTRAINT agent_canvas_mutations_pkey PRIMARY KEY (id);
CREATE INDEX idx_agent_canvas_mutations_conversation ON agent_canvas_mutations USING btree (conversation_id);
CREATE INDEX idx_agent_canvas_mutations_run_created ON agent_canvas_mutations USING btree (run_id, created_at);
CREATE INDEX idx_agent_canvas_mutations_user_canvas ON agent_canvas_mutations USING btree (user_id, canvas_id);

-- ============================================================================
-- admin（插件状态、提示词与导航工具）
-- ============================================================================

CREATE TABLE plugin_platform_states (
    plugin_id character varying(120) NOT NULL,
    available boolean,
    updated_by character varying(64),
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY plugin_platform_states
    ADD CONSTRAINT plugin_platform_states_pkey PRIMARY KEY (plugin_id);
CREATE INDEX idx_plugin_platform_states_available ON plugin_platform_states USING btree (available);
CREATE INDEX idx_plugin_platform_states_updated_by ON plugin_platform_states USING btree (updated_by);

CREATE TABLE user_plugin_states (
    id character varying(64) NOT NULL,
    user_id character varying(64),
    plugin_id character varying(120),
    enabled boolean,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY user_plugin_states
    ADD CONSTRAINT user_plugin_states_pkey PRIMARY KEY (id);
CREATE INDEX idx_user_plugin_states_enabled ON user_plugin_states USING btree (enabled);
CREATE INDEX idx_user_plugin_states_plugin_id ON user_plugin_states USING btree (plugin_id);
CREATE UNIQUE INDEX idx_user_plugin_state_user_plugin ON user_plugin_states USING btree (user_id, plugin_id);

CREATE TABLE plugin_registry_entries (
    id character varying(128) NOT NULL,
    source character varying(32),
    file_name character varying(255),
    package_sha256 character varying(64),
    manifest_json text,
    history_json text,
    withdrawn boolean DEFAULT false NOT NULL,
    revision bigint DEFAULT 1 NOT NULL,
    installed_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY plugin_registry_entries
    ADD CONSTRAINT plugin_registry_entries_pkey PRIMARY KEY (id);

CREATE TABLE plugin_package_blobs (
    sha256 character varying(64) NOT NULL,
    data bytea NOT NULL,
    size_bytes bigint NOT NULL,
    created_at character varying(64)
);
ALTER TABLE ONLY plugin_package_blobs
    ADD CONSTRAINT plugin_package_blobs_pkey PRIMARY KEY (sha256);

CREATE TABLE prompt_categories (
    category character varying(191) NOT NULL,
    name character varying(191),
    parent_id character varying(191),
    level bigint,
    sort_order bigint,
    updated_at character varying(64)
);
ALTER TABLE ONLY prompt_categories
    ADD CONSTRAINT prompt_categories_pkey PRIMARY KEY (category);
CREATE INDEX idx_prompt_categories_level ON prompt_categories USING btree (level);
CREATE INDEX idx_prompt_categories_parent_id ON prompt_categories USING btree (parent_id);

CREATE TABLE prompts (
    id text NOT NULL,
    title character varying(191),
    cover_url text,
    prompt text,
    tags text,
    category text,
    preview text,
    created_at character varying(64),
    updated_at character varying(64)
);
ALTER TABLE ONLY prompts
    ADD CONSTRAINT prompts_pkey PRIMARY KEY (id);
CREATE INDEX idx_prompts_category ON prompts USING btree (category);

-- ============================================================================
-- 全量表中文业务注释（供 PostgreSQL 元数据查询及 Navicat 等客户端直显）
-- ============================================================================
COMMENT ON TABLE schema_meta IS '数据库基线迁移元数据（记录 baseline_sha256 指纹）';
COMMENT ON TABLE admin_audit_events IS '管理端操作审计事件日志（覆盖 23 类目标类型）';
COMMENT ON TABLE settings IS '全局系统设置键值对（站点、认证、短信与功能开关等）';
COMMENT ON TABLE banner_announcements IS '首页横幅与系统公告';
COMMENT ON TABLE api_call_logs IS '外部上游模型接口调用与耗时健康日志';
COMMENT ON TABLE client_diagnostic_reports IS '前端客户端异常与性能诊断上报记录';

COMMENT ON TABLE users IS '用户账号主表（身份、状态、角色与会员归属）';
COMMENT ON TABLE user_groups IS '用户分组与会员等级权益配置';
COMMENT ON TABLE user_group_channels IS '用户分组可用系统渠道白名单关联';
COMMENT ON TABLE user_configs IS '用户个人偏好与工作台配置';
COMMENT ON TABLE assets IS '用户个人素材库（图片、视频、音频与文档）';
COMMENT ON TABLE asset_folders IS '用户素材文件夹分类树';
COMMENT ON TABLE official_assets IS '平台官方内置公开素材库';
COMMENT ON TABLE agent_skills IS 'Agent 可调用技能包定义与元数据';
COMMENT ON TABLE agent_skill_files IS 'Agent 技能包附属文件清单';

COMMENT ON TABLE user_sessions IS '用户登录会话与 Refresh Token 状态';
COMMENT ON TABLE login_logs IS '用户登录历史与终端 IP 记录';
COMMENT ON TABLE risk_events IS '登录与业务安全风控告警事件';
COMMENT ON TABLE sms_send_records IS '短信验证码发送流水与频控记录';

COMMENT ON TABLE storage_settings IS '对象存储全局模式与容量告警策略设置';
COMMENT ON TABLE storage_locations IS '对象存储节点配置（本地/S3/OSS/COS/Kodo/TOS）';
COMMENT ON TABLE resources IS '统一托管媒体文件资源元数据表';
COMMENT ON TABLE resource_references IS '资源反向引用索引（防误删与 GC 回收依据）';
COMMENT ON TABLE user_storage_grants IS '用户额外存储配额授予记录';
COMMENT ON TABLE user_storage_states IS '用户当前已用存储空间汇总状态';
COMMENT ON TABLE user_daily_upload_usages IS '用户每日上传流量与次数统计';
COMMENT ON TABLE upload_reservations IS '上传预占与 S3 分片上传会话状态';
COMMENT ON TABLE resource_offload_jobs IS '本地资源异步转存云端对象存储任务队列';
COMMENT ON TABLE resource_deletion_jobs IS '软删资源延迟异步物理清理任务队列';

COMMENT ON TABLE credit_accounts IS '用户算力账户余额（可用与冻结微积分）';
COMMENT ON TABLE credit_ledger_entries IS '算力账户变动总账流水（充值、扣费、退款与划转）';
COMMENT ON TABLE billing_orders IS 'AI 生成与直连调用计费预占、结算与退款订单';
COMMENT ON TABLE topup_products IS '算力充值包与会员商品配置';
COMMENT ON TABLE membership_periods IS '用户生效与历史会员有效期分段记录';
COMMENT ON TABLE redeem_batches IS '兑换码生成批次与配额规则';
COMMENT ON TABLE redeem_codes IS '单个兑换码核销状态与领取记录';

COMMENT ON TABLE teams IS '团队空间基础信息';
COMMENT ON TABLE team_memberships IS '团队成员角色与加入关系';
COMMENT ON TABLE credit_transfers IS '团队与成员间的算力划转记录';

COMMENT ON TABLE model_channels IS '上游 AI 模型供应商渠道连接配置与加密密钥';
COMMENT ON TABLE channel_catalog_snapshots IS '上游渠道远端模型列表抓取快照';
COMMENT ON TABLE channel_models IS '渠道下具体物理模型能力配置与协议绑定';
COMMENT ON TABLE channel_model_price_tiers IS '渠道模型细粒度计费价档（按分辨率、时长与画质等）';
COMMENT ON TABLE model_capability_templates IS '模型能力默认配置模板库';
COMMENT ON TABLE channel_protocol_selections IS '渠道模型协议自动推荐与历史选择记录';
COMMENT ON TABLE channel_route_policies IS '渠道路由亲和性与上游容错熔断策略配置';
COMMENT ON TABLE logical_models IS '对外统一逻辑模型与统一定价/跟随渠道策略';
COMMENT ON TABLE logical_model_revisions IS '逻辑模型配置变更历史版本快照';
COMMENT ON TABLE logical_model_routes IS '逻辑模型指向多条上游渠道模型的路由与权重';

COMMENT ON TABLE payment_provider_configs IS '第三方支付插件渠道配置（支付宝、微信与易支付等）';
COMMENT ON TABLE payment_orders IS '用户充值与购买会员支付订单';
COMMENT ON TABLE payment_notifications IS '支付渠道异步回调原始报文与验签记录';
COMMENT ON TABLE payment_anomalies IS '支付异常人工核查单（关单后付款与会员组缺失等）';
COMMENT ON TABLE payment_reconciliation_runs IS '支付日对账批次执行记录';
COMMENT ON TABLE payment_reconciliation_items IS '支付对账差异明细项（平台与渠道流水比对）';

COMMENT ON TABLE tasks IS '统一异步 AI 生成任务主表（图片、视频、音频与工作流）';
COMMENT ON TABLE route_attempts IS '任务多线路自动切线与上游尝试明细记录';
COMMENT ON TABLE task_text_delta IS '文本类任务增量流式输出片段表';
COMMENT ON TABLE video_generation_logs IS '视频工作台生成历史记录';
COMMENT ON TABLE image_generation_logs IS '图片工作台生成历史记录';

COMMENT ON TABLE canvas_projects IS '无限画布项目主表（节点连线文档、版本号与封面缩略图）';
COMMENT ON TABLE canvas_edit_leases IS '画布协同编辑锁与租约状态';
COMMENT ON TABLE canvas_shares IS '画布公开分享链接与访问权限配置';
COMMENT ON TABLE canvas_mutation_receipts IS '画布增量同步幂等回执摘要记录';
COMMENT ON TABLE canvas_media_versions IS '画布节点内多版本媒体历史快照';
COMMENT ON TABLE canvas_media_version_counters IS '画布节点媒体版本号单调递增计数器';
COMMENT ON TABLE canvas_snapshots IS '服务端整画布定时历史快照（支持时空回滚）';

COMMENT ON TABLE creative_workflows IS '自定义可视化创意工作流定义与草稿';
COMMENT ON TABLE comfy_bridges IS 'ComfyUI 本地与远端桥接节点注册及在线心跳';
COMMENT ON TABLE comfy_bridge_requests IS 'ComfyUI 桥接任务派发与轮询状态记录';

COMMENT ON TABLE agent_runs IS 'Agent 持久化运行实例、租约与状态机主表';
COMMENT ON TABLE agent_run_events IS 'Agent 运行过程增量事件流日志';
COMMENT ON TABLE agent_pi_sessions IS 'Agent 底层 Pi 运行时会话绑定与状态';
COMMENT ON TABLE agent_tool_calls IS 'Agent 工具调用入参、输出与耗时记录';
COMMENT ON TABLE agent_memory_documents IS 'Agent 长期用户与项目记忆文档主表';
COMMENT ON TABLE agent_memory_revisions IS 'Agent 记忆文档历史修改版本';
COMMENT ON TABLE agent_profiles IS 'Agent 角色人设与系统提示词模板配置';
COMMENT ON TABLE agent_canvas_memory_settings IS 'Agent 按画布粒度的记忆治理三开关配置';
COMMENT ON TABLE agent_memory_candidates IS 'Agent 对话结束后提炼的待确认记忆候选条目';
COMMENT ON TABLE agent_run_contexts IS 'Agent 运行上下文摘要与压缩检查点';
COMMENT ON TABLE agent_conversation_deletions IS '已删除 Agent 会话永久墓碑索引（禁止 ID 复用）';
COMMENT ON TABLE agent_action_intents IS 'Agent 待执行画布与媒体动作意图单';
COMMENT ON TABLE agent_session_permissions IS 'Agent 会话级三档权限与预算授权配置';
COMMENT ON TABLE agent_conversation_work IS 'Agent 会话当前在途工作状态投影';
COMMENT ON TABLE agent_approvals IS 'Agent 需用户确认的收费与敏感操作审批单';
COMMENT ON TABLE agent_execution_attempts IS 'Agent 动作受控执行与重试尝试记录';
COMMENT ON TABLE agent_waiting_calls IS 'Agent 挂起等待用户输入、审批或外部任务的工具调用';
COMMENT ON TABLE agent_media_batches IS 'Agent 批量媒体生成子任务编排与并发控制表';
COMMENT ON TABLE agent_project_checkpoints IS 'Agent 画布项目阶段性状态检查点';
COMMENT ON TABLE agent_turn_budgets IS 'Agent 单轮对话算力、任务数与视频时长可信预算追踪';
COMMENT ON TABLE agent_canvas_mutations IS 'Agent 画布写入单步语义快照（支持双哈希 CAS 精准撤销）';

COMMENT ON TABLE plugin_platform_states IS '平台级插件启停与全局版本状态';
COMMENT ON TABLE user_plugin_states IS '用户级插件授权与个人启停状态';
COMMENT ON TABLE plugin_registry_entries IS '声明式协议插件注册表权威记录';
COMMENT ON TABLE plugin_package_blobs IS '内容寻址插件包二进制与 JSON 存储块';
COMMENT ON TABLE prompt_categories IS '提示词库多级分类目录';
COMMENT ON TABLE prompts IS '广场与精选提示词条目库';

CREATE TABLE knowledge_sources (
    id TEXT PRIMARY KEY,
    scope TEXT NOT NULL DEFAULT 'system',
    owner_user_id TEXT NOT NULL DEFAULT '',
    name TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    domain TEXT NOT NULL DEFAULT 'general',
    source_type TEXT NOT NULL DEFAULT 'manual',
    repo_url TEXT NOT NULL DEFAULT '',
    repository TEXT NOT NULL DEFAULT '',
    commit_ref TEXT NOT NULL DEFAULT '',
    license TEXT NOT NULL DEFAULT '',
    license_text TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'active',
    bundle_hash TEXT NOT NULL DEFAULT '',
    error_message TEXT NOT NULL DEFAULT '',
    last_synced_at TIMESTAMPTZ,
    duplicate_count INTEGER NOT NULL DEFAULT 0,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX idx_knowledge_sources_scope_owner ON knowledge_sources (scope, owner_user_id, status);

CREATE TABLE knowledge_entries (
    id TEXT PRIMARY KEY,
    source_id TEXT NOT NULL,
    scope TEXT NOT NULL DEFAULT 'system',
    owner_user_id TEXT NOT NULL DEFAULT '',
    knowledge_domain TEXT NOT NULL DEFAULT '',
    entry_type TEXT NOT NULL DEFAULT 'general',
    title TEXT NOT NULL,
    summary TEXT NOT NULL DEFAULT '',
    content_json TEXT NOT NULL DEFAULT '{}',
    category TEXT NOT NULL DEFAULT 'general',
    platforms_json TEXT NOT NULL DEFAULT '[]',
    tags_json TEXT NOT NULL DEFAULT '[]',
    languages_json TEXT NOT NULL DEFAULT '[]',
    regions_json TEXT NOT NULL DEFAULT '[]',
    styles_json TEXT NOT NULL DEFAULT '[]',
    image_types_json TEXT NOT NULL DEFAULT '[]',
    source_url TEXT NOT NULL DEFAULT '',
    source_commit TEXT NOT NULL DEFAULT '',
    license TEXT NOT NULL DEFAULT '',
    version TEXT NOT NULL DEFAULT '',
    verified_at TIMESTAMPTZ,
    valid_until TIMESTAMPTZ,
    trust_level TEXT NOT NULL DEFAULT 'first_party',
    review_status TEXT NOT NULL DEFAULT 'approved',
    dedup_hash TEXT NOT NULL,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE UNIQUE INDEX uq_knowledge_entries_scope_owner_hash ON knowledge_entries (scope, owner_user_id, dedup_hash);
CREATE INDEX idx_knowledge_entries_source ON knowledge_entries (source_id, updated_at);
CREATE INDEX idx_knowledge_entries_retrieval ON knowledge_entries (scope, owner_user_id, review_status, category, entry_type);
CREATE INDEX idx_knowledge_entries_domain ON knowledge_entries (scope, knowledge_domain) WHERE knowledge_domain <> '';
CREATE INDEX idx_knowledge_entries_valid_until ON knowledge_entries (valid_until) WHERE valid_until IS NOT NULL;

COMMENT ON TABLE knowledge_sources IS '通用画布知识库来源与用户私有知识集定义';
COMMENT ON TABLE knowledge_entries IS '通用画布知识库结构化规范与事实卡片条目';

CREATE TABLE pose_library_sources (
    id VARCHAR(64) PRIMARY KEY,
    source_key VARCHAR(64) NOT NULL,
    name VARCHAR(200) NOT NULL,
    attribution TEXT NOT NULL DEFAULT '',
    homepage TEXT NOT NULL DEFAULT '',
    base_url TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX ux_pose_library_sources_key ON pose_library_sources (source_key);

CREATE TABLE pose_library_items (
    id VARCHAR(64) PRIMARY KEY,
    source_key VARCHAR(64) NOT NULL,
    item_key VARCHAR(128) NOT NULL,
    group_key VARCHAR(128) NOT NULL,
    code VARCHAR(64) NOT NULL DEFAULT '',
    system_name VARCHAR(120) NOT NULL,
    category VARCHAR(120) NOT NULL DEFAULT '',
    name VARCHAR(200) NOT NULL,
    angle VARCHAR(40) NOT NULL DEFAULT '正面',
    keywords TEXT NOT NULL DEFAULT '',
    sort_order INTEGER NOT NULL DEFAULT 0,
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    status VARCHAR(24) NOT NULL DEFAULT 'pending',
    error_message TEXT NOT NULL DEFAULT '',
    source_image_url TEXT NOT NULL DEFAULT '',
    source_thumb_url TEXT NOT NULL DEFAULT '',
    image_storage_key VARCHAR(255) NOT NULL DEFAULT '',
    thumb_storage_key VARCHAR(255) NOT NULL DEFAULT '',
    width INTEGER NOT NULL DEFAULT 0,
    height INTEGER NOT NULL DEFAULT 0,
    mime_type VARCHAR(80) NOT NULL DEFAULT '',
    size_bytes BIGINT NOT NULL DEFAULT 0,
    synced_at TIMESTAMPTZ,
    created_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP,
    updated_at TIMESTAMPTZ NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE UNIQUE INDEX ux_pose_library_items_source_item ON pose_library_items (source_key, item_key);
CREATE INDEX idx_pose_library_items_visible ON pose_library_items (enabled, status, system_name, category, group_key);
CREATE INDEX idx_pose_library_items_group ON pose_library_items (group_key, sort_order);
CREATE INDEX idx_pose_library_items_status ON pose_library_items (status, updated_at);

COMMENT ON TABLE pose_library_sources IS '姿势参考图库来源定义与归属声明';
COMMENT ON TABLE pose_library_items IS '姿势参考图库条目与对象存储同步状态';

CREATE TABLE bridge_devices (
    id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    device_instance_id character varying(80) NOT NULL,
    key_thumbprint character varying(96) NOT NULL,
    public_key character varying(128) NOT NULL,
    name character varying(120) NOT NULL,
    platform character varying(32) NOT NULL,
    arch character varying(32) NOT NULL,
    client_version character varying(32) NOT NULL,
    protocol_version character varying(48) NOT NULL,
    status character varying(24) NOT NULL,
    paused boolean DEFAULT false NOT NULL,
    description character varying(240),
    max_concurrency bigint DEFAULT 2 NOT NULL,
    connection_epoch bigint DEFAULT 0 NOT NULL,
    capability_revision bigint DEFAULT 0 NOT NULL,
    grant_revision bigint DEFAULT 0 NOT NULL,
    access_token_hash character varying(64),
    access_token_expires_at timestamp with time zone,
    refresh_token_hash character varying(64),
    prev_refresh_token_hash character varying(64) DEFAULT ''::character varying NOT NULL,
    refresh_token_expires_at timestamp with time zone,
    refresh_rotated_at timestamp with time zone,
    last_seen_at timestamp with time zone,
    revoked_at timestamp with time zone,
    revoke_reason character varying(120),
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY bridge_devices
    ADD CONSTRAINT bridge_devices_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_bridge_device_user_inst ON bridge_devices USING btree (user_id, device_instance_id);
CREATE INDEX idx_bridge_devices_key_thumbprint ON bridge_devices USING btree (key_thumbprint);
CREATE INDEX idx_bridge_devices_status ON bridge_devices USING btree (status);
CREATE INDEX idx_bridge_devices_access_token_hash ON bridge_devices USING btree (access_token_hash);
CREATE INDEX idx_bridge_devices_refresh_token_hash ON bridge_devices USING btree (refresh_token_hash);

CREATE TABLE bridge_pairing_sessions (
    id character varying(80) NOT NULL,
    user_id character varying(64),
    device_code_hash character varying(64) NOT NULL,
    authorize_token_hash character varying(64) NOT NULL,
    device_instance_id character varying(80) NOT NULL,
    device_name character varying(120) NOT NULL,
    platform character varying(32) NOT NULL,
    arch character varying(32) NOT NULL,
    client_version character varying(32) NOT NULL,
    public_key character varying(128) NOT NULL,
    key_thumbprint character varying(96) NOT NULL,
    server_instance character varying(160) NOT NULL,
    callback_url character varying(256) DEFAULT ''::character varying NOT NULL,
    callback_state character varying(128) DEFAULT ''::character varying NOT NULL,
    auth_code_hash character varying(64) DEFAULT ''::character varying NOT NULL,
    auth_code_expires_at timestamp with time zone,
    remote_ip_hash character varying(64),
    approved_device_id character varying(80),
    expires_at timestamp with time zone NOT NULL,
    approved_at timestamp with time zone,
    denied_at timestamp with time zone,
    consumed_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY bridge_pairing_sessions
    ADD CONSTRAINT bridge_pairing_sessions_pkey PRIMARY KEY (id);
CREATE INDEX idx_bridge_pairing_sessions_user_id ON bridge_pairing_sessions USING btree (user_id);
CREATE UNIQUE INDEX idx_bridge_pairing_sessions_device_code_hash ON bridge_pairing_sessions USING btree (device_code_hash);
CREATE UNIQUE INDEX idx_bridge_pairing_sessions_authorize_token_hash ON bridge_pairing_sessions USING btree (authorize_token_hash);
CREATE INDEX idx_bridge_pairing_sessions_key_thumbprint ON bridge_pairing_sessions USING btree (key_thumbprint);
CREATE INDEX idx_bridge_pairing_sessions_remote_ip_hash ON bridge_pairing_sessions USING btree (remote_ip_hash);
CREATE INDEX idx_bridge_pairing_sessions_expires_at ON bridge_pairing_sessions USING btree (expires_at);

CREATE TABLE bridge_capability_snapshots (
    id character varying(80) NOT NULL,
    device_id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    revision bigint NOT NULL,
    grant_revision bigint DEFAULT 0 NOT NULL,
    manifest_digest character varying(96) NOT NULL,
    snapshot_json text NOT NULL,
    observed_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone
);
ALTER TABLE ONLY bridge_capability_snapshots
    ADD CONSTRAINT bridge_capability_snapshots_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_bridge_cap_dev_rev ON bridge_capability_snapshots USING btree (device_id, revision);
CREATE INDEX idx_bridge_capability_snapshots_user_id ON bridge_capability_snapshots USING btree (user_id);

CREATE TABLE bridge_jobs (
    id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    operation_id character varying(120) NOT NULL,
    device_id character varying(80) NOT NULL,
    project_id character varying(80),
    canvas_id character varying(80),
    agent_run_id character varying(80),
    command character varying(64) NOT NULL,
    capability_revision bigint DEFAULT 0 NOT NULL,
    grant_revision bigint DEFAULT 0 NOT NULL,
    recovery_class character varying(32) NOT NULL,
    payload_json text NOT NULL,
    summary character varying(240) NOT NULL,
    call_hash character varying(64) NOT NULL,
    timeout_sec bigint DEFAULT 60 NOT NULL,
    execution_phase character varying(32) NOT NULL,
    reconcile_state character varying(32) NOT NULL,
    cancel_intent character varying(24) NOT NULL,
    effect_state character varying(24) NOT NULL,
    elevation_reason character varying(64),
    elevation_detail character varying(500),
    elevation_expires_at timestamp with time zone,
    active_attempt_id character varying(80),
    output_tail text,
    output_truncated boolean DEFAULT false NOT NULL,
    progress_pct bigint DEFAULT 0 NOT NULL,
    progress_message character varying(240),
    input_artifacts_json text,
    output_artifacts_json text,
    result_json text,
    exit_code bigint,
    error_reason character varying(64),
    error_message character varying(500),
    event_seq bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    completed_at timestamp with time zone
);
ALTER TABLE ONLY bridge_jobs
    ADD CONSTRAINT bridge_jobs_pkey PRIMARY KEY (id);
CREATE UNIQUE INDEX idx_bridge_job_user_op ON bridge_jobs USING btree (user_id, operation_id);
CREATE INDEX idx_bridge_jobs_device_id ON bridge_jobs USING btree (device_id);
CREATE INDEX idx_bridge_jobs_project_id ON bridge_jobs USING btree (project_id);
CREATE INDEX idx_bridge_jobs_canvas_id ON bridge_jobs USING btree (canvas_id);
CREATE INDEX idx_bridge_jobs_agent_run_id ON bridge_jobs USING btree (agent_run_id);
CREATE INDEX idx_bridge_jobs_execution_phase ON bridge_jobs USING btree (execution_phase);
CREATE INDEX idx_bridge_jobs_reconcile_state ON bridge_jobs USING btree (reconcile_state);

CREATE TABLE bridge_job_attempts (
    id character varying(80) NOT NULL,
    job_id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    device_id character varying(80) NOT NULL,
    attempt_generation bigint NOT NULL,
    connection_epoch bigint DEFAULT 0 NOT NULL,
    capability_revision bigint DEFAULT 0 NOT NULL,
    grant_revision bigint DEFAULT 0 NOT NULL,
    call_hash character varying(64) NOT NULL,
    prepared_nonce character varying(80),
    boot_id character varying(80),
    daemon_id character varying(80),
    start_permit_id character varying(80),
    start_authorized_at timestamp with time zone,
    start_not_after timestamp with time zone,
    execution_phase character varying(32) NOT NULL,
    reconcile_state character varying(32) NOT NULL,
    cancel_intent character varying(24) NOT NULL,
    effect_state character varying(24) NOT NULL,
    external_ref character varying(160),
    receipt_digest character varying(64),
    reconciled_by character varying(64),
    reconcile_note character varying(500),
    created_at timestamp with time zone,
    updated_at timestamp with time zone,
    finished_at timestamp with time zone
);
ALTER TABLE ONLY bridge_job_attempts
    ADD CONSTRAINT bridge_job_attempts_pkey PRIMARY KEY (id);
CREATE INDEX idx_bridge_job_attempts_job_id ON bridge_job_attempts USING btree (job_id);
CREATE INDEX idx_bridge_job_attempts_user_id ON bridge_job_attempts USING btree (user_id);
CREATE INDEX idx_bridge_job_attempts_device_id ON bridge_job_attempts USING btree (device_id);
CREATE INDEX idx_bridge_job_attempts_start_permit_id ON bridge_job_attempts USING btree (start_permit_id);
CREATE INDEX idx_bridge_job_attempts_execution_phase ON bridge_job_attempts USING btree (execution_phase);
CREATE INDEX idx_bridge_job_attempts_reconcile_state ON bridge_job_attempts USING btree (reconcile_state);

CREATE TABLE bridge_control_outboxes (
    id character varying(80) NOT NULL,
    device_id character varying(80) NOT NULL,
    job_id character varying(80),
    attempt_id character varying(80),
    message_type character varying(48) NOT NULL,
    payload_json text NOT NULL,
    expires_at timestamp with time zone,
    delivered_at timestamp with time zone,
    acknowledged_at timestamp with time zone,
    attempts bigint DEFAULT 0 NOT NULL,
    created_at timestamp with time zone
);
ALTER TABLE ONLY bridge_control_outboxes
    ADD CONSTRAINT bridge_control_outboxes_pkey PRIMARY KEY (id);
CREATE INDEX idx_bridge_control_outboxes_device_id ON bridge_control_outboxes USING btree (device_id);
CREATE INDEX idx_bridge_control_outboxes_job_id ON bridge_control_outboxes USING btree (job_id);
CREATE INDEX idx_bridge_control_outboxes_attempt_id ON bridge_control_outboxes USING btree (attempt_id);
CREATE INDEX idx_bridge_control_outboxes_created_at ON bridge_control_outboxes USING btree (created_at);

CREATE TABLE bridge_job_events (
    job_id character varying(80) NOT NULL,
    sequence bigint NOT NULL,
    user_id character varying(64) NOT NULL,
    attempt_id character varying(80),
    event_type character varying(48) NOT NULL,
    event_json text NOT NULL,
    created_at timestamp with time zone
);
ALTER TABLE ONLY bridge_job_events
    ADD CONSTRAINT bridge_job_events_pkey PRIMARY KEY (job_id, sequence);
CREATE INDEX idx_bridge_job_events_user_id ON bridge_job_events USING btree (user_id);

CREATE TABLE bridge_artifacts (
    id character varying(80) NOT NULL,
    user_id character varying(64) NOT NULL,
    source_device_id character varying(80),
    job_id character varying(80),
    filename character varying(200) NOT NULL,
    mime_type character varying(120),
    size_bytes bigint DEFAULT 0 NOT NULL,
    sha256 character varying(64),
    storage_key character varying(240) NOT NULL,
    resource_id character varying(80),
    status character varying(24) NOT NULL,
    upload_hash character varying(64),
    upload_expires timestamp with time zone,
    completed_at timestamp with time zone,
    created_at timestamp with time zone,
    updated_at timestamp with time zone
);
ALTER TABLE ONLY bridge_artifacts
    ADD CONSTRAINT bridge_artifacts_pkey PRIMARY KEY (id);
CREATE INDEX idx_bridge_artifacts_user_id ON bridge_artifacts USING btree (user_id);
CREATE INDEX idx_bridge_artifacts_source_device_id ON bridge_artifacts USING btree (source_device_id);
CREATE INDEX idx_bridge_artifacts_job_id ON bridge_artifacts USING btree (job_id);
CREATE INDEX idx_bridge_artifacts_sha256 ON bridge_artifacts USING btree (sha256);
CREATE INDEX idx_bridge_artifacts_resource_id ON bridge_artifacts USING btree (resource_id);
CREATE INDEX idx_bridge_artifacts_status ON bridge_artifacts USING btree (status);
CREATE INDEX idx_bridge_artifacts_upload_hash ON bridge_artifacts USING btree (upload_hash);

COMMENT ON TABLE bridge_devices IS '用户本机已绑定 mfn-bridge 客户端设备与令牌指纹表';
COMMENT ON TABLE bridge_pairing_sessions IS '用户本机设备码配对短期授权会话表';
COMMENT ON TABLE bridge_capability_snapshots IS '本机设备脱敏能力与本地 MCP 工具目录快照版本表';
COMMENT ON TABLE bridge_jobs IS '派发至本机设备的受控执行任务主表';
COMMENT ON TABLE bridge_job_attempts IS '本机任务具体执行尝试、启动许可与回执摘要表';
COMMENT ON TABLE bridge_control_outboxes IS '下行 WSS 设备控制消息事务发件箱表';
COMMENT ON TABLE bridge_job_events IS '本机任务单调递增审计与进度事件流表';
COMMENT ON TABLE bridge_artifacts IS '跨设备文件与媒体中转产物元数据表';

-- +goose Down
-- 逆序清理全部业务表与迁移元数据表（CASCADE 同步清理关联 SEQUENCE）。
DROP TABLE IF EXISTS bridge_artifacts CASCADE;
DROP TABLE IF EXISTS bridge_job_events CASCADE;
DROP TABLE IF EXISTS bridge_control_outboxes CASCADE;
DROP TABLE IF EXISTS bridge_job_attempts CASCADE;
DROP TABLE IF EXISTS bridge_jobs CASCADE;
DROP TABLE IF EXISTS bridge_capability_snapshots CASCADE;
DROP TABLE IF EXISTS bridge_pairing_sessions CASCADE;
DROP TABLE IF EXISTS bridge_devices CASCADE;
DROP TABLE IF EXISTS pose_library_items CASCADE;
DROP TABLE IF EXISTS pose_library_sources CASCADE;
DROP TABLE IF EXISTS knowledge_entries CASCADE;
DROP TABLE IF EXISTS knowledge_sources CASCADE;
DROP TABLE IF EXISTS prompts CASCADE;
DROP TABLE IF EXISTS prompt_categories CASCADE;
DROP TABLE IF EXISTS plugin_package_blobs CASCADE;
DROP TABLE IF EXISTS plugin_registry_entries CASCADE;
DROP TABLE IF EXISTS user_plugin_states CASCADE;
DROP TABLE IF EXISTS plugin_platform_states CASCADE;
DROP TABLE IF EXISTS agent_canvas_mutations CASCADE;
DROP TABLE IF EXISTS agent_turn_budgets CASCADE;
DROP TABLE IF EXISTS agent_project_checkpoints CASCADE;
DROP TABLE IF EXISTS agent_waiting_calls CASCADE;
DROP TABLE IF EXISTS agent_media_batches CASCADE;
DROP TABLE IF EXISTS agent_execution_attempts CASCADE;
DROP TABLE IF EXISTS agent_approvals CASCADE;
DROP TABLE IF EXISTS agent_conversation_work CASCADE;
DROP TABLE IF EXISTS agent_session_permissions CASCADE;
DROP TABLE IF EXISTS agent_action_intents CASCADE;
DROP TABLE IF EXISTS agent_conversation_deletions CASCADE;
DROP TABLE IF EXISTS agent_run_contexts CASCADE;
DROP TABLE IF EXISTS agent_memory_candidates CASCADE;
DROP TABLE IF EXISTS agent_canvas_memory_settings CASCADE;
DROP TABLE IF EXISTS agent_profiles CASCADE;
DROP TABLE IF EXISTS agent_memory_revisions CASCADE;
DROP TABLE IF EXISTS agent_memory_documents CASCADE;
DROP TABLE IF EXISTS agent_tool_calls CASCADE;
DROP TABLE IF EXISTS agent_pi_sessions CASCADE;
DROP TABLE IF EXISTS agent_run_events CASCADE;
DROP TABLE IF EXISTS agent_runs CASCADE;
DROP TABLE IF EXISTS comfy_bridge_requests CASCADE;
DROP TABLE IF EXISTS comfy_bridges CASCADE;
DROP TABLE IF EXISTS creative_workflows CASCADE;
DROP TABLE IF EXISTS canvas_snapshots CASCADE;
DROP TABLE IF EXISTS canvas_media_version_counters CASCADE;
DROP TABLE IF EXISTS canvas_media_versions CASCADE;
DROP TABLE IF EXISTS canvas_mutation_receipts CASCADE;
DROP TABLE IF EXISTS canvas_shares CASCADE;
DROP TABLE IF EXISTS canvas_edit_leases CASCADE;
DROP TABLE IF EXISTS canvas_projects CASCADE;
DROP TABLE IF EXISTS generation_policies CASCADE;
DROP TABLE IF EXISTS image_generation_logs CASCADE;
DROP TABLE IF EXISTS video_generation_logs CASCADE;
DROP TABLE IF EXISTS task_text_delta CASCADE;
DROP TABLE IF EXISTS route_attempts CASCADE;
DROP TABLE IF EXISTS tasks CASCADE;
DROP TABLE IF EXISTS payment_reconciliation_items CASCADE;
DROP TABLE IF EXISTS payment_reconciliation_runs CASCADE;
DROP TABLE IF EXISTS payment_anomalies CASCADE;
DROP TABLE IF EXISTS payment_notifications CASCADE;
DROP TABLE IF EXISTS payment_orders CASCADE;
DROP TABLE IF EXISTS payment_provider_configs CASCADE;
DROP TABLE IF EXISTS logical_model_routes CASCADE;
DROP TABLE IF EXISTS logical_model_revisions CASCADE;
DROP TABLE IF EXISTS logical_models CASCADE;
DROP TABLE IF EXISTS channel_route_policies CASCADE;
DROP TABLE IF EXISTS channel_protocol_selections CASCADE;
DROP TABLE IF EXISTS model_capability_templates CASCADE;
DROP TABLE IF EXISTS channel_model_price_tiers CASCADE;
DROP TABLE IF EXISTS channel_models CASCADE;
DROP TABLE IF EXISTS channel_catalog_snapshots CASCADE;
DROP TABLE IF EXISTS channel_api_keys CASCADE;
DROP TABLE IF EXISTS model_channels CASCADE;
DROP TABLE IF EXISTS credit_transfers CASCADE;
DROP TABLE IF EXISTS team_memberships CASCADE;
DROP TABLE IF EXISTS teams CASCADE;
DROP TABLE IF EXISTS redeem_codes CASCADE;
DROP TABLE IF EXISTS redeem_batches CASCADE;
DROP TABLE IF EXISTS membership_periods CASCADE;
DROP TABLE IF EXISTS topup_products CASCADE;
DROP TABLE IF EXISTS billing_orders CASCADE;
DROP TABLE IF EXISTS credit_ledger_entries CASCADE;
DROP TABLE IF EXISTS credit_accounts CASCADE;
DROP TABLE IF EXISTS resource_deletion_jobs CASCADE;
DROP TABLE IF EXISTS resource_offload_jobs CASCADE;
DROP TABLE IF EXISTS upload_reservations CASCADE;
DROP TABLE IF EXISTS user_daily_upload_usages CASCADE;
DROP TABLE IF EXISTS user_storage_states CASCADE;
DROP TABLE IF EXISTS user_storage_grants CASCADE;
DROP TABLE IF EXISTS resource_references CASCADE;
DROP TABLE IF EXISTS resources CASCADE;
DROP TABLE IF EXISTS storage_locations CASCADE;
DROP TABLE IF EXISTS storage_settings CASCADE;
DROP TABLE IF EXISTS sms_send_records CASCADE;
DROP TABLE IF EXISTS risk_events CASCADE;
DROP TABLE IF EXISTS login_logs CASCADE;
DROP TABLE IF EXISTS user_sessions CASCADE;
DROP TABLE IF EXISTS agent_skill_files CASCADE;
DROP TABLE IF EXISTS agent_skills CASCADE;
DROP TABLE IF EXISTS official_assets CASCADE;
DROP TABLE IF EXISTS asset_folders CASCADE;
DROP TABLE IF EXISTS assets CASCADE;
DROP TABLE IF EXISTS product_cards CASCADE;
DROP TABLE IF EXISTS character_cards CASCADE;
DROP TABLE IF EXISTS user_voices CASCADE;
DROP TABLE IF EXISTS user_configs CASCADE;
DROP TABLE IF EXISTS user_group_channels CASCADE;
DROP TABLE IF EXISTS user_groups CASCADE;
DROP TABLE IF EXISTS users CASCADE;
DROP TABLE IF EXISTS client_diagnostic_reports CASCADE;
DROP TABLE IF EXISTS api_call_logs CASCADE;
DROP TABLE IF EXISTS banner_announcements CASCADE;
DROP TABLE IF EXISTS settings CASCADE;
DROP TABLE IF EXISTS admin_audit_events CASCADE;
DROP TABLE IF EXISTS schema_meta CASCADE;
