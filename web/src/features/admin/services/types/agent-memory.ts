export type AdminAgentMemoryEntry = {
    id: string;
    section: string;
    text: string;
    source?: string;
    originRunId?: string;
};

export type AdminAgentMemoryProfile = {
    scope: string;
    canvasId?: string;
    content: string;
    revision: number;
    updatedAt?: string;
};

export type AdminAgentMemoryDocument = {
    userId: string;
    mode: string;
    revision: number;
    charCount: number;
    capacity: number;
    entries: AdminAgentMemoryEntry[];
    profiles: AdminAgentMemoryProfile[];
    updatedAt?: string;
    pendingCount: number;
};

export type AdminAgentMemoryDocumentList = {
    documents: AdminAgentMemoryDocument[];
    total?: number;
    page?: number;
    pageSize?: number;
};
