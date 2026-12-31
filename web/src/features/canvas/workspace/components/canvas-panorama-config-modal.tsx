import { useCallback, useEffect, useMemo, useState } from "react";
import { App, Input, Modal } from "antd";
import { Check, Compass, Copy, Globe, Image as ImageIcon, PenLine, Plus, Search, X } from "lucide-react";

import { resourceFileUrl, resourceIdFromStorageKey } from "@/shared/api/resources";
import { extractNodePrimaryVisual } from "@/features/canvas/editor/node-registry";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData } from "@/shared/types/canvas";
import { buildPanoramaPrompt, type PanoramaProjection } from "../utils/canvas-panorama";

type PanoramaSourceMode = "ai" | "image";

type PanoramaReferenceItem = {
    id: string;
    url: string;
    label: string;
    color: string;
};

export type PanoramaConfigConfirmPayload = {
    sourceMode: PanoramaSourceMode;
    projection: PanoramaProjection;
    prompt: string;
    referenceNodeIds: string[];
};

type CanvasPanoramaConfigModalProps = {
    open: boolean;
    sourceNodeId?: string;
    previewImageUrl?: string;
    nodes?: CanvasNodeData[];
    onCancel: () => void;
    onConfirm: (payload: PanoramaConfigConfirmPayload) => void;
};

const REF_COLORS = ["#60a5fa", "#34d399", "#fbbf24", "#f87171", "#a78bfa", "#fb7185", "#38bdf8", "#4ade80"];

/**
 * 全景创建前配置弹窗：
 * - 支持「AI 补全全景」与「图片直出」双模式、720° 球面 / 360° 柱面切换；
 * - 支持从当前画布挑选/搜索多张参考图（带颜色角标与悬停移除），支持 Cmd/Ctrl + Enter 提交。
 */
export function CanvasPanoramaConfigModal({
    open,
    sourceNodeId,
    previewImageUrl,
    nodes = [],
    onCancel,
    onConfirm,
}: CanvasPanoramaConfigModalProps) {
    const { message } = App.useApp();
    const theme = canvasThemes[useThemeStore((state) => state.theme)];

    const [sourceMode, setSourceMode] = useState<PanoramaSourceMode>("ai");
    const [projection, setProjection] = useState<PanoramaProjection>("sphere");
    const [userPrompt, setUserPrompt] = useState("");
    const [selectedIds, setSelectedIds] = useState<string[]>([]);
    const [pickerOpen, setPickerOpen] = useState(false);
    const [draftIds, setDraftIds] = useState<string[]>([]);
    const [assetQuery, setAssetQuery] = useState("");

    const allReferences = useMemo<PanoramaReferenceItem[]>(() => {
        const list: PanoramaReferenceItem[] = [];
        // 统一消费 L1 注册表 extractNodePrimaryVisual，支持从普通图、全景图、预处理与角色卡/商品卡选取参考图。
        nodes.forEach((node) => {
            const visual = extractNodePrimaryVisual(node);
            if (!visual) return;
            const resId = resourceIdFromStorageKey(visual.storageKey);
            const url = resId
                ? resourceFileUrl(resId, undefined, { proxy: true })
                : visual.content || visual.previewUrl || "";
            if (!url) return;
            list.push({
                id: node.id,
                url,
                label: (node.title || visual.label || "").trim() || `图${list.length + 1}`,
                color: REF_COLORS[list.length % REF_COLORS.length],
            });
        });
        if (previewImageUrl && !list.some((item) => item.id === sourceNodeId || item.url === previewImageUrl)) {
            list.unshift({
                id: sourceNodeId || "current-source",
                url: previewImageUrl,
                label: "当前图片",
                color: REF_COLORS[0],
            });
        }
        return list;
    }, [nodes, previewImageUrl, sourceNodeId]);

    useEffect(() => {
        if (!open) return;
        const initialId =
            (sourceNodeId && allReferences.find((item) => item.id === sourceNodeId)?.id) ||
            (previewImageUrl && allReferences.find((item) => item.url === previewImageUrl)?.id) ||
            allReferences[0]?.id;
        setSelectedIds(initialId ? [initialId] : []);
        setPickerOpen(false);
        setAssetQuery("");
    }, [allReferences, open, previewImageUrl, sourceNodeId]);

    useEffect(() => {
        if (sourceMode === "image") {
            setSelectedIds((current) => (current.length > 1 ? current.slice(0, 1) : current));
        }
    }, [sourceMode]);

    const selectedReferences = useMemo(() => {
        const byId = new Map(allReferences.map((item) => [item.id, item]));
        return selectedIds.map((id) => byId.get(id)).filter((item): item is PanoramaReferenceItem => Boolean(item));
    }, [allReferences, selectedIds]);

    const filteredReferences = useMemo(() => {
        const q = assetQuery.trim().toLowerCase();
        if (!q) return allReferences;
        return allReferences.filter((item) => `${item.label} ${item.id}`.toLowerCase().includes(q));
    }, [allReferences, assetQuery]);

    const fullPrompt =
        sourceMode === "image"
            ? ""
            : buildPanoramaPrompt(
                  userPrompt.trim() || "根据参考图片主体与风格，自然补全四周环境、天空与地面，生成无缝连续沉浸式全景图",
                  selectedReferences.length > 0,
              );

    const canSubmit = sourceMode === "ai" || selectedReferences.length > 0;

    const handleSubmit = useCallback(() => {
        if (!canSubmit) return;
        onConfirm({
            sourceMode,
            projection,
            prompt: sourceMode === "ai" ? userPrompt.trim() : "",
            referenceNodeIds: selectedReferences.map((item) => item.id),
        });
    }, [canSubmit, onConfirm, projection, selectedReferences, sourceMode, userPrompt]);

    useEffect(() => {
        if (!open || pickerOpen) return;
        const onKeyDown = (event: KeyboardEvent) => {
            if ((event.metaKey || event.ctrlKey) && event.key === "Enter") {
                event.preventDefault();
                handleSubmit();
            }
        };
        window.addEventListener("keydown", onKeyDown);
        return () => window.removeEventListener("keydown", onKeyDown);
    }, [handleSubmit, open, pickerOpen]);

    const handleCopyPrompt = async () => {
        if (!fullPrompt) return;
        try {
            await navigator.clipboard.writeText(fullPrompt);
            message.success("已复制完整全景提示词");
        } catch {
            message.error("复制失败");
        }
    };

    const openPicker = () => {
        setDraftIds(selectedIds);
        setPickerOpen(true);
    };

    const toggleDraft = (id: string) => {
        setDraftIds((current) => {
            if (sourceMode === "image") return current.includes(id) ? [] : [id];
            return current.includes(id) ? current.filter((item) => item !== id) : [...current, id];
        });
    };

    return (
        <Modal
            open={open}
            footer={null}
            closable={false}
            width={620}
            centered
            destroyOnHidden
            onCancel={onCancel}
            styles={{ container: { padding: 0, overflow: "hidden", background: "transparent", boxShadow: "none" }, body: { padding: 0 } }}
        >
            <div
                data-canvas-no-zoom
                className="relative overflow-hidden rounded-2xl border backdrop-blur-2xl"
                style={{
                    background: theme.toolbar.panel,
                    borderColor: theme.toolbar.border,
                    color: theme.node.text,
                    boxShadow: "0 28px 80px rgba(0, 0, 0, 0.45)",
                }}
            >
                <div className="flex h-12 items-center justify-between border-b px-4" style={{ borderColor: theme.toolbar.border }}>
                    <div className="flex items-center gap-2.5">
                        <span
                            className="grid size-7 place-items-center rounded-lg"
                            style={{ background: theme.toolbar.itemHover, color: theme.node.activeStroke }}
                        >
                            <Globe className="size-4" />
                        </span>
                        <div>
                            <div className="text-xs font-semibold leading-tight">全景图生成</div>
                            <div className="text-[11px]" style={{ color: theme.node.muted }}>
                                AI 补全四周无缝环境，或直接进入全景查看器
                            </div>
                        </div>
                    </div>
                    <button
                        type="button"
                        aria-label="关闭全景配置"
                        onClick={onCancel}
                        className="grid size-7 place-items-center rounded-full transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                        style={{ color: theme.node.muted }}
                    >
                        <X className="size-3.5" />
                    </button>
                </div>

                <div className="max-h-[min(520px,calc(100vh-180px))] space-y-3.5 overflow-y-auto px-4 py-3.5">
                    {/* 生成方式 */}
                    <div>
                        <div className="mb-1.5 text-[11px] font-semibold" style={{ color: theme.node.muted }}>
                            生成方式
                        </div>
                        <div className="grid grid-cols-2 gap-2">
                            {(
                                [
                                    { id: "ai" as const, icon: PenLine, title: "AI 补全全景", desc: "自动补全四周环境为无缝全景" },
                                    { id: "image" as const, icon: ImageIcon, title: "图片直出", desc: "零复制直连进入全景查看器" },
                                ] as const
                            ).map((item) => {
                                const Icon = item.icon;
                                const selected = sourceMode === item.id;
                                return (
                                    <button
                                        key={item.id}
                                        type="button"
                                        aria-pressed={selected}
                                        onClick={() => setSourceMode(item.id)}
                                        className="flex cursor-pointer items-center gap-2.5 rounded-xl border px-3 py-2 text-left transition-colors"
                                        style={{
                                            background: selected ? theme.toolbar.activeBg : theme.toolbar.itemHover,
                                            borderColor: selected ? theme.node.activeStroke : "transparent",
                                            color: selected ? theme.toolbar.activeText : theme.node.text,
                                        }}
                                    >
                                        <Icon className="size-4 shrink-0" />
                                        <div className="min-w-0">
                                            <div className="text-xs font-semibold">{item.title}</div>
                                            <div className="truncate text-[11px] opacity-75">{item.desc}</div>
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                    </div>

                    {/* 参考图 / 源图 */}
                    <div>
                        <div className="mb-1.5 flex items-center justify-between">
                            <span className="text-[11px] font-semibold" style={{ color: theme.node.muted }}>
                                {sourceMode === "image" ? "全景源图" : "画布参考图"}
                            </span>
                            <button
                                type="button"
                                onClick={openPicker}
                                className="inline-flex h-6 items-center gap-1 rounded-md px-2 text-[11px] font-medium transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                                style={{ color: theme.node.activeStroke }}
                            >
                                <Plus className="size-3" />
                                <span>{sourceMode === "image" && selectedReferences.length > 0 ? "替换" : "从画布添加"}</span>
                            </button>
                        </div>
                        <div className="flex flex-wrap gap-2">
                            {selectedReferences.map((image, index) => (
                                <div key={image.id} className={`group relative shrink-0 ${sourceMode === "image" ? "w-[132px]" : "w-[96px]"}`}>
                                    <div
                                        className="aspect-[4/3] overflow-hidden rounded-lg border"
                                        style={{ borderColor: theme.toolbar.border, background: theme.toolbar.itemHover }}
                                    >
                                        <img src={image.url} alt={image.label} draggable={false} className="h-full w-full object-cover" />
                                    </div>
                                    <span className="pointer-events-none absolute left-1.5 top-1.5 inline-flex items-center gap-1 rounded-full bg-black/60 px-1.5 py-0.5 text-[10px] font-medium text-white backdrop-blur-sm">
                                        <span className="size-1.5 rounded-full" style={{ backgroundColor: image.color }} />
                                        {sourceMode === "image" ? "源图" : `${index + 1}`}
                                    </span>
                                    <button
                                        type="button"
                                        aria-label={`移除 ${image.label}`}
                                        onClick={() => setSelectedIds((cur) => cur.filter((id) => id !== image.id))}
                                        className="absolute right-1 top-1 grid size-5 place-items-center rounded-full bg-black/65 text-white opacity-0 transition-opacity group-hover:opacity-100"
                                    >
                                        <X className="size-3" />
                                    </button>
                                </div>
                            ))}
                            {(sourceMode !== "image" || selectedReferences.length === 0) && (
                                <button
                                    type="button"
                                    onClick={openPicker}
                                    className={`flex aspect-[4/3] shrink-0 cursor-pointer flex-col items-center justify-center gap-1 rounded-lg border border-dashed text-[11px] transition-colors ${
                                        sourceMode === "image" ? "w-[132px]" : "w-[96px]"
                                    }`}
                                    style={{ borderColor: theme.toolbar.border, background: theme.toolbar.itemHover, color: theme.node.muted }}
                                >
                                    <Plus className="size-4" />
                                    <span>添加</span>
                                </button>
                            )}
                        </div>
                    </div>

                    {/* 场景描述 */}
                    {sourceMode === "ai" ? (
                        <div>
                            <div className="mb-1.5 flex items-center justify-between">
                                <span className="text-[11px] font-semibold" style={{ color: theme.node.muted }}>
                                    场景描述（可选）
                                </span>
                                <button
                                    type="button"
                                    onClick={() => void handleCopyPrompt()}
                                    className="inline-flex h-6 items-center gap-1 rounded-md px-2 text-[11px] transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                                    style={{ color: theme.node.muted }}
                                >
                                    <Copy className="size-3" />
                                    <span>复制完整提示词</span>
                                </button>
                            </div>
                            <Input.TextArea
                                value={userPrompt}
                                onChange={(event) => setUserPrompt(event.target.value)}
                                placeholder="例如：黄昏的海边木屋露台，能看到落日天空、木地板与四周海景"
                                autoSize={{ minRows: 2, maxRows: 4 }}
                            />
                        </div>
                    ) : null}

                    {/* 全景投影类型 */}
                    <div>
                        <div className="mb-1.5 text-[11px] font-semibold" style={{ color: theme.node.muted }}>
                            全景类型
                        </div>
                        <div className="grid grid-cols-2 gap-2">
                            {(
                                [
                                    { id: "sphere" as const, icon: Globe, title: "球形全景", ratio: "2:1", desc: "720° 沉浸式含天地" },
                                    { id: "cylinder" as const, icon: Compass, title: "环绕全景", ratio: "4:1", desc: "360° 水平柱面街景" },
                                ] as const
                            ).map((option) => {
                                const Icon = option.icon;
                                const selected = projection === option.id;
                                return (
                                    <button
                                        key={option.id}
                                        type="button"
                                        aria-pressed={selected}
                                        onClick={() => setProjection(option.id)}
                                        className="flex cursor-pointer items-center gap-2.5 rounded-xl border px-3 py-2 text-left transition-colors"
                                        style={{
                                            background: selected ? theme.toolbar.activeBg : theme.toolbar.itemHover,
                                            borderColor: selected ? theme.node.activeStroke : "transparent",
                                            color: selected ? theme.toolbar.activeText : theme.node.text,
                                        }}
                                    >
                                        <Icon className="size-4 shrink-0" />
                                        <div className="min-w-0 flex-1">
                                            <div className="flex items-center gap-1.5">
                                                <span className="text-xs font-semibold">{option.title}</span>
                                                <span className="rounded bg-black/15 px-1 py-px text-[10px] font-medium dark:bg-white/15">
                                                    {option.ratio}
                                                </span>
                                            </div>
                                            <div className="truncate text-[11px] opacity-75">{option.desc}</div>
                                        </div>
                                    </button>
                                );
                            })}
                        </div>
                    </div>
                </div>

                <div className="flex items-center justify-between border-t px-4 py-2.5" style={{ borderColor: theme.toolbar.border }}>
                    <span className="text-[11px]" style={{ color: theme.node.muted }}>
                        {sourceMode === "image"
                            ? selectedReferences.length > 0
                                ? "已选源图 · 零复制直连查看"
                                : "请选择一张源图"
                            : selectedReferences.length > 0
                              ? `已选 ${selectedReferences.length} 张参考图 · ⌘Enter 快速创建`
                              : "纯文本生成全景 · ⌘Enter 快速创建"}
                    </span>
                    <div className="flex items-center gap-2">
                        <button
                            type="button"
                            onClick={onCancel}
                            className="h-8 rounded-lg border px-3 text-xs font-medium transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                            style={{ borderColor: theme.toolbar.border, color: theme.node.text }}
                        >
                            取消
                        </button>
                        <button
                            type="button"
                            disabled={!canSubmit}
                            onClick={handleSubmit}
                            className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg px-3.5 text-xs font-semibold transition-opacity hover:opacity-90 disabled:opacity-45"
                            style={{ background: theme.toolbar.activeBg, color: theme.toolbar.activeText }}
                        >
                            {sourceMode === "image" ? <ImageIcon className="size-3.5" /> : <PenLine className="size-3.5" />}
                            <span>{sourceMode === "image" ? "创建全景查看器" : "创建 AI 全景"}</span>
                        </button>
                    </div>
                </div>

                {/* 画布选图子弹层 */}
                {pickerOpen ? (
                    <div className="absolute inset-0 z-30 flex items-center justify-center bg-black/50 p-4 backdrop-blur-sm">
                        <div
                            className="flex max-h-full w-[480px] max-w-full flex-col overflow-hidden rounded-xl border shadow-2xl"
                            style={{ background: theme.toolbar.panel, borderColor: theme.toolbar.border, color: theme.node.text }}
                        >
                            <div className="flex items-center justify-between border-b px-4 py-2.5" style={{ borderColor: theme.toolbar.border }}>
                                <div>
                                    <div className="text-xs font-semibold">{sourceMode === "image" ? "选择全景源图" : "选择画布参考图"}</div>
                                    <div className="text-[11px]" style={{ color: theme.node.muted }}>
                                        {sourceMode === "image" ? "单选一张作为全景查看源" : `已选 ${draftIds.length} 张`}
                                    </div>
                                </div>
                                <button
                                    type="button"
                                    aria-label="关闭选图"
                                    onClick={() => setPickerOpen(false)}
                                    className="grid size-6 place-items-center rounded-md hover:bg-black/5 dark:hover:bg-white/10"
                                >
                                    <X className="size-3.5" />
                                </button>
                            </div>
                            <div className="border-b px-4 py-2" style={{ borderColor: theme.toolbar.border }}>
                                <Input
                                    size="small"
                                    allowClear
                                    value={assetQuery}
                                    onChange={(event) => setAssetQuery(event.target.value)}
                                    placeholder="搜索画布图片名称"
                                    prefix={<Search className="size-3.5 opacity-50" />}
                                />
                            </div>
                            <div className="min-h-0 flex-1 overflow-y-auto p-3">
                                {filteredReferences.length === 0 ? (
                                    <div className="py-8 text-center text-xs" style={{ color: theme.node.muted }}>
                                        画布中暂无可选图片
                                    </div>
                                ) : (
                                    <div className="grid grid-cols-5 gap-2">
                                        {filteredReferences.map((image) => {
                                            const selected = draftIds.includes(image.id);
                                            return (
                                                <button
                                                    key={image.id}
                                                    type="button"
                                                    aria-pressed={selected}
                                                    onClick={() => toggleDraft(image.id)}
                                                    className="relative aspect-square overflow-hidden rounded-lg border transition-all"
                                                    style={{
                                                        borderColor: selected ? theme.node.activeStroke : theme.toolbar.border,
                                                        boxShadow: selected ? `0 0 0 2px ${theme.node.activeStroke}` : undefined,
                                                    }}
                                                >
                                                    <img src={image.url} alt={image.label} draggable={false} className="h-full w-full object-cover" />
                                                    {selected ? (
                                                        <span
                                                            className="absolute right-1 top-1 grid size-4 place-items-center rounded-full"
                                                            style={{ background: theme.toolbar.activeBg, color: theme.toolbar.activeText }}
                                                        >
                                                            <Check className="size-2.5" />
                                                        </span>
                                                    ) : null}
                                                </button>
                                            );
                                        })}
                                    </div>
                                )}
                            </div>
                            <div className="flex justify-end gap-2 border-t px-4 py-2.5" style={{ borderColor: theme.toolbar.border }}>
                                <button
                                    type="button"
                                    onClick={() => setPickerOpen(false)}
                                    className="h-7 rounded-md border px-2.5 text-xs"
                                    style={{ borderColor: theme.toolbar.border }}
                                >
                                    取消
                                </button>
                                <button
                                    type="button"
                                    disabled={sourceMode === "image" && draftIds.length === 0}
                                    onClick={() => {
                                        setSelectedIds(draftIds);
                                        setPickerOpen(false);
                                    }}
                                    className="h-7 rounded-md px-3 text-xs font-medium disabled:opacity-45"
                                    style={{ background: theme.toolbar.activeBg, color: theme.toolbar.activeText }}
                                >
                                    {sourceMode === "image" ? "使用此图" : `加入 ${draftIds.length} 张`}
                                </button>
                            </div>
                        </div>
                    </div>
                ) : null}
            </div>
        </Modal>
    );
}
