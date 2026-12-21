export const QWAPP_ACTION_TYPE = "mfn/canvas-action";
export const QWAPP_RESULT_TYPE = "mfn/canvas-result";
export const QWAPP_READY_TYPE = "mfn/canvas-ready";
export const QWAPP_UNREADY_TYPE = "mfn/canvas-unready";
export const QWAPP_PING_TYPE = "mfn/canvas-ping";
export const QWAPP_PONG_TYPE = "mfn/canvas-pong";

export type QwappCanvasActionMessage = {
    type: typeof QWAPP_ACTION_TYPE;
    requestId: string;
    token: string;
    name: string;
    arguments: Record<string, unknown>;
};

export type QwappCanvasResultMessage = {
    type: typeof QWAPP_RESULT_TYPE;
    requestId: string;
    token: string;
    ok: boolean;
    payload?: Record<string, unknown>;
    error?: string;
};

export type QwappCanvasReadyMessage = {
    type: typeof QWAPP_READY_TYPE;
    projectId: string;
};

export type QwappCanvasUnreadyMessage = {
    type: typeof QWAPP_UNREADY_TYPE;
    projectId?: string;
};

export function normalizeQwappCanvasActionArguments(value: unknown): Record<string, unknown> {
    if (value && typeof value === "object" && !Array.isArray(value)) {
        return value as Record<string, unknown>;
    }
    return {};
}

export function isQwappCanvasActionMessage(value: unknown): value is QwappCanvasActionMessage {
    if (!value || typeof value !== "object") return false;
    const record = value as Record<string, unknown>;
    if (record.type !== QWAPP_ACTION_TYPE || typeof record.requestId !== "string" || typeof record.token !== "string" || !record.token || typeof record.name !== "string") {
        return false;
    }
    const args = record.arguments;
    return args === undefined || (typeof args === "object" && args !== null && !Array.isArray(args));
}
