import { useEffect, useMemo, useState } from "react";
import { Alert, App, Button, Input } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { RefreshCw, RotateCcw, Save } from "lucide-react";

import {
    agentProfileQueryKey,
    fetchAgentProfile,
    saveAgentProfile,
    type AgentProfileLayer,
    type AgentProfileScope,
    type AgentProfileView,
} from "@/shared/api/agent-profile";
import { ApiError, queryErrorMessage } from "@/shared/api/client";

const CONTENT_LIMIT = 12000;

function layerOf(view: AgentProfileView | undefined, scope: AgentProfileScope, canvasId?: string): AgentProfileLayer {
    return (
        view?.layers.find((layer) => layer.scope === scope && (scope === "user" || layer.canvasId === canvasId)) || {
            scope,
            canvasId: scope === "canvas" ? canvasId : undefined,
            content: "",
            revision: 0,
        }
    );
}

export function AgentProfileEditor({
    userId,
    canvasId,
    scope,
    title,
    description,
    active = true,
}: {
    userId: string;
    canvasId?: string;
    scope: AgentProfileScope;
    title: string;
    description?: string;
    active?: boolean;
}) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const queryKey = useMemo(() => agentProfileQueryKey(userId, canvasId), [userId, canvasId]);
    const targetKey = `${userId}:${scope}:${canvasId || ""}`;
    const [draft, setDraft] = useState("");
    const [syncedTargetKey, setSyncedTargetKey] = useState(targetKey);
    const [syncedContent, setSyncedContent] = useState("");
    const [syncedRevision, setSyncedRevision] = useState<number | null>(null);
    const [saveError, setSaveError] = useState("");
    const query = useQuery({
        queryKey,
        queryFn: ({ signal }) => fetchAgentProfile({ canvasId }, signal),
        enabled: Boolean(userId) && active,
        retry: false,
    });
    const layer = layerOf(query.data, scope, canvasId);
    const savedContent = layer.content || "";
    const hasUnsavedDraft = syncedTargetKey === targetKey && draft !== syncedContent;

    useEffect(() => {
        if (!query.data || hasUnsavedDraft) return;
        setSyncedTargetKey(targetKey);
        setSyncedContent(savedContent);
        setSyncedRevision(layer.revision);
        setDraft(savedContent);
        setSaveError("");
    }, [hasUnsavedDraft, layer.revision, query.data, savedContent, targetKey]);

    const dirty = draft.trim() !== savedContent.trim();
    const mutation = useMutation({
        mutationFn: async () => {
            const next = await saveAgentProfile({
                scope,
                canvasId: scope === "canvas" ? canvasId : undefined,
                content: draft.trim(),
                expectedRevision: syncedRevision ?? layer.revision,
            });
            const savedLayer = layerOf(next, scope, canvasId);
            if (savedLayer.content !== draft.trim()) {
                throw new Error("服务端返回的长期偏好与本次保存内容不一致，请重新读取后核对");
            }
            return next;
        },
        onSuccess: (next) => {
            queryClient.setQueryData(queryKey, next);
            const savedLayer = layerOf(next, scope, canvasId);
            const nextContent = savedLayer.content || "";
            setSyncedTargetKey(targetKey);
            setSyncedContent(nextContent);
            setSyncedRevision(savedLayer.revision);
            setDraft(nextContent);
            setSaveError("");
            message.success(scope === "canvas" ? "画布长期偏好已保存" : "长期偏好已保存");
        },
        onError: (error) => {
            const text =
                error instanceof ApiError && error.status === 409
                    ? "长期偏好已被其他操作修改，请刷新后重新编辑"
                    : queryErrorMessage(error, "保存长期偏好失败");
            setSaveError(text);
            message.error(text);
        },
    });

    const refresh = async () => {
        const result = await query.refetch();
        if (result.isSuccess) {
            const refreshedLayer = layerOf(result.data, scope, canvasId);
            const nextContent = refreshedLayer.content || "";
            setSyncedTargetKey(targetKey);
            setSyncedContent(nextContent);
            setSyncedRevision(refreshedLayer.revision);
            setDraft(nextContent);
            setSaveError("");
        }
    };

    if (query.isPending) {
        return <div className="py-3 text-xs text-zinc-500">正在读取长期偏好…</div>;
    }
    if (query.isError) {
        return (
            <Alert
                type="error"
                showIcon
                title="读取长期偏好失败"
                description={queryErrorMessage(query.error, "读取长期偏好失败")}
                action={
                    <Button size="small" onClick={() => void refresh()}>
                        重试
                    </Button>
                }
            />
        );
    }

    return (
        <section>
            <div className="mb-2 flex items-center justify-between px-1">
                <span className="text-xs font-medium text-zinc-500 dark:text-zinc-400">{title}</span>
                <span className="font-mono text-[11px] tabular-nums text-zinc-400 dark:text-zinc-500">
                    {draft.length} / {CONTENT_LIMIT}
                </span>
            </div>

            <div className="space-y-3 rounded-xl border border-zinc-200/75 bg-zinc-50/55 p-4 dark:border-zinc-800/80 dark:bg-zinc-900/45">
                <p className="m-0 text-xs leading-5 text-zinc-500 dark:text-zinc-400">
                    {description || "写下长期稳定的创作风格与回答习惯；画布级偏好可按项目单独覆盖。"}
                </p>
                {saveError ? <Alert type="error" showIcon title={saveError} /> : null}
                <Input.TextArea
                    aria-label={title}
                    rows={7}
                    maxLength={CONTENT_LIMIT}
                    value={draft}
                    placeholder={
                        scope === "canvas"
                            ? "例如：这个画布默认使用 16:9 横版构图和冷色调。"
                            : "例如：回答先给结论，生图偏好简洁冷色电影感与自然光影。"
                    }
                    onChange={(event) => {
                        setDraft(event.target.value);
                        setSaveError("");
                    }}
                    className="!rounded-lg !bg-white dark:!bg-zinc-950"
                />
                <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
                    <span className="font-mono text-xs text-zinc-400 dark:text-zinc-500">
                        版本 {layer.revision || "未保存"}
                    </span>
                    <div className="flex flex-wrap items-center gap-2">
                        <button
                            type="button"
                            disabled={query.isFetching || mutation.isPending}
                            onClick={() => void refresh()}
                            className="inline-flex h-8 items-center gap-1.5 rounded-lg px-2.5 text-xs font-medium !text-zinc-500 transition-colors hover:!bg-zinc-200/60 hover:!text-zinc-950 disabled:opacity-40 dark:!text-zinc-400 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-100"
                        >
                            <RefreshCw className={`size-3.5 ${query.isFetching ? "animate-spin" : ""}`} />
                            <span>刷新</span>
                        </button>
                        {dirty || hasUnsavedDraft ? (
                            <button
                                type="button"
                                disabled={mutation.isPending}
                                onClick={() => {
                                    setSyncedTargetKey(targetKey);
                                    setSyncedContent(savedContent);
                                    setSyncedRevision(layer.revision);
                                    setDraft(savedContent);
                                    setSaveError("");
                                }}
                                className="inline-flex h-8 items-center gap-1.5 rounded-lg border border-zinc-200 !bg-white px-3 text-xs font-medium !text-zinc-700 transition-colors hover:border-zinc-300 hover:!text-zinc-950 disabled:opacity-40 dark:border-zinc-800 dark:!bg-zinc-900 dark:!text-zinc-300"
                            >
                                <RotateCcw className="size-3.5" />
                                <span>撤销改动</span>
                            </button>
                        ) : null}
                        <button
                            type="button"
                            disabled={!dirty || mutation.isPending}
                            onClick={() => mutation.mutate()}
                            className="inline-flex h-8 items-center gap-1.5 rounded-lg !bg-zinc-950 px-3.5 text-xs font-medium !text-white transition-colors hover:!bg-zinc-800 disabled:cursor-not-allowed disabled:!bg-zinc-200 disabled:!text-zinc-400 dark:!bg-zinc-50 dark:!text-zinc-950 dark:hover:!bg-zinc-200 dark:disabled:!bg-zinc-800 dark:disabled:!text-zinc-500"
                        >
                            <Save className="size-3.5" />
                            <span>{mutation.isPending ? "保存中…" : "保存偏好"}</span>
                        </button>
                    </div>
                </div>
            </div>
        </section>
    );
}
