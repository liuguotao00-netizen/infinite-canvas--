import { useEffect, useState, type CSSProperties, type PointerEvent as ReactPointerEvent } from "react";
import { Dropdown } from "antd";
import { Bot, Check, ChevronDown, History, PanelRight, PanelRightClose, PictureInPicture2, PlugZap, Plus, Settings2 } from "lucide-react";

import { TooltipIconButton } from "@/features/canvas/workspace/assistant-ui/elements/tooltip-icon-button";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { CanvasAssistantSession } from "@/shared/types/canvas";
import type { AssistantPanelMode, AssistantPanelView } from "../agent/hooks/assistant-panel-store";
import { validateSessionTitle } from "../agent/core/canvas-agent-session";

type CanvasAssistantPanelHeaderProps = {
    colorTheme: "light" | "dark";
    mode: AssistantPanelMode;
    view: AssistantPanelView;
    showCodexConnection: boolean;
    activeSession: CanvasAssistantSession | null;
    resolvedActiveSessionId: string | null;
    isRunning: boolean;
    hasMessages: boolean;
    isFloating?: boolean;
    canDock?: boolean;
    iconButtonStyle: CSSProperties;
    onSwitchMode: () => void;
    onToggleDockMode?: () => void;
    onHeaderPointerDown?: (event: ReactPointerEvent<HTMLDivElement>) => void;
    onRenameSession: (sessionId: string, title: string) => Promise<void>;
    onOpenConnect: () => void;
    onToggleHistory: () => void;
    onNewChat: () => void;
    onOpenSettings: () => void;
    onCollapse: () => void;
    onRenameError: (message: string) => void;
};

/** 助手面板顶部栏：模式切换、会话标题行内编辑与视图/设置/收起快捷入口。 */
export function CanvasAssistantPanelHeader({
    colorTheme,
    mode,
    view,
    showCodexConnection,
    activeSession,
    resolvedActiveSessionId,
    isRunning,
    hasMessages,
    isFloating = false,
    canDock = true,
    iconButtonStyle,
    onSwitchMode,
    onToggleDockMode,
    onHeaderPointerDown,
    onRenameSession,
    onOpenConnect,
    onToggleHistory,
    onNewChat,
    onOpenSettings,
    onCollapse,
    onRenameError,
}: CanvasAssistantPanelHeaderProps) {
    const theme = canvasThemes[colorTheme];
    const [titleEditing, setTitleEditing] = useState(false);
    const [titleDraft, setTitleDraft] = useState("");
    const [titleSaving, setTitleSaving] = useState(false);

    useEffect(() => {
        setTitleEditing(false);
    }, [resolvedActiveSessionId, view, mode]);

    const activeTitle = view === "history"
        ? "历史会话"
        : showCodexConnection
            ? "连接外部 Agent"
            : (activeSession?.title?.trim() || "新对话");

    const startInlineTitleEdit = () => {
        if (view !== "chat" || showCodexConnection || !activeSession) return;
        setTitleDraft(activeSession.title || "");
        setTitleEditing(true);
    };

    const commitInlineTitleEdit = async () => {
        if (!activeSession || titleSaving) return;
        const validation = validateSessionTitle(titleDraft);
        if (!validation.ok) {
            onRenameError(validation.message);
            setTitleEditing(false);
            return;
        }
        if (validation.title === (activeSession.title || "").trim()) {
            setTitleEditing(false);
            return;
        }
        setTitleSaving(true);
        try {
            await onRenameSession(activeSession.id, validation.title);
            setTitleEditing(false);
        } catch (error) {
            onRenameError(error instanceof Error && error.message ? error.message : "会话标题保存失败");
        } finally {
            setTitleSaving(false);
        }
    };

    return (
        <div
            className={`flex h-12 shrink-0 items-center justify-between gap-2 border-b px-3.5 ${isFloating ? "cursor-grab active:cursor-grabbing" : ""}`}
            style={{ borderColor: colorTheme === "dark" ? "rgba(255, 255, 255, 0.08)" : theme.node.stroke }}
            onPointerDown={onHeaderPointerDown}
        >
            <div className="flex min-w-0 flex-1 items-center gap-1.5">
                <Dropdown
                    trigger={["click"]}
                    disabled={isRunning}
                    menu={{
                        selectedKeys: [mode],
                        items: [
                            {
                                key: "api",
                                label: (
                                    <div className="flex min-w-[196px] items-start justify-between gap-3 py-0.5 text-xs">
                                        <div>
                                            <div className="font-medium">创作 Agent</div>
                                            <div className="mt-0.5 text-[11px] opacity-60">内置画布编排与图视频生成</div>
                                        </div>
                                        {mode !== "codex" ? <Check className="mt-0.5 size-3.5 shrink-0" /> : null}
                                    </div>
                                ),
                            },
                            {
                                key: "codex",
                                label: (
                                    <div className="flex min-w-[196px] items-start justify-between gap-3 py-0.5 text-xs">
                                        <div>
                                            <div className="font-medium">外部 Agent</div>
                                            <div className="mt-0.5 text-[11px] opacity-60">连接本地 Codex / MCP 协作</div>
                                        </div>
                                        {mode === "codex" ? <Check className="mt-0.5 size-3.5 shrink-0" /> : null}
                                    </div>
                                ),
                            },
                        ],
                        onClick: ({ key }) => {
                            if ((key === "codex") !== (mode === "codex")) onSwitchMode();
                        },
                    }}
                >
                    <button
                        type="button"
                        disabled={isRunning}
                        aria-label={mode === "codex" ? "当前模式：外部 Agent，点击切换" : "当前模式：创作 Agent，点击切换"}
                        title={mode === "codex" ? "外部 Agent（点击切换）" : "创作 Agent（点击切换）"}
                        className="inline-flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-md px-2 text-xs font-medium transition-colors hover:bg-foreground/[0.06] disabled:cursor-not-allowed disabled:opacity-45"
                        style={{ color: theme.node.muted }}
                    >
                        <Bot className="size-3.5 shrink-0" aria-hidden="true" />
                        <span>{mode === "codex" ? "外部 Agent" : "创作 Agent"}</span>
                        <ChevronDown className="size-3 shrink-0 opacity-60" aria-hidden="true" />
                    </button>
                </Dropdown>
                <span className="h-3.5 w-px shrink-0" style={{ background: theme.node.stroke }} aria-hidden="true" />
                <div className="min-w-0 flex-1">
                    {titleEditing ? (
                        <input
                            autoFocus
                            value={titleDraft}
                            disabled={titleSaving}
                            aria-label="编辑当前会话标题"
                            onChange={(event) => setTitleDraft(event.target.value)}
                            onBlur={() => void commitInlineTitleEdit()}
                            onKeyDown={(event) => {
                                if (event.key === "Enter" && !event.nativeEvent.isComposing) {
                                    event.preventDefault();
                                    void commitInlineTitleEdit();
                                } else if (event.key === "Escape") {
                                    event.preventDefault();
                                    setTitleEditing(false);
                                }
                            }}
                            className="h-7 w-full rounded-md border bg-transparent px-2 text-sm font-medium outline-none"
                            style={{ borderColor: theme.node.stroke, color: theme.node.text }}
                        />
                    ) : view === "chat" && !showCodexConnection && activeSession ? (
                        <button
                            type="button"
                            onClick={startInlineTitleEdit}
                            aria-label={`当前会话：${activeTitle}，点击重命名`}
                            title={`${activeTitle}（点击重命名）`}
                            className="block max-w-full cursor-pointer truncate rounded-md px-1.5 py-1 text-left text-sm font-medium transition-colors hover:bg-foreground/[0.05]"
                            style={{ color: theme.node.text }}
                        >
                            {activeTitle}
                        </button>
                    ) : (
                        <span className="block truncate px-1.5 text-sm font-medium" style={{ color: theme.node.text }}>
                            {activeTitle}
                        </span>
                    )}
                </div>
            </div>
            <div className="flex shrink-0 items-center gap-0.5">
                {mode === "codex" ? (
                    <TooltipIconButton tooltip="连接教程" side="bottom" style={iconButtonStyle} disabled={isRunning} onClick={onOpenConnect}>
                        <PlugZap className="size-4" />
                    </TooltipIconButton>
                ) : null}
                <TooltipIconButton tooltip={view === "history" ? "返回对话" : "历史记录"} side="bottom" style={iconButtonStyle} onClick={onToggleHistory}>
                    <History className="size-4" />
                </TooltipIconButton>
                <TooltipIconButton
                    tooltip="新对话"
                    side="bottom"
                    style={iconButtonStyle}
                    disabled={!hasMessages}
                    onClick={onNewChat}
                >
                    <Plus className="size-4" />
                </TooltipIconButton>
                <TooltipIconButton tooltip="Agent 设置" side="bottom" style={iconButtonStyle} onClick={onOpenSettings}>
                    <Settings2 className="size-4" />
                </TooltipIconButton>
                {onToggleDockMode && canDock ? (
                    <TooltipIconButton
                        tooltip={isFloating ? "停靠到右侧" : "切换为浮动窗口"}
                        side="bottom"
                        style={iconButtonStyle}
                        onClick={onToggleDockMode}
                    >
                        {isFloating ? <PanelRight className="size-4" /> : <PictureInPicture2 className="size-4" />}
                    </TooltipIconButton>
                ) : null}
                <TooltipIconButton tooltip="收起对话" side="bottom" style={iconButtonStyle} onClick={onCollapse}>
                    <PanelRightClose className="size-4" />
                </TooltipIconButton>
            </div>
        </div>
    );
}
