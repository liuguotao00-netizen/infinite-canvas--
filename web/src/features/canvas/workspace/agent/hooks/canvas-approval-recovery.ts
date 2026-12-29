import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { getCanvasAgentRun, type AgentRunSnapshot } from "@/features/canvas/services/api/agent-run";
import type { CanvasAgentToolEvent, CanvasAssistantMessage } from "@/shared/types/canvas";
import { CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION } from "@/shared/types/canvas-agent";
import type { CanvasWorkWaiting } from "@/features/canvas/types/canvas-agent-work";
import { isTrustedApiApprovalProjection, type CanvasApprovalRunProjection, type CanvasApprovalScope } from "../core/canvas-approval-policy";
import { applyServerRunSnapshot, createServerRunMessageState } from "../core/server-events";

type RecoveryResult = {
    key: string;
    projection: CanvasApprovalRunProjection;
    recoveredTool?: CanvasAgentToolEvent;
};

function unavailable(runId: string, unavailableReason: string): CanvasApprovalRunProjection {
    return { runId, toolEvents: [], unavailableReason };
}

/** 在归约去重前检查原始调用唯一性。快照只提供事实，不能推进消息游标。 */
function recover(key: string, snapshot: AgentRunSnapshot, waiting: CanvasWorkWaiting, scope: CanvasApprovalScope): RecoveryResult {
    const reject = (reason: string) => ({ key, projection: unavailable(waiting.runId, reason) });
    if (snapshot.id !== waiting.runId || snapshot.projectId !== scope.projectId || snapshot.conversationId !== scope.conversationId) {
        return reject("原 Run 归属与当前会话不一致，无法确认审批");
    }
    if (["completed", "failed", "cancelled"].includes(snapshot.status)) {
        return { key, projection: { ...unavailable(waiting.runId, "原 Run 已结束，该审批不再可操作"), terminal: true } };
    }
    const raw = snapshot.projection;
    if (snapshot.status !== "waiting_approval" || raw?.version !== CANVAS_AGENT_SNAPSHOT_PROJECTION_VERSION
        || !Number.isSafeInteger(snapshot.latestEventSeq) || snapshot.latestEventSeq < 1 || raw.eventWatermark !== snapshot.latestEventSeq
        || !Array.isArray(raw.contextUsage) || !Array.isArray(raw.tools) || raw.tools.filter((entry) => entry.payload.callId === waiting.callId).length !== 1) {
        return reject("审批快照不完整或存在重复调用，请重新同步");
    }
    const state = applyServerRunSnapshot(createServerRunMessageState({ runId: snapshot.id }), snapshot);
    const projection = { runId: snapshot.id, projectId: snapshot.projectId, conversationId: snapshot.conversationId, waitingCall: state.waitingCall, toolEvents: state.toolEvents };
    if (!isTrustedApiApprovalProjection(projection, waiting, scope)) return reject("等待阶段与审批快照不一致，请重新同步");
    return { key, projection, recoveredTool: state.toolEvents.find((event) => event.id === waiting.callId) };
}

/** 仅恢复当前等待阶段；本地多宿主没有唯一可寻址的 Part，即使服务器返回单一工具也不能批准。 */
export function useCanvasApprovalRecovery(input: {
    account?: string;
    projectId: string;
    conversationId: string;
    enabled: boolean;
    messages: readonly CanvasAssistantMessage[];
    waiting?: CanvasWorkWaiting;
}) {
    const { account, projectId, conversationId, enabled, messages, waiting } = input;
    const scope = useMemo<CanvasApprovalScope>(() => ({ account, projectId, conversationId, runtime: "api" }), [account, projectId, conversationId]);
    const local = useMemo<CanvasApprovalRunProjection | null | undefined>(() => {
        if (!enabled || !account || waiting?.runtime !== "api" || waiting.kind !== "approval" || waiting.status !== "waiting" || !waiting.runId) return null;
        const hosts = messages.filter((message) => message.role === "assistant" && message.runId === waiting.runId);
        const exact = hosts.filter((message) => message.toolEvents?.some((event) => event.id === waiting.callId));
        const candidates = exact.length ? exact : hosts;
        const host = candidates[0];
        if (candidates.length > 1 || (host && (!host.id || messages.filter((message) => message.id === host.id).length !== 1
            || (host.toolEvents?.filter((event) => event.id === waiting.callId).length ?? 0) > 1))) {
            return unavailable(waiting.runId, "当前审批存在多个工具宿主，请重新同步");
        }
        if (host?.status !== "waiting" || host.protocolIssues?.length) return undefined;
        const projection = { runId: waiting.runId, waitingCall: host.waitingCall, toolEvents: host.toolEvents ?? [] };
        return isTrustedApiApprovalProjection(projection, waiting, scope) ? projection : undefined;
    }, [enabled, account, waiting, messages, scope]);
    const [nonce, setNonce] = useState(0);
    const [result, setResult] = useState<RecoveryResult | null>(null);
    const key = local === undefined && waiting ? JSON.stringify([scope, waiting.runId, waiting.callId, waiting.tool, waiting.id, waiting.formId, waiting.formVersion, nonce]) : "";
    const current = useRef(waiting);
    current.current = waiting;
    useEffect(() => {
        const stage = current.current;
        if (!key || !stage) { setResult(null); return; }
        let cancelled = false;
        const controller = new AbortController();
        void Promise.resolve(getCanvasAgentRun(stage.runId, controller.signal)).then((snapshot) => {
            if (cancelled || controller.signal.aborted) return;
            if (!snapshot) throw new Error("Run 快照无效，请重新同步");
            setResult(recover(key, snapshot, stage, scope));
        }).catch((error: unknown) => {
            if (cancelled || controller.signal.aborted) return;
            setResult({ key, projection: unavailable(stage.runId, error instanceof Error ? error.message : "读取审批快照失败，请重新同步") });
        });
        return () => {
            cancelled = true;
            controller.abort(new DOMException("审批快照恢复已取消", "AbortError"));
        };
    }, [key, scope]);
    const resync = useCallback(() => setNonce((value) => value + 1), []);
    const restored = result?.key === key ? result : undefined;
    const projection = local ?? restored?.projection;
    return { runProjections: projection ? [projection] : [], recoveredTool: restored?.recoveredTool, resync };
}
