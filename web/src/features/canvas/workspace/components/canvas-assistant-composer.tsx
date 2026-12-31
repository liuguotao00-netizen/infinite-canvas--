import { memo, useEffect, useMemo, useRef, useState, type ClipboardEvent as ReactClipboardEvent, type ReactNode } from "react";
import { ArrowUp, FileText, FolderOpen, Plus, ScanEye, Square, Upload, X } from "lucide-react";
import { Button, Dropdown, Input, Modal, Popover, Progress, Tooltip } from "antd";
import { ComposerPrimitive } from "@assistant-ui/react";
import { nanoid } from "nanoid";

import { canvasGlassPanelSurface, CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { ContextBreakdown } from "@/features/canvas/workspace/assistant-ui/elements/context-breakdown";
import type {
    EcommerceBriefCharacterCard,
    EcommerceBriefProductCard,
} from "@/features/canvas/lib/canvas-anchor-cards";
import { resolveCanvasAgentTextSelection, resolveCanvasAgentThinkingLevel, writeCanvasAgentThinkingPreference } from "@/features/canvas/lib/canvas-agent-config";
import type { CanvasAgentPermissionMode } from "@/features/canvas/services/api/agent-control";
import { useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useKnowledgeStore } from "@/shared/stores/use-knowledge-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { ApiCanvasAgentContextUsageState, CanvasAgentConfig, CanvasAssistantReference } from "@/shared/types/canvas";
import {
    AGENT_MAX_TEXT_ATTACHMENTS,
    composePromptWithTextAttachments,
    createAgentTextAttachment,
    shouldConvertPasteToAttachment,
    updateAgentTextAttachment,
    type AgentTextAttachment,
} from "../agent/core/agent-composer-attachments";
import { buildApiContextUsageDisplay, contextUsagePercent } from "../agent/core/context-usage-display";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasAgentKnowledgePopover } from "./canvas-agent-knowledge-popover";
import { CanvasAgentSkillPopover } from "./canvas-agent-skill-popover";
import { CanvasEcommerceBriefPopover } from "./canvas-ecommerce-brief-popover";
import { CanvasKnowledgeLibraryModal } from "./canvas-knowledge-library-modal";
import { knowledgeDomainDotColor, knowledgePresetLabel } from "@/features/canvas/lib/canvas-knowledge-meta";
import { CanvasModelThinkingMenu } from "./canvas-model-thinking-menu";
import { CanvasPromptChipInput, assistantToPromptReference, type CanvasPromptChipInputActions } from "../shared/canvas-prompt-chip-input";

type CanvasAssistantComposerProps = {
    /** 当前画布项目 ID，供知识库固定挂载与管理弹窗绑定画布级偏好。 */
    projectId?: string;
    prompt: string;
    isRunning: boolean;
    /** API Run 双范围用量状态：最近一次模型输入与 Pi 会话估算分别存储。 */
    apiContextUsage?: ApiCanvasAgentContextUsageState;
    sessionThinkingLevel?: string;
    references: CanvasAssistantReference[];
    availableReferences?: CanvasResourceReference[];
    pendingReferences?: CanvasResourceReference[];
    /** 当前画布已选中的图片参考节点，供风格企划起手自动附带。 */
    selectedImageReferences?: CanvasResourceReference[];
    /** 当前画布已选中的商品卡结构化摘要（每个 product 节点计为 1 个主体）。 */
    selectedProductCards?: EcommerceBriefProductCard[];
    /** 当前画布已选中的角色卡（模特/主播）结构化摘要。 */
    selectedCharacterCards?: EcommerceBriefCharacterCard[];
    /** 当前会话执行权限档位，供电商企划指令自适应 `auto` 直通流。 */
    permissionMode?: CanvasAgentPermissionMode;
    /** 可直接发起一键视觉质检的成图节点 ID 列表（画布已选或已引用成图）。 */
    inspectableImageNodeIds?: string[];
    pinnedSkillIds?: string[];
    agentConfig: CanvasAgentConfig;
    onAgentConfigChange: (patch: Partial<CanvasAgentConfig>) => void;
    onPromptChange: (prompt: string) => void;
    onReferenceIdsChange: (ids: string[]) => void;
    onPendingReferenceRemove?: (nodeId: string) => void;
    onTogglePinnedSkill?: (skillId: string) => void;
    onRemovePinnedSkill?: (skillId: string) => void;
    onSubmit: (prompt?: string, referenceIds?: string[]) => void | Promise<void>;
    /** 快捷结构化指令直发回调（如风格企划起手），保留当前草稿并附带指定参考节点。 */
    onSubmitQuickPrompt?: (prompt: string, referenceNodeIds: string[]) => void | Promise<void>;
    /** 针对已选成图节点发起一键视觉质检。 */
    onTriggerVisualQa?: (nodeIds: string[]) => void | Promise<void>;
    onStop?: () => void;
    onOpenUpload: () => void;
    onOpenAssets: () => void;
    onPasteImage: (file: File) => void;
    permissionControl?: ReactNode;
    /** L4 组合根注入的本地连接器胶囊插槽。 */
    bridgeControl?: ReactNode;
    /** 接入 assistant-ui Composer 外壳。 */
    assistantUi?: boolean;
    /** 由外层面板传入，供右键「发送到 Agent」直接向输入框插入 @节点 芯片并聚焦。 */
    externalPromptActionsRef?: { current: CanvasPromptChipInputActions | null };
}

export const CanvasAssistantComposer = memo(function CanvasAssistantComposer({
    projectId,
    prompt,
    isRunning,
    apiContextUsage,
    sessionThinkingLevel,
    references,
    availableReferences,
    pendingReferences,
    selectedImageReferences,
    selectedProductCards,
    selectedCharacterCards,
    permissionMode,
    inspectableImageNodeIds,
    pinnedSkillIds,
    agentConfig,
    onAgentConfigChange,
    onPromptChange,
    onReferenceIdsChange,
    onPendingReferenceRemove,
    onTogglePinnedSkill,
    onRemovePinnedSkill,
    onSubmit,
    onSubmitQuickPrompt,
    onTriggerVisualQa,
    onStop,
    onOpenUpload,
    onOpenAssets,
    onPasteImage,
    permissionControl,
    bridgeControl,
    assistantUi = false,
    externalPromptActionsRef,
}: CanvasAssistantComposerProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const effectiveConfig = useEffectiveConfig();
    const localPromptActionsRef = useRef<CanvasPromptChipInputActions | null>(null);
    const promptActionsRef = externalPromptActionsRef ?? localPromptActionsRef;
    const [contextOpen, setContextOpen] = useState(false);
    const [knowledgeLibraryOpen, setKnowledgeLibraryOpen] = useState(false);
    const [textAttachments, setTextAttachments] = useState<AgentTextAttachment[]>([]);
    const [editingAttachmentId, setEditingAttachmentId] = useState<string | null>(null);
    const editingAttachment = useMemo(
        () => textAttachments.find((item) => item.id === editingAttachmentId) ?? null,
        [editingAttachmentId, textAttachments],
    );
    const knowledgeEnabled = Boolean(projectId);
    const userKnowledgeSources = useKnowledgeStore((state) => state.userSources);
    const knowledgeMountPrefs = useKnowledgeStore((state) => state.mountPrefs);
    const loadKnowledgeSources = useKnowledgeStore((state) => state.loadSources);
    const toggleKnowledgePreset = useKnowledgeStore((state) => state.togglePreset);
    const togglePinnedKnowledgeSource = useKnowledgeStore((state) => state.togglePinnedSource);

    const knowledgePref = projectId
        ? knowledgeMountPrefs[projectId] ?? { autoSystem: true, presets: [], pinnedSourceIds: [] }
        : null;

    const pinnedKnowledgeSources = useMemo(() => {
        if (!knowledgeEnabled || !knowledgePref?.pinnedSourceIds.length) return [];
        const byId = new Map(userKnowledgeSources.map((source) => [source.id, source]));
        return knowledgePref.pinnedSourceIds
            .map((id) => byId.get(id))
            .filter((source): source is NonNullable<typeof source> => Boolean(source && source.status !== "disabled"));
    }, [knowledgeEnabled, knowledgePref?.pinnedSourceIds, userKnowledgeSources]);

    useEffect(() => {
        if (!knowledgeEnabled || !knowledgePref?.pinnedSourceIds.length || userKnowledgeSources.length) return;
        void loadKnowledgeSources().catch(() => undefined);
    }, [knowledgeEnabled, knowledgePref?.pinnedSourceIds.length, loadKnowledgeSources, userKnowledgeSources.length]);

    const activeKnowledgePresets = knowledgeEnabled && knowledgePref?.autoSystem ? knowledgePref.presets : [];
    const showKnowledgeMountStrip = activeKnowledgePresets.length > 0 || pinnedKnowledgeSources.length > 0;
    const textSelection = resolveCanvasAgentTextSelection(agentConfig, effectiveConfig);
    const thinking = resolveCanvasAgentThinkingLevel({ agentConfig, effectiveConfig, sessionThinkingLevel });
    const thinkingLabels: Record<string, string> = { off: "关闭", minimal: "最低", low: "低", medium: "中", high: "高", xhigh: "极高", max: "最大" };
    const thinkingLevels = thinking.capability.supports ? Array.from(new Set(["off", ...thinking.capability.levels])) : ["off"];
    const thinkingOptions = thinkingLevels.map((level) => ({ value: level, label: thinkingLabels[level] || level }));
    const textModelConfig = useMemo(() => ({ ...effectiveConfig, ...textSelection }), [effectiveConfig, textSelection.activeChannelId, textSelection.model, textSelection.textChannelId]);
    const contextDisplay = useMemo(
        () => buildApiContextUsageDisplay(apiContextUsage),
        [apiContextUsage],
    );
    const contextPercent = contextUsagePercent(contextDisplay);
    const contextTooltip = contextDisplay.mode === "none" || contextDisplay.mode === "invalidated"
        ? contextDisplay.statusText || "暂未获取用量"
        : contextPercent === undefined
            ? "无可用输入预算"
            : "输入预算剩余 " + Math.max(0, 100 - contextPercent) + "%";
    const promptReferences = useMemo(() => {
        const seen = new Set<string>();
        return [...(availableReferences || []), ...references.map(assistantToPromptReference)].filter((reference) => {
            if (seen.has(reference.nodeId)) return false;
            seen.add(reference.nodeId);
            return true;
        });
    }, [availableReferences, references]);
    const effectiveSelectedImageReferences = useMemo(() => {
        if (selectedImageReferences) return selectedImageReferences;
        const seen = new Set<string>();
        return [...(pendingReferences || []), ...references.map(assistantToPromptReference)].filter((ref) => {
            if (ref.kind !== "image" || seen.has(ref.nodeId)) return false;
            seen.add(ref.nodeId);
            return true;
        });
    }, [pendingReferences, references, selectedImageReferences]);
    const effectiveInspectableNodeIds = inspectableImageNodeIds ?? [];
    const showVisualQaButton = Boolean(onTriggerVisualQa && effectiveInspectableNodeIds.length > 0);
    const showContextRing = contextDisplay.mode !== "none";
    const handlePasteCapture = (event: ReactClipboardEvent<HTMLDivElement>) => {
        const clipboard = event.clipboardData;
        if (!clipboard) return;
        const hasImageFile = Array.from(clipboard.items || []).some((item) => item.kind === "file" && item.type.startsWith("image/"));
        if (hasImageFile) return;
        const text = clipboard.getData("text/plain");
        if (!shouldConvertPasteToAttachment(text)) return;
        if (textAttachments.length >= AGENT_MAX_TEXT_ATTACHMENTS) return;
        event.preventDefault();
        event.stopPropagation();
        setTextAttachments((current) => [
            ...current,
            createAgentTextAttachment(text, nanoid(), current.length),
        ]);
    };
    const submit = (nextPrompt = prompt, referenceIds = references.map((reference) => reference.id)) => {
        const composed = composePromptWithTextAttachments(nextPrompt, textAttachments);
        if (!composed && !isRunning) return;
        setTextAttachments([]);
        setEditingAttachmentId(null);
        return onSubmit(composed, referenceIds);
    };
    const surfaceStyle = canvasGlassPanelSurface(colorTheme);
    const canSend = isRunning || Boolean(prompt.trim()) || textAttachments.length > 0;

    const content = (
        <div className="px-2.5 pb-2.5 pt-1" onWheelCapture={(event) => event.stopPropagation()}>
            <div
                className={`rounded-xl border px-3 pb-2.5 pt-2.5 transition-colors ${colorTheme === "dark" ? "" : CANVAS_GLASS_BACKDROP_CLASS}`}
                style={{
                    ...surfaceStyle,
                    background: colorTheme === "dark" ? "#16161a" : surfaceStyle.background,
                    borderColor: colorTheme === "dark" ? "rgba(255, 255, 255, 0.085)" : theme.node.stroke,
                }}
                onPasteCapture={handlePasteCapture}
            >
                {textAttachments.length > 0 ? (
                    <div className="mb-2 flex flex-wrap gap-1.5" aria-label="超长文本附件列表">
                        {textAttachments.map((item) => (
                            <span
                                key={item.id}
                                className="inline-flex max-w-full items-center gap-1.5 rounded-lg border px-2 py-1 text-[11.5px]"
                                style={{
                                    borderColor: theme.node.stroke,
                                    background: colorTheme === "dark" ? "rgba(255, 255, 255, 0.05)" : "rgba(24, 24, 27, 0.04)",
                                    color: theme.node.text,
                                }}
                            >
                                <button
                                    type="button"
                                    className="inline-flex min-w-0 cursor-pointer items-center gap-1.5 text-left"
                                    title="点击查看或编辑附加文本"
                                    onClick={() => setEditingAttachmentId(item.id)}
                                >
                                    <FileText className="size-3.5 shrink-0 opacity-70" />
                                    <span className="max-w-[140px] truncate font-medium">{item.title}</span>
                                    <span className="shrink-0 text-[10.5px] opacity-55">
                                        {item.charCount} 字 · {item.lineCount} 行
                                    </span>
                                </button>
                                <button
                                    type="button"
                                    aria-label={`移除文本附件 ${item.title}`}
                                    className="inline-flex size-4 shrink-0 cursor-pointer items-center justify-center rounded opacity-60 transition hover:bg-black/10 hover:opacity-100 dark:hover:bg-white/10"
                                    onClick={() => {
                                        setTextAttachments((current) => current.filter((entry) => entry.id !== item.id));
                                        if (editingAttachmentId === item.id) setEditingAttachmentId(null);
                                    }}
                                >
                                    <X className="size-3" />
                                </button>
                            </span>
                        ))}
                    </div>
                ) : null}
                {showKnowledgeMountStrip && projectId && knowledgePref ? (
                    <div className="mb-2 flex flex-wrap gap-1.5" aria-label="已挂载的知识库">
                        {activeKnowledgePresets.map((preset) => {
                            const label = knowledgePresetLabel(preset);
                            return (
                                <span
                                    key={preset}
                                    className="inline-flex h-[21px] items-center gap-1 rounded-[6px] border px-1.5 text-[11px]"
                                    style={{
                                        borderColor: colorTheme === "dark" ? "rgba(255, 255, 255, 0.095)" : "rgba(24, 24, 27, 0.085)",
                                        background: colorTheme === "dark" ? "rgba(255, 255, 255, 0.042)" : "rgba(24, 24, 27, 0.036)",
                                        color: theme.node.muted,
                                    }}
                                >
                                    <span>{label}</span>
                                    <button
                                        type="button"
                                        aria-label={`取消场景 ${label}`}
                                        className="cursor-pointer opacity-60 transition-opacity hover:opacity-100"
                                        onClick={() => toggleKnowledgePreset(projectId, preset)}
                                    >
                                        ×
                                    </button>
                                </span>
                            );
                        })}
                        {pinnedKnowledgeSources.map((source) => (
                            <span
                                key={source.id}
                                className="inline-flex h-[21px] max-w-[180px] items-center gap-1 rounded-[6px] border px-1.5 text-[11px]"
                                style={{
                                    borderColor: colorTheme === "dark" ? "rgba(255, 255, 255, 0.095)" : "rgba(24, 24, 27, 0.085)",
                                    background: colorTheme === "dark" ? "rgba(255, 255, 255, 0.042)" : "rgba(24, 24, 27, 0.036)",
                                    color: theme.node.muted,
                                }}
                            >
                                <span
                                    className="size-[5px] shrink-0 rounded-full"
                                    style={{ background: knowledgeDomainDotColor(source.domain, source.scope, colorTheme === "dark") }}
                                />
                                <span className="truncate">{source.name}</span>
                                <button
                                    type="button"
                                    aria-label={`取消挂载 ${source.name}`}
                                    className="shrink-0 cursor-pointer opacity-60 transition-opacity hover:opacity-100"
                                    onClick={() => togglePinnedKnowledgeSource(projectId, source.id)}
                                >
                                    ×
                                </button>
                            </span>
                        ))}
                    </div>
                ) : null}
                <CanvasPromptChipInput
                    value={prompt}
                    references={promptReferences}
                    pendingReferences={pendingReferences}
                    enableSkillSlash={Boolean(onTogglePinnedSkill)}
                    enableKnowledgeHash={knowledgeEnabled}
                    actionsRef={promptActionsRef}
                    removableChips
                    onPendingReferenceRemove={onPendingReferenceRemove}
                    onChange={onPromptChange}
                    onReferenceIdsChange={onReferenceIdsChange}
                    onPasteImage={onPasteImage}
                    onSubmit={submit}
                    className="min-h-[68px] max-h-[200px] w-full px-0.5 py-0 text-sm leading-6"
                    style={{ color: theme.node.text }}
                    placeholder={
                        onTogglePinnedSkill && knowledgeEnabled
                            ? "描述创作目标，@ 引用节点，/ 点名技能，# 点名知识库"
                            : onTogglePinnedSkill
                                ? "描述创作目标，@ 引用画布节点，/ 点名技能"
                                : "描述创作目标，输入 @ 在句中引用画布节点"
                    }
                    placeholderClassName="!left-0.5 !top-0"
                />
                <div className="@container mt-2 flex items-center justify-between gap-2">
                    <div className="flex min-w-0 flex-1 items-center gap-1">
                        {permissionControl}
                        {bridgeControl}
                        <Dropdown
                            trigger={["click"]}
                            menu={{
                                items: [
                                    { key: "upload", icon: <Upload className="size-4" />, label: "上传文件" },
                                    { key: "assets", icon: <FolderOpen className="size-4" />, label: "我的素材" },
                                ],
                                onClick: ({ key }) => (key === "upload" ? onOpenUpload() : onOpenAssets()),
                            }}
                        >
                            <Tooltip title="添加素材或上传文件">
                                <Button type="text" className="!h-7 !w-7 !min-w-7 !rounded-lg !p-0" style={{ color: theme.node.muted }} icon={<Plus className="size-4" />} aria-label="添加素材" />
                            </Tooltip>
                        </Dropdown>
                        {onTogglePinnedSkill ? (
                            <CanvasAgentSkillPopover
                                pinnedSkillIds={pinnedSkillIds}
                                onTogglePin={onTogglePinnedSkill}
                                onRemovePinned={onRemovePinnedSkill}
                                onInsertMention={(skillId) => promptActionsRef.current?.insertSkill(skillId)}
                            />
                        ) : null}
                        {knowledgeEnabled && projectId ? (
                            <CanvasAgentKnowledgePopover
                                projectId={projectId}
                                onInsertKnowledge={(sourceId) => promptActionsRef.current?.insertKnowledge(sourceId)}
                                onOpenLibrary={() => setKnowledgeLibraryOpen(true)}
                            />
                        ) : null}
                        {knowledgeEnabled && projectId ? (
                            <CanvasEcommerceBriefPopover
                                projectId={projectId}
                                selectedImageReferences={effectiveSelectedImageReferences}
                                selectedProductCards={selectedProductCards}
                                selectedCharacterCards={selectedCharacterCards}
                                permissionMode={permissionMode}
                                disabled={isRunning}
                                onSubmitBrief={(briefPrompt, refIds) =>
                                    onSubmitQuickPrompt
                                        ? onSubmitQuickPrompt(briefPrompt, refIds)
                                        : onSubmit(briefPrompt, refIds)
                                }
                            />
                        ) : null}
                        {showVisualQaButton ? (
                            <Tooltip title={`对已选 ${effectiveInspectableNodeIds.length} 张成图发起一键视觉质检`}>
                                <Button
                                    type="text"
                                    disabled={isRunning}
                                    className="!h-7 !min-w-7 !rounded-lg !px-1.5"
                                    style={{
                                        color: colorTheme === "dark" ? "#6ee7b7" : "#047857",
                                        background: colorTheme === "dark" ? "rgba(16, 185, 129, 0.14)" : "rgba(5, 150, 105, 0.085)",
                                    }}
                                    aria-label="视觉质检"
                                    onClick={() => void onTriggerVisualQa?.(effectiveInspectableNodeIds)}
                                >
                                    <span className="inline-flex items-center gap-1">
                                        <ScanEye className="size-3.5" />
                                        {effectiveInspectableNodeIds.length > 1 ? (
                                            <span className="text-[11px] font-semibold tabular-nums leading-none">
                                                {effectiveInspectableNodeIds.length}
                                            </span>
                                        ) : null}
                                    </span>
                                </Button>
                            </Tooltip>
                        ) : null}
                        <CanvasModelThinkingMenu
                            config={textModelConfig}
                            value={textSelection.model}
                            channelId={textSelection.textChannelId}
                            thinkingOptions={thinkingOptions}
                            thinkingValue={thinking.level}
                            thinkingDisabled={isRunning || !thinking.capability.supports}
                            disabled={isRunning}
                            onThinkingChange={(key) => {
                                writeCanvasAgentThinkingPreference(thinking.model, key);
                                onAgentConfigChange({ textThinkingLevel: key });
                            }}
                            onModelChange={(model, nextChannelId) => {
                                const nextThinking = resolveCanvasAgentThinkingLevel({
                                    agentConfig: { textModel: model, textChannelId: nextChannelId || "", textThinkingLevel: undefined },
                                    effectiveConfig,
                                });
                                onAgentConfigChange({ textModel: model, textChannelId: nextChannelId || "", textThinkingLevel: nextThinking.level });
                            }}
                        />
                    </div>
                    <div className="flex shrink-0 items-center gap-1.5">
                        {showContextRing ? (
                            <Popover
                                trigger="click"
                                placement="topRight"
                                arrow={false}
                                open={contextOpen}
                                onOpenChange={setContextOpen}
                                styles={{ container: { padding: 0, background: "transparent", border: "none", boxShadow: "none" } }}
                                content={
                                    <div data-canvas-no-zoom tabIndex={-1} className="outline-none">
                                        <ContextBreakdown
                                            segments={contextDisplay.segments}
                                            tokens={contextDisplay.tokens}
                                            limit={contextDisplay.limit}
                                            note={contextDisplay.note}
                                            statusText={contextDisplay.statusText}
                                            className="w-[330px] max-w-[calc(100vw-32px)]"
                                        />
                                    </div>
                                }
                            >
                                <Tooltip
                                    placement="top"
                                    open={contextOpen ? false : undefined}
                                    title={contextTooltip}
                                    color={theme.canvas.background}
                                    styles={{ container: { color: theme.node.text, border: "1px solid " + theme.node.stroke, borderRadius: 6, fontSize: 12, padding: "4px 8px" } }}
                                >
                                    <Button data-canvas-no-zoom type="text" className="!h-7 !w-7 !min-w-7 !justify-center !rounded-lg !p-0" style={{ color: theme.node.muted, background: theme.toolbar.itemHover }} aria-label="上下文用量" aria-expanded={contextOpen}>
                                        <Progress type="circle" percent={contextPercent ?? 0} size={16} strokeWidth={14} showInfo={false} strokeColor={theme.node.text} railColor={theme.node.stroke} />
                                    </Button>
                                </Tooltip>
                            </Popover>
                        ) : null}
                        <button
                            type="button"
                            disabled={!canSend}
                            onClick={() => (isRunning ? onStop?.() : void submit())}
                            aria-label={isRunning ? "停止" : "发送"}
                            title={isRunning ? "停止生成" : "发送（Enter）"}
                            className="inline-flex size-8 shrink-0 cursor-pointer items-center justify-center rounded-lg border-0 transition-opacity disabled:cursor-not-allowed disabled:opacity-35"
                            style={{
                                background: colorTheme === "dark" ? "#f4f4f6" : "#18181b",
                                color: colorTheme === "dark" ? "#09090b" : "#ffffff",
                            }}
                        >
                            {isRunning ? <Square className="size-3.5 fill-current" /> : <ArrowUp className="size-4" />}
                        </button>
                    </div>
                </div>
            </div>
            <Modal
                title={editingAttachment ? `编辑附加文本 · ${editingAttachment.title}` : "编辑附加文本"}
                open={Boolean(editingAttachment)}
                centered
                width={560}
                footer={null}
                destroyOnHidden
                onCancel={() => setEditingAttachmentId(null)}
            >
                {editingAttachment ? (
                    <div className="space-y-3">
                        <Input.TextArea
                            value={editingAttachment.content}
                            autoSize={{ minRows: 8, maxRows: 18 }}
                            onChange={(event) => {
                                const nextVal = event.target.value;
                                setTextAttachments((current) =>
                                    current.map((entry) =>
                                        entry.id === editingAttachment.id ? updateAgentTextAttachment(entry, nextVal) : entry,
                                    ),
                                );
                            }}
                        />
                        <div className="flex items-center justify-between text-xs opacity-60">
                            <span>
                                {editingAttachment.charCount} 字符 · {editingAttachment.lineCount} 行
                            </span>
                            <Button size="small" type="primary" onClick={() => setEditingAttachmentId(null)}>
                                完成
                            </Button>
                        </div>
                    </div>
                ) : null}
            </Modal>
            {knowledgeEnabled && projectId ? (
                <CanvasKnowledgeLibraryModal
                    open={knowledgeLibraryOpen}
                    projectId={projectId}
                    onClose={() => setKnowledgeLibraryOpen(false)}
                />
            ) : null}
        </div>
    );
    return assistantUi ? <ComposerPrimitive.Root className="contents">{content}</ComposerPrimitive.Root> : content;
});
