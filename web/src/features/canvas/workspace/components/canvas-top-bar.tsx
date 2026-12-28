import { useEffect, useRef } from "react";
import { Bot, History, Home, Menu, Plus, Redo2, Share2, Trash2, Undo2, Upload } from "lucide-react";
import { Button, Dropdown, Modal } from "antd";

import { CanvasSyncStatus } from "@/features/canvas/workspace/components/canvas-sync-status";
import { UserStatusActions } from "@/shared/components/user-status-actions";
import { CANVAS_GLASS_BACKDROP_CLASS, canvasGlassSurface, canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";

export function CanvasTopBar({
    projectId,
    title,
    titleDraft,
    isTitleEditing,
    onTitleDraftChange,
    onStartTitleEditing,
    onFinishTitleEditing,
    onCancelTitleEditing,
    canUndo,
    canRedo,
    onHome,
    onProjects,
    onCreateProject,
    onDeleteProject,
    onImportImage,
    onUndo,
    onRedo,
    shortcutsOpen,
    onShortcutsOpenChange,
    assistantCollapsed,
    onExpandAssistant,
    onShare,
    onOpenHistory,
}: {
    projectId: string;
    title: string;
    titleDraft: string;
    isTitleEditing: boolean;
    onTitleDraftChange: (value: string) => void;
    onStartTitleEditing: () => void;
    onFinishTitleEditing: () => void;
    onCancelTitleEditing: () => void;
    canUndo: boolean;
    canRedo: boolean;
    onHome: () => void;
    onProjects: () => void;
    onCreateProject: () => void;
    onDeleteProject: () => void;
    onImportImage: () => void;
    onUndo: () => void;
    onRedo: () => void;
    shortcutsOpen: boolean;
    onShortcutsOpenChange: (open: boolean) => void;
    assistantCollapsed: boolean;
    onExpandAssistant: () => void;
    onShare: () => void;
    onOpenHistory?: () => void;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const titleRef = useRef<HTMLDivElement>(null);

    useEffect(() => {
        if (!isTitleEditing) return;
        const close = (event: PointerEvent) => {
            if (!titleRef.current?.contains(event.target as Node)) onFinishTitleEditing();
        };
        document.addEventListener("pointerdown", close, true);
        return () => document.removeEventListener("pointerdown", close, true);
    }, [isTitleEditing, onFinishTitleEditing]);

    return (
        <>
            <div data-canvas-topbar className="pointer-events-none absolute left-0 right-0 top-0 z-50 flex h-16 items-center justify-between px-4">
                <div className="pointer-events-auto flex min-w-0 items-center gap-3">
                    <button
                        type="button"
                        className="grid size-9 place-items-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10"
                        style={{ color: theme.node.text }}
                        aria-label="返回主页"
                        title="主页"
                        onClick={onHome}
                    >
                        <Home className="size-5" />
                    </button>

                    <button
                        type="button"
                        className="grid size-9 place-items-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10"
                        style={{ color: theme.node.text }}
                        aria-label="返回无限画布"
                        title="返回无限画布"
                        onClick={onProjects}
                    >
                        <Undo2 className="size-5" />
                    </button>

                    <Dropdown
                        trigger={["click"]}
                        menu={{
                            items: [
                                { key: "new", icon: <Plus className="size-4" />, label: "新建画布", onClick: onCreateProject },
                                { key: "delete", danger: true, icon: <Trash2 className="size-4" />, label: "删除当前画布", onClick: onDeleteProject },
                                { type: "divider" },
                                { key: "import", icon: <Upload className="size-4" />, label: "导入素材", onClick: onImportImage },
                                { type: "divider" },
                                { key: "undo", disabled: !canUndo, icon: <Undo2 className="size-4" />, label: <MenuLabel text="撤销" shortcut="⌘ Z" />, onClick: onUndo },
                                { key: "redo", disabled: !canRedo, icon: <Redo2 className="size-4" />, label: <MenuLabel text="重做" shortcut="⌘ ⇧ Z / ⌘ Y" />, onClick: onRedo },
                            ],
                        }}
                    >
                        <button type="button" className="grid size-9 place-items-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10" style={{ color: theme.node.text }} aria-label="打开画布菜单">
                            <Menu className="size-5" />
                        </button>
                    </Dropdown>

                    <div ref={titleRef} className="flex min-w-0 items-center gap-2">
                        {isTitleEditing ? (
                            <input
                                autoFocus
                                value={titleDraft}
                                onChange={(event) => onTitleDraftChange(event.target.value)}
                                onBlur={onFinishTitleEditing}
                                onKeyDown={(event) => {
                                    if (event.key === "Enter") onFinishTitleEditing();
                                    if (event.key === "Escape") onCancelTitleEditing();
                                }}
                                className="max-w-[280px] bg-transparent p-0 text-left text-lg font-semibold tracking-normal outline-none"
                                style={{ color: theme.node.text }}
                                aria-label="画布名称"
                            />
                        ) : (
                            <button
                                type="button"
                                className="max-w-[280px] truncate border-b border-dashed border-transparent text-left text-lg font-semibold tracking-normal transition hover:border-current"
                                onDoubleClick={onStartTitleEditing}
                                title="双击修改画布名称"
                            >
                                {title}
                            </button>
                        )}
                        <CanvasSyncStatus projectId={projectId} />
                    </div>
                </div>

                <div className="pointer-events-auto flex items-center gap-1.5">
                    {onOpenHistory ? (
                        <button type="button" className="grid size-9 place-items-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10" style={{ color: theme.node.text }} aria-label="历史版本" title="历史版本" onClick={onOpenHistory}>
                            <History className="size-4" />
                        </button>
                    ) : null}
                    <button type="button" className="grid size-9 place-items-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10" style={{ color: theme.node.text }} aria-label="分享画布" title="分享画布" onClick={onShare}>
                        <Share2 className="size-4" />
                    </button>
                    <UserStatusActions
                        variant="canvas"
                        onOpenShortcuts={() => onShortcutsOpenChange(true)}
                    />
                    {assistantCollapsed ? (
                        <>
                            <span className="h-6 w-px" style={{ background: theme.toolbar.border }} />
                            <Button
                                type="text"
                                className={`!h-10 !rounded-xl !px-3 !font-medium ${CANVAS_GLASS_BACKDROP_CLASS}`}
                                style={{ ...canvasGlassSurface(colorTheme), color: theme.node.text }}
                                icon={<Bot className="size-4" />}
                                onClick={onExpandAssistant}
                            >
                                Agent
                            </Button>
                        </>
                    ) : null}
                </div>
            </div>
            <Modal title="快捷键" open={shortcutsOpen} onCancel={() => onShortcutsOpenChange(false)} footer={null} centered>
                <div className="space-y-2 border-t pt-4 text-sm" style={{ borderColor: theme.node.stroke }}>
                    <Shortcut keys={["Space", "拖动"]} value="临时反转选择/移动工具" />
                    <Shortcut keys={["中键拖动"]} value="移动画布" />
                    <Shortcut keys={["滚轮"]} value="缩放画布" />
                    <Shortcut keys={["Ctrl / Cmd", "+"]} value="放大" />
                    <Shortcut keys={["Ctrl / Cmd", "−"]} value="缩小" />
                    <Shortcut keys={["Ctrl / Cmd", "0"]} value="缩放到 100%" />
                    <Shortcut keys={["Ctrl / Cmd", "2"]} value="适应画布" />
                    <Shortcut keys={["Ctrl / Cmd", "3"]} value="适应选区" />
                    <Shortcut keys={["拖动"]} value="使用当前工具操作画布" />
                    <Shortcut keys={["双击空白处"]} value="添加节点" />
                    <Shortcut keys={["Shift / Ctrl / Cmd", "点击"]} value="追加选择节点" />
                    <Shortcut keys={["Ctrl / Cmd", "G"]} value="创建组" />
                    <Shortcut keys={["Ctrl / Cmd", "C / V"]} value="复制 / 粘贴节点，或粘贴剪切板文本/图片" />
                    <Shortcut keys={["Ctrl / Cmd", "Z"]} value="撤销" />
                    <Shortcut keys={["Ctrl / Cmd", "Shift", "Z"]} value="重做" />
                    <Shortcut keys={["Delete / Backspace"]} value="删除选中" />
                    <Shortcut keys={["Esc"]} value="取消选择并关闭浮层" />
                    <Shortcut keys={["拖入图片/视频/音频"]} value="上传到画布" />
                </div>
            </Modal>
        </>
    );
}

function MenuLabel({ text, shortcut }: { text: string; shortcut: string }) {
    return (
        <span className="flex min-w-36 items-center justify-between gap-8">
            <span>{text}</span>
            <span className="text-xs opacity-45">{shortcut}</span>
        </span>
    );
}

function Shortcut({ keys, value }: { keys: string[]; value: string }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    return (
        <div className="grid grid-cols-[minmax(0,1fr)_120px] items-center gap-6 rounded-lg px-1 py-1.5">
            <span className="flex min-w-0 flex-wrap items-center gap-1.5">
                {keys.map((key, index) => (
                    <span key={`${key}-${index}`} className="flex items-center gap-1.5">
                        {index ? <span className="text-xs opacity-35">+</span> : null}
                        <kbd
                            className="min-w-9 rounded-md border px-2.5 py-1.5 text-center text-xs font-medium leading-none shadow-[inset_0_-1px_0_rgba(0,0,0,.08),0_1px_2px_rgba(0,0,0,.06)]"
                            style={{ borderColor: theme.toolbar.border, background: theme.toolbar.panel, color: theme.node.text }}
                        >
                            {key}
                        </kbd>
                    </span>
                ))}
            </span>
            <span className="text-right text-sm opacity-55">{value}</span>
        </div>
    );
}

