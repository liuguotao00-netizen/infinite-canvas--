import { Plus, RefreshCw, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";
import { App, Button, Drawer, Input, InputNumber, Spin, Switch, Tag } from "antd";

import {
    fetchAdminPromptSyncStatus,
    saveAdminPromptSyncConfig,
    syncAdminPromptsNow,
    type AdminPromptSyncConfig,
    type AdminPromptSyncStatus,
} from "@/features/admin/services/content";

function formatSyncTime(value?: string) {
    if (!value) return "尚未同步";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

export function PromptSyncDrawer({
    open,
    onClose,
    onSynced,
}: {
    open: boolean;
    onClose: () => void;
    onSynced: () => void;
}) {
    const { message } = App.useApp();
    const [loading, setLoading] = useState(false);
    const [saving, setSaving] = useState(false);
    const [syncing, setSyncing] = useState(false);
    const [status, setStatus] = useState<AdminPromptSyncStatus | null>(null);
    const [draft, setDraft] = useState<AdminPromptSyncConfig | null>(null);

    const loadStatus = async () => {
        setLoading(true);
        try {
            const data = await fetchAdminPromptSyncStatus();
            setStatus(data);
            setDraft(data.config);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "加载同步配置失败");
        } finally {
            setLoading(false);
        }
    };

    useEffect(() => {
        if (open) void loadStatus();
    }, [open]);

    const handleSave = async () => {
        if (!draft) return;
        setSaving(true);
        try {
            const next = await saveAdminPromptSyncConfig(draft);
            setStatus(next);
            setDraft(next.config);
            message.success("同步配置已保存");
        } catch (error) {
            message.error(error instanceof Error ? error.message : "保存失败");
        } finally {
            setSaving(false);
        }
    };

    const handleSyncNow = async () => {
        setSyncing(true);
        try {
            const next = await syncAdminPromptsNow();
            setStatus(next);
            setDraft(next.config);
            if (next.state.lastError) {
                message.warning(`同步完成，但部分来源异常：${next.state.lastError}`);
            } else {
                const created = next.state.sources.reduce((sum, s) => sum + s.created, 0);
                const updated = next.state.sources.reduce((sum, s) => sum + s.updated, 0);
                message.success(`同步完成：新增 ${created} 条，更新 ${updated} 条`);
            }
            onSynced();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "同步失败");
        } finally {
            setSyncing(false);
        }
    };

    const sourceResultById = new Map((status?.state.sources || []).map((s) => [s.id, s]));

    return (
        <Drawer
            title="外部提示词库同步"
            open={open}
            width={560}
            onClose={onClose}
            extra={
                <Button
                    type="primary"
                    icon={<RefreshCw className="size-3.5" />}
                    loading={syncing || Boolean(status?.running)}
                    disabled={!draft || loading}
                    onClick={() => void handleSyncNow()}
                >
                    立即同步
                </Button>
            }
            footer={
                <div className="flex justify-end gap-2">
                    <Button onClick={onClose}>关闭</Button>
                    <Button type="primary" loading={saving} disabled={!draft || loading} onClick={() => void handleSave()}>
                        保存配置
                    </Button>
                </div>
            }
        >
            {loading || !draft ? (
                <div className="flex h-60 items-center justify-center">
                    <Spin />
                </div>
            ) : (
                <div className="space-y-5">
                    {/* 状态概览 */}
                    <div className="divide-y divide-zinc-100 rounded-xl border border-zinc-200/80 dark:divide-zinc-800/80 dark:border-zinc-800">
                        <div className="flex items-center justify-between px-4 py-2.5 text-xs">
                            <span className="text-zinc-500">上次成功同步</span>
                            <span className="tabular-nums text-zinc-900 dark:text-zinc-100">
                                {formatSyncTime(status?.state.lastSuccessAt)}
                            </span>
                        </div>
                        {draft.autoSyncEnabled ? (
                            <div className="flex items-center justify-between px-4 py-2.5 text-xs">
                                <span className="text-zinc-500">下次定时同步</span>
                                <span className="tabular-nums text-zinc-900 dark:text-zinc-100">
                                    {formatSyncTime(status?.nextSyncAt)}
                                </span>
                            </div>
                        ) : null}
                        {status?.state.lastError ? (
                            <div className="px-4 py-2.5 text-xs text-red-600 dark:text-red-400">
                                最近异常：{status.state.lastError}
                            </div>
                        ) : null}
                    </div>

                    {/* 自动定时同步 */}
                    <div className="space-y-2">
                        <div className="text-xs font-medium text-zinc-500">定时同步与网络</div>
                        <div className="divide-y divide-zinc-100 rounded-xl border border-zinc-200/80 dark:divide-zinc-800/80 dark:border-zinc-800">
                            <div className="flex items-center justify-between gap-4 px-4 py-3">
                                <div>
                                    <div className="text-sm font-medium">开启自动定时同步</div>
                                    <div className="text-xs text-zinc-500">后台按间隔自动拉取已启用的外部源并幂等更新</div>
                                </div>
                                <Switch
                                    checked={draft.autoSyncEnabled}
                                    onChange={(checked) => setDraft({ ...draft, autoSyncEnabled: checked })}
                                />
                            </div>
                            <div className="flex items-center justify-between gap-4 px-4 py-3">
                                <div>
                                    <div className="text-sm font-medium">同步间隔（小时）</div>
                                    <div className="text-xs text-zinc-500">范围 1 ~ 168 小时，默认 24 小时</div>
                                </div>
                                <InputNumber
                                    min={1}
                                    max={168}
                                    value={draft.intervalHours}
                                    onChange={(value) => setDraft({ ...draft, intervalHours: Number(value) || 24 })}
                                />
                            </div>
                            <div className="space-y-1.5 px-4 py-3">
                                <div className="text-sm font-medium">GitHub 代理前缀（可选）</div>
                                <Input
                                    value={draft.githubProxyPrefix}
                                    placeholder="例如 https://ghproxy.net/（留空直连 raw.githubusercontent.com）"
                                    onChange={(event) => setDraft({ ...draft, githubProxyPrefix: event.target.value })}
                                />
                            </div>
                        </div>
                    </div>

                    {/* 内置源 */}
                    <div className="space-y-2">
                        <div className="text-xs font-medium text-zinc-500">内置同步源</div>
                        <div className="divide-y divide-zinc-100 rounded-xl border border-zinc-200/80 dark:divide-zinc-800/80 dark:border-zinc-800">
                            {[
                                {
                                    id: "youmind",
                                    name: "YouMind 中文提示词库",
                                    desc: "YouMind-OpenLab/awesome-nano-banana-pro-prompts & awesome-gpt-image-2",
                                    checked: draft.youMindEnabled,
                                    onChange: (checked: boolean) => setDraft({ ...draft, youMindEnabled: checked }),
                                },
                                {
                                    id: "seedance",
                                    name: "awesome-seedance 视频灵感",
                                    desc: "LearnPrompt/awesome-seedance 中文视频提示词案例",
                                    checked: draft.seedanceEnabled,
                                    onChange: (checked: boolean) => setDraft({ ...draft, seedanceEnabled: checked }),
                                },
                            ].map((item) => {
                                const res = sourceResultById.get(item.id);
                                return (
                                    <div key={item.id} className="flex items-center justify-between gap-3 px-4 py-3">
                                        <div className="min-w-0 flex-1">
                                            <div className="flex flex-wrap items-center gap-2">
                                                <span className="text-sm font-medium">{item.name}</span>
                                                {res ? (
                                                    res.error ? (
                                                        <Tag color="error" className="m-0 text-[11px]">
                                                            失败
                                                        </Tag>
                                                    ) : (
                                                        <Tag color="success" className="m-0 text-[11px]">
                                                            +{res.created} / 更新 {res.updated}
                                                        </Tag>
                                                    )
                                                ) : null}
                                            </div>
                                            <div className="truncate text-xs text-zinc-500">{item.desc}</div>
                                            {res?.error ? (
                                                <div className="mt-1 text-xs text-red-500">{res.error}</div>
                                            ) : null}
                                        </div>
                                        <Switch checked={item.checked} onChange={item.onChange} />
                                    </div>
                                );
                            })}
                        </div>
                    </div>

                    {/* 自定义 JSON URL 源 */}
                    <div className="space-y-2">
                        <div className="flex items-center justify-between">
                            <span className="text-xs font-medium text-zinc-500">自定义 JSON URL 源</span>
                            <Button
                                size="small"
                                icon={<Plus className="size-3.5" />}
                                onClick={() =>
                                    setDraft({
                                        ...draft,
                                        customSources: [
                                            ...draft.customSources,
                                            { id: "", name: "", url: "", enabled: true },
                                        ],
                                    })
                                }
                            >
                                添加源
                            </Button>
                        </div>
                        <div className="space-y-2">
                            {draft.customSources.length === 0 ? (
                                <div className="rounded-xl border border-dashed border-zinc-200 px-4 py-5 text-center text-xs text-zinc-400 dark:border-zinc-800">
                                    支持返回数组或 {"{ items | prompts }"} 的 JSON 接口（字段：title、prompt、coverUrl、category、tags）
                                </div>
                            ) : (
                                draft.customSources.map((src, index) => {
                                    const res = src.id ? sourceResultById.get(src.id) : undefined;
                                    return (
                                        <div
                                            key={src.id || `new-${index}`}
                                            className="space-y-2 rounded-xl border border-zinc-200/80 p-3 dark:border-zinc-800"
                                        >
                                            <div className="flex items-center gap-2">
                                                <Input
                                                    size="small"
                                                    placeholder="源名称（如：团队提示词库）"
                                                    value={src.name}
                                                    onChange={(event) => {
                                                        const next = [...draft.customSources];
                                                        next[index] = { ...src, name: event.target.value };
                                                        setDraft({ ...draft, customSources: next });
                                                    }}
                                                />
                                                <Switch
                                                    size="small"
                                                    checked={src.enabled}
                                                    onChange={(checked) => {
                                                        const next = [...draft.customSources];
                                                        next[index] = { ...src, enabled: checked };
                                                        setDraft({ ...draft, customSources: next });
                                                    }}
                                                />
                                                <Button
                                                    size="small"
                                                    type="text"
                                                    danger
                                                    icon={<Trash2 className="size-3.5" />}
                                                    onClick={() =>
                                                        setDraft({
                                                            ...draft,
                                                            customSources: draft.customSources.filter((_, i) => i !== index),
                                                        })
                                                    }
                                                />
                                            </div>
                                            <Input
                                                size="small"
                                                placeholder="https://example.com/prompts.json"
                                                value={src.url}
                                                onChange={(event) => {
                                                    const next = [...draft.customSources];
                                                    next[index] = { ...src, url: event.target.value };
                                                    setDraft({ ...draft, customSources: next });
                                                }}
                                            />
                                            {res ? (
                                                <div className="text-xs">
                                                    {res.error ? (
                                                        <span className="text-red-500">失败：{res.error}</span>
                                                    ) : (
                                                        <span className="text-zinc-500">
                                                            上次同步：新增 {res.created} / 更新 {res.updated}
                                                        </span>
                                                    )}
                                                </div>
                                            ) : null}
                                        </div>
                                    );
                                })
                            )}
                        </div>
                    </div>
                </div>
            )}
        </Drawer>
    );
}
