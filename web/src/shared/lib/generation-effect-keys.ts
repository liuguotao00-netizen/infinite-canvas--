import { getActiveUserScope } from "@/shared/lib/user-scope";

/** 生成任务产物物化幂等键（按用户 scope + taskId + outputIndex 隔离）。 */
export function materializeEffectKey(taskId: string, outputIndex: number, scope = getActiveUserScope()) {
    return `materialize:${scope}:${taskId}:${outputIndex}`;
}

/** 画布节点绑定幂等键（按用户 scope + taskId + nodeId + outputIndex 隔离）。 */
export function attachNodeEffectKey(taskId: string, nodeId: string, outputIndex: number, scope = getActiveUserScope()) {
    return `attach-node:${scope}:${taskId}:${nodeId}:${outputIndex}`;
}

/** 对话消息挂载幂等键（按用户 scope + taskId + messageId + outputIndex 隔离）。 */
export function attachMessageEffectKey(taskId: string, messageId: string, outputIndex: number, scope = getActiveUserScope()) {
    return `attach-message:${scope}:${taskId}:${messageId}:${outputIndex}`;
}
