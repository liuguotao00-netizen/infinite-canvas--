import { useMemo, useState, type ReactNode } from "react";
import { Dropdown } from "antd";
import { Captions, Check, Copy, FileText, FolderPlus, History, Info, Lock, LockOpen, MessageSquare, MoreHorizontal, Trash2, Unlock, Upload, Video } from "lucide-react";

import { hasMediaVersionHistory, listMediaVersions } from "@/features/canvas/lib/canvas-media-versions";
import { nodeMediaTools } from "@/features/canvas/editor/media-tools";
import {
    generationEntryInMoreMenu,
    moreMenuAspectLock,
    moreMenuReplaceImage,
    moreMenuReversePrompt,
    moreMenuSaveToAsset,
} from "./canvas-node-toolbar-by-type";
import { type CanvasColorTheme, canvasGlassFrostedSurface, canvasThemes, CANVAS_GLASS_FROSTED_CLASS } from "@/shared/lib/canvas-theme";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { CanvasNodeType, type CanvasNodeData } from "@/shared/types/canvas";
import { isPanoramaNodeType } from "../utils/canvas-panorama";
import { canvasNodePrompt } from "../utils/canvas-resource-references";

export type CanvasNodeMoreMenuHandlers = {
    onInfo: (node: CanvasNodeData) => void;
    onToggleLock: (node: CanvasNodeData) => void;
    onToggleFreeResize?: (node: CanvasNodeData) => void;
    onReversePrompt: (node: CanvasNodeData) => void;
    onReplaceMedia: (node: CanvasNodeData) => void;
    onSaveAsset: (node: CanvasNodeData) => void;
    onDelete: (node: CanvasNodeData) => void;
    onGenerationSettings: (node: CanvasNodeData) => void;
    onOpenMediaVersions?: (node: CanvasNodeData) => void;
    onDownloadSubtitles?: (node: CanvasNodeData) => void;
};

const TOGGLE_MENU_KEYS = new Set(["aspectLock", "positionLock"]);

const toolbarButtonClass =
    "inline-flex h-8 items-center gap-1.5 rounded-lg px-2 text-[13px] transition-colors duration-150 hover:bg-(--canvas-tool-hover) aria-expanded:bg-(--canvas-tool-hover) focus-visible:outline focus-visible:outline-1 focus-visible:-outline-offset-1 motion-reduce:transition-none [.no-motion_&]:transition-none [&_svg]:shrink-0 [&_svg]:stroke-[1.75]";

export type CanvasNodeOverflowMenuItem = {
    key: string;
    label: string;
    title?: string;
    icon: ReactNode;
    onClick: () => void;
    checked?: boolean;
    danger?: boolean;
    disabled?: boolean;
};

type MoreMenuItem = CanvasNodeOverflowMenuItem;

type MoreMenuGroup = {
    title: string;
    items: MoreMenuItem[];
};

function resolveNodePromptText(node: CanvasNodeData) {
    if (isPanoramaNodeType(node.type)) return String(node.metadata?.panoramaSourcePrompt || "").trim();
    return canvasNodePrompt(node);
}

/** 锁定/上传态下列表仍展示，与 open-ai-canvas 一致：用 disabled 而不是藏项。 */
function buildCanvasNodeMoreMenuGroups(
    node: CanvasNodeData,
    handlers: CanvasNodeMoreMenuHandlers,
    onCopyPrompt: (text: string) => void,
): MoreMenuGroup[] {
    const nodeLocked = Boolean(node.metadata?.locked);
    const fileUpload = Boolean(node.metadata?.fileUpload);
    const mutatingBlocked = nodeLocked || fileUpload;
    const aspectRatioLocked = !node.metadata?.freeResize;
    const { hasSource, settings } = nodeMediaTools(node);
    const isVideo = node.type === CanvasNodeType.Video;
    const isAudio = node.type === CanvasNodeType.Audio;
    const promptText = resolveNodePromptText(node);

    const nodeManagement: MoreMenuItem[] = [
        {
            key: "info",
            label: "节点信息",
            title: "查看节点信息",
            icon: <Info className="size-4" />,
            onClick: () => handlers.onInfo(node),
        },
    ];

    if (moreMenuAspectLock(node) && handlers.onToggleFreeResize) {
        nodeManagement.push({
            key: "aspectLock",
            label: "锁定宽高比",
            title: aspectRatioLocked ? "切换为自由比例" : "切换为锁定宽高比",
            icon: aspectRatioLocked ? <Lock className="size-4" /> : <LockOpen className="size-4" />,
            checked: aspectRatioLocked,
            disabled: mutatingBlocked,
            onClick: () => handlers.onToggleFreeResize!(node),
        });
    }

    nodeManagement.push({
        key: "positionLock",
        label: nodeLocked ? "解锁位置与尺寸" : "锁定位置与尺寸",
        title: nodeLocked ? "解锁后，可拖动节点与缩放尺寸" : "锁定后，拖动画布上的节点与边角都不会改变它的位置和尺寸",
        icon: nodeLocked ? <Unlock className="size-4" /> : <Lock className="size-4" />,
        checked: nodeLocked,
        disabled: fileUpload,
        onClick: () => handlers.onToggleLock(node),
    });

    const generation: MoreMenuItem[] = [];
    if (settings && generationEntryInMoreMenu(node)) {
        generation.push({
            key: "settings",
            label: "生成设置",
            title: "打开节点的提示词与生成参数",
            icon: <MessageSquare className="size-4" />,
            disabled: mutatingBlocked,
            onClick: () => handlers.onGenerationSettings(node),
        });
    }
    if (promptText) {
        generation.push({
            key: "copyPrompt",
            label: "复制提示词",
            title: "复制提示词到剪贴板",
            icon: <Copy className="size-4" />,
            onClick: () => onCopyPrompt(promptText),
        });
    }
    if (moreMenuReversePrompt(node)) {
        generation.push({
            key: "reversePrompt",
            label: "反推提示词",
            title: "创建反推提示词的文本和配置节点",
            icon: <FileText className="size-4" />,
            disabled: mutatingBlocked,
            onClick: () => handlers.onReversePrompt(node),
        });
    }

    const assets: MoreMenuItem[] = [];
    if (moreMenuSaveToAsset(node)) {
        assets.push({
            key: "saveAsset",
            label: "保存到素材库",
            title: "保存到我的素材库，供其他画布引用",
            icon: <FolderPlus className="size-4" />,
            disabled: mutatingBlocked,
            onClick: () => handlers.onSaveAsset(node),
        });
    }
    if (isVideo && hasSource) {
        assets.push({
            key: "replaceVideo",
            label: "替换视频",
            title: "替换视频",
            icon: <Video className="size-4" />,
            disabled: mutatingBlocked,
            onClick: () => handlers.onReplaceMedia(node),
        });
    }
    if (moreMenuReplaceImage(node)) {
        assets.push({
            key: "replaceImage",
            label: "替换图片",
            title: "替换图片",
            icon: <Upload className="size-4" />,
            disabled: mutatingBlocked,
            onClick: () => handlers.onReplaceMedia(node),
        });
    }
    if (isAudio && hasSource) {
        assets.push({
            key: "replaceAudio",
            label: "替换音频",
            title: "替换音频",
            icon: <Upload className="size-4" />,
            disabled: mutatingBlocked,
            onClick: () => handlers.onReplaceMedia(node),
        });
    }
    if (
        isVideo &&
        handlers.onDownloadSubtitles &&
        node.metadata?.subtitleEntries?.length
    ) {
        assets.push({
            key: "downloadSubtitles",
            label: "下载字幕",
            title: "将视频字幕导出为 SRT 文件",
            icon: <Captions className="size-4" />,
            disabled: mutatingBlocked,
            onClick: () => handlers.onDownloadSubtitles!(node),
        });
    }

    const workspace: MoreMenuItem[] = [];
    if (handlers.onOpenMediaVersions && hasMediaVersionHistory(node)) {
        const count = listMediaVersions(node).length;
        workspace.push({
            key: "mediaVersions",
            label: `版本 ${count}`,
            title: "预览、对比并切换历史版本",
            icon: <History className="size-4" />,
            onClick: () => handlers.onOpenMediaVersions!(node),
        });
    }

    const danger: MoreMenuItem[] = [
        {
            key: "delete",
            label: "移除节点",
            title: "从当前画布移除这个节点及其连线",
            icon: <Trash2 className="size-4" />,
            danger: true,
            disabled: mutatingBlocked,
            onClick: () => handlers.onDelete(node),
        },
    ];

    const groups: MoreMenuGroup[] = [
        { title: "节点管理", items: nodeManagement },
        { title: "生成信息", items: generation },
        { title: "素材", items: assets },
        ...(workspace.length ? [{ title: "版本", items: workspace }] : []),
        { title: "危险操作", items: danger },
    ];

    return groups.filter((group) => group.items.length > 0);
}

function MoreMenuPanel({
    groups,
    colorTheme,
    onItemActivate,
}: {
    groups: MoreMenuGroup[];
    colorTheme: CanvasColorTheme;
    onItemActivate: (item: MoreMenuItem) => void;
}) {
    const panelTheme = canvasThemes[colorTheme];
    const iconWellStyle = { background: panelTheme.node.fill, borderColor: panelTheme.node.stroke, color: panelTheme.node.text };
    const muted = panelTheme.node.muted;

    return (
        <div
            className={`canvas-node-more-menu grid w-[360px] max-w-[calc(100vw-24px)] grid-cols-2 gap-x-4 gap-y-3 rounded-2xl border p-3 ${CANVAS_GLASS_FROSTED_CLASS}`}
            style={canvasGlassFrostedSurface(colorTheme)}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
        >
            {groups.map((group) => (
                <div key={group.title} className="flex min-w-0 flex-col gap-1">
                    <div className="px-1 text-xs font-medium leading-5" style={{ color: muted }}>
                        {group.title}
                    </div>
                    <div className="flex flex-col gap-0.5">
                        {group.items.map((item) => (
                            <button
                                key={item.key}
                                type="button"
                                title={item.disabled ? "节点已锁定或不可编辑" : item.title ?? item.label}
                                disabled={item.disabled}
                                aria-pressed={item.checked}
                                className={`flex w-full min-w-0 items-center gap-2 rounded-xl px-1 py-1 text-left text-[13px] leading-tight transition-colors hover:bg-(--canvas-tool-hover) disabled:cursor-not-allowed disabled:opacity-40 ${
                                    item.danger && !item.disabled ? "hover:opacity-95" : ""
                                } ${item.checked && !item.disabled ? "bg-(--canvas-tool-hover)/40" : ""}`}
                                style={
                                    item.danger && !item.disabled
                                        ? { background: "color-mix(in srgb, var(--destructive) 12%, transparent)", color: "var(--destructive)" }
                                        : { color: item.disabled ? panelTheme.node.muted : panelTheme.node.text }
                                }
                                onClick={() => {
                                    if (item.disabled) return;
                                    onItemActivate(item);
                                }}
                            >
                                <span className="flex size-8 shrink-0 items-center justify-center rounded-lg border [&_svg]:size-4" style={iconWellStyle}>
                                    {item.icon}
                                </span>
                                <span className="min-w-0 flex-1 truncate">{item.label}</span>
                                {item.checked ? <Check className="size-4 shrink-0 opacity-55" style={{ color: muted }} aria-hidden /> : null}
                            </button>
                        ))}
                    </div>
                </div>
            ))}
        </div>
    );
}

/** 节点浮动工具条末端三点菜单（双列分组，并合并窄宽度下折叠的主工具项，避免出现双三点按钮）。 */
export function CanvasNodeToolbarMoreMenu({
    node,
    handlers,
    overflowItems = [],
    colorTheme,
    onOpen,
}: {
    node: CanvasNodeData;
    handlers: CanvasNodeMoreMenuHandlers;
    overflowItems?: CanvasNodeOverflowMenuItem[];
    colorTheme: CanvasColorTheme;
    onOpen: () => void;
}) {
    const copyText = useCopyText();
    const [open, setOpen] = useState(false);
    const groups = useMemo(() => {
        const base = buildCanvasNodeMoreMenuGroups(node, handlers, (text) => copyText(text, "已复制提示词"));
        return overflowItems.length ? [{ title: "常用操作", items: overflowItems }, ...base] : base;
    }, [copyText, handlers, node, overflowItems]);

    return (
        <Dropdown
            trigger={["click"]}
            placement="top"
            open={open}
            onOpenChange={(nextOpen) => {
                setOpen(nextOpen);
                if (nextOpen) onOpen();
            }}
            popupRender={() => (
                <MoreMenuPanel
                    groups={groups}
                    colorTheme={colorTheme}
                    onItemActivate={(item) => {
                        item.onClick();
                        if (!TOGGLE_MENU_KEYS.has(item.key)) setOpen(false);
                    }}
                />
            )}
        >
            <button
                type="button"
                data-hover-toolbar-item="more"
                className={`${toolbarButtonClass} shrink-0`}
                aria-expanded={open}
                aria-label="节点更多操作"
                title="节点更多操作"
                onClick={(event) => event.stopPropagation()}
            >
                <MoreHorizontal className="size-4" aria-hidden="true" />
            </button>
        </Dropdown>
    );
}