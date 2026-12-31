import { useEffect, useState, type CSSProperties } from "react";
import { History, Map as MapIcon, Maximize2, Minimize2, PanelRightClose, Plus, Settings2 } from "lucide-react";

import { TooltipIconButton } from "@/features/canvas/workspace/assistant-ui/elements/tooltip-icon-button";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import type { CanvasAssistantSession } from "@/shared/types/canvas";
import type { AssistantPanelView } from "../agent/hooks/assistant-panel-store";
import { validateSessionTitle } from "../agent/core/canvas-agent-session";

type CanvasAssistantPanelHeaderProps = {
    colorTheme: "light" | "dark";
    view: AssistantPanelView;
    activeSession: CanvasAssistantSession | null;
    resolvedActiveSessionId: string | null;
    hasMessages: boolean;
    isExpanded?: boolean;
    previewOpen?: boolean;
    iconButtonStyle: CSSProperties;
    onToggleExpanded?: () => void;
    onOpenPreview?: () => void;
    onRenameSession: (sessionId: string, title: string) => Promise<void>;
    onToggleHistory: () => void;
    onNewChat: () => void;
    onOpenSettings: () => void;
    onCollapse: () => void;
    onRenameError: (message: string) => void;
};

/** 助手面板顶部栏：极简会话标题（支持点击行内重命名）与历史/新建/设置/全屏/收起操作入口。 */
export function CanvasAssistantPanelHeader({
    colorTheme,
    view,
    activeSession,
    resolvedActiveSessionId,
    hasMessages,
    isExpanded = false,
    previewOpen = false,
    iconButtonStyle,
    onToggleExpanded,
    onOpenPreview,
    onRenameSession,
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
    }, [resolvedActiveSessionId, view]);

    const activeTitle = view === "history"
        ? "历史会话"
        : (activeSession?.title?.trim() || "新对话");

    const startInlineTitleEdit = () => {
        if (view !== "chat" || !activeSession) return;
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
            className="flex h-12 shrink-0 items-center justify-between gap-2 border-b px-3.5"
            style={{ borderColor: colorTheme === "dark" ? "rgba(255, 255, 255, 0.08)" : theme.node.stroke }}
        >
            <div className="flex min-w-0 flex-1 items-center gap-1.5">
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
                    ) : view === "chat" && activeSession ? (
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
                {isExpanded && !previewOpen && onOpenPreview ? (
                    <TooltipIconButton
                        tooltip="显示画布预览"
                        side="bottom"
                        style={iconButtonStyle}
                        onClick={onOpenPreview}
                    >
                        <MapIcon className="size-4" />
                    </TooltipIconButton>
                ) : null}
                {onToggleExpanded ? (
                    <TooltipIconButton
                        tooltip={isExpanded ? "停靠到右侧" : "放大全屏并预览画布"}
                        side="bottom"
                        style={iconButtonStyle}
                        onClick={onToggleExpanded}
                    >
                        {isExpanded ? <Minimize2 className="size-4" /> : <Maximize2 className="size-4" />}
                    </TooltipIconButton>
                ) : null}
                <TooltipIconButton tooltip="收起对话" side="bottom" style={iconButtonStyle} onClick={onCollapse}>
                    <PanelRightClose className="size-4" />
                </TooltipIconButton>
            </div>
        </div>
    );
}
