import { describe, expect, it } from "vitest";
import { canvasAgentUserErrorMessage } from "./canvas-agent-error";

describe("canvasAgentUserErrorMessage", () => {
    it("保留服务端事件对象 { code, message } 中的业务错误提示", () => {
        expect(canvasAgentUserErrorMessage({ code: "model_step_error", message: "模型价格未配置" })).toBe("模型价格未配置");
        expect(canvasAgentUserErrorMessage({ code: "model_step_error", message: "" }, "默认失败")).toBe("默认失败");
    });

    it("为携带 requestId 的系统/配置类错误自动附带错误编号，用户可处理错误不冗余拼接", () => {
        expect(
            canvasAgentUserErrorMessage({
                message: "当前模型暂不可用，请联系管理员处理",
                status: 400,
                reason: "model_price_not_configured",
                requestId: "req-9f8a",
            }),
        ).toBe("当前模型暂不可用，请联系管理员处理（错误编号：req-9f8a）");
        expect(
            canvasAgentUserErrorMessage({
                message: "积分不足",
                status: 402,
                reason: "insufficient_pool_credits",
                requestId: "req-1111",
            }),
        ).toBe("积分不足");
    });

    it("兼容 Error 与 string 并继续过滤敏感细节和映射已知错误码", () => {
        expect(canvasAgentUserErrorMessage(new Error("积分不足"))).toBe("积分不足");
        expect(canvasAgentUserErrorMessage("上游限流")).toBe("上游限流");
        expect(canvasAgentUserErrorMessage({ code: "model_step_error", message: "failed https://secret.internal token=abc" })).toBe("Agent 执行失败");
        expect(canvasAgentUserErrorMessage({ code: "agent_budget_exceeded", message: "exceeded" })).toContain("本轮 Agent 积分预算不足");
    });
});
