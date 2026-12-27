import { useEffect, useMemo, useState } from "react";
import { Alert, App, Button, Input, Space, Typography } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Save } from "lucide-react";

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
    return view?.layers.find((layer) => layer.scope === scope && (scope === "user" || layer.canvasId === canvasId)) || {
        scope, canvasId: scope === "canvas" ? canvasId : undefined, content: "", revision: 0,
    };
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

    // 仅在草稿未产生本地修改（!hasUnsavedDraft）或切换目标作用域时同步服务端内容，防止后台 refetch 覆写草稿。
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
            const text = error instanceof ApiError && error.status === 409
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

    if (query.isPending) return <div className="text-xs text-zinc-500">正在读取长期偏好…</div>;
    if (query.isError) return <Alert type="error" showIcon title="读取长期偏好失败" description={queryErrorMessage(query.error, "读取长期偏好失败")} action={<Button size="small" onClick={() => void refresh()}>重试</Button>} />;

    return (
        <div className="rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
            <div className="flex flex-wrap items-start justify-between gap-2">
                <div>
                    <div className="text-sm font-semibold text-zinc-900 dark:text-zinc-100">{title}</div>
                    <div className="mt-1 text-xs leading-5 text-zinc-500">
                        {description || "用于保存长期稳定的创作偏好；用户级与当前画布级偏好会在每轮开始时冻结为数据消息，后层覆盖冲突偏好，不构成执行授权。"}
                    </div>
                </div>
                <Typography.Text type="secondary" className="text-xs">{draft.length} / {CONTENT_LIMIT}</Typography.Text>
            </div>
            {saveError ? <Alert className="mt-2" type="error" showIcon title={saveError} /> : null}
            <Input.TextArea
                className="mt-3"
                aria-label={title}
                rows={5}
                maxLength={CONTENT_LIMIT}
                value={draft}
                placeholder={scope === "canvas" ? "例如：这个画布默认使用 16:9 横版构图和冷色调。" : "例如：回答先给结论，偏好简洁冷色电影感。"}
                onChange={(event) => { setDraft(event.target.value); setSaveError(""); }}
            />
            <Space className="mt-2" wrap>
                <Button size="small" type="primary" icon={<Save size={14} />} disabled={!dirty} loading={mutation.isPending} onClick={() => mutation.mutate()}>保存偏好</Button>
                <Button
                    size="small"
                    disabled={(!dirty && !hasUnsavedDraft) || mutation.isPending}
                    onClick={() => {
                        setSyncedTargetKey(targetKey);
                        setSyncedContent(savedContent);
                        setSyncedRevision(layer.revision);
                        setDraft(savedContent);
                        setSaveError("");
                    }}
                >
                    撤销改动
                </Button>
                <Button size="small" loading={query.isFetching} disabled={mutation.isPending} onClick={() => void refresh()}>刷新</Button>
                <Typography.Text type="secondary" className="text-xs">版本 {layer.revision || "未保存"}</Typography.Text>
            </Space>
        </div>
    );
}
