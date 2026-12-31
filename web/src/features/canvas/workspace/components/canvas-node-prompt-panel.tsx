import { useEffect, useMemo, useRef, useState } from "react";
import { ArrowLeftRight, ArrowUp, Clapperboard, LoaderCircle, Maximize2, Square, X } from "lucide-react";
import { Button, InputNumber, Modal, Popover, Segmented, Tooltip } from "antd";

import { ModelPicker } from "@/shared/components/workbench/model-picker";
import { WorkflowCustomFieldsPopover } from "@/shared/components/workbench/workflow-custom-fields-popover";
import {
    videoDraftCapabilityFor,
    videoDraftSupportsReferenceOnly,
    videoProfileForOperation,
    videoSupportsFrameReferences,
} from "@/shared/lib/catalog-capability";
import { canvasModelSelectionPatch, modelRequestOptions, type ModelRequirements } from "@/shared/lib/model-selection";
import { validateVideoInput } from "@/shared/lib/video-input-plan";
import { canvasGlassFrostedSurface, CANVAS_GLASS_BACKDROP_CLASS, canvasThemes } from "@/shared/lib/canvas-theme";
import { isWorkflowProviderProtocol } from "@/shared/lib/model-channel";
import { catalogModelCostFor, catalogModelProtocol, channelIdForActiveModel, type AiConfig } from "@/shared/lib/model-config-pure";
import { getCustomExposedWorkflowFields } from "@/shared/lib/workflow-fields";
import { useConfigStore, useEffectiveConfig } from "@/shared/stores/use-config-store";
import { CreditSymbol } from "@/shared/constant/credits";
import { billingQuoteCompactAmount, billingQuoteLabel, useBillingQuote } from "@/shared/hooks/use-billing-quote";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { buildGenerationConfig, defaultMode } from "../../generation/domain/config";
import { effectiveInputCandidateFromNode, resolveGenerationInputs, type EffectiveInputCandidate } from "../../generation/domain/effective-inputs";
import {
    clampPromptModalSize,
    PROMPT_INPUT_DEFAULT_HEIGHT,
    PROMPT_MODAL_DEFAULT_HEIGHT,
    PROMPT_MODAL_DEFAULT_WIDTH,
    PROMPT_MODAL_VIEWPORT_MARGIN,
} from "../../lib/canvas-prompt-editor-size";
import { autoMentionCanvasResourceReferences, extractReferencedMediaNodeIds, formatReferenceMentionLabel } from "../../lib/canvas-prompt-tokens";
import { readNodeGenerationSpec } from "../../lib/generation-contract";
import { coalesceCanvasImageConfigChange } from "../image-config-change";
import type { CanvasGenerationMode as CanvasNodeGenerationMode } from "@/shared/types/canvas";
import { CanvasImageSettingsPopover } from "./canvas-image-settings-popover";
import { CanvasPortraitTexturePopover } from "./canvas-portrait-texture-popover";
import { hasCameraMoveInPrompt, toggleCameraMoveInPrompt, VIDEO_CAMERA_MOVE_PRESETS } from "../../media/domain/video-camera-moves";
import { CanvasCameraControl } from "./canvas-camera-control";
import { CanvasPromptLibrary } from "./canvas-prompt-library";
import { CanvasAudioSettingsPopover, type CanvasAudioSettingKey } from "./canvas-audio-settings-popover";
import { CanvasPromptChipInput, type CanvasPromptChipInputActions } from "../shared/canvas-prompt-chip-input";
import {
    CanvasNodeReferenceBar,
    CanvasReferenceAddMenuButton,
    CanvasReferencePickerButton,
} from "./canvas-node-reference-bar";
import {
    PromptFontSizeControl,
    PromptHeightResizeHandle,
    PromptModalResizeHandles,
    useCanvasPromptFontSize,
} from "./canvas-node-prompt-resize";
import { CanvasPromptReferenceTools } from "./canvas-prompt-reference-tools";
import {
    CanvasVideoSettingsPopover,
    findMatchedFrameOption,
    frameOptionSelectionKey,
    FrameReferenceTile,
    type CanvasVideoFrameOption,
    type CanvasVideoResourceOption,
} from "./canvas-video-settings-popover";
import {
    CanvasVideoDraftActions,
    isUpgradeableVideoDraftNode,
    type CanvasVideoDraftActionMode,
} from "./canvas-video-draft-actions";
import { CanvasImageLayerControls } from "./canvas-image-layer-controls";
import { CanvasNodeType, type CanvasConnection, type CanvasNodeData, type CanvasNodeMetadata } from "@/shared/types/canvas";
import { isCanvasImageNodeType, isPanoramaNodeType } from "../utils/canvas-panorama";
import { canvasVideoOperation, canvasVideoReferenceMode, videoMediaMentionIssue, videoReferenceOperation } from "../utils/canvas-video-reference-mode";
import { planCanvasVideoPanelInput } from "../canvas-video-request";
import type { CanvasVideoReferenceMode } from "@/shared/types/canvas";
import type { CanvasResourceReference } from "../utils/canvas-resource-references";
import { useIsCanvasNodeRunning } from "../[id]/hooks/use-canvas-generation-store";

export type { CanvasVideoFrameOption };

const EMPTY_MENTION_REFERENCES: CanvasResourceReference[] = [];
const EMPTY_CONNECTED_NODES: CanvasNodeData[] = [];
const EMPTY_VIDEO_FRAME_OPTIONS: CanvasVideoFrameOption[] = [];
const EMPTY_VIDEO_RESOURCE_OPTIONS: CanvasVideoResourceOption[] = [];

type CanvasNodePromptPanelProps = {
    node: CanvasNodeData;
    projectId?: string;
    isRunning?: boolean;
    onPromptChange: (nodeId: string, prompt: string) => void;
    onConfigChange: (nodeId: string, patch: Partial<CanvasNodeData["metadata"]>) => void;
    onGenerate: (nodeId: string, mode: CanvasNodeGenerationMode, prompt: string) => void;
    onStop: (nodeId: string) => void;
    mentionReferences?: CanvasResourceReference[];
    connectedNodes?: CanvasNodeData[];
    allNodes?: readonly CanvasNodeData[];
    connections?: readonly CanvasConnection[];
    onDisconnectReference?: (fromNodeId: string, toNodeId: string) => void;
    movableReferenceIds?: ReadonlySet<string>;
    onMoveReference?: (nodeId: string, movedId: string, targetId: string) => void;
    onReplaceReferenceWithNode?: (targetNodeId: string, oldSourceId: string, newSourceId: string) => void;
    onReplaceReferenceWithFile?: (targetNodeId: string, oldSourceId: string, file: File) => void;
    onStartReferenceSelection?: (nodeId: string) => void;
    onUploadReferenceFiles?: (nodeId: string, files: File[]) => void;
    onOpenReferenceAssetPicker?: (nodeId: string) => void;
    videoFrameOptions?: CanvasVideoFrameOption[];
    videoResourceOptions?: CanvasVideoResourceOption[];
    onImageSettingsOpenChange?: (open: boolean) => void;
    onUpgradeVideoDraft?: (node: CanvasNodeData, resolution: string) => Promise<void> | void;
    onCompactPanelWidthChange?: (width: number | undefined) => void;
    onClose?: () => void;
};

export function CanvasNodePromptPanel({ node, projectId = "", isRunning, onPromptChange, onConfigChange, onGenerate, onStop, mentionReferences = EMPTY_MENTION_REFERENCES, connectedNodes = EMPTY_CONNECTED_NODES, allNodes, connections, videoFrameOptions = EMPTY_VIDEO_FRAME_OPTIONS, videoResourceOptions = EMPTY_VIDEO_RESOURCE_OPTIONS, onDisconnectReference, movableReferenceIds, onMoveReference, onReplaceReferenceWithNode, onReplaceReferenceWithFile, onStartReferenceSelection, onUploadReferenceFiles, onOpenReferenceAssetPicker, onImageSettingsOpenChange, onUpgradeVideoDraft, onCompactPanelWidthChange, onClose }: CanvasNodePromptPanelProps) {
    const subscribedRunning = useIsCanvasNodeRunning(projectId, node.id);
    const effectiveRunning = isRunning ?? subscribedRunning;
    const globalConfig = useEffectiveConfig();
    const openConfigDialog = useConfigStore((state) => state.openConfigDialog);
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const mode = defaultMode(node.type);
    const config = buildGenerationConfig(globalConfig, node, mode, connectedNodes);
    const isPanorama = isPanoramaNodeType(node.type);
    const isPortraitTexture = mode === "image" && node.metadata?.workflowKind === "portrait-texture";
    const textOverwrite = node.type === CanvasNodeType.Text && node.metadata?.status === "loading";
    const mediaLoading = (isCanvasImageNodeType(node.type) || node.type === CanvasNodeType.Video || node.type === CanvasNodeType.Audio || textOverwrite) && node.metadata?.status === "loading";
    const isStopping = node.metadata?.status === "stopping";
    const stopFailed = isStopping && Boolean(node.metadata?.errorDetails);
    const canStop = Boolean(node.metadata?.clientTaskId) && !node.metadata?.isBatchRoot && (mediaLoading || stopFailed);
    const generating = (effectiveRunning && node.metadata?.status !== "stopped") || mediaLoading;
    const showStop = canStop || isStopping;
    const hasTextContent = node.type === CanvasNodeType.Text && Boolean(node.metadata?.content?.trim());
    const hasImageContent = isCanvasImageNodeType(node.type) && Boolean(node.metadata?.content);
    const sourcePrompt = isPanorama ? node.metadata?.panoramaSourcePrompt || "" : node.metadata?.composerContent || node.metadata?.prompt || "";
    const [prompt, setPrompt] = useState(sourcePrompt);
    const [expanded, setExpanded] = useState(false);
    const [autoLinkEnabled, setAutoLinkEnabled] = useState(true);
    const [compactEditorHeight, setCompactEditorHeight] = useState<number>(PROMPT_INPUT_DEFAULT_HEIGHT);
    const [expandedModalSize, setExpandedModalSize] = useState<{ width: number; height: number } | null>(null);
    const expandedModalBodyRef = useRef<HTMLDivElement>(null);
    const compactInputActionsRef = useRef<CanvasPromptChipInputActions | null>(null);
    const expandedInputActionsRef = useRef<CanvasPromptChipInputActions | null>(null);
    const { fontSize, setFontSize } = useCanvasPromptFontSize();
    const showVideoDraftActions = mode === "video" && isUpgradeableVideoDraftNode(node, config);
    const draftCapability = useMemo(
        () =>
            mode === "video"
                ? videoDraftCapabilityFor(
                      config,
                      node.metadata?.model || config.model || config.videoModel,
                      node.metadata?.channelId || config.videoChannelId || config.activeChannelId,
                  )
                : null,
        [config, mode, node.metadata?.channelId, node.metadata?.model],
    );
    const defaultDraftResolution = useMemo(() => {
        const resolutions = draftCapability?.finalResolutions || [];
        const saved = node.metadata?.videoDraftResolution?.trim() || "";
        if (saved && resolutions.includes(saved)) return saved;
        return resolutions[0] || "";
    }, [draftCapability?.finalResolutions, node.metadata?.videoDraftResolution]);
    const [draftActionMode, setDraftActionMode] = useState<CanvasVideoDraftActionMode>("final");
    const [selectedDraftResolution, setSelectedDraftResolution] = useState<string>(defaultDraftResolution);
    const [submittingUpgrade, setSubmittingUpgrade] = useState(false);
    const showCompactDraftFinalCard = showVideoDraftActions && draftActionMode === "final";
    const draftUpgrading = submittingUpgrade || generating || node.metadata?.videoDraftStage === "final_generating";

    useEffect(() => {
        setDraftActionMode("final");
    }, [node.id]);

    useEffect(() => {
        setSelectedDraftResolution((current) => {
            const resolutions = draftCapability?.finalResolutions || [];
            if (current && resolutions.includes(current)) return current;
            return defaultDraftResolution;
        });
    }, [node.id, defaultDraftResolution, draftCapability?.finalResolutions]);

    useEffect(() => {
        onCompactPanelWidthChange?.(showCompactDraftFinalCard ? 300 : undefined);
        return () => {
            onCompactPanelWidthChange?.(undefined);
        };
    }, [onCompactPanelWidthChange, showCompactDraftFinalCard]);

    const handleDraftActionModeChange = (nextMode: CanvasVideoDraftActionMode) => {
        setDraftActionMode(nextMode);
        if (nextMode === "draft" && node.metadata?.videoDraft && node.metadata?.mode !== "draft") {
            onConfigChange(node.id, { videoDraft: true, mode: "draft" });
        }
    };

    const handleUpgradeVideoDraft = async (resolution: string) => {
        if (!onUpgradeVideoDraft || draftUpgrading) return;
        setSubmittingUpgrade(true);
        try {
            await onUpgradeVideoDraft(node, resolution);
        } finally {
            setSubmittingUpgrade(false);
        }
    };
    const effectiveInputState = useMemo(() => {
        const candidates: EffectiveInputCandidate[] = [];
        const seenNodeIds = new Set<string>();
        const connectedById = new Map(connectedNodes.map((item) => [item.id, item]));
        for (const reference of mentionReferences) {
            if (reference.nodeId && seenNodeIds.has(reference.nodeId)) continue;
            if (reference.nodeId) seenNodeIds.add(reference.nodeId);
            const resourceId = reference.storageKey?.trim() || undefined;
            const connected = reference.nodeId ? connectedById.get(reference.nodeId) : undefined;
            const durationMs = connected?.metadata?.durationMs;
            const naturalWidth = connected?.metadata?.naturalWidth;
            const naturalHeight = connected?.metadata?.naturalHeight;
            candidates.push({
                ...(reference.nodeId ? { nodeId: reference.nodeId } : {}),
                kind: reference.kind,
                label: reference.label,
                ...(resourceId && resourceId.startsWith("resource:") ? { resourceId } : {}),
                ...(reference.storageKey ? { storageKey: reference.storageKey } : {}),
                ...(reference.previewUrl ? { url: reference.previewUrl } : {}),
                ...(reference.text ? { text: reference.text } : {}),
                ...(durationMs !== undefined ? { durationMs } : {}),
                ...(naturalWidth !== undefined ? { naturalWidth } : {}),
                ...(naturalHeight !== undefined ? { naturalHeight } : {}),
                title: reference.title,
            });
        }
        for (const connected of connectedNodes) {
            if (seenNodeIds.has(connected.id)) continue;
            const candidate = effectiveInputCandidateFromNode(connected);
            if (!candidate) continue;
            seenNodeIds.add(connected.id);
            candidates.push(candidate);
        }
        const spec = readNodeGenerationSpec(node);
        const common = {
            prompt,
            candidates,
            ...(spec ? { spec } : {}),
            ...(node.metadata?.firstFrameNodeId ? { firstFrameNodeId: node.metadata.firstFrameNodeId } : {}),
            ...(node.metadata?.lastFrameNodeId ? { lastFrameNodeId: node.metadata.lastFrameNodeId } : {}),
        };
        const base = resolveGenerationInputs(common);
        const modeValue = mode === "video" ? canvasVideoReferenceMode(node, base.counts.image + base.counts.video + base.counts.audio > 0) : undefined;
        const resolved = mode === "video" && (modeValue === "text" || modeValue === "frames") ? resolveGenerationInputs({ ...common, videoReferenceMode: modeValue }) : base;
        return { base, resolved, modeValue };
    }, [connectedNodes, mentionReferences, mode, node, prompt]);
    const effectiveBase = effectiveInputState.base;
    const rawCounts = effectiveBase.counts;
    const rawVideoOperation = mode === "video"
        ? canvasVideoOperation(node, { textCount: 0, imageCount: rawCounts.image, referenceImageCount: rawCounts.image, videoCount: rawCounts.video, audioCount: rawCounts.audio, characterCount: 0 })
        : undefined;
    // 面板与执行器/工作台共用规范输入计划：模式支持过滤、交集限额、去重、有效时长与未参与引用提示一致。
    const videoPlan = mode === "video" ? planCanvasVideoPanelInput(config, config.model, node, { references: effectiveBase.references }, rawVideoOperation || "") : null;
    const imageCount = mode === "video" && videoPlan ? videoPlan.effectiveCounts.image : rawCounts.image;
    const videoCount = mode === "video" && videoPlan ? videoPlan.effectiveCounts.video : rawCounts.video;
    const audioCount = mode === "video" && videoPlan ? videoPlan.effectiveCounts.audio : rawCounts.audio;
    const hasVideoMedia = rawCounts.image + rawCounts.video + rawCounts.audio > 0;
    const videoReferenceModeValue = effectiveInputState.modeValue;
    const videoOperation = mode === "video" && videoPlan ? (videoPlan.quoteOperation || videoPlan.selectedOperation) : undefined;
    const videoLimitIssues = videoPlan ? validateVideoInput(videoPlan) : [];
    const videoLimitIssue = videoLimitIssues[0] || "";
    const videoUnusedIssue = videoPlan?.unusedMessage || "";
    const quoteVideoDurations = videoPlan?.referenceVideoDurationsMs;
    const billingQuote = useBillingQuote({
        config,
        capability: mode,
        model: config.model,
        channelId: channelIdForActiveModel(config),
        vquality: mode === "video" ? config.vquality : undefined,
        count: mode === "image" ? config.count : 1,
        videoSeconds: mode === "video" ? config.videoSeconds : undefined,
        operation: mode === "image" ? (imageCount > 0 ? "image_to_image" : "text_to_image") : videoOperation,
        imageCount,
        videoCount,
        audioCount,
        ...(quoteVideoDurations ? { referenceVideoDurationsMs: quoteVideoDurations } : {}),
        videoGenerateAudio: mode === "video" ? config.videoGenerateAudio : undefined,
    });
    const quoteLabel = billingQuoteLabel(billingQuote);
    const compactQuoteNumber = billingQuoteCompactAmount(billingQuote);
    const imageRequirements = useMemo(
        () => ({ capability: "image", imageSize: config.size, options: modelRequestOptions(config, "image") }) satisfies ModelRequirements,
        [config],
    );
    const handleImageConfigChange = useMemo(() => coalesceCanvasImageConfigChange((patch) => onConfigChange(node.id, patch)), [node.id, onConfigChange]);

    useEffect(() => {
        setPrompt(sourcePrompt);
    }, [node.id, sourcePrompt]);

    useEffect(() => {
        setCompactEditorHeight(PROMPT_INPUT_DEFAULT_HEIGHT);
        setExpanded(false);
        setExpandedModalSize(null);
    }, [node.id]);

    useEffect(() => {
        if (!expanded) return;
        const onWindowResize = () => {
            setExpandedModalSize((current) =>
                current ? clampPromptModalSize(current, { width: window.innerWidth, height: window.innerHeight }) : current,
            );
        };
        window.addEventListener("resize", onWindowResize);
        return () => window.removeEventListener("resize", onWindowResize);
    }, [expanded]);

    const updatePrompt = (value: string) => {
        setPrompt(value);
        onPromptChange(node.id, value);
    };

    const autoMentionedPrompt = useMemo(
        () => autoMentionCanvasResourceReferences(prompt, mentionReferences),
        [mentionReferences, prompt],
    );
    const canAutoMention = autoMentionedPrompt !== prompt;

    const handleInsertReference = (reference: CanvasResourceReference) => {
        const matched = mentionReferences.find((item) => item.nodeId === reference.nodeId) ?? reference;
        const activeActions = expanded ? expandedInputActionsRef.current : compactInputActionsRef.current;
        if (activeActions) {
            activeActions.insertReference(matched);
            return;
        }
        const token = formatReferenceMentionLabel(matched.label, matched.mentionToken);
        const trimmed = prompt.replace(/\s+$/, "");
        updatePrompt(trimmed ? `${trimmed} ${token} ` : `${token} `);
    };

    const measureExpandedModalSize = () => {
        const rect = expandedModalBodyRef.current?.getBoundingClientRect();
        if (!rect?.width || !rect.height) {
            return { width: PROMPT_MODAL_DEFAULT_WIDTH, height: PROMPT_MODAL_DEFAULT_HEIGHT };
        }
        return { width: Math.round(rect.width), height: Math.round(rect.height) };
    };

    const mediaMentionIds = useMemo(
        () => extractReferencedMediaNodeIds(prompt, mentionReferences),
        [mentionReferences, prompt],
    );
    const firstFrameOption = findMatchedFrameOption(videoFrameOptions, node.metadata?.firstFrameNodeId, node.metadata?.firstFrameSlotId);
    const lastFrameOption = findMatchedFrameOption(videoFrameOptions, node.metadata?.lastFrameNodeId, node.metadata?.lastFrameSlotId);
    const frameNodeIds = [firstFrameOption?.nodeId, lastFrameOption?.nodeId].filter((id): id is string => Boolean(id));
    const videoMentionIssue =
        mode === "video" && (videoReferenceModeValue === "text" || videoReferenceModeValue === "frames")
        && mediaMentionIds.some((id) => videoReferenceModeValue === "text" || !frameNodeIds.includes(id))
            ? videoMediaMentionIssue(videoReferenceModeValue === "frames" ? "frames" : "text")
            : "";
    const videoDraftMode = mode === "video" && config.videoMode === "draft";
    const workflowChannelId =
        mode === "image"
            ? config.imageChannelId
            : mode === "video"
              ? config.videoChannelId
              : mode === "audio"
                ? config.audioChannelId || config.activeChannelId
                : config.textChannelId;
    const workflowModel =
        mode !== "text" && isWorkflowProviderProtocol(catalogModelProtocol(config, config.model, workflowChannelId));
    const customWorkflowFields = useMemo(() => {
        if (!workflowModel) return [];
        const cost = catalogModelCostFor(config, config.model, workflowChannelId);
        return getCustomExposedWorkflowFields(cost?.capabilityConfig);
    }, [config, workflowChannelId, workflowModel]);
    const hasEffectiveVideoReference = mode === "video" && imageCount + videoCount + audioCount > 0;
    const canDraftReferenceOnly =
        videoDraftMode &&
        videoDraftSupportsReferenceOnly(videoPlan?.capability) &&
        hasEffectiveVideoReference;
    const canSubmit =
        !videoMentionIssue &&
        !videoLimitIssue &&
        (node.metadata?.status === "stopped" ||
            workflowModel ||
            Boolean(prompt.trim()) ||
            canDraftReferenceOnly ||
            (isPortraitTexture && (hasImageContent || connectedNodes.length > 0 || mentionReferences.length > 0)) ||
            (isPanorama && (hasImageContent || mentionReferences.length > 0)));

    const changeVideoReferenceMode = (next: CanvasVideoReferenceMode) => {
        if (next === videoReferenceModeValue) return;
        const baseHasVisual = rawCounts.image + rawCounts.video > 0;
        const operation = videoReferenceOperation(next, baseHasVisual);
        const nextProfile = videoPlan?.capability ? videoProfileForOperation(videoPlan.capability, operation) : null;
        onConfigChange(node.id, {
            videoReferenceMode: next,
            videoEditOperation: operation,
            ...(nextProfile?.ratios?.length && !nextProfile.ratios.includes(config.size) ? { size: nextProfile.defaultRatio } : {}),
            ...(next === "frames" ? {
                firstFrameNodeId: videoFrameOptions[0]?.nodeId,
                ...(videoFrameOptions[0]?.slotId ? { firstFrameSlotId: videoFrameOptions[0].slotId } : { firstFrameSlotId: undefined }),
                lastFrameNodeId: videoFrameOptions[1]?.nodeId,
                ...(videoFrameOptions[1]?.slotId ? { lastFrameSlotId: videoFrameOptions[1].slotId } : { lastFrameSlotId: undefined }),
            } : {
                firstFrameNodeId: undefined,
                firstFrameSlotId: undefined,
                lastFrameNodeId: undefined,
                lastFrameSlotId: undefined,
            }),
        });
    };

    const setFrameNode = (patch: { first?: CanvasVideoFrameOption | null; last?: CanvasVideoFrameOption | null }) => {
        const nextPatch: Partial<CanvasNodeMetadata> = {};
        if (patch.first !== undefined) {
            nextPatch.firstFrameNodeId = patch.first?.nodeId || undefined;
            if (patch.first?.slotId || node.metadata?.firstFrameSlotId) {
                nextPatch.firstFrameSlotId = patch.first?.slotId || undefined;
            }
        }
        if (patch.last !== undefined) {
            nextPatch.lastFrameNodeId = patch.last?.nodeId || undefined;
            if (patch.last?.slotId || node.metadata?.lastFrameSlotId) {
                nextPatch.lastFrameSlotId = patch.last?.slotId || undefined;
            }
        }
        onConfigChange(node.id, nextPatch);
    };

    const submit = (closeExpandedOnSubmit = false) => {
        const text = prompt.trim();
        if (!canSubmit || generating || isStopping) return;
        if (!text && canDraftReferenceOnly) {
            onConfigChange(node.id, { videoDraft: true, mode: "draft", videoDraftReferenceOnly: true });
            onGenerate(node.id, mode, "生成样片");
            if (closeExpandedOnSubmit) setExpanded(false);
            return;
        }
        if (node.metadata?.videoDraftReferenceOnly) {
            onConfigChange(node.id, { videoDraftReferenceOnly: undefined });
        }
        onGenerate(node.id, mode, text);
        if (closeExpandedOnSubmit) setExpanded(false);
    };

    const showCameraControl = mode === "image" && !isPanorama;
    const showVideoFrameTiles = mode === "video" && videoReferenceModeValue === "frames" && videoSupportsFrameReferences(videoPlan?.capability);
    const panelIconButtonClass = "!h-[30px] !w-[30px] !min-w-[30px] shrink-0 !rounded-full !bg-transparent !p-0";
    const settingsPillClass = "!h-8 !max-w-[172px] !shrink-0 !justify-start !rounded-full !bg-transparent !px-2.5 !text-[12.5px] hover:!bg-[rgb(24_24_27/0.055)] dark:hover:!bg-[rgb(255_255_255/0.07)]";
    const modelPickerPillClass = "!h-8 !max-w-[188px] !min-w-0 !shrink-0 !text-[12.5px]";
    const firstFrameKey = firstFrameOption ? frameOptionSelectionKey(firstFrameOption) : "";
    const lastFrameKey = lastFrameOption ? frameOptionSelectionKey(lastFrameOption) : "";

    if (showCompactDraftFinalCard) {
        return (
            <CanvasVideoDraftActions
                node={node}
                config={config}
                mode="final"
                onModeChange={handleDraftActionModeChange}
                selectedResolution={selectedDraftResolution || defaultDraftResolution}
                onResolutionChange={setSelectedDraftResolution}
                upgrading={draftUpgrading}
                onUpgrade={(resolution) => void handleUpgradeVideoDraft(resolution)}
                onClose={onClose}
            />
        );
    }

    const effectivePlaceholder = isPanorama
        ? "描述想生成的全景，或上传/连接图片作为参考"
        : isPortraitTexture
          ? "可补充额外人像细节要求，或直接按左上角「人像质感」预设生成"
          : workflowModel
            ? "可选补充提示词，或调整下方「工作流参数」后直接生成"
            : canDraftReferenceOnly
              ? "描述要生成的视频内容（可留空，直接按参考素材生成样片）"
              : promptPlaceholder(mode, hasImageContent, hasTextContent);

    const textGenerationCount = Math.max(1, Math.min(15, Math.floor(Math.abs(Number(node.metadata?.count || config.count) || 1))));

    const renderFooterControls = (inExpandedModal: boolean) => {
        const modalPopupContainer = inExpandedModal
            ? (trigger: HTMLElement) => trigger.closest<HTMLElement>(".ant-modal") ?? document.body
            : undefined;
        return (
            <div className="mt-2.5 flex min-w-0 items-center justify-between gap-2">
                <div className="flex min-w-0 items-center gap-1">
                    <CanvasPromptLibrary onSelect={updatePrompt} />
                    {mode === "image" ? (
                        <>
                            <ModelPicker canvasPill className={modelPickerPillClass} config={config} value={config.model} channelId={config.imageChannelId} requirements={imageRequirements} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId, ...canvasModelSelectionPatch(config, model, channelId, "image") })} capability="image" showSelectedPrice={false} onMissingConfig={() => openConfigDialog(true)} />
                            <CanvasImageSettingsPopover
                                config={config}
                                placement={inExpandedModal ? "topRight" : "topLeft"}
                                buttonClassName={settingsPillClass}
                                onConfigChange={handleImageConfigChange}
                                onMissingConfig={() => openConfigDialog(true)}
                                onOpenChange={inExpandedModal ? undefined : onImageSettingsOpenChange}
                                showSize={!isPanorama}
                            />
                            {workflowModel && customWorkflowFields.length > 0 ? (
                                <WorkflowCustomFieldsPopover
                                    fields={customWorkflowFields}
                                    values={node.metadata?.workflowFieldValues}
                                    placement={inExpandedModal ? "topRight" : "topLeft"}
                                    onChange={(workflowFieldValues) => onConfigChange(node.id, { workflowFieldValues })}
                                />
                            ) : null}
                            {node.metadata?.imageLayerGroup ? <CanvasImageLayerControls node={node} onChange={(patch) => onConfigChange(node.id, patch)} /> : null}
                        </>
                    ) : mode === "video" ? (
                        <>
                            <ModelPicker canvasPill className={modelPickerPillClass} config={config} value={config.model} channelId={config.videoChannelId} requirements={{ capability: "video", videoOperation: videoOperation } satisfies ModelRequirements} videoDraftMode={videoDraftMode} onVideoDraftModeChange={(enabled) => onConfigChange(node.id, { videoDraft: enabled, mode: enabled ? "draft" : undefined })} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId, ...canvasModelSelectionPatch(config, model, channelId, "video") })} capability="video" showSelectedPrice={false} onMissingConfig={() => openConfigDialog(true)} />
                            {videoReferenceModeValue ? (
                                <Segmented
                                    size="small"
                                    className="mx-0.5 shrink-0"
                                    value={videoReferenceModeValue}
                                    disabled={generating}
                                    options={[
                                        { label: "文生", value: "text" },
                                        { label: "全能", value: "all", disabled: !hasVideoMedia },
                                        { label: "首尾帧", value: "frames", disabled: !videoFrameOptions.length && videoReferenceModeValue !== "frames" },
                                    ]}
                                    onChange={(value) => changeVideoReferenceMode(value as CanvasVideoReferenceMode)}
                                />
                            ) : null}
                            <CanvasVideoSettingsPopover config={config} operation={videoOperation} placement={inExpandedModal ? "topRight" : "topLeft"} buttonClassName={settingsPillClass} resourceOptions={videoResourceOptions} metadata={node.metadata} onMetadataChange={(patch) => onConfigChange(node.id, patch)} onConfigChange={(key, value) => onConfigChange(node.id, videoConfigPatch(key, value))} />
                            {workflowModel && customWorkflowFields.length > 0 ? (
                                <WorkflowCustomFieldsPopover
                                    fields={customWorkflowFields}
                                    values={node.metadata?.workflowFieldValues}
                                    placement={inExpandedModal ? "topRight" : "topLeft"}
                                    onChange={(workflowFieldValues) => onConfigChange(node.id, { workflowFieldValues })}
                                />
                            ) : null}
                        </>
                    ) : mode === "audio" ? (
                        <>
                            <ModelPicker canvasPill className={modelPickerPillClass} config={config} value={config.model} channelId={config.audioChannelId || config.activeChannelId} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="audio" showSelectedPrice={false} onMissingConfig={() => openConfigDialog(true)} />
                            <CanvasAudioSettingsPopover config={config} placement={inExpandedModal ? "topRight" : "topLeft"} resourceOptions={videoResourceOptions} metadata={node.metadata} onMetadataChange={(patch) => onConfigChange(node.id, patch)} buttonClassName={settingsPillClass} onConfigChange={(key, value) => onConfigChange(node.id, audioConfigPatch(key, value))} />
                            {workflowModel && customWorkflowFields.length > 0 ? (
                                <WorkflowCustomFieldsPopover
                                    fields={customWorkflowFields}
                                    values={node.metadata?.workflowFieldValues}
                                    placement={inExpandedModal ? "topRight" : "topLeft"}
                                    onChange={(workflowFieldValues) => onConfigChange(node.id, { workflowFieldValues })}
                                />
                            ) : null}
                        </>
                    ) : (
                        <>
                            <ModelPicker canvasPill className={modelPickerPillClass} config={config} value={config.model} channelId={config.textChannelId} onChange={(model, channelId) => onConfigChange(node.id, { model, channelId })} capability="text" showSelectedPrice={false} onMissingConfig={() => openConfigDialog(true)} />
                            <Tooltip title="文本生成份数（1~15 份；超过 1 份将在右侧并发派生多个文本结果节点）">
                                <InputNumber
                                    size="small"
                                    min={1}
                                    max={15}
                                    precision={0}
                                    value={textGenerationCount}
                                    aria-label="文本生成份数"
                                    suffix="份"
                                    className="!w-16 shrink-0"
                                    onChange={(next) => {
                                        const count = Math.max(1, Math.min(15, Math.floor(Math.abs(Number(next) || 1))));
                                        onConfigChange(node.id, { count });
                                    }}
                                />
                            </Tooltip>
                        </>
                    )}
                </div>
                <div className="flex shrink-0 items-center gap-1.5">
                    {mentionReferences.length > 0 ? (
                        <CanvasPromptReferenceTools
                            canAutoMention={canAutoMention}
                            autoLinkEnabled={autoLinkEnabled}
                            onAutoMention={() => updatePrompt(autoMentionedPrompt)}
                            onAutoLinkChange={setAutoLinkEnabled}
                            getPopupContainer={modalPopupContainer}
                        />
                    ) : null}
                    {!showStop && compactQuoteNumber ? (
                        <span
                            className="inline-flex items-center gap-1 text-[12.5px] font-medium tabular-nums"
                            style={{ color: theme.node.muted }}
                            title={quoteLabel}
                        >
                            <CreditSymbol />
                            <span>{compactQuoteNumber}</span>
                        </span>
                    ) : null}
                    <Button
                        type={showStop ? "primary" : "default"}
                        danger={showStop}
                        className="!grid !size-[34px] !min-w-[34px] shrink-0 !place-items-center !rounded-full !border-0 !p-0 !shadow-none transition-transform active:scale-95"
                        style={showStop ? undefined : {
                            background: theme.node.text,
                            color: theme.node.panel,
                        }}
                        disabled={(isStopping && !stopFailed) || (!canStop && (generating || !canSubmit))}
                        title={videoMentionIssue || videoLimitIssue || (canStop ? "停止" : compactQuoteNumber ? `${quoteLabel} · 点击生成` : "点击生成")}
                        onClick={canStop ? () => onStop(node.id) : () => submit(inExpandedModal)}
                        aria-label={canStop ? stopFailed ? "重试停止" : "停止" : isStopping ? "停止中" : "生成"}
                    >
                        {showStop ? (
                            isStopping && !stopFailed ? <LoaderCircle className="size-3.5 animate-spin" /> : <Square className="size-3" fill="currentColor" />
                        ) : generating ? (
                            <LoaderCircle className="size-3.5 animate-spin" />
                        ) : (
                            <ArrowUp className="size-4" strokeWidth={2.3} />
                        )}
                    </Button>
                </div>
            </div>
        );
    };

    const promptPanelBody = (
        <div
            data-canvas-no-zoom
            className="relative"
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
        <div
            className={`relative rounded-[22px] border px-3.5 pb-3 pt-3 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{
                ...canvasGlassFrostedSurface(colorTheme),
                boxShadow: colorTheme === "dark"
                    ? "0 24px 56px rgba(0, 0, 0, 0.58), inset 0 1px 0 rgba(255, 255, 255, 0.07)"
                    : "0 20px 48px rgba(15, 23, 42, 0.11), inset 0 1px 0 rgba(255, 255, 255, 0.96)",
            }}
        >
            {/* 面板内部顶行：左侧 [鼠标箭头画布点选] + [参考缩略图 / 首尾帧] + [+ 上传或素材库]，右侧面板工具按钮 */}
            <div className="mb-2 flex items-center justify-between gap-2">
                <div className="flex min-w-0 flex-1 items-center gap-1.5">
                    {showVideoFrameTiles ? (
                        <div className="flex items-center gap-1.5">
                            <CanvasReferencePickerButton nodeId={node.id} onStartSelection={onStartReferenceSelection} />
                            <FrameReferenceTile label="首帧" value={firstFrameKey} options={videoFrameOptions} theme={theme} onChange={(option) => setFrameNode({ first: option })} />
                            <Tooltip title="互换首尾帧">
                                <button
                                    type="button"
                                    aria-label="互换首尾帧"
                                    disabled={generating || (!firstFrameOption && !lastFrameOption)}
                                    className="grid size-6 shrink-0 cursor-pointer place-items-center rounded-full border transition-all duration-150 hover:scale-105 disabled:cursor-not-allowed disabled:opacity-40"
                                    style={{
                                        borderColor: theme.toolbar.border,
                                        color: theme.node.muted,
                                        background: colorTheme === "dark" ? "rgba(22, 22, 26, 0.74)" : "rgba(255, 255, 255, 0.78)",
                                    }}
                                    onClick={() =>
                                        setFrameNode({
                                            first: lastFrameOption ?? null,
                                            last: firstFrameOption ?? null,
                                        })
                                    }
                                >
                                    <ArrowLeftRight className="size-3" />
                                </button>
                            </Tooltip>
                            <FrameReferenceTile label="尾帧" value={lastFrameKey} options={videoFrameOptions} theme={theme} onChange={(option) => setFrameNode({ last: option })} />
                            <CanvasReferenceAddMenuButton
                                nodeId={node.id}
                                onUploadFiles={onUploadReferenceFiles}
                                onOpenAssetPicker={onOpenReferenceAssetPicker}
                            />
                        </div>
                    ) : (
                        <CanvasNodeReferenceBar
                            nodeId={node.id}
                            connectedNodes={connectedNodes}
                            allNodes={allNodes}
                            connections={connections}
                            onDisconnect={onDisconnectReference}
                            onInsertReference={handleInsertReference}
                            movableIds={movableReferenceIds}
                            onMove={onMoveReference}
                            onReplaceReferenceWithNode={onReplaceReferenceWithNode ? (oldId, newId) => onReplaceReferenceWithNode(node.id, oldId, newId) : undefined}
                            onReplaceReferenceWithFile={onReplaceReferenceWithFile ? (oldId, file) => onReplaceReferenceWithFile(node.id, oldId, file) : undefined}
                            onStartSelection={onStartReferenceSelection}
                            onUploadFiles={onUploadReferenceFiles}
                            onOpenAssetPicker={onOpenReferenceAssetPicker}
                        />
                    )}
                    {isPortraitTexture ? (
                        <CanvasPortraitTexturePopover
                            value={node.metadata?.portraitTexture}
                            placement="topLeft"
                            onChange={(portraitTexture) => onConfigChange(node.id, { portraitTexture })}
                        />
                    ) : null}
                </div>
                <div className="flex shrink-0 items-center gap-0.5">
                {mode === "video" ? (
                    <Popover
                        trigger="click"
                        placement="topRight"
                        arrow={false}
                        destroyOnHidden
                        styles={{ container: { padding: 0, background: "transparent", boxShadow: "none" } }}
                        content={
                            <div
                                className="w-[228px] rounded-xl border p-2 shadow-xl"
                                data-canvas-no-zoom
                                style={{
                                    background: colorTheme === "dark" ? "rgba(22, 22, 26, 0.97)" : "rgba(255, 255, 255, 0.98)",
                                    borderColor: theme.toolbar.border,
                                    color: theme.node.text,
                                }}
                                onMouseDown={(event) => event.stopPropagation()}
                                onPointerDown={(event) => event.stopPropagation()}
                            >
                                <div className="mb-1.5 px-1 text-[11px] font-medium" style={{ color: theme.node.muted }}>
                                    运镜快捷词片
                                </div>
                                <div className="grid grid-cols-2 gap-1">
                                    {VIDEO_CAMERA_MOVE_PRESETS.map((preset) => {
                                        const active = hasCameraMoveInPrompt(prompt, preset.snippet);
                                        return (
                                            <button
                                                key={preset.id}
                                                type="button"
                                                aria-pressed={active}
                                                className="h-7 cursor-pointer truncate rounded-lg border px-2 text-left text-[11px] transition-colors"
                                                style={{
                                                    borderColor: active ? theme.node.activeStroke : theme.node.stroke,
                                                    background: active ? theme.toolbar.activeBg : "transparent",
                                                    color: active ? theme.toolbar.activeText : theme.node.text,
                                                }}
                                                onClick={() => updatePrompt(toggleCameraMoveInPrompt(prompt, preset.snippet))}
                                            >
                                                {preset.label}
                                            </button>
                                        );
                                    })}
                                </div>
                            </div>
                        }
                    >
                        <Tooltip title="运镜词片">
                            <Button
                                type="text"
                                className={panelIconButtonClass}
                                style={{ color: theme.node.muted }}
                                icon={<Clapperboard className="size-3.5" />}
                                aria-label="运镜词片"
                            />
                        </Tooltip>
                    </Popover>
                ) : null}
                {showCameraControl ? (
                    <CanvasCameraControl
                        iconOnly
                        value={node.metadata?.cameraControl}
                        onChange={(cameraControl) => onConfigChange(node.id, { cameraControl })}
                    />
                ) : null}
                <PromptFontSizeControl fontSize={fontSize} onChange={setFontSize} />
                <Tooltip title="放大编辑">
                    <Button type="text" className={panelIconButtonClass} style={{ color: theme.node.muted }} icon={<Maximize2 className="size-3.5" />} onClick={() => setExpanded(true)} aria-label="放大编辑" />
                </Tooltip>
                {onClose ? (
                    <Tooltip title="关闭">
                        <Button type="text" className={panelIconButtonClass} style={{ color: theme.node.muted }} icon={<X className="size-3.5" />} onClick={onClose} aria-label="关闭" />
                    </Tooltip>
                ) : null}
                </div>
            </div>
            <CanvasPromptChipInput
                value={prompt}
                references={mentionReferences}
                actionsRef={compactInputActionsRef}
                autoLinkEnabled={autoLinkEnabled}
                onChange={updatePrompt}
                onSubmit={() => submit(false)}
                className="w-full resize-none overflow-y-auto rounded-xl px-1 py-1 leading-relaxed outline-none"
                style={{ background: "transparent", color: theme.node.text, height: compactEditorHeight, fontSize }}
                placeholder={effectivePlaceholder}
            />
            <PromptHeightResizeHandle height={compactEditorHeight} onResize={setCompactEditorHeight} />
            {videoMentionIssue ? (
                <div role="alert" className="mt-1 px-1 text-[11px] leading-4 text-destructive">{videoMentionIssue}</div>
            ) : videoUnusedIssue ? (
                <div className="mt-1 px-1 text-[11px] leading-4 text-amber-600 dark:text-amber-400">{videoUnusedIssue}</div>
            ) : null}

            {renderFooterControls(false)}

            <Modal
                className="canvas-prompt-editor-modal"
                title={
                    <div className="flex items-center justify-between pr-8">
                        <span className="text-sm font-semibold">编辑提示词</span>
                        <div className="flex items-center gap-1">
                            {showCameraControl ? (
                                <CanvasCameraControl
                                    iconOnly
                                    value={node.metadata?.cameraControl}
                                    onChange={(cameraControl) => onConfigChange(node.id, { cameraControl })}
                                />
                            ) : null}
                            <PromptFontSizeControl fontSize={fontSize} onChange={setFontSize} />
                        </div>
                    </div>
                }
                open={expanded}
                centered
                width={expandedModalSize ? expandedModalSize.width : PROMPT_MODAL_DEFAULT_WIDTH}
                style={{ maxWidth: `calc(100vw - ${PROMPT_MODAL_VIEWPORT_MARGIN}px)` }}
                footer={null}
                onCancel={() => setExpanded(false)}
                destroyOnHidden
            >
                <div
                    ref={expandedModalBodyRef}
                    data-canvas-no-zoom
                    className="relative flex flex-col pt-2"
                    style={{
                        height: expandedModalSize ? expandedModalSize.height : PROMPT_MODAL_DEFAULT_HEIGHT,
                        maxHeight: `calc(100dvh - ${PROMPT_MODAL_VIEWPORT_MARGIN + 72}px)`,
                    }}
                    onWheelCapture={(event) => event.stopPropagation()}
                >
                    {isPortraitTexture ? (
                        <div className="mb-2 flex shrink-0 items-center gap-2">
                            <CanvasPortraitTexturePopover
                                value={node.metadata?.portraitTexture}
                                placement="topLeft"
                                onChange={(portraitTexture) => onConfigChange(node.id, { portraitTexture })}
                            />
                        </div>
                    ) : null}
                    <div className="mb-2 shrink-0">
                        <CanvasNodeReferenceBar
                            nodeId={node.id}
                            connectedNodes={connectedNodes}
                            allNodes={allNodes}
                            connections={connections}
                            onDisconnect={onDisconnectReference}
                            onInsertReference={handleInsertReference}
                            movableIds={movableReferenceIds}
                            onMove={onMoveReference}
                            onReplaceReferenceWithNode={onReplaceReferenceWithNode ? (oldId, newId) => onReplaceReferenceWithNode(node.id, oldId, newId) : undefined}
                            onReplaceReferenceWithFile={onReplaceReferenceWithFile ? (oldId, file) => onReplaceReferenceWithFile(node.id, oldId, file) : undefined}
                            onStartSelection={(nodeId) => { setExpanded(false); onStartReferenceSelection?.(nodeId); }}
                            onUploadFiles={onUploadReferenceFiles}
                            onOpenAssetPicker={onOpenReferenceAssetPicker ? (nodeId) => { setExpanded(false); onOpenReferenceAssetPicker(nodeId); } : undefined}
                        />
                    </div>
                    <CanvasPromptChipInput
                        value={prompt}
                        references={mentionReferences}
                        actionsRef={expandedInputActionsRef}
                        autoLinkEnabled={autoLinkEnabled}
                        onChange={updatePrompt}
                        onSubmit={() => submit(true)}
                        containerClassName="min-h-0 flex-1"
                        className="h-full w-full cursor-text overflow-y-auto rounded-2xl border p-4 leading-relaxed outline-none"
                        style={{ background: "transparent", borderColor: theme.toolbar.border, color: theme.node.text, fontSize }}
                        placeholder={effectivePlaceholder}
                    />
                    {videoMentionIssue ? (
                        <div role="alert" className="mt-1 shrink-0 px-1 text-[11px] leading-4 text-destructive">{videoMentionIssue}</div>
                    ) : videoUnusedIssue ? (
                        <div className="mt-1 shrink-0 px-1 text-[11px] leading-4 text-amber-600 dark:text-amber-400">{videoUnusedIssue}</div>
                    ) : null}
                    <div className="shrink-0">{renderFooterControls(true)}</div>
                    <PromptModalResizeHandles size={expandedModalSize} measure={measureExpandedModalSize} onResize={setExpandedModalSize} />
                </div>
            </Modal>
        </div>
        </div>
    );

    if (showVideoDraftActions) {
        return (
            <div className="flex flex-col gap-2">
                <CanvasVideoDraftActions
                    node={node}
                    config={config}
                    mode="draft"
                    onModeChange={handleDraftActionModeChange}
                    selectedResolution={selectedDraftResolution || defaultDraftResolution}
                    onResolutionChange={setSelectedDraftResolution}
                    upgrading={draftUpgrading}
                    onUpgrade={(resolution) => void handleUpgradeVideoDraft(resolution)}
                    onClose={onClose}
                />
                {promptPanelBody}
            </div>
        );
    }

    return promptPanelBody;
}

function promptPlaceholder(mode: CanvasNodeGenerationMode, hasImageContent: boolean, hasTextContent: boolean) {
    if (mode === "video") return "描述要生成的视频内容";
    if (mode === "audio") return "描述要生成的音频内容";
    if (mode === "image") return hasImageContent ? "请输入你想要把这张图修改成什么" : "描述要生成的图片内容";
    return hasTextContent ? "请输入你想要将本段文本修改成什么" : "请输入你想要生成的文本内容";
}

function videoConfigPatch(key: keyof AiConfig, value: string) {
    if (key === "videoSeconds") return { seconds: value };
    if (key === "videoMode") return { mode: value };
    if (key === "videoNegativePrompt") return { negativePrompt: value };
    if (key === "videoMultiShot") return { multiShot: value };
    if (key === "videoShotType") return { shotType: value };
    if (key === "videoGenerateAudio") return { generateAudio: value };
    if (key === "videoCharacterOrientation") return { characterOrientation: value };
    if (key === "videoWatermark") return { watermark: value };
    return { [key]: value };
}

function audioConfigPatch(key: CanvasAudioSettingKey, value: string): Partial<CanvasNodeMetadata> {
    return { [key]: value } as Partial<CanvasNodeMetadata>;
}
