import fs from "node:fs";
import path from "node:path";
import { randomUUID } from "node:crypto";
import { SessionManager, defineTool, parseSessionEntries } from "@earendil-works/pi-coding-agent";
import { Type } from "typebox";
import {
    PROTOCOL_VERSION,
    buildArgumentsErrorIssue,
    combineSignals,
    formatToolResult,
    isAbortError,
    recordToolCallMeta,
} from "./protocol.mjs";
import { isFatalBridgeHttpError } from "./bridge-client.mjs";
import { validateToolArguments } from "./schema-validator.mjs";

// 沿当前叶子的 parentId 链提取活跃路径，并跳过最新 compaction 节点及其之前的已压缩历史，
// 仅对活跃路径上尚未收到 toolResult 的工具调用执行恢复回放。
export function extractActivePendingToolCalls(entries) {
    if (!Array.isArray(entries) || entries.length <= 1) return [];
    const byId = new Map();
    for (const row of entries.slice(1)) {
        if (row?.id) byId.set(row.id, row);
    }
    const leaf = entries[entries.length - 1];
    if (!leaf?.id) return [];

    const activePath = [];
    const visited = new Set();
    let cursor = leaf;
    while (cursor && cursor.id && !visited.has(cursor.id)) {
        visited.add(cursor.id);
        activePath.push(cursor);
        cursor = cursor.parentId ? byId.get(cursor.parentId) : null;
    }
    activePath.reverse();

    let lastCompactionIdx = -1;
    for (let i = activePath.length - 1; i >= 0; i -= 1) {
        if (activePath[i]?.type === "compaction") {
            lastCompactionIdx = i;
            break;
        }
    }
    const effectivePath = lastCompactionIdx >= 0 ? activePath.slice(lastCompactionIdx + 1) : activePath;

    const answeredToolCalls = new Set();
    for (const row of effectivePath) {
        if (row?.type === "message" && row.message?.role === "toolResult" && row.message.toolCallId) {
            answeredToolCalls.add(String(row.message.toolCallId));
        }
    }
    const pendingParts = [];
    for (const row of effectivePath) {
        if (row?.type !== "message" || row.message?.role !== "assistant" || !Array.isArray(row.message.content)) continue;
        for (const part of row.message.content) {
            if (part?.type === "toolCall" && part.id && !answeredToolCalls.has(String(part.id))) {
                pendingParts.push(part);
            }
        }
    }
    return pendingParts;
}

// 进程重启恢复未答工具调用：按原 callId 回放校验/执行回执（服务端幂等），不重跑原始提示也不重复副作用。
async function resolveRestoredPendingToolCall({
    part,
    runId,
    restoredToolDefinitions,
    toolCallMeta,
    runAbortController,
    forward,
    reportValidationFailure,
}) {
    const name = String(part?.name || "").trim();
    const callId = String(part?.id || "");
    const params = part?.arguments && typeof part.arguments === "object" && !Array.isArray(part.arguments) ? part.arguments : {};
    const errorKind = typeof part?.argumentsErrorKind === "string" ? part.argumentsErrorKind.trim() : "";
    const meta = errorKind ? recordToolCallMeta(toolCallMeta, callId, name, errorKind, part.argumentsDigest) : null;
    const toolDefinition = restoredToolDefinitions.get(name) || { name, parameters: { type: "object", properties: {} } };

    let payload;
    let fallbackError = false;
    if (meta?.argumentsError) {
        payload = await reportValidationFailure(toolDefinition, callId, {}, [buildArgumentsErrorIssue(meta.argumentsError)], meta, runAbortController.signal);
        fallbackError = true;
    } else {
        const issues = validateToolArguments(toolDefinition, params);
        if (issues.length > 0) {
            payload = await reportValidationFailure(toolDefinition, callId, params, issues, null, runAbortController.signal);
            fallbackError = true;
        } else {
            try {
                payload = await forward("/tool", {
                    protocolVersion: PROTOCOL_VERSION,
                    runId,
                    callId,
                    name,
                    arguments: params ?? {},
                }, runAbortController.signal);
            } catch (error) {
                if (isAbortError(error, runAbortController.signal) || isFatalBridgeHttpError(error)) throw error;
                const message = error instanceof Error ? error.message : String(error);
                const details = { ok: false, code: "tool_error", message, retryable: false, requiredAction: "review", callId };
                payload = { content: [{ type: "text", text: JSON.stringify(details) }], details, isError: true };
                fallbackError = true;
            }
        }
    }

    const response = formatToolResult(payload, fallbackError);
    return {
        terminate: Boolean(response.terminate),
        message: {
            role: "toolResult",
            toolCallId: callId,
            toolName: name,
            content: response.content,
            details: response.details,
            isError: response.isError,
            durationMs: 0,
            timestamp: Date.now(),
        },
    };
}

// 打开新会话或严格校验并恢复既有 JSONL 快照，必要时补齐崩溃前未答工具调用回执。
export async function openOrRestoreSession({
    cwd,
    sessionDir,
    request,
    runId,
    toolCallMeta,
    runAbortController,
    forward,
    reportValidationFailure,
}) {
    const restoreJsonl = typeof request.sessionJsonl === "string" ? request.sessionJsonl.trim() : "";
    if (!restoreJsonl) {
        return {
            sessionManager: SessionManager.create(cwd, sessionDir),
            recoveredPendingToolCalls: 0,
            recoveredPendingTerminate: false,
        };
    }

    const restoredToolDefinitions = new Map((request.tools || []).map((tool) => [String(tool?.name || "").trim(), tool]));
    let recoveredPendingToolCalls = 0;
    let recoveredPendingTerminate = false;
    const restoreFile = path.join(sessionDir, "restore-session.jsonl");
    let entries;
    let header;
    let ids;
    // 缩小“快照损坏”捕获范围：仅包裹本地 JSONL 语法与 parentId 树拓扑校验，绝不吞掉恢复期的网络 AbortError 或 BridgeHttpError。
    try {
        entries = parseSessionEntries(restoreJsonl);
        // Pi 的宽松解析器会跳过坏行，不能把截断快照当成可恢复会话。
        const rows = restoreJsonl.split(/\r?\n/).map((line) => JSON.parse(line));
        header = rows[0];
        if (header?.type !== "session" || header.version !== 3 || !header.id || rows.length !== entries.length) {
            throw new Error("无效的会话头或记录数");
        }
        ids = new Set();
        for (const row of rows.slice(1)) {
            if (!row?.id || !row.type || row.type === "session" || ids.has(row.id) || (row.parentId !== null && !ids.has(row.parentId)) || (row.type === "message" && !row.message?.role)) {
                throw new Error("会话记录损坏");
            }
            ids.add(row.id);
        }
    } catch (error) {
        throw new Error("Pi 会话快照损坏，已拒绝恢复，请新建会话", { cause: error });
    }

    const pendingParts = extractActivePendingToolCalls(entries);
    if (pendingParts.length > 0) {
        let parentId = entries[entries.length - 1]?.id || null;
        for (const part of pendingParts) {
            const resolved = await resolveRestoredPendingToolCall({
                part,
                runId,
                restoredToolDefinitions,
                toolCallMeta,
                runAbortController,
                forward,
                reportValidationFailure,
            });
            const entry = {
                type: "message",
                id: randomUUID(),
                parentId,
                timestamp: new Date().toISOString(),
                message: resolved.message,
            };
            entries.push(entry);
            ids.add(entry.id);
            parentId = entry.id;
            recoveredPendingToolCalls += 1;
            if (resolved.terminate) {
                recoveredPendingTerminate = true;
                break;
            }
        }
    }

    try {
        fs.writeFileSync(restoreFile, entries.map((entry) => JSON.stringify(entry)).join("\n") + "\n", { mode: 0o600 });
        const sessionManager = SessionManager.open(restoreFile, sessionDir, cwd);
        if (sessionManager.getSessionId() !== header.id) throw new Error("Pi 恢复会话标识不匹配");
        return { sessionManager, recoveredPendingToolCalls, recoveredPendingTerminate };
    } catch (error) {
        throw new Error("Pi 会话快照损坏，已拒绝恢复，请新建会话", { cause: error });
    }
}

// 进程恢复后从未答工具调用重建坏参数元数据（写入有界 toolCallMeta）。
export function rebuildToolCallMetaFromSession(session, toolCallMeta) {
    for (const message of session.messages || []) {
        if (message?.role !== "assistant" || !Array.isArray(message.content)) continue;
        for (const part of message.content) {
            if (part?.type !== "toolCall" || !part.id || !part.argumentsErrorKind) continue;
            recordToolCallMeta(toolCallMeta, part.id, part.name, part.argumentsErrorKind, part.argumentsDigest);
        }
    }
}

// 提取当前会话最新 assistant 消息条目 ID，用于精准界定同一 assistant turn 内的工具调用批次。
function latestAssistantTurnKey(ctx) {
    try {
        const entries = ctx?.sessionManager?.getEntries?.();
        if (!Array.isArray(entries)) return "";
        for (let i = entries.length - 1; i >= 0; i -= 1) {
            const row = entries[i];
            if (row?.type === "message" && row.message?.role === "assistant" && row.id) {
                return String(row.id);
            }
        }
    } catch {
        // 忽略上下文读取异常，回退默认空键
    }
    return "";
}

// 注册自定义顺序工具：先校验坏参数元数据与 TypeBox Schema，再透传 Go Bridge /tool。
// 混合批次停驻保护：Pi SDK 的 shouldTerminateToolBatch 要求同批所有工具结果均为 terminate === true 才会停止循环；
// 若同一 assistant turn 内任一工具已返回 terminate: true（登记了 waiting_media / waiting_approval / waiting_input），
// 而同批其他并列工具同步返回了错误或普通结果（terminate: false），必须将本批全部结果原地对齐为 terminate: true，
// 确保整批并列工具执行完毕后立即安全 settled 退出停驻，绝不在后台仍有挂起等待时抢跑下一轮 /model 步。
export function createCustomTools({ tools, runId, toolCallMeta, runAbortController, forward, reportValidationFailure }) {
    let currentTurnKey = null;
    let batchResults = [];
    let batchHasTerminate = false;

    const finalizeBatchResult = (turnKey, res) => {
        if (turnKey !== "" && turnKey !== currentTurnKey) {
            currentTurnKey = turnKey;
            batchResults = [];
            batchHasTerminate = false;
        }
        batchResults.push(res);
        if (res.terminate === true) {
            batchHasTerminate = true;
        }
        if (batchHasTerminate) {
            for (const item of batchResults) {
                item.terminate = true;
            }
        }
        return res;
    };

    return (tools || []).map((tool) =>
        defineTool({
            name: tool.name,
            label: tool.name,
            description: tool.description || "",
            // 使用宽松入参让 SDK 不先于 Bridge 拒绝；由本地 TypeBox Schema 校验后回报 tool_validation_failed。
            parameters: Type.Unsafe({ type: "object", additionalProperties: true }),
            executionMode: "sequential",
            execute: async (toolCallId, params, signal, _onUpdate, ctx) => {
                const activeSignal = combineSignals(signal, runAbortController.signal);
                if (activeSignal?.aborted) throw new DOMException("工具执行已取消", "AbortError");
                const turnKey = latestAssistantTurnKey(ctx);
                const meta = toolCallMeta.get(toolCallId);
                if (meta?.argumentsError) {
                    const issue = buildArgumentsErrorIssue(meta.argumentsError);
                    const payload = await reportValidationFailure(tool, toolCallId, {}, [issue], meta, activeSignal);
                    return finalizeBatchResult(turnKey, formatToolResult(payload, true));
                }
                const issues = validateToolArguments(tool, params);
                if (issues.length > 0) {
                    const payload = await reportValidationFailure(tool, toolCallId, params, issues, meta, activeSignal);
                    return finalizeBatchResult(turnKey, formatToolResult(payload, true));
                }
                const payload = await forward("/tool", {
                    protocolVersion: PROTOCOL_VERSION,
                    runId,
                    callId: toolCallId,
                    name: tool.name,
                    arguments: params ?? {},
                }, activeSignal);
                return finalizeBatchResult(turnKey, formatToolResult(payload, false));
            },
        }),
    );
}
