import { useMemo } from "react";
import { App, Button, Switch } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw } from "lucide-react";

import {
    agentCanvasMemorySettingsQueryKey,
    agentMemoryCandidatesQueryKey,
    fetchCanvasMemorySettings,
    updateCanvasMemorySettings,
    type AgentCanvasMemorySettings,
    type AgentCanvasMemorySettingsPatch,
} from "@/shared/api/agent-memory";
import { queryErrorMessage } from "@/shared/api/client";

type GovernanceToggleKey = "candidateCardsEnabled" | "canvasProfileEnabled" | "crossCanvasRecallEnabled";

const GOVERNANCE_ITEMS: ReadonlyArray<{
    key: GovernanceToggleKey;
    label: string;
    hint: string;
}> = [
    {
        key: "candidateCardsEnabled",
        label: "对话后记忆候选卡",
        hint: "对话结束时自动提炼本画布中的长期偏好与纠正，需勾选确认后才写入记忆",
    },
    {
        key: "canvasProfileEnabled",
        label: "本画布专属偏好档案",
        hint: "开启后新对话自动注入本画布偏好，并允许候选卡将偏好归档至本画布",
    },
    {
        key: "crossCanvasRecallEnabled",
        label: "跨画布历史工作回忆",
        hint: "关闭后严格隔离在当前画布内，不检索也不注入其他画布的历史工作记录",
    },
];

type AgentCanvasMemoryGovernanceProps = {
    userId: string;
    canvasId: string;
    active?: boolean;
};

/**
 * 按画布粒度的 Agent 记忆治理三开关面板（位于 shared 层，零反向依赖具体业务 feature）。
 */
export function AgentCanvasMemoryGovernance({ userId, canvasId, active = true }: AgentCanvasMemoryGovernanceProps) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const queryKey = useMemo(() => agentCanvasMemorySettingsQueryKey(userId, canvasId), [userId, canvasId]);

    const settingsQuery = useQuery({
        queryKey,
        queryFn: ({ signal }) => fetchCanvasMemorySettings(canvasId, signal),
        enabled: Boolean(userId && canvasId) && active,
        retry: false,
    });

    const patchMutation = useMutation({
        mutationFn: (patch: AgentCanvasMemorySettingsPatch) => updateCanvasMemorySettings(patch),
        onMutate: async (patch) => {
            await queryClient.cancelQueries({ queryKey });
            const previous = queryClient.getQueryData<AgentCanvasMemorySettings>(queryKey);
            if (previous) {
                queryClient.setQueryData<AgentCanvasMemorySettings>(queryKey, {
                    ...previous,
                    ...(patch.candidateCardsEnabled !== undefined ? { candidateCardsEnabled: patch.candidateCardsEnabled } : {}),
                    ...(patch.canvasProfileEnabled !== undefined ? { canvasProfileEnabled: patch.canvasProfileEnabled } : {}),
                    ...(patch.crossCanvasRecallEnabled !== undefined ? { crossCanvasRecallEnabled: patch.crossCanvasRecallEnabled } : {}),
                });
            }
            return { previous };
        },
        onSuccess: (next) => {
            queryClient.setQueryData(queryKey, next);
            void queryClient.invalidateQueries({ queryKey: agentMemoryCandidatesQueryKey(userId, canvasId) });
        },
        onError: (error, _patch, ctx) => {
            if (ctx?.previous) {
                queryClient.setQueryData(queryKey, ctx.previous);
            }
            message.error(queryErrorMessage(error, "更新画布记忆策略失败"));
        },
    });

    const settings = settingsQuery.data;

    return (
        <div className="mb-4 rounded-xl border border-zinc-200/80 bg-zinc-50/70 px-3.5 py-2.5 dark:border-zinc-800 dark:bg-zinc-900/50">
            <div className="mb-1.5 flex items-center justify-between gap-2">
                <div>
                    <div className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">本画布记忆治理策略</div>
                    <div className="text-[11px] text-zinc-500 dark:text-zinc-400">仅作用于当前画布，独立于其他画布</div>
                </div>
                {settingsQuery.isError ? (
                    <Button
                        size="small"
                        type="text"
                        icon={<RefreshCw className="size-3" />}
                        onClick={() => void settingsQuery.refetch()}
                    >
                        重试
                    </Button>
                ) : null}
            </div>

            {settingsQuery.isError ? (
                <div className="py-2 text-xs text-zinc-500 dark:text-zinc-400" role="alert">
                    暂时无法读取本画布记忆策略，请稍后重试。
                </div>
            ) : (
                <div className="divide-y divide-zinc-200/70 dark:divide-zinc-800/80">
                    {GOVERNANCE_ITEMS.map((item) => (
                        <div key={item.key} className="flex items-center justify-between gap-4 py-2.5">
                            <div className="min-w-0">
                                <div className="text-xs font-medium text-zinc-800 dark:text-zinc-200">{item.label}</div>
                                <div className="mt-0.5 text-[11px] leading-4 text-zinc-500 dark:text-zinc-400">{item.hint}</div>
                            </div>
                            <Switch
                                size="small"
                                aria-label={item.label}
                                checked={Boolean(settings?.[item.key])}
                                loading={settingsQuery.isLoading}
                                disabled={!settings || patchMutation.isPending}
                                onChange={(checked) =>
                                    patchMutation.mutate({
                                        canvasId,
                                        [item.key]: checked,
                                    })
                                }
                            />
                        </div>
                    ))}
                </div>
            )}
        </div>
    );
}
