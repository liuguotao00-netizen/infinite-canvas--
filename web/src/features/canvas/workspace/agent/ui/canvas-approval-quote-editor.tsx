import { useMemo, useState } from "react";
import { Check, Film, Image as ImageIcon, Music2, RotateCcw } from "lucide-react";

import { ContractAudioSettingsPanel, type ContractAudioSettingKey } from "@/shared/components/workbench/contract-audio-settings-panel";
import { ContractVideoSettingsPanel } from "@/shared/components/workbench/contract-video-settings-panel";
import { ImageSettingsPanel } from "@/shared/components/workbench/image-settings-panel";
import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { ModelRequirements } from "@/shared/lib/model-selection";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type {
    CanvasAgentActionCard as ActionCard,
    CanvasAgentRequoteInput,
} from "@/features/canvas/types/canvas-agent-work";
import {
    buildApprovalPanelAiConfig,
    buildApprovalRequotePayload,
    deriveApprovalVideoOperation,
    normalizeImageApprovalForModel,
    normalizeVideoApprovalForModel,
    parseApprovalImageParameters,
    resolveApprovalModelIdentity,
    toApprovalModelSelection,
    type ApprovalDraftSettings,
    type ApprovalMediaCapability,
    type ApprovalModelSelection,
} from "../core/canvas-approval-capability";
import { parseCanvasApprovalCommand } from "../core/canvas-approval-policy";
import { useStableCanvasSelectableNodes } from "../hooks/use-stable-canvas-selectable-nodes";

const UUID_FILE_PATTERN = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}(?:\.[a-z0-9]+)?$/i;

function toError(value: unknown, fallback: string) {
    return value instanceof Error ? value : new Error(fallback);
}

function readableReferenceTitle(title: string | undefined, type: string | undefined, index: number) {
    const trimmed = (title || "").trim();
    if (trimmed && !UUID_FILE_PATTERN.test(trimmed)) return trimmed;
    const prefix = type === "video" ? "视频" : type === "audio" ? "音频" : type === "panorama" ? "全景图" : "图片";
    return `${prefix} ${index + 1}`;
}

/**
 * 审批报价调参编辑器（L3 薄展示层，硬切零静态枚举、零双轨）：
 * - 模型与图/视/音规格 100% 复用共享权威能力组件（ModelPicker / ImageSettingsPanel / ContractVideoSettingsPanel / ContractAudioSettingsPanel）；
 * - 切模型自动通过 L2 纯 TS 层按目录能力合同归一化合法参数；
 * - 保留单张审批改提示词与参考素材、批量审批 `clearKeys` 恢复单项各自默认及逻辑模型零脏 `modelKey`。
 */
export function CanvasApprovalQuoteEditor({
    card,
    projectId,
    onRequote,
    disabled,
}: {
    card: ActionCard;
    projectId: string;
    onRequote: (input: CanvasAgentRequoteInput) => Promise<unknown>;
    disabled?: boolean;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const effectiveConfig = useEffectiveConfig();
    const frontendModelsEnabled = useConfigStore((state) => state.publicSettings?.features?.frontendModelsEnabled === true);
    const command = parseCanvasApprovalCommand(card.intent.command);
    const request = command?.request;
    const frozenArgs = command?.args || {};
    const proposalArgs = command?.proposal?.args || frozenArgs;
    const tool = card.intent.tool;
    const isBatch = tool === "generate_media_batch";
    const batchMode = isBatch ? command?.mode : undefined;
    const capability: ApprovalMediaCapability = (isBatch ? batchMode === "video" : tool === "generate_video")
        ? "video"
        : (isBatch ? batchMode === "audio" : tool === "generate_audio")
          ? "audio"
          : "image";
    const nodes = useStableCanvasSelectableNodes(projectId);

    const commandSelection = isBatch ? command?.selection : request?.Selection || command?.selection;
    const priceModel = typeof command?.price?.model === "string" ? command.price.model.trim() : "";
    const priceChannel = typeof command?.price?.channel === "string" ? command.price.channel.trim() : "";
    const initialSelection: ApprovalModelSelection = {
        logicalModelId: String(commandSelection?.logicalModelId || (!isBatch ? command?.logicalModelId : "") || proposalArgs.logicalModelId || "").trim() || undefined,
        channelId: String(commandSelection?.channelId || command?.channelId || (!isBatch ? priceChannel : "") || proposalArgs.channelId || "").trim() || undefined,
        modelKey: String(commandSelection?.modelKey || proposalArgs.modelKey || "").trim() || undefined,
    };
    // 批量审批未显式下发 selection 时，若 command.model 精确命中目录真实模型则仅用于能力回显与选模；若已有 logicalModelId 则绝不掺入脏 modelKey。
    const catalogMatchedBatchModel =
        isBatch && !initialSelection.logicalModelId && !initialSelection.modelKey && command?.model
            ? (effectiveConfig.publicChannels || []).some((ch) => (!initialSelection.channelId || ch.id === initialSelection.channelId) && (ch.models || []).includes(command.model!))
                ? command.model
                : undefined
            : undefined;
    const initialIdentity = resolveApprovalModelIdentity(
        initialSelection,
        !isBatch ? command?.model || priceModel : catalogMatchedBatchModel,
        frontendModelsEnabled,
    );
    const initialSources = Array.isArray(proposalArgs.sourceNodeIds) ? proposalArgs.sourceNodeIds.map(String) : [];

    const [pending, setPending] = useState(false);
    const [error, setError] = useState<Error | null>(null);
    const [prompt, setPrompt] = useState(String(request?.Prompt || proposalArgs.prompt || ""));
    const [selectedModel, setSelectedModel] = useState(initialIdentity.model);
    const [selectedChannelId, setSelectedChannelId] = useState<string | undefined>(initialIdentity.channelId);
    const [selection, setSelection] = useState<ApprovalModelSelection>(
        initialSelection.logicalModelId
            ? { logicalModelId: initialSelection.logicalModelId }
            : initialSelection.modelKey
              ? { ...(initialSelection.channelId ? { channelId: initialSelection.channelId } : {}), modelKey: initialSelection.modelKey }
              : toApprovalModelSelection(initialIdentity.model, initialIdentity.channelId, frontendModelsEnabled),
    );
    const [sources, setSources] = useState<string[]>(initialSources);
    const [clearedBatchKeys, setClearedBatchKeys] = useState<ReadonlySet<string>>(() => new Set());
    const [draft, setDraft] = useState<ApprovalDraftSettings>(() => ({
        size: String(request?.Options?.size || proposalArgs.size || ""),
        imageResolution: String(request?.Options?.imageResolution || proposalArgs.imageResolution || ""),
        quality: String(request?.Options?.quality || proposalArgs.quality || ""),
        count: String(request?.Options?.count || proposalArgs.count || "1"),
        imageParameters: parseApprovalImageParameters(request?.Options?.imageParameters ?? proposalArgs.imageParameters),
        imageOutputFormat: String(request?.Options?.imageOutputFormat || proposalArgs.imageOutputFormat || ""),
        vquality: String(request?.Options?.vquality || proposalArgs.vquality || ""),
        seconds: String(request?.Options?.seconds || proposalArgs.seconds || ""),
        generateAudio: Boolean(request?.Options?.generateAudio ?? proposalArgs.generateAudio ?? false),
        watermark: Boolean(request?.Options?.watermark ?? proposalArgs.watermark ?? false),
        fpsBand: String(request?.Options?.fpsBand || proposalArgs.fpsBand || ""),
        voice: String(request?.Options?.voice || proposalArgs.voice || ""),
        audioFormat: String(request?.Options?.audioFormat || proposalArgs.audioFormat || ""),
        audioSpeed: String(request?.Options?.audioSpeed ?? proposalArgs.audioSpeed ?? ""),
        instructions: String(request?.Options?.instructions || proposalArgs.instructions || ""),
        audioMode: String(request?.Options?.audioMode || proposalArgs.audioMode || "tts"),
    }));

    const referenceNodes = useMemo(
        () => nodes.filter((node) => ["image", "video", "audio", "panorama", "colorgrade", "media-conversion"].includes(String(node.type || ""))),
        [nodes],
    );
    const selectedSourceCounts = useMemo(() => {
        const selectedSet = new Set(sources);
        let imageCount = 0;
        let videoCount = 0;
        let audioCount = 0;
        for (const node of referenceNodes) {
            if (!selectedSet.has(node.id)) continue;
            if (node.type === "video") videoCount += 1;
            else if (node.type === "audio") audioCount += 1;
            else imageCount += 1;
        }
        return { imageCount, videoCount, audioCount };
    }, [referenceNodes, sources]);
    const videoOperation = useMemo(
        () => (capability === "video" ? deriveApprovalVideoOperation(selectedSourceCounts, proposalArgs) : undefined),
        [capability, proposalArgs, selectedSourceCounts],
    );
    const panelAiConfig = useMemo(
        () => buildApprovalPanelAiConfig(effectiveConfig, capability, selectedModel, selectedChannelId, draft),
        [capability, draft, effectiveConfig, selectedChannelId, selectedModel],
    );
    const modelRequirements = useMemo<ModelRequirements>(
        () => ({
            capability,
            ...(capability === "video" && videoOperation ? { videoOperation } : {}),
            ...(capability === "image" && draft.size ? { imageSize: draft.size } : {}),
        }),
        [capability, draft.size, videoOperation],
    );

    const markBatchKeyActive = (key: string) => {
        if (!isBatch || !clearedBatchKeys.has(key)) return;
        setClearedBatchKeys((prev) => {
            const next = new Set(prev);
            next.delete(key);
            return next;
        });
    };

    const clearBatchOverrideKey = (key: string) => {
        setClearedBatchKeys((prev) => new Set(prev).add(key));
        setDraft((prev) => {
            if (key === "size") return { ...prev, size: "" };
            if (key === "vquality") return { ...prev, vquality: "" };
            if (key === "seconds") return { ...prev, seconds: "" };
            if (key === "quality") return { ...prev, quality: "" };
            if (key === "imageResolution") return { ...prev, imageResolution: "" };
            if (key === "voice") return { ...prev, voice: "" };
            if (key === "audioFormat") return { ...prev, audioFormat: "" };
            if (key === "audioSpeed") return { ...prev, audioSpeed: "" };
            return prev;
        });
    };

    const handleModelChange = (nextModel: string, nextChannelId?: string) => {
        setSelectedModel(nextModel);
        setSelectedChannelId(nextChannelId);
        setSelection(toApprovalModelSelection(nextModel, nextChannelId, frontendModelsEnabled));
        if (capability === "image") {
            setDraft((current) => normalizeImageApprovalForModel(effectiveConfig, nextModel, nextChannelId, current));
        } else if (capability === "video") {
            setDraft((current) =>
                normalizeVideoApprovalForModel(effectiveConfig, nextModel, nextChannelId, videoOperation || "text_to_video", current),
            );
        }
    };

    const handleImageConfigChange = (key: "quality" | "size" | "count" | "imageResolution", value: string) => {
        markBatchKeyActive(key);
        setDraft((current) => ({ ...current, [key]: value }));
    };

    const handleVideoConfigChange = (
        key: "vquality" | "size" | "videoSeconds" | "videoMode" | "videoNegativePrompt" | "videoGenerateAudio" | "videoWatermark" | "fpsBand",
        value: string,
    ) => {
        if (key === "size") {
            markBatchKeyActive("size");
            setDraft((current) => ({ ...current, size: value }));
        } else if (key === "vquality") {
            markBatchKeyActive("vquality");
            setDraft((current) => ({ ...current, vquality: value }));
        } else if (key === "videoSeconds") {
            markBatchKeyActive("seconds");
            setDraft((current) => ({ ...current, seconds: value }));
        } else if (key === "videoGenerateAudio") {
            markBatchKeyActive("generateAudio");
            setDraft((current) => ({ ...current, generateAudio: value === "true" }));
        } else if (key === "videoWatermark") {
            setDraft((current) => ({ ...current, watermark: value === "true" }));
        } else if (key === "fpsBand") {
            setDraft((current) => ({ ...current, fpsBand: value }));
        }
    };

    const handleAudioConfigChange = (key: ContractAudioSettingKey, value: string) => {
        if (key === "audioVoice") {
            markBatchKeyActive("voice");
            setDraft((current) => ({ ...current, voice: value }));
        } else if (key === "audioFormat") {
            markBatchKeyActive("audioFormat");
            setDraft((current) => ({ ...current, audioFormat: value }));
        } else if (key === "audioSpeed") {
            markBatchKeyActive("audioSpeed");
            setDraft((current) => ({ ...current, audioSpeed: value }));
        } else if (key === "audioInstructions") {
            markBatchKeyActive("instructions");
            setDraft((current) => ({ ...current, instructions: value }));
        } else if (key === "audioMode") {
            setDraft((current) => ({ ...current, audioMode: value }));
        }
    };

    const requote = async () => {
        if (pending || disabled) return;
        setPending(true);
        setError(null);
        try {
            const payload = buildApprovalRequotePayload({
                approvalId: card.approval.approvalId,
                version: card.intent.version,
                digest: card.intent.digest,
                capability,
                isBatch,
                nodeId: request?.NodeID,
                proposalArgs,
                prompt,
                sources,
                selection,
                draft,
                clearedBatchKeys,
            });
            await onRequote(payload);
        } catch (cause) {
            setError(toError(cause, "重新报价失败"));
        } finally {
            setPending(false);
        }
    };

    const batchClearableFields = isBatch
        ? (capability === "video"
            ? [
                { key: "size", label: "画幅", active: Boolean(draft.size && !clearedBatchKeys.has("size")) },
                { key: "vquality", label: "分辨率", active: Boolean(draft.vquality && !clearedBatchKeys.has("vquality")) },
                { key: "seconds", label: "时长", active: Boolean(draft.seconds && !clearedBatchKeys.has("seconds")) },
            ]
            : capability === "image"
              ? [
                  { key: "size", label: "画幅", active: Boolean(draft.size && !clearedBatchKeys.has("size")) },
                  { key: "imageResolution", label: "分辨率", active: Boolean(draft.imageResolution && !clearedBatchKeys.has("imageResolution")) },
                  { key: "quality", label: "质量", active: Boolean(draft.quality && !clearedBatchKeys.has("quality")) },
              ]
              : [
                  { key: "voice", label: "声音", active: Boolean(draft.voice && !clearedBatchKeys.has("voice")) },
                  { key: "audioFormat", label: "格式", active: Boolean(draft.audioFormat && !clearedBatchKeys.has("audioFormat")) },
                  { key: "audioSpeed", label: "语速", active: Boolean(draft.audioSpeed && !clearedBatchKeys.has("audioSpeed")) },
              ]
        ).filter((item) => item.active)
        : [];

    const displayModelFallback = String(command?.displayModelName || command?.model || selectedModel || "选择模型");
    const labelClass = "block text-[11px] font-medium leading-4";

    return (
        <fieldset
            disabled={Boolean(disabled || pending)}
            className="min-w-0 space-y-2.5 border-0 border-t p-0 pt-2.5 text-xs"
            style={{ borderColor: theme.node.stroke }}
            data-canvas-no-zoom
        >
            {!isBatch ? (
                <div
                    className="rounded-xl border px-2.5 py-2 transition-colors focus-within:border-foreground/25"
                    style={{
                        borderColor: theme.node.stroke,
                        background: `color-mix(in srgb, ${theme.node.text} 3.5%, transparent)`,
                    }}
                >
                    <label className="block">
                        <span className="block text-[10.5px] font-medium leading-4" style={{ color: theme.node.muted }}>
                            {capability === "audio" ? "台词文案" : "提示词"}
                        </span>
                        <textarea
                            className="mt-1 block max-h-28 min-h-[56px] w-full resize-y border-0 bg-transparent text-xs leading-relaxed outline-none"
                            style={{ color: theme.node.text }}
                            value={prompt}
                            onChange={(event) => setPrompt(event.target.value)}
                        />
                    </label>
                </div>
            ) : null}

            <div className="space-y-1">
                <div className={labelClass} style={{ color: theme.node.muted }}>
                    模型
                </div>
                <ModelPicker
                    fullWidth
                    config={effectiveConfig}
                    capability={capability}
                    value={selectedModel}
                    channelId={selectedChannelId}
                    requirements={modelRequirements}
                    placeholder={displayModelFallback}
                    showSelectedPrice={false}
                    onChange={handleModelChange}
                />
            </div>

            {batchClearableFields.length ? (
                <div className="flex flex-wrap items-center gap-1.5">
                    <span className="text-[11px]" style={{ color: theme.node.muted }}>
                        全局覆盖：
                    </span>
                    {batchClearableFields.map((field) => (
                        <button
                            key={field.key}
                            type="button"
                            onClick={() => clearBatchOverrideKey(field.key)}
                            className="inline-flex h-6 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px] transition-colors hover:bg-black/[0.04] dark:hover:bg-white/[0.06]"
                            style={{ borderColor: theme.node.stroke, color: theme.node.muted }}
                            title={`恢复每项各自默认${field.label}`}
                        >
                            <RotateCcw className="size-2.5" aria-hidden="true" />
                            <span>清除{field.label}覆盖</span>
                        </button>
                    ))}
                </div>
            ) : null}

            <div
                className="rounded-xl border p-2.5"
                style={{
                    borderColor: theme.node.stroke,
                    background: `color-mix(in srgb, ${theme.node.text} 2.5%, transparent)`,
                }}
            >
                {capability === "image" ? (
                    <ImageSettingsPanel
                        config={panelAiConfig}
                        theme={theme}
                        showTitle={false}
                        showCount={!isBatch}
                        className="min-w-0 space-y-3"
                        onConfigChange={handleImageConfigChange}
                        onImageParametersChange={(imageParameters) => setDraft((current) => ({ ...current, imageParameters }))}
                        onOutputFormatChange={(imageOutputFormat) => setDraft((current) => ({ ...current, imageOutputFormat }))}
                    />
                ) : capability === "video" ? (
                    <ContractVideoSettingsPanel
                        config={panelAiConfig}
                        operation={videoOperation}
                        modelName={selectedModel}
                        theme={theme}
                        showTitle={false}
                        hideNegativePrompt
                        className="min-w-0 space-y-3"
                        onConfigChange={handleVideoConfigChange}
                    />
                ) : (
                    <ContractAudioSettingsPanel
                        config={panelAiConfig}
                        theme={theme}
                        showTitle={false}
                        className="min-w-0 space-y-3"
                        onConfigChange={handleAudioConfigChange}
                    />
                )}
            </div>

            {!isBatch ? (
                <div className="space-y-1.5">
                    <div className={labelClass} style={{ color: theme.node.muted }}>
                        参考素材
                    </div>
                    <div className="flex flex-wrap gap-1.5">
                        {referenceNodes.length ? (
                            referenceNodes.map((node, index) => {
                                const selected = sources.includes(node.id);
                                const displayName = readableReferenceTitle(node.title, String(node.type || ""), index);
                                const TypeIcon = node.type === "video" ? Film : node.type === "audio" ? Music2 : ImageIcon;
                                return (
                                    <button
                                        key={node.id}
                                        type="button"
                                        title={node.title || displayName}
                                        aria-pressed={selected}
                                        onClick={() =>
                                            setSources((current) =>
                                                current.includes(node.id) ? current.filter((id) => id !== node.id) : [...current, node.id],
                                            )
                                        }
                                        className="inline-flex h-7 max-w-44 cursor-pointer items-center gap-1.5 rounded-lg border px-2 text-[11.5px] transition-colors"
                                        style={{
                                            borderColor: selected
                                                ? `color-mix(in srgb, ${theme.node.text} 24%, transparent)`
                                                : theme.node.stroke,
                                            background: selected
                                                ? `color-mix(in srgb, ${theme.node.text} 7.5%, transparent)`
                                                : "transparent",
                                            color: selected ? theme.node.text : theme.node.muted,
                                        }}
                                    >
                                        {selected ? (
                                            <Check className="size-3 shrink-0" aria-hidden="true" />
                                        ) : (
                                            <TypeIcon className="size-3 shrink-0 opacity-65" aria-hidden="true" />
                                        )}
                                        <span className="truncate">{displayName}</span>
                                    </button>
                                );
                            })
                        ) : (
                            <span className="text-[11.5px] opacity-60">当前画布没有可用素材节点</span>
                        )}
                    </div>
                </div>
            ) : null}

            <div className="flex justify-end">
                <button
                    type="button"
                    className="inline-flex h-7 cursor-pointer items-center justify-center rounded-lg border px-3 text-xs font-medium transition-colors hover:bg-black/[0.04] disabled:cursor-not-allowed disabled:opacity-45 dark:hover:bg-white/[0.06]"
                    style={{ borderColor: `color-mix(in srgb, ${theme.node.text} 16%, transparent)`, color: theme.node.text }}
                    disabled={pending || disabled || (!isBatch && !prompt.trim())}
                    onClick={() => void requote()}
                >
                    {pending ? "重新报价中…" : "更新报价并重新确认"}
                </button>
            </div>
            {error ? (
                <p role="alert" className="text-red-500">
                    {error.message}
                </p>
            ) : null}
        </fieldset>
    );
}
