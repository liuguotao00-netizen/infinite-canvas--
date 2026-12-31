import { useEffect, useLayoutEffect, useRef, useState, type ReactNode, type RefObject } from "react";
import { Tooltip } from "antd";
import { BookUser, Images, PenTool, PersonStanding, Upload, X } from "lucide-react";

import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassFrostedSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { CanvasNodeType, type Position, type ViewportTransform } from "@/shared/types/canvas";
import { getCanvasLiveViewport, subscribeCanvasGraphicsViewportPreview } from "@/features/canvas/viewport/live";
import type { CanvasOverlayBounds } from "@/features/canvas/lib/canvas-overlay-layout";
import { useCanvasOverlayLayer } from "./canvas-overlay-layer";
import { useCanvasOverlayLayout } from "./use-canvas-overlay-layout";

import {
    CANVAS_CONNECTION_CREATE_SPECS,
    CANVAS_GENERATE_SUBMENU_SPECS,
    CANVAS_TOP_LEVEL_CREATE_SPECS,
} from "@/features/canvas/editor/node-registry";
import type { PendingConnectionCreate } from "@/features/canvas/connection/draft";
import { getCanvasNodeIcon } from "./canvas-node-icons";

type CreateMenuSpec = (typeof CANVAS_CONNECTION_CREATE_SPECS)[number];

const MENU_WIDTH = 268;

const COMPACT_NODE_HINTS: Partial<Record<CanvasNodeType, string>> = {
    [CanvasNodeType.Text]: "文案 / 剧本",
    [CanvasNodeType.Note]: "批注 / 灵感备注",
    [CanvasNodeType.Image]: "文生 / 图生",
    [CanvasNodeType.Video]: "动态镜头",
    [CanvasNodeType.Audio]: "旁白 / 音效",
    [CanvasNodeType.Character]: "角色 / 换装 / 音色",
    [CanvasNodeType.Product]: "商品图 / 比例 / 卖点",
    [CanvasNodeType.Panorama]: "360° 全景",
    [CanvasNodeType.ColorGrade]: "无损调色",
    [CanvasNodeType.Config]: "批量参数",
    [CanvasNodeType.MediaConversion]: "边缘 / 线稿",
    [CanvasNodeType.Director]: "场景 / 机位",
};

const GENERATE_NODE_TYPES = new Set<CanvasNodeType>([
    CanvasNodeType.Text,
    CanvasNodeType.Image,
    CanvasNodeType.Video,
    CanvasNodeType.Audio,
]);

const ANCHOR_CARD_NODE_TYPES = new Set<CanvasNodeType>([
    CanvasNodeType.Character,
    CanvasNodeType.Product,
]);

function renderCreateMenuIcon(type: CanvasNodeType) {
    const Icon = getCanvasNodeIcon(type);
    return <Icon className="size-[14px]" strokeWidth={1.8} />;
}

function compactHintFor(spec: CreateMenuSpec): string | undefined {
    return COMPACT_NODE_HINTS[spec.type] || spec.createMenu.description;
}

function menuSurfaceStyle(colorTheme: "light" | "dark") {
    return {
        ...canvasGlassFrostedSurface(colorTheme),
        background: colorTheme === "dark" ? "rgba(24, 24, 27, 0.92)" : "rgba(255, 255, 255, 0.94)",
        boxShadow: colorTheme === "dark"
            ? "0 24px 56px rgba(0, 0, 0, 0.58), 0 2px 10px rgba(0, 0, 0, 0.34)"
            : "0 20px 50px rgba(15, 23, 42, 0.12), 0 2px 8px rgba(15, 23, 42, 0.05)",
    };
}

function MenuSectionLabel({ label, color }: { label: string; color: string }) {
    return (
        <div className="px-2 pb-0.5 pt-1 text-[10.5px] font-medium leading-4" style={{ color }}>
            {label}
        </div>
    );
}

function MenuDivider({ color }: { color: string }) {
    return <div className="mx-1.5 my-1 h-px" style={{ background: color }} />;
}

/** 拖线释放到空白处后弹出的「引用该节点生成」菜单（Linear 极简紧凑单列，按生成/工具分组）。 */
export function ConnectionCreateMenu({
    pending,
    containerRef,
    onCreate,
    onClose,
    disabledReason,
}: {
    disabledReason: (type: CanvasNodeType) => string;
    pending: PendingConnectionCreate;
    containerRef: RefObject<HTMLDivElement | null>;
    onCreate: (type: CanvasNodeType) => void;
    onClose: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const overlayLayer = useCanvasOverlayLayer("connection-create-menu");
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const menuRef = useRef<HTMLDivElement>(null);
    const [menuSize, setMenuSize] = useState({ width: MENU_WIDTH, height: 360 });
    const placementRef = useRef({ position: pending.position, overlayBounds, menuSize });
    placementRef.current = { position: pending.position, overlayBounds, menuSize };

    useLayoutEffect(() => {
        if (!containerRef.current || !menuRef.current) return;
        const measure = () => {
            const rect = menuRef.current?.getBoundingClientRect();
            if (rect && rect.width > 0 && rect.height > 0) {
                setMenuSize((current) =>
                    current.width === rect.width && current.height === rect.height
                        ? current
                        : { width: rect.width, height: rect.height },
                );
            }
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(menuRef.current);
        return () => observer.disconnect();
    }, [containerRef]);

    useLayoutEffect(() => {
        const container = containerRef.current;
        const element = menuRef.current;
        if (!container || !element) return;
        const update = (liveViewport: ViewportTransform) => {
            const live = placementRef.current;
            const placement = computeMenuPlacement(live.position, liveViewport, live.overlayBounds, live.menuSize);
            element.style.left = `${placement.left}px`;
            element.style.top = `${placement.top}px`;
        };
        update(getCanvasLiveViewport(container));
        return subscribeCanvasGraphicsViewportPreview(container, update);
    }, [containerRef]);

    const generateSpecs = CANVAS_CONNECTION_CREATE_SPECS.filter((spec) => GENERATE_NODE_TYPES.has(spec.type));
    const toolSpecs = CANVAS_CONNECTION_CREATE_SPECS.filter((spec) => !GENERATE_NODE_TYPES.has(spec.type));
    const placement = computeMenuPlacement(
        pending.position,
        containerRef.current ? getCanvasLiveViewport(containerRef.current) : { x: 0, y: 0, k: 1 },
        overlayBounds,
        menuSize,
    );

    return (
        <div
            ref={menuRef}
            className={`absolute w-[268px] rounded-[16px] border p-2 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            data-connection-create-menu
            data-canvas-no-zoom
            style={{ left: placement.left, top: placement.top, zIndex: overlayLayer.zIndex, ...menuSurfaceStyle(colorTheme) }}
            onPointerDownCapture={overlayLayer.activate}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className="mb-1 flex items-center justify-between px-2 py-0.5">
                <span className="text-xs font-semibold" style={{ color: theme.node.muted }}>
                    引用该节点生成
                </span>
                <button
                    type="button"
                    className="grid size-6 cursor-pointer place-items-center rounded-md opacity-55 transition hover:bg-black/5 hover:opacity-100 dark:hover:bg-white/10"
                    style={{ color: theme.node.muted }}
                    onClick={onClose}
                    aria-label="关闭"
                >
                    <X className="size-3.5" />
                </button>
            </div>
            <div className="flex flex-col gap-0.5">
                {generateSpecs.length ? (
                    <>
                        <MenuSectionLabel label="生成" color={theme.node.faint} />
                        {generateSpecs.map((spec) => (
                            <ConnectionCreateOption
                                key={spec.type}
                                theme={theme}
                                icon={renderCreateMenuIcon(spec.type)}
                                title={spec.createMenu.title}
                                description={compactHintFor(spec)}
                                reason={disabledReason(spec.type)}
                                onClick={() => onCreate(spec.type)}
                            />
                        ))}
                    </>
                ) : null}
                {generateSpecs.length && toolSpecs.length ? <MenuDivider color={theme.node.stroke} /> : null}
                {toolSpecs.length ? (
                    <>
                        <MenuSectionLabel label="工具" color={theme.node.faint} />
                        {toolSpecs.map((spec) => (
                            <ConnectionCreateOption
                                key={spec.type}
                                theme={theme}
                                icon={renderCreateMenuIcon(spec.type)}
                                title={spec.createMenu.title}
                                description={compactHintFor(spec)}
                                reason={disabledReason(spec.type)}
                                onClick={() => onCreate(spec.type)}
                            />
                        ))}
                    </>
                ) : null}
            </div>
        </div>
    );
}

/** 极简紧凑单行菜单项（34px 行高，禁用态完整原因走统一 Tooltip 不截断）。 */
export function ConnectionCreateOption({
    theme,
    icon,
    title,
    description,
    onClick,
    reason,
}: {
    reason?: string;
    theme: (typeof canvasThemes)[keyof typeof canvasThemes];
    icon: ReactNode;
    title: string;
    description?: string;
    onClick?: () => void;
}) {
    const disabled = Boolean(reason);
    const button = (
        <button
            type="button"
            disabled={disabled}
            className="group flex h-[34px] w-full cursor-pointer items-center justify-between gap-2 rounded-[9px] px-2 text-left transition-colors hover:bg-black/[0.055] disabled:cursor-not-allowed disabled:opacity-40 disabled:hover:bg-transparent dark:hover:bg-white/[0.08] dark:disabled:hover:bg-transparent"
            style={{ color: theme.node.text }}
            onClick={onClick}
        >
            <span className="flex min-w-0 items-center gap-2">
                <span className="grid size-4 shrink-0 place-items-center transition-colors" style={{ color: theme.node.muted }}>
                    {icon}
                </span>
                <span className="truncate text-[12.5px] font-medium leading-4">{title}</span>
            </span>
            {disabled ? (
                <span className="shrink-0 text-[10.5px]" style={{ color: theme.node.faint }}>
                    暂不支持
                </span>
            ) : description ? (
                <span className="shrink-0 text-[10.5px]" style={{ color: theme.node.faint }}>
                    {description}
                </span>
            ) : null}
        </button>
    );

    return reason ? (
        <Tooltip title={reason} placement="right">
            <span className="block w-full">{button}</span>
        </Tooltip>
    ) : (
        button
    );
}

/** 复用的「生成 / 资产卡 / 工具 / 资源」分组添加节点清单（供双击画布菜单与左侧悬浮栏 `+` 入口共用，零双轨）。 */
export function NodeCreateMenuList({
    onCreate,
    onUpload,
    onOpenAssetLibrary,
    onOpenAnchorCardLibrary,
    onOpenPoseLibrary,
    onOpenDrawingBoard,
}: {
    onCreate: (type: CanvasNodeType) => void;
    onUpload: () => void;
    onOpenAssetLibrary: () => void;
    onOpenAnchorCardLibrary?: () => void;
    onOpenPoseLibrary?: () => void;
    onOpenDrawingBoard?: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const generateSpecs = [
        ...CANVAS_GENERATE_SUBMENU_SPECS,
        ...CANVAS_TOP_LEVEL_CREATE_SPECS.filter((spec) => GENERATE_NODE_TYPES.has(spec.type)),
    ];
    const anchorCardSpecs = CANVAS_TOP_LEVEL_CREATE_SPECS.filter((spec) => ANCHOR_CARD_NODE_TYPES.has(spec.type));
    const toolSpecs = CANVAS_TOP_LEVEL_CREATE_SPECS.filter(
        (spec) => !GENERATE_NODE_TYPES.has(spec.type) && !ANCHOR_CARD_NODE_TYPES.has(spec.type),
    );

    return (
        <div className="flex flex-col gap-0.5">
            <MenuSectionLabel label="生成" color={theme.node.faint} />
            {generateSpecs.map((spec) => (
                <ConnectionCreateOption
                    key={spec.type}
                    theme={theme}
                    icon={renderCreateMenuIcon(spec.type)}
                    title={spec.createMenu.title}
                    description={compactHintFor(spec)}
                    onClick={() => onCreate(spec.type)}
                />
            ))}
            {anchorCardSpecs.length || onOpenAnchorCardLibrary ? (
                <>
                    <MenuDivider color={theme.node.stroke} />
                    <MenuSectionLabel label="资产卡" color={theme.node.faint} />
                    {anchorCardSpecs.map((spec) => (
                        <ConnectionCreateOption
                            key={spec.type}
                            theme={theme}
                            icon={renderCreateMenuIcon(spec.type)}
                            title={spec.createMenu.title}
                            description={compactHintFor(spec)}
                            onClick={() => onCreate(spec.type)}
                        />
                    ))}
                    {onOpenAnchorCardLibrary ? (
                        <ConnectionCreateOption
                            theme={theme}
                            icon={<BookUser className="size-[14px]" strokeWidth={1.8} />}
                            title="从卡库插入"
                            description="角色 / 商品卡库"
                            onClick={onOpenAnchorCardLibrary}
                        />
                    ) : null}
                </>
            ) : null}
            {toolSpecs.length || onOpenDrawingBoard ? (
                <>
                    <MenuDivider color={theme.node.stroke} />
                    <MenuSectionLabel label="工具" color={theme.node.faint} />
                    {toolSpecs.map((spec) => (
                        <ConnectionCreateOption
                            key={spec.type}
                            theme={theme}
                            icon={renderCreateMenuIcon(spec.type)}
                            title={spec.createMenu.title}
                            description={compactHintFor(spec)}
                            onClick={() => onCreate(spec.type)}
                        />
                    ))}
                    {onOpenDrawingBoard ? (
                        <ConnectionCreateOption
                            theme={theme}
                            icon={<PenTool className="size-[14px]" strokeWidth={1.8} />}
                            title="涂鸦草图"
                            description="自由构图 / 线稿"
                            onClick={onOpenDrawingBoard}
                        />
                    ) : null}
                </>
            ) : null}
            <MenuDivider color={theme.node.stroke} />
            <MenuSectionLabel label="资源" color={theme.node.faint} />
            <ConnectionCreateOption
                theme={theme}
                icon={<Upload className="size-[14px]" strokeWidth={1.8} />}
                title="上传"
                description="图 / 视 / 音"
                onClick={onUpload}
            />
            <ConnectionCreateOption
                theme={theme}
                icon={<Images className="size-[14px]" strokeWidth={1.8} />}
                title="从素材库选择"
                description="已有素材"
                onClick={onOpenAssetLibrary}
            />
            {onOpenPoseLibrary ? (
                <ConnectionCreateOption
                    theme={theme}
                    icon={<PersonStanding className="size-[14px]" strokeWidth={1.8} />}
                    title="姿势参考库"
                    description="人像 / 动作"
                    onClick={onOpenPoseLibrary}
                />
            ) : null}
        </div>
    );
}

/** 画布「添加节点」菜单（Linear 极简紧凑单列：彻底取消二级 hover 子菜单，按生成/资产卡/工具/资源分组一键直达）。 */
export function NodeCreateMenu({
    position,
    containerRef,
    onCreate,
    onUpload,
    onOpenAssetLibrary,
    onOpenAnchorCardLibrary,
    onOpenPoseLibrary,
    onOpenDrawingBoard,
    onClose,
}: {
    position: Position;
    containerRef: RefObject<HTMLDivElement | null>;
    onCreate: (type: CanvasNodeType) => void;
    onUpload: () => void;
    onOpenAssetLibrary: () => void;
    onOpenAnchorCardLibrary?: () => void;
    onOpenPoseLibrary?: () => void;
    onOpenDrawingBoard?: () => void;
    onClose: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const menuRef = useRef<HTMLDivElement>(null);
    const overlayLayer = useCanvasOverlayLayer("node-create-menu");
    const overlayBounds = useCanvasOverlayLayout(containerRef);
    const [menuSize, setMenuSize] = useState({ width: MENU_WIDTH, height: 420 });
    const placementRef = useRef({ position, overlayBounds, menuSize });
    placementRef.current = { position, overlayBounds, menuSize };

    useLayoutEffect(() => {
        if (!containerRef.current || !menuRef.current) return;
        const measure = () => {
            const rect = menuRef.current?.getBoundingClientRect();
            if (rect && rect.width > 0 && rect.height > 0) {
                setMenuSize((current) =>
                    current.width === rect.width && current.height === rect.height
                        ? current
                        : { width: rect.width, height: rect.height },
                );
            }
        };
        measure();
        const observer = new ResizeObserver(measure);
        observer.observe(menuRef.current);
        return () => observer.disconnect();
    }, [containerRef]);

    useLayoutEffect(() => {
        const container = containerRef.current;
        const element = menuRef.current;
        if (!container || !element) return;
        const update = (liveViewport: ViewportTransform) => {
            const live = placementRef.current;
            const placement = computeMenuPlacement(live.position, liveViewport, live.overlayBounds, live.menuSize);
            element.style.left = `${placement.left}px`;
            element.style.top = `${placement.top}px`;
        };
        update(getCanvasLiveViewport(container));
        return subscribeCanvasGraphicsViewportPreview(container, update);
    }, [containerRef]);

    useEffect(() => {
        const handlePointerDown = (event: PointerEvent) => {
            if (menuRef.current && !menuRef.current.contains(event.target as Node)) onClose();
        };
        const handleKeyDown = (event: KeyboardEvent) => {
            if (event.key !== "Escape") return;
            event.stopPropagation();
            onClose();
        };
        document.addEventListener("pointerdown", handlePointerDown, true);
        window.addEventListener("keydown", handleKeyDown, true);
        return () => {
            document.removeEventListener("pointerdown", handlePointerDown, true);
            window.removeEventListener("keydown", handleKeyDown, true);
        };
    }, [onClose]);

    const placement = computeMenuPlacement(
        position,
        containerRef.current ? getCanvasLiveViewport(containerRef.current) : { x: 0, y: 0, k: 1 },
        overlayBounds,
        menuSize,
    );

    return (
        <div
            ref={menuRef}
            className={`absolute w-[268px] rounded-[16px] border p-2 shadow-2xl ${CANVAS_GLASS_BACKDROP_CLASS}`}
            data-canvas-no-zoom
            data-node-create-menu
            style={{ left: placement.left, top: placement.top, zIndex: overlayLayer.zIndex, ...menuSurfaceStyle(colorTheme) }}
            onPointerDownCapture={overlayLayer.activate}
            onPointerDown={(event) => event.stopPropagation()}
        >
            <div className="mb-1 flex items-center justify-between px-2 py-0.5">
                <span className="text-xs font-semibold" style={{ color: theme.node.muted }}>
                    添加节点
                </span>
                <button
                    type="button"
                    className="grid size-6 cursor-pointer place-items-center rounded-md opacity-55 transition hover:bg-black/5 hover:opacity-100 dark:hover:bg-white/10"
                    style={{ color: theme.node.muted }}
                    onClick={onClose}
                    aria-label="关闭"
                >
                    <X className="size-3.5" />
                </button>
            </div>
            <NodeCreateMenuList
                onCreate={onCreate}
                onUpload={onUpload}
                onOpenAssetLibrary={onOpenAssetLibrary}
                onOpenAnchorCardLibrary={onOpenAnchorCardLibrary}
                onOpenPoseLibrary={onOpenPoseLibrary}
                onOpenDrawingBoard={onOpenDrawingBoard}
            />
        </div>
    );
}

function computeMenuPlacement(position: Position, viewport: ViewportTransform, bounds: CanvasOverlayBounds, size: { width: number; height: number }) {
    const screenX = viewport.x + position.x * viewport.k;
    const screenY = viewport.y + position.y * viewport.k;
    const maxWidth = Math.max(160, bounds.right - bounds.left);
    const maxHeight = Math.max(120, bounds.bottom - bounds.top);
    const width = Math.min(size.width || MENU_WIDTH, maxWidth);
    const height = Math.min(size.height || 360, maxHeight);
    const left = Math.min(Math.max(screenX, bounds.left), Math.max(bounds.left, bounds.right - width));
    const top = Math.min(Math.max(screenY, bounds.top), Math.max(bounds.top, bounds.bottom - height));
    return { left, top };
}
