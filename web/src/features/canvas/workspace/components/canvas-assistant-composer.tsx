import { useMemo, useState, type ReactNode } from "react";
import { ArrowUp, FolderOpen, Menu, Square, Upload } from "lucide-react";
import { Button, Dropdown, Popover, Progress, Tooltip } from "antd";
import { ComposerPrimitive } from "@assistant-ui/react";

import { canvasGlassPanelSurface, CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { ContextBreakdown } from "@/features/canvas/workspace/assistant-ui/elements/context-breakdown";
import { resolveCanvasAgentTextSelection, resolveCanvasAgentThinkingLevel, writeCanvasAgentThinkingPreference } from "@/features/canvas/lib/canvas-agent-config";
import { useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type ApiCanvasAgentContextUsageState, type CanvasAgentConfig, type CanvasAgentContextUsage, type CanvasAgentSkillSelection, type CanvasAssistantReference } from "@/shared/types/canvas";
import { buildApiContextUsageDisplay, buildCodexContextUsageDisplay, contextUsagePercent } from "../agent/context-usage-display";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { CanvasAgentSkillPopover } from "./canvas-agent-skill-popover";
import { CanvasModelThinkingMenu } from "./canvas-model-thinking-menu";
import { CanvasPromptChipInput } from "./canvas-prompt-chip-input";

type CanvasAssistantComposerProps = {
    prompt: string;
    isRunning: boolean;
    codexControls?: ReactNode;
    /** Codex 本地线程用量（独立链路）。 */
    contextUsage?: CanvasAgentContextUsage;
    /** API Run 双范围用量状态：最近一次模型输入与 Pi 会话估算分别存储。 */
    apiContextUsage?: ApiCanvasAgentContextUsageState;
    sessionThinkingLevel?: string;
    references: CanvasAssistantReference[];
    availableReferences?: CanvasResourceReference[];
    pendingReferences?: CanvasResourceReference[];
    selectedSkills?: CanvasAgentSkillSelection[];
    agentConfig: CanvasAgentConfig;
    onAgentConfigChange: (patch: Partial<CanvasAgentConfig>) => void;
    onPromptChange: (prompt: string) => void;
    onReferenceIdsChange: (ids: string[]) => void;
    onSkillSelect?: (skill: CanvasAgentSkillSelection) => void;
    onSkillRemove?: (id: string, source: CanvasAgentSkillSelection["source"]) => void;
    onSubmit: (prompt?: string, referenceIds?: string[]) => void | Promise<void>;
    onStop?: () => void;
    onOpenUpload: () => void;
    onOpenAssets: () => void;
    onPasteImage: (file: File) => void;
    permissionControl?: ReactNode;
    /** API 模式接入 assistant-ui Composer 外壳；Codex 旧路径不使用 runtime，不启用。 */
    assistantUi?: boolean;
}

export function CanvasAssistantComposer({
    prompt,
    isRunning,
    codexControls,
    contextUsage,
    apiContextUsage,
    sessionThinkingLevel,
    references,
    availableReferences,
    pendingReferences,
    selectedSkills,
    agentConfig,
    onAgentConfigChange,
    onPromptChange,
    onReferenceIdsChange,
    onSkillSelect,
    onSkillRemove,
    onSubmit,
    onStop,
    onOpenUpload,
    onOpenAssets,
    onPasteImage,
    permissionControl,
    assistantUi = false,
}: CanvasAssistantComposerProps) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const effectiveConfig = useEffectiveConfig();
    const [contextOpen, setContextOpen] = useState(false);
    const codexMode = agentConfig.mode === "codex";
    const textSelection = resolveCanvasAgentTextSelection(agentConfig, effectiveConfig);
    const thinking = resolveCanvasAgentThinkingLevel({ agentConfig, effectiveConfig, sessionThinkingLevel });
    const thinkingLabels: Record<string, string> = { off: "关闭", minimal: "最低", low: "低", medium: "中", high: "高", xhigh: "极高", max: "最大" };
    const thinkingLevels = thinking.capability.supports ? Array.from(new Set(["off", ...thinking.capability.levels])) : ["off"];
    const thinkingOptions = thinkingLevels.map((level) => ({ value: level, label: thinkingLabels[level] || level }));
    const textModelConfig = useMemo(() => ({ ...effectiveConfig, ...textSelection }), [effectiveConfig, textSelection.activeChannelId, textSelection.model, textSelection.textChannelId]);
    const contextDisplay = useMemo(
        () => codexMode ? buildCodexContextUsageDisplay(contextUsage) : buildApiContextUsageDisplay(apiContextUsage),
        [codexMode, contextUsage, apiContextUsage],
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
    const submit = (nextPrompt = prompt, referenceIds = references.map((reference) => reference.id)) => onSubmit(nextPrompt, referenceIds);

    const content = (
        <div className="px-2 pb-2" onWheelCapture={(event) => event.stopPropagation()}>
            <div className={`rounded-2xl border px-3 pb-3 pt-3 ${CANVAS_GLASS_BACKDROP_CLASS}`} style={canvasGlassPanelSurface(colorTheme)}>
                <CanvasPromptChipInput
                    value={prompt}
                    references={promptReferences}
                    pendingReferences={pendingReferences}
                    skills={selectedSkills}
                    onSkillRemove={onSkillRemove}
                    onChange={onPromptChange}
                    onReferenceIdsChange={onReferenceIdsChange}
                    onPasteImage={onPasteImage}
                    onSubmit={submit}
                    className="min-h-20 max-h-[220px] w-full px-1 py-0 text-sm leading-5"
                    style={{ color: theme.node.text }}
                    placeholder="描述创作目标，或让我继续操作画布"
                    placeholderClassName="!left-1 !top-0"
                />
                <div className="@container mt-2 flex items-center justify-between gap-2">
                    <div className={`flex min-w-0 flex-1 items-center gap-1${codexMode ? " @max-[340px]:gap-px @max-[340px]:[&_.ant-btn]:!size-[30px] @max-[340px]:[&_.ant-btn]:!min-w-[30px] @max-[340px]:[&_.ant-btn]:!px-0 @max-[340px]:[&_.ant-btn]:!justify-center" : ""}`}>
                        {permissionControl}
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
                            <Button type="text" shape="circle" className="!h-8 !w-8 !min-w-8" style={{ color: theme.node.text }} icon={<Menu className="size-4" />} aria-label="添加素材" />
                        </Dropdown>
                        {onSkillSelect && onSkillRemove ? <CanvasAgentSkillPopover selectedSkills={selectedSkills} onSelect={onSkillSelect} onDeleteSelected={onSkillRemove} /> : null}
                        {codexControls}
                        {!codexMode ? (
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
                        ) : null}
                    </div>
                    <div className="flex shrink-0 items-center gap-1">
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
                                <Button data-canvas-no-zoom type="text" className="!h-8 !w-8 !min-w-8 !justify-center !rounded-full !p-0" style={{ color: theme.node.muted, background: theme.toolbar.itemHover }} aria-label="上下文用量" aria-expanded={contextOpen}>
                                    <Progress type="circle" percent={contextPercent ?? 0} size={18} strokeWidth={14} showInfo={false} strokeColor={theme.node.text} railColor={theme.node.stroke} />
                                </Button>
                            </Tooltip>
                        </Popover>
                        <Button
                            type="primary"
                            shape="circle"
                            className="!size-10 !min-w-10"
                            disabled={!isRunning && !prompt.trim() && !selectedSkills?.length}
                            onClick={() => (isRunning ? onStop?.() : void submit())}
                            aria-label={isRunning ? "停止" : "发送"}
                            icon={isRunning ? <Square className="size-4 fill-current" /> : <ArrowUp className="size-4" />}
                        />
                    </div>
                </div>
            </div>
        </div>
    );
    return assistantUi ? <ComposerPrimitive.Root className="contents">{content}</ComposerPrimitive.Root> : content;
}

export function assistantToPromptReference(reference: CanvasAssistantReference): CanvasResourceReference {
    const kind = reference.type === CanvasNodeType.Video ? "video" : reference.type === CanvasNodeType.Audio ? "audio" : reference.type === CanvasNodeType.Text ? "text" : "image";
    return { id: reference.id, nodeId: reference.id, kind, label: reference.label || reference.title, title: reference.title, previewUrl: reference.dataUrl || reference.url, storageKey: reference.storageKey, mimeType: reference.mimeType, text: reference.text, active: true };
}
