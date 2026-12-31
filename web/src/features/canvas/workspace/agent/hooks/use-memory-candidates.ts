import { useCallback, useEffect, useMemo, useRef } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import {
    agentMemoryCandidatesQueryKey,
    decideAgentMemoryCandidates,
    fetchAgentMemoryCandidates,
    type AgentMemoryCandidate,
    type AgentMemoryCandidateConfirmItem,
} from "@/shared/api/agent-memory";

type UseMemoryCandidatesParams = {
    userId?: string;
    projectId: string;
    isDraftProject?: boolean;
    enabled: boolean;
    isRunning: boolean;
};

/**
 * L2 编排层：管理当前画布「对话后记忆候选卡」的数据订阅、Run 结束自动刷新以及确认/忽略用例，
 * 让 L3 UI 表现组件保持完全纯受控与零 API 直连。
 */
export function useMemoryCandidates({
    userId,
    projectId,
    isDraftProject,
    enabled,
    isRunning,
}: UseMemoryCandidatesParams) {
    const queryClient = useQueryClient();
    const canQuery = Boolean(userId && projectId && !isDraftProject && enabled);
    const queryKey = useMemo(
        () => agentMemoryCandidatesQueryKey(userId || "", projectId),
        [userId, projectId],
    );

    const candidatesQuery = useQuery({
        queryKey,
        queryFn: ({ signal }) => fetchAgentMemoryCandidates(projectId, signal),
        enabled: canQuery,
        retry: false,
    });

    // 监听 isRunning 由 true -> false（Run 收尾落定）自动拉取最新提炼出的记忆候选。
    const wasRunningRef = useRef(isRunning);
    useEffect(() => {
        const prev = wasRunningRef.current;
        wasRunningRef.current = isRunning;
        if (prev && !isRunning && canQuery) {
            void queryClient.invalidateQueries({ queryKey });
        }
    }, [canQuery, isRunning, queryClient, queryKey]);

    const decideMutation = useMutation({
        mutationFn: (payload: {
            action: "confirm" | "dismiss";
            items?: AgentMemoryCandidateConfirmItem[];
            ids?: string[];
        }) =>
            decideAgentMemoryCandidates({
                canvasId: projectId,
                ...payload,
            }),
        onSuccess: (resp) => {
            queryClient.setQueryData(queryKey, {
                canvasId: resp.canvasId,
                candidates: resp.candidates,
            });
            if (resp.confirmedGlobal > 0) {
                void queryClient.invalidateQueries({ queryKey: ["agent-memory"] });
            }
            if (resp.confirmedCanvas > 0) {
                void queryClient.invalidateQueries({ queryKey: ["agent-profile"] });
            }
        },
    });

    const confirm = useCallback(
        (items: AgentMemoryCandidateConfirmItem[]) => {
            if (!items.length || decideMutation.isPending) return;
            decideMutation.mutate({ action: "confirm", items });
        },
        [decideMutation],
    );

    const dismiss = useCallback(
        (ids?: string[]) => {
            if (decideMutation.isPending) return;
            decideMutation.mutate({ action: "dismiss", ids });
        },
        [decideMutation],
    );

    const candidates: AgentMemoryCandidate[] = canQuery ? (candidatesQuery.data?.candidates ?? []) : [];
    const rawError = decideMutation.error;
    const error = rawError
        ? (rawError instanceof Error && rawError.message.trim() ? rawError.message.trim() : "保存记忆候选失败")
        : "";

    return {
        candidates,
        busy: decideMutation.isPending,
        error,
        confirm,
        dismiss,
    };
}
