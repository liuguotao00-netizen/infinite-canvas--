export type Tab = "overview" | "mcp" | "tasks";
export type TaskFilter = "all" | "running" | "pending" | "succeeded" | "failed";
export type TaskSubView = "jobs" | "logs";
export type LogFilter = "all" | "info" | "warn" | "error";
export type ElevationDecision = "allow_once" | "allow_and_trust" | "deny";
export type McpTransport = "stdio" | "streamable_http" | "sse";

export type AdapterConfig = {
    comfyui: {
        endpoint?: string;
        paused?: boolean;
    };
    jianying: {
        draftsDir?: string;
        paused?: boolean;
    };
    rag: {
        folders?: string[];
        paused?: boolean;
    };
};

export type AdapterDetect = {
    jianyingDraftsDir?: string;
    jianyingDraftsCount?: number;
    comfyuiOnline?: boolean;
    ffmpegAvailable?: boolean;
};

export type BindingInfo = {
    serverOrigin: string;
    deviceId: string;
    deviceName?: string;
    userId?: string;
    username?: string;
    userDisplayName?: string;
    userEmail?: string;
    keyThumbprint: string;
    pairedAt: string;
};

export type ConnectionInfo = {
    state: string;
    serverOrigin?: string;
    deviceId?: string;
    lastError?: string;
    connectedAt?: string;
    lastHeartbeatAt?: string;
    lastSyncAt?: string;
    reconnectCount?: number;
};

export type ElevationItem = {
    attemptId: string;
    jobId: string;
    command: string;
    reason: string;
    detail: string;
    summary: string;
    argumentsJson: string;
    expiresAt: string;
};

export type StatusPayload = {
    connection?: ConnectionInfo;
    binding?: BindingInfo | null;
    elevations?: ElevationItem[];
    stats?: {
        running: number;
        pending: number;
        elevations: number;
        completed: number;
        failed: number;
    };
};

export type PairStartResult = {
    authorizeUrl?: string;
    keyThumbprint?: string;
    expiresIn?: number;
};

export type TrustProfile = {
    grantRevision: number;
    mcpServers?: Array<{
        serverId: string;
        alias: string;
        revision: number;
        allowedTools?: string[];
    }>;
};

export type McpServer = {
    serverId: string;
    alias: string;
    transport: McpTransport;
    command?: string;
    args?: string[];
    env?: Record<string, string>;
    url?: string;
    revision: number;
    enabled: boolean;
};

export type McpConfig = {
    servers: McpServer[];
};

export type AttemptRow = {
    AttemptID: string;
    JobID: string;
    Command: string;
    ExecutionPhase: string;
    GrantRevision?: number;
    TimeoutSec?: number;
    ArgumentsJSON?: string;
    CancelRequested: boolean;
    Acked?: boolean;
    ElevationReason?: string;
    ElevationDetail?: string;
    UpdatedAt: string;
    StartedAt?: string;
    FinishedAt?: string;
    ProgressPct?: number;
    ProgressMessage?: string;
    OutputTail?: string;
    Truncated?: boolean;
    ExitCode?: number | null;
    ErrorReason?: string;
    ErrorMessage?: string;
    ResultJSON?: string;
};

export type LogEntry = {
    id: number;
    timestamp: string;
    level: "info" | "warn" | "error";
    source: string;
    jobId?: string;
    attemptId?: string;
    command?: string;
    message: string;
};

export type DoctorReport = {
    os?: string;
    arch?: string;
    numCpu?: number;
    memoryMb?: number;
    freeDiskMb?: number;
    gpuName?: string;
    gpuVramMb?: number;
    jianyingDraftsDetected?: boolean;
    jianyingDraftsCount?: number;
    keystoreStatus?: string;
    detectedTools?: Record<string, string>;
};

export type CloudCanvasItem = {
    id: string;
    title: string;
    nodeCount?: number;
    revision?: number;
    updatedAt?: string;
};

export type CloudOverview = {
    connected: boolean;
    serverOrigin?: string;
    error?: string;
    wallet?: {
        balanceCredits?: number;
        frozenCredits?: number;
        credits?: number;
        balance?: number;
        creditsEnabled?: boolean;
    };
    canvases?: CloudCanvasItem[];
    canvasTotal?: number;
    context?: {
        defaultCanvasId?: string;
    };
    fetchedAt?: string;
};

export type AgentStatusItem = {
    id: string;
    name: string;
    detected: boolean;
    skillDir: string;
    skillInstalled: boolean;
    skillVersion?: string;
    mcpSupported: boolean;
    mcpConfigured: boolean;
    mcpConfigPath?: string;
};

export type CliPathStatus = {
    executablePath?: string;
    bridgeInPath?: string;
    aliasMfnInPath?: string;
    mfnInPath?: string;
    aliasInPath?: string;
    installedDir?: string;
    needsShellPathHint?: boolean;
    pathHintCommand?: string;
};

export type AgentSetupStatus = {
    cli?: CliPathStatus;
    agents?: AgentStatusItem[];
    bundleVersion?: string;
};

export type CloudTestResult = {
    ok: boolean;
    latencyMs?: number;
    error?: string;
};

export type TaskCounts = {
    running: number;
    pending: number;
    succeeded: number;
    failed: number;
    total: number;
};
