import { useCallback, useEffect, useState, type MutableRefObject } from "react";
import type { QueryClient } from "@tanstack/react-query";

import { acknowledgeAdviceStep, answerAgentWork } from "@/features/canvas/services/api/agent-control";
import type { CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import { canvasWorkQueryKey } from "./assistant-ui-hooks";
import { resolveCanvasInteraction, type CanvasApprovalScope } from "../core/canvas-approval-policy";
import type { CanvasApprovalFacts } from "../core/canvas-approval-commands";
import type { ScopedActionRunner } from "../core/canvas-interaction-scope";

type UseWorkInteractionOptions = {
    account?: string;
    projectId: string;
    conversationId: string;
    scope: CanvasApprovalScope;
    scopeKey: string;
    queryClient: QueryClient;
    runnerRef: MutableRefObject<ScopedActionRunner | null>;
    isCurrentScope: () => boolean;
    readFacts: () => CanvasApprovalFacts;
    reread: () => Promise<void>;
};

function toError(value: unknown, fallback: string) {
    return value instanceof Error ? value : new Error(fallback);
}

/**
 * 工作流表单回答与建议确认子 Hook：
 * 通过共享 `ScopedActionRunner` 统一防重入与防切换画布/会话串写。
 */
export function useWorkInteraction(options: UseWorkInteractionOptions) {
    const {
        account,
        projectId,
        conversationId,
        scope,
        scopeKey,
        queryClient,
        runnerRef,
        isCurrentScope,
        readFacts,
        reread,
    } = options;

    const [answerPending, setAnswerPending] = useState(false);
    const [answerError, setAnswerError] = useState<Error | null>(null);
    const [acknowledgePending, setAcknowledgePending] = useState(false);
    const [acknowledgeError, setAcknowledgeError] = useState<Error | null>(null);

    useEffect(() => {
        setAnswerError(null);
        setAcknowledgeError(null);
    }, [scopeKey]);

    // 服务端已提交的版本不能被提交前发起的轮询或读副本的旧响应降级。
    const publishWork = useCallback(async (next: CanvasAgentWork) => {
        if (!isCurrentScope()) return;
        const key = canvasWorkQueryKey(account, projectId, conversationId);
        await queryClient.cancelQueries({ queryKey: key });
        if (!isCurrentScope()) return;
        queryClient.setQueryData<CanvasAgentWork>(key, (old) => (old && old.version > next.version ? old : next));
        void reread();
    }, [account, projectId, conversationId, isCurrentScope, queryClient, reread]);

    const submitAnswers = useCallback(async (input: { reject?: boolean; answers?: Record<string, unknown>; reason?: string }) => {
        const runner = runnerRef.current;
        if (!runner || runner.isDisposed()) throw new Error("当前会话未就绪或已切换，请稍后重试");
        if (runner.isInFlight("answer")) throw new Error("表单正在提交，请稍候");
        const facts = readFacts();
        if (!scope.account || facts.account !== scope.account) throw new Error("账号已切换，请重新确认");
        if (!facts.work?.form) throw new Error("当前没有待回答表单");
        const currentForm = facts.work.form;
        const currentWaiting = facts.work.waiting;
        const freshResolution = resolveCanvasInteraction({
            scope,
            work: facts.work,
            actions: facts.actions,
            run: facts.run,
            now: Date.now(),
        });
        if (!freshResolution.canAnswerForm) throw new Error("表单已回答或已失效，请刷新");
        if (!currentWaiting || currentWaiting.status !== "waiting" || currentWaiting.kind === "approval") {
            throw new Error("等待调用不在可回答状态，请刷新");
        }
        setAnswerPending(true);
        setAnswerError(null);
        try {
            await runner.run("answer", async ({ isCurrent }) => {
                const next = await answerAgentWork({
                    projectId,
                    conversationId,
                    version: facts.work!.version,
                    waitingCallId: currentWaiting.id,
                    formId: currentForm.id,
                    formVersion: currentForm.version,
                    reject: Boolean(input.reject),
                    answers: input.answers || {},
                    ...(input.reject ? { reason: input.reason || "用户拒绝回答表单" } : {}),
                });
                if (isCurrent()) await publishWork(next);
            });
        } catch (error) {
            const nextError = toError(error, "提交回答失败");
            if (isCurrentScope()) setAnswerError(nextError);
            throw nextError;
        } finally {
            setAnswerPending(false);
        }
    }, [runnerRef, readFacts, scope, projectId, conversationId, publishWork, isCurrentScope]);

    const acknowledge = useCallback(async (stepId: string) => {
        const runner = runnerRef.current;
        if (!runner || runner.isDisposed() || runner.isInFlight("acknowledge")) return;
        const facts = readFacts();
        if (!scope.account || facts.account !== scope.account) throw new Error("账号已切换，请重新确认");
        if (!facts.work) throw new Error("执行进度尚未就绪");
        setAcknowledgePending(true);
        setAcknowledgeError(null);
        try {
            await runner.run("acknowledge", async ({ isCurrent }) => {
                const next = await acknowledgeAdviceStep({
                    projectId,
                    conversationId,
                    version: facts.work!.version,
                    stepId,
                });
                if (isCurrent()) await publishWork(next);
            });
        } catch (error) {
            const nextError = toError(error, "确认建议失败");
            if (isCurrentScope()) setAcknowledgeError(nextError);
            throw nextError;
        } finally {
            setAcknowledgePending(false);
        }
    }, [runnerRef, readFacts, scope, projectId, conversationId, publishWork, isCurrentScope]);

    return {
        submitAnswers,
        answerPending,
        answerError,
        acknowledge,
        acknowledgePending,
        acknowledgeError,
    };
}
