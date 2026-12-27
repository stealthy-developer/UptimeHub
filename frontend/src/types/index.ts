// ─── API Response Types ─────────────────────────────────────────────

export interface ServiceStatus {
    id: string;
    name: string;
    status: 'up' | 'down' | 'degraded' | 'unknown';
    group_name: string;
    uptime_pct: number | null; // null until there is data
    history?: UptimeDayStatus[];
    // Average response time of the last 24 hours, and of each of them; only
    // when the status page is set to show it
    response_ms?: number;
    response_times?: (number | null)[];
}

export interface UptimeDayStatus {
    date: string;
    uptime_pct: number;
    status: 'up' | 'down' | 'degraded' | 'partial';
}

export interface Incident {
    id: string;
    service_id: string | null;
    title: string;
    description: string;
    status: 'investigating' | 'identified' | 'monitoring' | 'resolved';
    severity: 'minor' | 'major' | 'critical';
    cause?: string; // why the service was seen as down; admin API only
    started_at: string;
    failing_since?: string; // when the checks began to fail, before started_at
    resolved_at: string | null;
    is_manual: boolean;
    created_at: string;
    updated_at: string;
    updates?: IncidentUpdate[];
    service?: ServiceBasic;
    outage_id?: string | null; // the same for services that failed together; admin API only
    changes?: Change[]; // what happened to the service just before; admin API only
    // Who looks after it, and since when; left out while nobody does; admin API only
    taken_by?: string;
    taken_at?: string;
}

// Something that happened to a service and may explain an outage
export interface Change {
    id: string;
    service_id: string;
    kind: 'version' | 'restart' | 'certificate' | 'settings';
    summary: string; // such as "New version: shop:1.4 → shop:1.5"
    times: number;
    happened_at: string;
}

export interface IncidentUpdate {
    id: string;
    incident_id: string;
    status: string;
    message: string;
    created_at: string;
}

export interface ServiceBasic {
    id: string;
    name: string;
    status: string;
}

export interface MaintenanceWindow {
    id: string;
    title: string;
    description: string;
    service_ids: string[];
    scheduled_start: string;
    scheduled_end: string;
    repeats: '' | 'daily' | 'weekly' | 'monthly';
    time_zone?: string; // whose clock counts for one that repeats
    created_at: string;
}

export interface AgentGroup {
    id: string;
    name: string;
    token?: string; // Only returned on creation
    created_at: string;
}

export interface Agent {
    id: string;
    name: string;
    cluster_id: string;
    group?: AgentGroup;
    status: 'pending' | 'active' | 'offline' | 'inactive';
    last_heartbeat: string | null;
    metadata: Record<string, unknown>;
    built_in: boolean; // the UptimeHub server's own checks
    created_at: string;
}

export type ServiceType = 'http' | 'tcp' | 'dns' | 'ping' | 'container' | 'heartbeat';

export type DNSRecord = 'A' | 'AAAA' | 'CNAME' | 'MX' | 'NS' | 'TXT';

export interface Service {
    id: string;
    agent_id: string | null;
    also_from: string[]; // more agents that check it
    failing_from?: string[]; // names of the places that can't reach it; only in the list of all services
    name: string;
    type: ServiceType;
    source: 'manual' | 'discovered' | 'file';
    url: string;
    check_interval: number;
    timeout: number;
    retries: number;
    failure_threshold: number;
    status: string;
    is_public: boolean;
    group_name: string;
    discovery_key?: string; // starts with docker/ for a container
    version?: string; // what runs behind it, such as its image
    cert_expires_at?: string; // for https addresses
    // What the answer of a website must look like; empty for the usual
    expect_text: string;
    status_codes: string; // such as 200-299, 401
    header_names?: string[]; // their values may be secrets and stay on the server
    dns_record?: DNSRecord; // for the type dns; expect_text is then what it must say
    slow_ms: number; // slower than this is slow; 0 for never
    slow_since?: string; // left out while it isn't
    // For scheduled jobs (type heartbeat), in seconds
    job_every?: number;
    job_grace?: number;
    last_ping_at?: string; // left out until the first report
    last_ping_problem?: string;
    created_at: string;
    updated_at: string;
    agent?: Agent;
}

// A running Docker container that no service checks
export interface UnwatchedContainer {
    name: string;
    title: string; // what to call its service
    group: string;
    image: string;
    status: string; // such as "Up 2 hours (healthy)"
}

export interface ContainersResponse {
    connected: boolean; // the server has a DOCKER_HOST
    unwatched: UnwatchedContainer[];
}

export type AdminRole = 'admin' | 'viewer';

export interface AdminUser {
    id: string;
    email: string;
    name: string;
    role: AdminRole;
    sso: boolean; // signs in with single sign-on
    has_password: boolean;
    created_at: string;
}

// The signed-in user, and the version of the server
export interface Me extends AdminUser {
    version: string;
}

export interface SignInOptions {
    sso: string; // what to call it on the button; empty without single sign-on
    password: boolean;
}

export interface ApiKey {
    id: string;
    name: string;
    hint: string; // the key's first characters
    role: AdminRole;
    created_by: string;
    expires_at: string | null;
    last_used_at: string | null;
    created_at: string;
    token?: string; // the key itself, only returned when it is made
}

export type ChannelType = 'email' | 'slack' | 'discord' | 'telegram' | 'teams' | 'ntfy' | 'webhook';

export interface NotificationChannel {
    id: string;
    name: string;
    type: ChannelType;
    config: Record<string, any>;
    enabled: boolean;
    source: 'manual' | 'file';
    // Groups, and IDs of services, that it hears about; everything with neither
    only_groups: string[];
    only_services: string[];
    created_at: string;
    updated_at: string;
}

// An alert that went out, or didn't
export interface AlertLogEntry {
    id: string;
    title: string; // empty before 0.8
    channel: string;
    type: ChannelType;
    sent: boolean;
    error?: string;
    created_at: string;
}

// ─── One service in the admin UI ────────────────────────────────────

export interface CheckDetail {
    checked_at: string;
    is_up: boolean;
    status_code: number;
    response_time_ms: number;
    reason: string; // short, such as "Connection refused"
    error: string; // as the agent reported it
}

export interface CheckPoint {
    start: string;
    avg_ms: number | null; // null when every check failed
    max_ms: number | null;
    checks: number;
    failures: number;
}

export interface ServiceDetail {
    service: Service;
    ping_path?: string; // for admins: what a scheduled job calls
    last_check: CheckDetail | null;
    failures: CheckDetail[]; // of the last 7 days, newest first
    uptime: { day: number | null; week: number | null; month: number | null; quarter: number | null };
    hours: number;
    step_seconds: number;
    points: CheckPoint[];
    incidents: Incident[];
    changes: Change[]; // newest first
    domain: Domain | null; // null for one that nobody has to renew
    places: PlaceDetail[]; // empty when only one agent checks it
}

// What one of several agents sees of a service
export interface PlaceDetail {
    agent_id: string;
    name: string;
    built_in: boolean;
    check: CheckDetail | null; // null while it doesn't report
    failing_since: string | null;
}

// A registered name, and when it runs out
export interface Domain {
    name: string;
    expires_at: string | null; // null when the registry doesn't tell
    problem: string;
    looked_at: string | null;
}

// ─── Fire drill ─────────────────────────────────────────────────────

export interface DrillResult {
    channel: string;
    type: ChannelType;
    sent: boolean;
    ms: number;
    error?: string;
}

export interface DrillResponse {
    service: string;
    channels: DrillResult[];
    noticed_from: number; // seconds until a real outage is noticed, at best
    noticed_to: number; // and at worst
}

// How copying the status page goes; the rest is only there when it is on
export interface StatusCopyState {
    enabled: boolean;
    target: string;
    url: string;
    interval_seconds: number;
    copied_at: string | null;
    bytes: number;
    problem: string;
    problem_since: string | null;
    address_problem: string;
}

// Visitors who get news by email; the rest is only there with a mail server
export interface SubscribersState {
    enabled: boolean;
    confirmed: number;
    waiting: number; // haven't opened the link yet
    problem: string;
    problem_since: string | null;
    last_mail_at: string | null;
    subscribers: { id: string; email: string; confirmed_at: string; failures: number }[];
}

// What became of CONFIG_FILE; the rest is only there with a file
export interface ConfigFileState {
    enabled: boolean;
    file: string;
    applied_at: string | null;
    problems: string[];
    warnings: string[];
    services: number;
    alerts: number;
    status_page: boolean;
}
