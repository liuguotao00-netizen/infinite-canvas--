import { apiDelete, apiGet, apiPatch, apiPost } from "@/shared/api/client";
import type {
    BridgeDevice,
    BridgeJob,
    BridgePairingPreview,
    BridgeReleaseManifest,
} from "../lib/types";

/**
 * Bridge 模块唯一 HTTP 请求层：
 * 统一经 `@/shared/api/client` 访问 `/api/bridge/*`（Cookie 会话 + 401 single-flight + 顶层 reason）。
 */

export function getBridgeLatestRelease(signal?: AbortSignal) {
    return apiGet<BridgeReleaseManifest>("/api/bridge/releases/latest", undefined, signal);
}

export function listBridgeDevices(signal?: AbortSignal) {
    return apiGet<{ devices: BridgeDevice[] }>("/api/bridge/devices", undefined, signal);
}

export function updateBridgeDevice(
    id: string,
    input: {
        paused?: boolean;
    },
) {
    return apiPatch<BridgeDevice>(`/api/bridge/devices/${encodeURIComponent(id)}`, input);
}

export function revokeBridgeDevice(id: string) {
    return apiDelete<{ revoked: boolean }>(`/api/bridge/devices/${encodeURIComponent(id)}`);
}

export function listBridgeJobs(params?: { deviceId?: string; limit?: number }, signal?: AbortSignal) {
    return apiGet<{ jobs: BridgeJob[] }>("/api/bridge/jobs", params, signal);
}

export function createBridgeJob(input: {
    deviceId: string;
    command: string;
    arguments: Record<string, unknown>;
    timeoutSec?: number;
    summary?: string;
}) {
    return apiPost<BridgeJob>("/api/bridge/jobs", input);
}

export function cancelBridgeJob(id: string, reason = "user_cancelled") {
    return apiPost<BridgeJob>(`/api/bridge/jobs/${encodeURIComponent(id)}/cancel`, { reason });
}

export function reconcileBridgeJob(
    id: string,
    input: { outcome: "succeeded" | "failed" | "cancelled"; note: string },
) {
    return apiPost<BridgeJob>(`/api/bridge/jobs/${encodeURIComponent(id)}/reconcile`, input);
}

export function previewBridgePairing(token: string, signal?: AbortSignal) {
    return apiGet<BridgePairingPreview>("/api/bridge/device-authorizations/preview", { token }, signal);
}

export function decideBridgePairing(input: {
    token: string;
    decision: "approve" | "deny";
}) {
    return apiPost<BridgePairingPreview>("/api/bridge/device-authorizations/approve", input);
}
