type CanvasWorkWaitingKind = "form" | "approval" | "media" | "media_batch";

export type CanvasWorkWaitingResume = {
    waitingCallId: string;
    callId: string;
    tool: string;
    kind?: CanvasWorkWaitingKind | string;
    formId: string;
    formVersion: number;
    workVersion?: number;
    answers?: Record<string, unknown>;
    rejected: boolean;
    reason?: string;
    approval?: {
        approvalId: string;
        intentId: string;
        tool: string;
        stage: string;
        decision: string;
        executed: boolean;
        outcome?: string;
        reason?: string;
        result?: Record<string, unknown>;
    };
};

export type CanvasWorkWaiting = {
    id: string;
    runtime: "api" | "external" | string;
    kind?: CanvasWorkWaitingKind | string;
    runId: string;
    callId: string;
    tool: string;
    formId: string;
    formVersion: number;
    taskId?: string;
    batchId?: string;
    status: string;
    canResume: boolean;
    resumeEpoch?: number;
    resume?: CanvasWorkWaitingResume;
    updatedAt?: string;
};

type CanvasWorkCheckpoint = {
    version: number;
    hash: string;
    canvasRevision: number;
    objects?: Array<{ id: string; type: string; status?: string; taskId?: string; version: string }>;
    decisions?: Array<{ intentId: string; approvalId: string; tool: string; stage: string; decision: string; state: string; revision: number; node?: string; taskId?: string; current: boolean; actionKey?: string }>;
    pendingTodos?: Array<{ id: string; title: string; state: string; tool: string; stage: string; depends?: string[]; nodeId?: string; intentId?: string; product?: string; taskId?: string; stepVersion?: number }>;
    unansweredForms?: Array<{ id: string; version: number; state: string; fields?: string[]; expires: string }>;
    taskIds?: Array<{ taskId: string; intentId?: string; nodeId?: string; state?: string; decision?: string; stage?: string; current: boolean }>;
    waitingCalls?: Array<{ id: string; runtime: string; callId: string; formId: string; formVersion: number; status: string }>;
    confirmed?: Array<{ intentId: string; approvalId: string; actor?: string; decision: string; reason?: string; decidedAt?: string }>;
};

export type CanvasAgentWork = {
    version: number;
    agentState?: Record<string, unknown>;
    steps?: Array<{ stepVersion?: number; id: string; title: string; stage?: string; tool?: string; state: string; depends?: string[]; inputs?: string[]; nodeId?: string; intentId?: string; product?: string; taskId?: string; acknowledgedAt?: string }>;
    form?: {
        id: string;
        version: number;
        state: string;
        fingerprint?: string;
        fields: Array<{ id: string; label: string; kind: string; options?: string[]; min?: number; max?: number }>;
        expires: string;
        answers?: Record<string, unknown>;
    };
    confirmations?: Array<{ key: string; fingerprint: string; formId: string; state: string; answers?: Record<string, unknown>; reason?: string; at: string }>;
    since?: string;
    facts?: unknown;
    waiting?: CanvasWorkWaiting;
    checkpoint?: CanvasWorkCheckpoint;
};

export type AgentWorkScope = { projectId: string; conversationId: string };

export type CanvasAgentActionDecision = "approved" | "rejected" | "cancelled" | "observe";

export type CanvasAgentRequoteInput = {
    approvalId: string;
    version: number;
    digest: string;
    args: Record<string, unknown>;
    selection: { logicalModelId?: string; channelId?: string; modelKey?: string };
};

export type CanvasAgentActionCard = {
    intent: {
        intentId?: string;
        actionKey?: string;
        stepId?: string;
        stepVersion?: number;
        permissionVersion?: number;
        stage: string;
        tool: string;
        version: number;
        digest: string;
        command: string;
        revision: number;
        policyRevision?: number;
        runtime: string;
        runId: string;
        callId: string;
        projectId: string;
        conversationId: string;
        createdAt?: string;
    };
    approval: { approvalId: string; intentId?: string; state: string; expiresAt: string; decidedAt?: string; actor?: string; reason?: string; source?: string };
    attempt: { attemptId?: string; intentId?: string; stepId?: string; stepVersion?: number; state: string; receipt?: string; updatedAt?: string };
};
