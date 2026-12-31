/**
 * mfn-bridge 前端领域契约类型定义（零外部业务 feature 依赖）。
 */

type BridgeConnectionState = "online" | "suspect" | "offline";

type BridgeExecutionPhase =
    | "queued"
    | "offered"
    | "prepared"
    | "awaiting_local_elevation"
    | "start_authorized"
    | "starting"
    | "submitted"
    | "running"
    | "succeeded"
    | "failed"
    | "cancelled"
    | "rejected";

type BridgeReconcileState =
    | "observed"
    | "stale"
    | "reconciling"
    | "outcome_unknown"
    | "human_reconciled";

type BridgeCancelIntent =
    | "not_requested"
    | "requested"
    | "confirmed"
    | "not_supported"
    | "too_late";

type BridgeMCPServerGrantSummary = {
    serverId: string;
    mode: string;
    allowedTools?: string[];
};

type BridgeSkillBundleFile = {
    path: string;
    content: string;
};

export type BridgeSkillBundlePayload = {
    name: string;
    version: string;
    serverOrigin: string;
    files: BridgeSkillBundleFile[];
};

type BridgeMCPToolSummary = {
    name: string;
    description?: string;
    inputSchema?: Record<string, unknown>;
    whitelisted: boolean;
    readOnlyHint?: boolean;
};

type BridgeMCPServerSnapshot = {
    serverId: string;
    alias: string;
    revision: number;
    status: string;
    tools?: BridgeMCPToolSummary[];
};

type BridgeArtifactRef = {
    artifactId: string;
    filename: string;
    mimeType?: string;
    sizeBytes?: number;
    sha256?: string;
    downloadUrl?: string;
    uploadUrl?: string;
    resourceId?: string;
};

type BridgeCapabilitySnapshot = {
    protocol: string;
    grantRevision: number;
    manifestDigest: string;
    probe: {
        os: string;
        arch: string;
        numCpu?: number;
        memoryMb?: number;
        freeDiskBytes?: number;
        freeDiskMb?: number;
        gpuName?: string;
        gpuVramMb?: number;
        jianyingDraftsDetected?: boolean;
        jianyingDraftsCount?: number;
        adapters?: string[];
        detectedTools?: Record<string, string>;
        keystoreStatus?: string;
    };
    trustProfile: {
        grantRevision: number;
        mcpServers?: BridgeMCPServerGrantSummary[];
    };
    mcpServers?: BridgeMCPServerSnapshot[];
    observedAt: string;
};

export type BridgeDevice = {
    id: string;
    name: string;
    platform: string;
    arch: string;
    clientVersion: string;
    protocolVersion: string;
    keyThumbprint: string;
    status: "active" | "revoked";
    connectionState: BridgeConnectionState;
    paused: boolean;
    capabilityRevision: number;
    grantRevision: number;
    lastSeenAt?: string;
    revokedAt?: string;
    revokeReason?: string;
    capabilities?: BridgeCapabilitySnapshot;
    createdAt: string;
    updatedAt: string;
};

export type BridgeJob = {
    id: string;
    userId: string;
    operationId: string;
    deviceId: string;
    deviceName?: string;
    command: string;
    summary: string;
    timeoutSec: number;
    executionPhase: BridgeExecutionPhase;
    reconcileState: BridgeReconcileState;
    cancelIntent: BridgeCancelIntent;
    effectState: string;
    elevationReason?: string;
    elevationDetail?: string;
    elevationExpiresAt?: string;
    outputTail?: string;
    outputTruncated: boolean;
    progressPct?: number;
    progressMessage?: string;
    inputArtifacts?: BridgeArtifactRef[];
    outputArtifacts?: BridgeArtifactRef[];
    exitCode?: number;
    errorReason?: string;
    errorMessage?: string;
    arguments?: Record<string, unknown>;
    result?: Record<string, unknown>;
    createdAt: string;
    updatedAt: string;
    completedAt?: string;
};

type BridgeReleaseArtifact = {
    platform: string;
    arch: string;
    label: string;
    format: string;
    filename: string;
    url: string;
    sizeLabel?: string;
};

export type BridgeReleaseManifest = {
    version: string;
    baseUrl: string;
    installScript: string;
    windowsScript: string;
    checksumsUrl: string;
    downloadReady: boolean;
    unsignedNotice?: string;
    artifacts: BridgeReleaseArtifact[];
};

export type BridgePairingPreview = {
    deviceName: string;
    platform: string;
    arch: string;
    clientVersion: string;
    keyThumbprint: string;
    serverInstance: string;
    status: "pending" | "approved" | "denied" | "consumed" | "expired";
    hasCallback?: boolean;
    callbackRedirectUrl?: string;
    expiresAt: string;
};
