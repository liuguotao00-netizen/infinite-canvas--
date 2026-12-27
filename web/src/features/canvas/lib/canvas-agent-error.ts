import { formatErrorWithRequestId } from "@/shared/lib/error-format";

/** 把 Agent/任务错误净化为可展示中文，过滤 URL、密钥、堆栈等敏感细节，并为系统/配置错误附带错误编号。 */
export function canvasAgentUserErrorMessage(error: unknown, fallback = "Agent 执行失败") {
    const raw =
        error instanceof Error
            ? error.message
            : typeof error === "string"
              ? error
              : error && typeof error === "object" && "message" in error && typeof (error as { message?: unknown }).message === "string"
                ? (error as { message: string }).message
                : "";
    const code = error && typeof error === "object" && "code" in error ? String((error as { code?: unknown }).code || "") : "";
    const message = raw.trim();
    if (code === "agent_budget_exceeded" || /agent_budget_exceeded|本轮 Agent 积分预算不足/.test(`${code} ${message}`)) {
        return "本轮 Agent 积分预算不足，请提高本轮积分上限或减少生成任务后重试。";
    }
    if (code === "step_timeout" || /step_timeout|单步模型调用超时/.test(`${code} ${message}`)) {
        return "单步模型调用超时，请稍后重试或减少上下文长度。";
    }
    if (code === "output_incomplete" || /output_incomplete|输出.*截断|未完整返回/.test(`${code} ${message}`)) {
        return "模型输出未完整返回，请重试或缩短生成长度。";
    }
    if (code === "context_budget_exceeded" || /上下文.*预算|context_budget_exceeded|context_length_exceeded|上下文超限/i.test(`${code} ${message}`)) {
        return "上下文超出模型预算，请压缩历史或新开对话后重试。";
    }
    if (!message) return formatErrorWithRequestId(fallback, error);
    if (/https?:\/\/|authorization|cookie|secret|token|api[_-]?key|stack trace|traceback/i.test(message)) {
        return formatErrorWithRequestId(fallback, error);
    }
    return formatErrorWithRequestId(message.slice(0, 300), error);
}
