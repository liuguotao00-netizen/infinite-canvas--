import {
    useEffect,
    useLayoutEffect,
    useRef,
    useState,
    type PointerEvent as ReactPointerEvent,
    type RefObject,
} from "react";
import { createPortal } from "react-dom";
import { Loader2, LoaderCircle, Play, ScanFace, SquareDashedMousePointer, X } from "lucide-react";

import {
    CANVAS_GLASS_BACKDROP_CLASS,
    canvasGlassPanelSurface,
    canvasThemes,
} from "@/shared/lib/canvas-theme";
import { isAbortError } from "@/shared/lib/abort-error";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasNodeData, ViewportTransform } from "@/shared/types/canvas";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import {
    buildPortraitEmotionPrompt,
    emotionBlendshapes,
    NEUTRAL_EMOTION_PRESET,
    PORTRAIT_EMOTION_PRESETS,
    type PortraitEmotionImageArtifacts,
    type PortraitEmotionPayload,
    type PortraitEmotionPreset,
    type PortraitFaceBox,
} from "../../media/domain/portrait-emotion";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";

type WorkspaceStatus = "detecting" | "selecting" | "manual" | "editing" | "generating" | "error";

type EmotionCharacter = {
    id: string;
    name: string;
    faceBox: PortraitFaceBox;
};

type EmotionHeadController = {
    applyPreset: (preset: PortraitEmotionPreset) => void;
};

type CanvasEmotionWorkspaceMediaPorts = {
    detectFaces: (url: string, signal?: AbortSignal) => Promise<{ faces: PortraitFaceBox[]; imageWidth: number; imageHeight: number }>;
    buildEmotionArtifacts: (
        url: string,
        box: PortraitFaceBox,
        imageWidth: number,
        imageHeight: number,
        signal?: AbortSignal,
    ) => Promise<PortraitEmotionImageArtifacts>;
};

type CanvasEmotionWorkspaceProps = {
    node: CanvasNodeData;
    /** 同源代理或已解析的安全图片地址，避免跨域污染画布读取像素。 */
    sourceUrl: string;
    viewport: ViewportTransform;
    containerRef: RefObject<HTMLDivElement | null>;
    media: CanvasEmotionWorkspaceMediaPorts;
    onClose: () => void;
    onConfirm: (payload: PortraitEmotionPayload) => void;
};

/**
 * 原位画布表情精调工作区：
 * 1. 画布原图上直接覆盖 SVG 镂空亮窗遮罩，点击识别到的人脸框或按住原图直接拖拽「手动框选」；
 * 2. 节点正上方 48px 紧凑毛玻璃状态条；
 * 3. 选中人物后，在节点正下方浮出 580px 原位面板（人物裁切胶囊 + Three.js 3D 头模 + 5×5 拖拽情绪盘 + 紧凑生成按钮）。
 */
export function CanvasEmotionWorkspace({
    node,
    sourceUrl,
    viewport,
    containerRef,
    media,
    onClose,
    onConfirm,
}: CanvasEmotionWorkspaceProps) {
    const overlayLayer = useCanvasOverlayLayer("page-overlay");
    const [status, setStatus] = useState<WorkspaceStatus>("detecting");
    const [faces, setFaces] = useState<PortraitFaceBox[]>([]);
    const [characters, setCharacters] = useState<EmotionCharacter[]>([]);
    const [activeCharacterId, setActiveCharacterId] = useState("");
    const [preset, setPreset] = useState<PortraitEmotionPreset>(NEUTRAL_EMOTION_PRESET);
    const [imageSize, setImageSize] = useState({
        width: node.metadata?.naturalWidth || 0,
        height: node.metadata?.naturalHeight || 0,
    });
    const [error, setError] = useState("");
    const [manualDraft, setManualDraft] = useState<PortraitFaceBox | null>(null);
    const portalTarget = containerRef.current;

    const mediaRef = useRef(media);
    mediaRef.current = media;

    useEffect(() => {
        if (!sourceUrl) return;
        const controller = new AbortController();
        setStatus("detecting");
        setError("");
        setFaces([]);
        setCharacters([]);
        setActiveCharacterId("");
        setPreset(NEUTRAL_EMOTION_PRESET);
        setManualDraft(null);
        void mediaRef.current
            .detectFaces(sourceUrl, controller.signal)
            .then((result) => {
                if (controller.signal.aborted) return;
                setImageSize({ width: result.imageWidth, height: result.imageHeight });
                setFaces(result.faces);
                if (result.faces.length) {
                    setStatus("selecting");
                    return;
                }
                setStatus("error");
                setError("未识别到清晰人脸，可点击右侧「手动框选」直接在原图框选");
            })
            .catch((reason) => {
                if (controller.signal.aborted || isAbortError(reason)) return;
                setStatus("error");
                setError(reason instanceof Error ? `人脸识别失败：${reason.message}` : "人脸识别失败，请尝试手动框选");
            });
        return () => controller.abort();
    }, [node.id, sourceUrl]);

    useEffect(() => {
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.preventDefault();
            if (status === "manual") {
                setManualDraft(null);
                setStatus(activeCharacterId ? "editing" : faces.length ? "selecting" : "error");
                return;
            }
            onClose();
        };
        window.addEventListener("keydown", handleKeyDown);
        return () => window.removeEventListener("keydown", handleKeyDown);
    }, [activeCharacterId, faces.length, onClose, status]);

    const selectFace = (face: PortraitFaceBox) => {
        const existing = characters.find((character) => sameFace(character.faceBox, face));
        if (existing) {
            setActiveCharacterId(existing.id);
            setStatus("editing");
            setError("");
            return;
        }
        const index = characters.length + 1;
        const character: EmotionCharacter = {
            id: `character-${face.id}`,
            name: `人物 ${index}`,
            faceBox: face,
        };
        setCharacters((current) => [...current, character]);
        setActiveCharacterId(character.id);
        setStatus("editing");
        setError("");
    };

    const beginManualSelection = () => {
        setStatus("manual");
        setManualDraft(null);
        setError("");
    };

    const confirmGeneration = async () => {
        const character = characters.find((item) => item.id === activeCharacterId);
        if (!character || !imageSize.width || !imageSize.height) return;
        setStatus("generating");
        setError("");
        try {
            const artifacts = await mediaRef.current.buildEmotionArtifacts(
                sourceUrl,
                character.faceBox,
                imageSize.width,
                imageSize.height,
            );
            const prompt = buildPortraitEmotionPrompt(preset, {
                characterName: character.name,
                faceBox: character.faceBox,
                editRegion: artifacts.editRegion,
            });
            onConfirm({
                presetId: preset.id,
                intimacy: preset.intimacy,
                arousal: preset.arousal,
                label: preset.label,
                characterName: character.name,
                faceBox: character.faceBox,
                prompt,
                sourceDataUrl: artifacts.sourceDataUrl,
                maskDataUrl: artifacts.maskDataUrl,
                characterDataUrl: artifacts.characterDataUrl,
                editRegion: artifacts.editRegion,
                imageWidth: artifacts.imageWidth,
                imageHeight: artifacts.imageHeight,
            });
        } catch (reason) {
            setStatus("editing");
            setError(reason instanceof Error ? reason.message : "准备局部编辑素材失败");
        }
    };

    if (!portalTarget || !sourceUrl) return null;
    const activeCharacter = characters.find((character) => character.id === activeCharacterId);

    return createPortal(
        <>
            <FaceSelectionOverlay
                node={node}
                viewport={viewport}
                containerRef={containerRef}
                zIndex={overlayLayer.zIndex}
                imageWidth={imageSize.width}
                imageHeight={imageSize.height}
                faces={faces}
                characters={characters}
                activeCharacterId={activeCharacterId}
                status={status}
                manualDraft={manualDraft}
                onManualDraftChange={setManualDraft}
                onManualComplete={(face) => {
                    setFaces((current) => [...current, face]);
                    selectFace(face);
                    setManualDraft(null);
                }}
                onFaceSelect={selectFace}
            />
            <SelectionToolbar
                node={node}
                viewport={viewport}
                containerRef={containerRef}
                zIndex={overlayLayer.zIndex + 2}
                status={status}
                faceCount={faces.length}
                error={error}
                onManualSelect={beginManualSelection}
                onClose={onClose}
            />
            {activeCharacter && (status === "editing" || status === "generating") ? (
                <EmotionPanelAnchor
                    node={node}
                    viewport={viewport}
                    containerRef={containerRef}
                    zIndex={overlayLayer.zIndex + 3}
                >
                    <CanvasNodeEmotionPanel
                        sourceUrl={sourceUrl}
                        imageWidth={imageSize.width}
                        imageHeight={imageSize.height}
                        characters={characters}
                        activeCharacterId={activeCharacterId}
                        preset={preset}
                        generating={status === "generating"}
                        error={error}
                        onSelectCharacter={(id) => {
                            setActiveCharacterId(id);
                            setError("");
                        }}
                        onManualSelect={beginManualSelection}
                        onPresetChange={setPreset}
                        onClose={onClose}
                        onConfirm={() => void confirmGeneration()}
                    />
                </EmotionPanelAnchor>
            ) : null}
        </>,
        portalTarget,
    );
}

/** 贴合原图节点渲染矩形的 SVG 镂空亮窗与人脸框选层。 */
function FaceSelectionOverlay({
    node,
    viewport,
    containerRef,
    zIndex,
    imageWidth,
    imageHeight,
    faces,
    characters,
    activeCharacterId,
    status,
    manualDraft,
    onManualDraftChange,
    onManualComplete,
    onFaceSelect,
}: {
    node: CanvasNodeData;
    viewport: ViewportTransform;
    containerRef: RefObject<HTMLDivElement | null>;
    zIndex: number;
    imageWidth: number;
    imageHeight: number;
    faces: PortraitFaceBox[];
    characters: EmotionCharacter[];
    activeCharacterId: string;
    status: WorkspaceStatus;
    manualDraft: PortraitFaceBox | null;
    onManualDraftChange: (box: PortraitFaceBox | null) => void;
    onManualComplete: (box: PortraitFaceBox) => void;
    onFaceSelect: (box: PortraitFaceBox) => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayRef = useRef<HTMLDivElement>(null);
    const dragStartRef = useRef<{ x: number; y: number } | null>(null);
    const draftIdRef = useRef<string>("");

    useScreenAnchor(overlayRef, node, viewport, containerRef, (next) =>
        imageScreenRect(node, next, imageWidth, imageHeight),
    );

    if (!imageWidth || !imageHeight) return null;
    const interactive = status !== "detecting" && status !== "generating";
    const faceIsSelected = (face: PortraitFaceBox) => characters.find((character) => sameFace(character.faceBox, face));
    const pointerPosition = (event: ReactPointerEvent<HTMLDivElement>) => {
        const bounds = event.currentTarget.getBoundingClientRect();
        return {
            x: clamp(((event.clientX - bounds.left) / Math.max(1, bounds.width)) * imageWidth, 0, imageWidth),
            y: clamp(((event.clientY - bounds.top) / Math.max(1, bounds.height)) * imageHeight, 0, imageHeight),
        };
    };

    const maskId = `emotion-face-mask-${node.id}`;
    return (
        <div
            ref={overlayRef}
            data-canvas-no-zoom
            className={`absolute overflow-hidden rounded-2xl ${status === "manual" ? "cursor-crosshair touch-none" : "pointer-events-none"}`}
            style={{
                left: 0,
                top: 0,
                width: node.width * viewport.k,
                height: node.height * viewport.k,
                zIndex,
            }}
            onPointerDown={
                status === "manual"
                    ? (event) => {
                          event.preventDefault();
                          event.stopPropagation();
                          event.currentTarget.setPointerCapture(event.pointerId);
                          const start = pointerPosition(event);
                          dragStartRef.current = start;
                          draftIdRef.current = `manual-${Date.now()}`;
                          onManualDraftChange({
                              id: draftIdRef.current,
                              x: start.x,
                              y: start.y,
                              width: 0,
                              height: 0,
                              source: "manual",
                          });
                      }
                    : undefined
            }
            onPointerMove={
                status === "manual"
                    ? (event) => {
                          const start = dragStartRef.current;
                          if (!start) return;
                          const current = pointerPosition(event);
                          onManualDraftChange({
                              id: draftIdRef.current || `manual-${Date.now()}`,
                              x: Math.min(start.x, current.x),
                              y: Math.min(start.y, current.y),
                              width: Math.abs(current.x - start.x),
                              height: Math.abs(current.y - start.y),
                              source: "manual",
                          });
                      }
                    : undefined
            }
            onPointerUp={
                status === "manual"
                    ? (event) => {
                          const start = dragStartRef.current;
                          dragStartRef.current = null;
                          if (event.currentTarget.hasPointerCapture(event.pointerId)) {
                              event.currentTarget.releasePointerCapture(event.pointerId);
                          }
                          if (!start) return;
                          const current = pointerPosition(event);
                          const box: PortraitFaceBox = {
                              id: draftIdRef.current || `manual-${Date.now()}`,
                              x: Math.min(start.x, current.x),
                              y: Math.min(start.y, current.y),
                              width: Math.abs(current.x - start.x),
                              height: Math.abs(current.y - start.y),
                              source: "manual",
                          };
                          if (box.width >= Math.max(18, imageWidth * 0.025) && box.height >= Math.max(18, imageHeight * 0.025)) {
                              onManualComplete(box);
                          } else {
                              onManualDraftChange(null);
                          }
                      }
                    : undefined
            }
            onPointerCancel={
                status === "manual"
                    ? () => {
                          dragStartRef.current = null;
                          onManualDraftChange(null);
                      }
                    : undefined
            }
        >
            <svg
                aria-hidden="true"
                className="pointer-events-none absolute inset-0 size-full"
                viewBox={`0 0 ${imageWidth} ${imageHeight}`}
                preserveAspectRatio="none"
            >
                <defs>
                    <mask id={maskId}>
                        <rect width={imageWidth} height={imageHeight} fill="white" />
                        {faces.map((face) => (
                            <rect
                                key={face.id}
                                x={face.x}
                                y={face.y}
                                width={face.width}
                                height={face.height}
                                rx={Math.min(face.width, face.height) * 0.16}
                                fill="black"
                            />
                        ))}
                        {manualDraft ? (
                            <rect
                                x={manualDraft.x}
                                y={manualDraft.y}
                                width={manualDraft.width}
                                height={manualDraft.height}
                                rx={Math.min(manualDraft.width, manualDraft.height) * 0.12}
                                fill="black"
                            />
                        ) : null}
                    </mask>
                </defs>
                <rect width={imageWidth} height={imageHeight} fill="rgba(0,0,0,.38)" mask={`url(#${maskId})`} />
            </svg>

            {faces.map((face) => {
                const selected = faceIsSelected(face);
                const active = selected?.id === activeCharacterId;
                return (
                    <button
                        key={face.id}
                        type="button"
                        aria-label={selected ? `选择 ${selected.name}` : "选择该人脸"}
                        className={`absolute rounded-lg border-2 transition-transform duration-150 hover:scale-[1.025] active:scale-[0.985] ${
                            interactive ? "pointer-events-auto cursor-pointer" : "pointer-events-none"
                        }`}
                        style={{
                            left: `${(face.x / imageWidth) * 100}%`,
                            top: `${(face.y / imageHeight) * 100}%`,
                            width: `${(face.width / imageWidth) * 100}%`,
                            height: `${(face.height / imageHeight) * 100}%`,
                            borderColor: active ? theme.node.activeStroke : "rgba(255,255,255,.94)",
                            boxShadow: active
                                ? `0 0 0 3px color-mix(in srgb, ${theme.node.activeStroke} 28%, transparent), 0 8px 24px rgba(0,0,0,.28)`
                                : "0 8px 20px rgba(0,0,0,.22)",
                        }}
                        onPointerDown={(event) => event.stopPropagation()}
                        onClick={(event) => {
                            event.stopPropagation();
                            onFaceSelect(face);
                        }}
                    >
                        {selected ? (
                            <span
                                className="absolute -top-2.5 left-1/2 -translate-x-1/2 whitespace-nowrap rounded-full px-2 py-0.5 text-[10px] font-semibold shadow-sm"
                                style={{
                                    background: active ? theme.node.activeStroke : "rgba(20,20,22,.82)",
                                    color: active ? theme.node.panel : "#ffffff",
                                }}
                            >
                                {selected.name}
                            </span>
                        ) : null}
                    </button>
                );
            })}

            {manualDraft ? (
                <div
                    className="pointer-events-none absolute rounded-lg border-2 border-dashed border-white"
                    style={{
                        left: `${(manualDraft.x / imageWidth) * 100}%`,
                        top: `${(manualDraft.y / imageHeight) * 100}%`,
                        width: `${(manualDraft.width / imageWidth) * 100}%`,
                        height: `${(manualDraft.height / imageHeight) * 100}%`,
                        boxShadow: "0 0 0 3px rgba(255,255,255,.16)",
                    }}
                />
            ) : null}
        </div>
    );
}

/** 节点正上方 48px 紧凑毛玻璃浮动状态条（检测/选人/手动框选态）。 */
function SelectionToolbar({
    node,
    viewport,
    containerRef,
    zIndex,
    status,
    faceCount,
    error,
    onManualSelect,
    onClose,
}: {
    node: CanvasNodeData;
    viewport: ViewportTransform;
    containerRef: RefObject<HTMLDivElement | null>;
    zIndex: number;
    status: WorkspaceStatus;
    faceCount: number;
    error: string;
    onManualSelect: () => void;
    onClose: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const toolbarRef = useRef<HTMLDivElement>(null);

    useScreenAnchor(toolbarRef, node, viewport, containerRef, (next, container) =>
        toolbarScreenRect(node, next, container, toolbarRef.current),
    );

    if (status === "editing" || status === "generating") return null;

    const label =
        status === "detecting"
            ? "正在识别图中人脸..."
            : status === "manual"
              ? "在图片上按住拖拽，框选需要调表情的人脸"
              : status === "selecting"
                ? `已识别 ${faceCount} 张人脸，点击亮窗选择人物`
                : error || "点击人脸或手动框选要调整的人物";

    return (
        <div
            ref={toolbarRef}
            data-canvas-no-zoom
            className={`absolute flex h-12 w-[420px] max-w-[calc(100%-24px)] items-center rounded-2xl border px-2 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={{
                left: 12,
                top: 76,
                zIndex,
                ...canvasGlassPanelSurface(colorTheme),
            }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className="flex size-full items-center">
                <button
                    type="button"
                    aria-label="关闭表情精调"
                    className="grid size-8 shrink-0 place-items-center rounded-full transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                    onClick={onClose}
                >
                    <X className="size-4" />
                </button>
                <span className="mx-2 h-5 w-px" style={{ background: theme.toolbar.border }} />
                <span
                    className="grid size-8 shrink-0 place-items-center rounded-full"
                    style={{ background: theme.toolbar.itemHover }}
                >
                    {status === "detecting" ? <LoaderCircle className="size-4 animate-spin" /> : <ScanFace className="size-4" />}
                </span>
                <span className="min-w-0 flex-1 truncate px-2 text-xs font-medium leading-none" title={label}>
                    {label}
                </span>
                {status !== "detecting" ? (
                    <button
                        type="button"
                        className="flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl px-2.5 text-xs font-medium leading-none transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                        onClick={onManualSelect}
                    >
                        <SquareDashedMousePointer className="size-3.5" />
                        <span>手动框选</span>
                    </button>
                ) : null}
            </div>
        </div>
    );
}

/** 节点正下方 580px 原位面板定位锚点（严格跟随缩放与平移，不越界）。 */
function EmotionPanelAnchor({
    node,
    viewport,
    containerRef,
    zIndex,
    children,
}: {
    node: CanvasNodeData;
    viewport: ViewportTransform;
    containerRef: RefObject<HTMLDivElement | null>;
    zIndex: number;
    children: React.ReactNode;
}) {
    const anchorRef = useRef<HTMLDivElement>(null);
    useScreenAnchor(anchorRef, node, viewport, containerRef, (next, container) =>
        emotionPanelScreenRect(node, next, container, anchorRef.current),
    );
    return (
        <div
            ref={anchorRef}
            data-canvas-no-zoom
            className="absolute w-[580px] max-w-[calc(100%-24px)]"
            style={{ left: 12, top: 76, zIndex }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            {children}
        </div>
    );
}

/** 节点下方原位 580px 情绪调节面板：人物裁切切换条 + 3D 头模 + 5×5 拖拽情绪坐标盘 + 紧凑生成栏。 */
function CanvasNodeEmotionPanel({
    sourceUrl,
    imageWidth,
    imageHeight,
    characters,
    activeCharacterId,
    preset,
    generating,
    error,
    onSelectCharacter,
    onManualSelect,
    onPresetChange,
    onClose,
    onConfirm,
}: {
    sourceUrl: string;
    imageWidth: number;
    imageHeight: number;
    characters: EmotionCharacter[];
    activeCharacterId: string;
    preset: PortraitEmotionPreset;
    generating: boolean;
    error?: string;
    onSelectCharacter: (characterId: string) => void;
    onManualSelect: () => void;
    onPresetChange: (preset: PortraitEmotionPreset) => void;
    onClose: () => void;
    onConfirm: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];

    return (
        <div
            data-canvas-no-zoom
            className={`w-full overflow-hidden rounded-2xl border shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            style={canvasGlassPanelSurface(colorTheme)}
        >
            {/* 顶栏：人物裁切胶囊切换 + 手动框选 + 关闭 */}
            <div className="flex h-11 items-center gap-2 border-b px-2" style={{ borderColor: theme.toolbar.border }}>
                <div className="flex min-w-0 flex-1 items-center gap-1.5 overflow-x-auto [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
                    {characters.map((character) => {
                        const active = character.id === activeCharacterId;
                        return (
                            <button
                                key={character.id}
                                type="button"
                                className="flex h-8 shrink-0 cursor-pointer items-center gap-2 rounded-xl border px-2 text-xs font-medium outline-none transition-colors"
                                style={{
                                    background: active ? theme.toolbar.activeBg : "transparent",
                                    borderColor: active ? theme.node.activeStroke : theme.toolbar.border,
                                    color: theme.node.text,
                                }}
                                onClick={() => onSelectCharacter(character.id)}
                            >
                                <FaceThumbnail
                                    sourceUrl={sourceUrl}
                                    imageWidth={imageWidth}
                                    imageHeight={imageHeight}
                                    box={character.faceBox}
                                />
                                <span>{character.name}</span>
                            </button>
                        );
                    })}
                    <button
                        type="button"
                        className="flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl border px-2.5 text-xs font-medium opacity-75 transition hover:opacity-100"
                        style={{ borderColor: theme.toolbar.border, color: theme.node.text }}
                        onClick={onManualSelect}
                    >
                        <ScanFace className="size-3.5" />
                        <span>手动框选</span>
                    </button>
                </div>
                <button
                    type="button"
                    aria-label="关闭表情精调"
                    className="grid size-7 shrink-0 place-items-center rounded-full transition-colors hover:bg-black/5 dark:hover:bg-white/10"
                    onClick={onClose}
                >
                    <X className="size-3.5" />
                </button>
            </div>

            {/* 中栏：左侧 3D 头模实时预览 + 右侧 5×5 情绪坐标盘 */}
            <div className="grid h-[216px] grid-cols-[minmax(0,1fr)_212px] gap-2 p-2">
                <EmotionHeadPreview preset={preset} fallbackUrl={sourceUrl} />
                <EmotionPad preset={preset} onChange={onPresetChange} />
            </div>

            {/* 底栏：情绪定位 + 错误提示 + 紧凑生成按钮 */}
            <div className="flex min-h-11 items-center gap-2 border-t px-3" style={{ borderColor: theme.toolbar.border }}>
                <span className="text-[11px]" style={{ color: theme.node.muted }}>
                    情绪定位
                </span>
                <span className="text-xs font-semibold">{preset.label}</span>
                {error ? (
                    <span className="min-w-0 flex-1 truncate text-right text-[11px] text-destructive" title={error}>
                        {error}
                    </span>
                ) : (
                    <span className="flex-1" />
                )}
                <button
                    type="button"
                    disabled={generating}
                    className="flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-xl px-3.5 text-xs font-semibold transition-opacity hover:opacity-90 disabled:cursor-wait disabled:opacity-55"
                    style={{ background: theme.node.activeStroke, color: theme.node.panel }}
                    onClick={onConfirm}
                >
                    {generating ? <LoaderCircle className="size-3.5 animate-spin" /> : <Play className="size-3.5" />}
                    <span>{generating ? "准备生成" : "生成"}</span>
                </button>
            </div>
        </div>
    );
}

/** 精准裁切展示检出或手动框选到的人脸小缩略图。 */
function FaceThumbnail({
    sourceUrl,
    imageWidth,
    imageHeight,
    box,
}: {
    sourceUrl: string;
    imageWidth: number;
    imageHeight: number;
    box: PortraitFaceBox;
}) {
    const scaleX = imageWidth / Math.max(1, box.width);
    const scaleY = imageHeight / Math.max(1, box.height);
    return (
        <span className="relative block size-6 shrink-0 overflow-hidden rounded-md bg-black/20">
            <img
                src={sourceUrl}
                alt=""
                draggable={false}
                className="pointer-events-none absolute max-w-none"
                style={{
                    width: `${scaleX * 100}%`,
                    height: `${scaleY * 100}%`,
                    left: `${-(box.x / Math.max(1, box.width)) * 100}%`,
                    top: `${-(box.y / Math.max(1, box.height)) * 100}%`,
                }}
            />
        </span>
    );
}

/** 5×5 = 25 格拖拽式情绪坐标盘（激动/平静 × 亲近/疏离，含磁吸缩放、十字引导与键盘方向键）。 */
function EmotionPad({
    preset,
    onChange,
}: {
    preset: PortraitEmotionPreset;
    onChange: (preset: PortraitEmotionPreset) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [pointer, setPointer] = useState<{ x: number; y: number } | null>(null);
    const [dragging, setDragging] = useState(false);

    const update = (event: ReactPointerEvent<HTMLDivElement>) => {
        const rect = event.currentTarget.getBoundingClientRect();
        const x = clamp(((event.clientX - rect.left) / Math.max(1, rect.width)) * 5 - 0.5, 0, 4);
        const y = clamp(((event.clientY - rect.top) / Math.max(1, rect.height)) * 5 - 0.5, 0, 4);
        setPointer({ x, y });
        const next = PORTRAIT_EMOTION_PRESETS[Math.round(y) * 5 + Math.round(x)];
        if (next && next.id !== preset.id) onChange(next);
    };

    const selectedColumn = 2 - preset.intimacy;
    const selectedRow = 2 - preset.arousal;

    return (
        <div
            className="relative rounded-xl border px-6 pb-6 pt-6"
            style={{ background: theme.toolbar.itemHover, borderColor: theme.toolbar.border }}
        >
            <span className="pointer-events-none absolute inset-x-0 top-1.5 text-center text-[10px]" style={{ color: theme.node.muted }}>
                激动
            </span>
            <span className="pointer-events-none absolute inset-x-0 bottom-1.5 text-center text-[10px]" style={{ color: theme.node.muted }}>
                平静
            </span>
            <span
                className="pointer-events-none absolute left-1 top-1/2 -translate-y-1/2 text-[10px] [writing-mode:vertical-rl]"
                style={{ color: theme.node.muted }}
            >
                亲近
            </span>
            <span
                className="pointer-events-none absolute right-1 top-1/2 -translate-y-1/2 text-[10px] [writing-mode:vertical-rl]"
                style={{ color: theme.node.muted }}
            >
                疏离
            </span>
            <div
                role="slider"
                aria-label="情绪强度"
                aria-valuetext={preset.label}
                tabIndex={0}
                className="relative grid size-full touch-none cursor-crosshair grid-cols-5 grid-rows-5 outline-none"
                onPointerDown={(event) => {
                    event.preventDefault();
                    event.currentTarget.setPointerCapture(event.pointerId);
                    setDragging(true);
                    update(event);
                }}
                onPointerMove={(event) => {
                    if (dragging) update(event);
                }}
                onPointerUp={(event) => {
                    setDragging(false);
                    setPointer(null);
                    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
                        event.currentTarget.releasePointerCapture(event.pointerId);
                    }
                }}
                onPointerCancel={() => {
                    setDragging(false);
                    setPointer(null);
                }}
                onKeyDown={(event) => {
                    const column = clamp(selectedColumn + (event.key === "ArrowRight" ? 1 : event.key === "ArrowLeft" ? -1 : 0), 0, 4);
                    const row = clamp(selectedRow + (event.key === "ArrowDown" ? 1 : event.key === "ArrowUp" ? -1 : 0), 0, 4);
                    if (column !== selectedColumn || row !== selectedRow) {
                        event.preventDefault();
                        const next = PORTRAIT_EMOTION_PRESETS[row * 5 + column];
                        if (next) onChange(next);
                    }
                }}
            >
                {PORTRAIT_EMOTION_PRESETS.map((item, index) => {
                    const column = index % 5;
                    const row = Math.floor(index / 5);
                    const active = item.id === preset.id;
                    const onPath = !dragging && (column === selectedColumn || row === selectedRow);
                    const distance = pointer ? Math.hypot(pointer.x - column, pointer.y - row) : 4;
                    const proximity = dragging ? Math.max(0, 1 - distance / 1.7) : 0;
                    const scale = active ? 1.6 : 1 + proximity * 0.42;
                    return (
                        <button
                            key={item.id}
                            type="button"
                            aria-label={item.label}
                            title={item.label}
                            className="relative m-auto grid size-7 place-items-center rounded-full outline-none"
                            onClick={() => onChange(item)}
                        >
                            <span
                                className={`block rounded-full transition-transform duration-150 ${
                                    active ? "size-3 border-2 bg-transparent" : "size-2 bg-current"
                                }`}
                                style={{
                                    transform: `scale(${scale})`,
                                    opacity: active ? 1 : onPath ? 0.85 : 0.42 + proximity * 0.45,
                                    color: active || onPath ? theme.node.activeStroke : theme.node.muted,
                                    borderColor: theme.node.activeStroke,
                                    boxShadow: active
                                        ? `0 0 0 4px color-mix(in srgb, ${theme.node.activeStroke} 18%, transparent)`
                                        : undefined,
                                }}
                            />
                        </button>
                    );
                })}
                {dragging && pointer ? (
                    <span
                        className="pointer-events-none absolute size-8 -translate-x-1/2 -translate-y-1/2 rounded-full border"
                        style={{
                            left: `${10 + pointer.x * 20}%`,
                            top: `${10 + pointer.y * 20}%`,
                            borderColor: theme.node.activeStroke,
                            opacity: 0.7,
                        }}
                    />
                ) : null}
            </div>
        </div>
    );
}

/** 原生 Three.js 加载 `/canvas/models/facecap.glb` 实时驱动 28 路 ARKit Blendshapes 头模预览。 */
function EmotionHeadPreview({ preset, fallbackUrl }: { preset: PortraitEmotionPreset; fallbackUrl: string }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const hostRef = useRef<HTMLDivElement>(null);
    const controllerRef = useRef<EmotionHeadController | null>(null);
    const initialPresetRef = useRef(preset);
    const [loading, setLoading] = useState(true);
    const [loadFailed, setLoadFailed] = useState(false);

    useEffect(() => {
        controllerRef.current?.applyPreset(preset);
    }, [preset]);

    useEffect(() => {
        const host = hostRef.current;
        if (!host) return;
        let disposed = false;
        let animFrame = 0;
        const teardowns: Array<() => void> = [];
        setLoading(true);
        setLoadFailed(false);

        void (async () => {
            try {
                const [THREE, { GLTFLoader }, { KTX2Loader }, { MeshoptDecoder }] = await Promise.all([
                    import("three"),
                    import("three/examples/jsm/loaders/GLTFLoader.js"),
                    import("three/examples/jsm/loaders/KTX2Loader.js"),
                    import("three/examples/jsm/libs/meshopt_decoder.module.js"),
                ]);
                if (disposed) return;

                const renderer = new THREE.WebGLRenderer({ antialias: true, alpha: false, powerPreference: "high-performance" });
                renderer.setPixelRatio(Math.min(window.devicePixelRatio || 1, 1.5));
                const scene = new THREE.Scene();
                scene.background = new THREE.Color("#26272a");

                const camera = new THREE.PerspectiveCamera(38, 1, 0.1, 20);
                camera.position.set(0, 0, 4.15);

                scene.add(new THREE.AmbientLight(0xffffff, 0.82));
                const keyLight = new THREE.DirectionalLight(0xffffff, 1.45);
                keyLight.position.set(-2.8, 4, 3);
                scene.add(keyLight);
                const fillLight = new THREE.DirectionalLight(0xc9d0dc, 0.5);
                fillLight.position.set(3, 1, 2);
                scene.add(fillLight);

                const ktx2Loader = new KTX2Loader().setTranscoderPath("/three/basis/").detectSupport(renderer);
                const loader = new GLTFLoader();
                loader.setKTX2Loader(ktx2Loader);
                loader.setMeshoptDecoder(MeshoptDecoder);

                const gltf = await loader.loadAsync("/canvas/models/facecap.glb");
                if (disposed) {
                    ktx2Loader.dispose();
                    renderer.forceContextLoss();
                    renderer.dispose();
                    return;
                }

                const model = gltf.scene.clone(true);
                const morphMeshes: Array<InstanceType<typeof THREE.Mesh>> = [];
                const createdMaterials: Array<InstanceType<typeof THREE.Material>> = [];

                model.traverse((object) => {
                    if (!(object instanceof THREE.Mesh)) return;
                    const material = new THREE.MeshStandardMaterial({
                        color: new THREE.Color("#aaacae"),
                        roughness: 0.9,
                        metalness: 0.01,
                    });
                    createdMaterials.push(material);
                    object.material = material;
                    object.castShadow = false;
                    object.receiveShadow = false;
                    if (object.morphTargetDictionary && object.morphTargetInfluences) {
                        morphMeshes.push(object);
                    }
                });

                const bounds = new THREE.Box3().setFromObject(model);
                const size = bounds.getSize(new THREE.Vector3());
                model.scale.multiplyScalar(2.35 / Math.max(size.y, 0.001));
                const normalizedBounds = new THREE.Box3().setFromObject(model);
                model.position.sub(normalizedBounds.getCenter(new THREE.Vector3()));
                scene.add(model);

                const canvas = renderer.domElement;
                canvas.style.cssText = "width:100%;height:100%;display:block";
                host.appendChild(canvas);

                const renderOnce = () => renderer.render(scene, camera);
                const resize = () => {
                    const width = Math.max(1, host.clientWidth || 1);
                    const height = Math.max(1, host.clientHeight || 1);
                    renderer.setSize(width, height, false);
                    camera.aspect = width / height;
                    camera.updateProjectionMatrix();
                    renderOnce();
                };
                const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(resize) : null;
                observer?.observe(host);
                resize();

                const applyPreset = (nextPreset: PortraitEmotionPreset) => {
                    const targets = emotionBlendshapes(nextPreset);
                    const starts = morphMeshes.map((mesh) => [...(mesh.morphTargetInfluences || [])]);
                    const startTime = performance.now();
                    const duration = 220;
                    if (animFrame) cancelAnimationFrame(animFrame);
                    const step = (now: number) => {
                        if (disposed) return;
                        const progress = Math.min(1, (now - startTime) / duration);
                        const eased = 1 - Math.pow(1 - progress, 3);
                        morphMeshes.forEach((mesh, meshIndex) => {
                            const dictionary = mesh.morphTargetDictionary || {};
                            const influences = mesh.morphTargetInfluences || [];
                            Object.entries(dictionary).forEach(([name, index]) => {
                                const target = targets[name as keyof typeof targets] || 0;
                                const from = starts[meshIndex]?.[index] || 0;
                                influences[index] = from + (target - from) * eased;
                            });
                        });
                        renderOnce();
                        if (progress < 1) animFrame = requestAnimationFrame(step);
                    };
                    animFrame = requestAnimationFrame(step);
                };

                controllerRef.current = { applyPreset };
                applyPreset(initialPresetRef.current);
                setLoading(false);

                teardowns.push(() => {
                    if (animFrame) cancelAnimationFrame(animFrame);
                    observer?.disconnect();
                    canvas.remove();
                    model.traverse((object) => {
                        if (object instanceof THREE.Mesh) object.geometry?.dispose();
                    });
                    createdMaterials.forEach((mat) => mat.dispose());
                    ktx2Loader.dispose();
                    if (controllerRef.current) controllerRef.current = null;
                    renderer.forceContextLoss();
                    renderer.dispose();
                });
            } catch {
                if (disposed) return;
                setLoading(false);
                setLoadFailed(true);
            }
        })();

        return () => {
            disposed = true;
            teardowns.forEach((fn) => fn());
        };
    }, []);

    return (
        <div
            className="relative overflow-hidden rounded-xl border"
            style={{ background: "#26272a", borderColor: theme.toolbar.border }}
        >
            <div ref={hostRef} className="size-full" />
            {loadFailed ? (
                <img src={fallbackUrl} alt="人像原图" className="absolute inset-0 size-full object-contain p-2" />
            ) : null}
            {loading ? (
                <div className="pointer-events-none absolute inset-0 flex items-center justify-center gap-1.5 bg-black/35 text-xs text-white/75">
                    <Loader2 className="size-3.5 animate-spin" />
                    <span>加载 3D 头模...</span>
                </div>
            ) : null}
            <div className="pointer-events-none absolute inset-x-0 bottom-0 h-10 bg-gradient-to-t from-black/55 to-transparent" />
            <span className="pointer-events-none absolute bottom-2 left-2.5 text-[11px] font-medium text-white/75">
                实时预览 · {preset.label}
            </span>
        </div>
    );
}

/** 将 DOM 浮层按实时画布视口同步定位到目标节点，拖拽与缩放零延迟。 */
function useScreenAnchor(
    ref: RefObject<HTMLElement | null>,
    node: CanvasNodeData,
    viewport: ViewportTransform,
    containerRef: RefObject<HTMLDivElement | null>,
    resolve: (viewport: ViewportTransform, container: HTMLDivElement) => { left: number; top: number; width?: number; height?: number },
) {
    const resolveRef = useRef(resolve);
    resolveRef.current = resolve;
    useLayoutEffect(() => {
        const element = ref.current;
        const container = containerRef.current;
        if (!element || !container) return;
        let currentViewport = getCanvasLiveViewport(container) ?? viewport;
        const update = (next: ViewportTransform) => {
            currentViewport = next;
            const rect = resolveRef.current(next, container);
            element.style.left = `${rect.left}px`;
            element.style.top = `${rect.top}px`;
            if (typeof rect.width === "number") element.style.width = `${rect.width}px`;
            if (typeof rect.height === "number") element.style.height = `${rect.height}px`;
        };
        update(currentViewport);
        const observer = typeof ResizeObserver !== "undefined" ? new ResizeObserver(() => update(currentViewport)) : null;
        observer?.observe(container);
        observer?.observe(element);
        const unsubscribe = subscribeCanvasGraphicsViewportPreview(container, update);
        return () => {
            observer?.disconnect();
            unsubscribe();
        };
    }, [containerRef, node.height, node.id, node.metadata?.freeResize, node.position.x, node.position.y, node.width, ref, viewport]);
}

function imageScreenRect(node: CanvasNodeData, viewport: ViewportTransform, imageWidth: number, imageHeight: number) {
    const nodeWidth = node.width * viewport.k;
    const nodeHeight = node.height * viewport.k;
    const nodeLeft = viewport.x + node.position.x * viewport.k;
    const nodeTop = viewport.y + node.position.y * viewport.k;
    if (node.metadata?.freeResize || !imageWidth || !imageHeight) {
        return { left: nodeLeft, top: nodeTop, width: nodeWidth, height: nodeHeight };
    }
    const scale = Math.min(nodeWidth / imageWidth, nodeHeight / imageHeight);
    const width = imageWidth * scale;
    const height = imageHeight * scale;
    return { left: nodeLeft + (nodeWidth - width) / 2, top: nodeTop + (nodeHeight - height) / 2, width, height };
}

function toolbarScreenRect(node: CanvasNodeData, viewport: ViewportTransform, container: HTMLDivElement, element: HTMLElement | null) {
    const width = Math.min(element?.offsetWidth || 420, Math.max(320, container.clientWidth - 24));
    const height = element?.offsetHeight || 48;
    const nodeRect = imageScreenRect(node, viewport, node.metadata?.naturalWidth || node.width, node.metadata?.naturalHeight || node.height);
    const left = clamp(nodeRect.left + nodeRect.width / 2 - width / 2, 12, Math.max(12, container.clientWidth - width - 12));
    const above = nodeRect.top - height - 10;
    const top =
        above >= 72
            ? above
            : clamp(nodeRect.top + nodeRect.height + 10, 72, Math.max(72, container.clientHeight - height - 12));
    return { left, top };
}

function emotionPanelScreenRect(node: CanvasNodeData, viewport: ViewportTransform, container: HTMLDivElement, element: HTMLElement | null) {
    const width = Math.min(element?.offsetWidth || 580, Math.max(320, container.clientWidth - 24));
    const height = element?.offsetHeight || 308;
    const nodeRect = imageScreenRect(node, viewport, node.metadata?.naturalWidth || node.width, node.metadata?.naturalHeight || node.height);
    const left = clamp(nodeRect.left + nodeRect.width / 2 - width / 2, 12, Math.max(12, container.clientWidth - width - 12));
    const below = nodeRect.top + nodeRect.height + 12;
    const maxTop = Math.max(72, container.clientHeight - height - 16);
    const top = below <= maxTop ? below : clamp(nodeRect.top - height - 12, 72, maxTop);
    return { left, top };
}

function sameFace(left: PortraitFaceBox, right: PortraitFaceBox) {
    return (
        left.id === right.id ||
        (Math.abs(left.x - right.x) < 1 &&
            Math.abs(left.y - right.y) < 1 &&
            Math.abs(left.width - right.width) < 1 &&
            Math.abs(left.height - right.height) < 1)
    );
}

function clamp(value: number, min: number, max: number) {
    return Math.min(Math.max(value, min), max);
}
