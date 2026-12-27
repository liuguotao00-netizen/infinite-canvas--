import { type ComponentProps, useCallback, useEffect, useRef, useState } from "react";
import {
    MessagePrimitive,
    ThreadPrimitive,
    useAui,
    useAuiState,
    type MessageState,
} from "@assistant-ui/react";
import { Streamdown } from "streamdown";
import { ArrowUpRight, Sparkles } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAssistantMessage } from "@/shared/types/canvas";
import { assistantToPromptReference } from "@/features/canvas/workspace/components/canvas-assistant-composer";
import { CanvasPromptChipInput } from "@/features/canvas/workspace/components/canvas-prompt-chip-input";
import { MessageActions } from "@/features/canvas/workspace/assistant-ui/elements/message-actions";
import { RunActivity, type RunActivityEntry, type RunActivityStatus } from "@/features/canvas/workspace/assistant-ui/elements/run-activity";
import { canvasToolLabel } from "./canvas-tool-call";
import { CanvasInteractionHistory } from "./canvas-interaction-history";
import { isCanvasAssistantToolArtifact } from "./assistant-ui-adapter";
import { useCanvasAssistantApiContext } from "./assistant-ui-context";
import { CanvasToolUI } from "./assistant-ui-tool-ui";
import {
    CanvasMemoryUpdatesPart,
    CanvasProtocolIssuesPart,
    CanvasRunStatusPart,
} from "./assistant-ui-data-parts";
import { CanvasMarkdownText, ReasoningEntryContent } from "./assistant-ui-thread-markdown";

const ACTIVITY_PART_COMPONENTS = { tools: { Override: CanvasToolUI } } as ComponentProps<typeof MessagePrimitive.PartByIndex>["components"];

function UserMessageRow({ message }: { message: MessageState }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const content = message.content || [];
    const text = content
        .filter((part): part is Extract<(typeof content)[number], { type: "text" }> => part.type === "text")
        .map((part) => part.text)
        .join("");
    const metaPart = content.find(
        (part): part is Extract<(typeof content)[number], { type: "data" }> => part.type === "data" && part.name === "canvas-user-meta",
    );
    const meta = metaPart?.data as
        | { references?: CanvasAssistantMessage["references"]; skills?: CanvasAssistantMessage["skills"]; skillsSelected?: boolean }
        | undefined;
    const references = meta?.references?.map(assistantToPromptReference);
    const showSkills = meta?.skillsSelected ?? Boolean(meta?.skills?.length);
    return (
        <div className="flex flex-col items-end gap-1.5 py-1.5">
            <div className="max-w-[88%] rounded-2xl px-3 py-2 text-sm leading-[22px]" style={{ background: theme.toolbar.activeBg, color: theme.toolbar.activeText }}>
                <CanvasPromptChipInput
                    value={text}
                    references={references || []}
                    skills={showSkills ? meta?.skills : undefined}
                    onChange={() => undefined}
                    readOnly
                />
            </div>
        </div>
    );
}

function TurnEndRow({ message }: { message: { role: string; status?: { type?: string } } }) {
    const { reloadDisabled } = useCanvasAssistantApiContext();
    if (message.role !== "assistant") return null;
    const status = message.status?.type;
    if (status === "running" || status === "requires-action") return null;
    return (
        <div className="group/turn flex min-h-7 items-center pb-1 pt-0.5">
            <MessageActions reloadDisabled={reloadDisabled} />
        </div>
    );
}

function CanvasRunStatusDataUI({ data }: { data: { status?: CanvasAssistantMessage["status"]; activity?: string; pendingToolLabel?: string } }) {
    return <CanvasRunStatusPart data={data} />;
}

function CanvasMemoryUpdatesDataUI({ data }: { data: { updates: NonNullable<CanvasAssistantMessage["memoryUpdates"]> } }) {
    return <CanvasMemoryUpdatesPart data={data} />;
}

function CanvasProtocolIssuesDataUI({ data }: { data: { issues: NonNullable<CanvasAssistantMessage["protocolIssues"]> } }) {
    return <CanvasProtocolIssuesPart data={data} />;
}

/**
 * 对话末尾以轻量折叠行展示刷新后仍可回看的表单回答与审批回执（无历史时组件自行返回 null）；
 * 已归属到具体工具行的回执仍由 CanvasToolCall 内联展示，避免重复堆叠。
 */
export function ThreadReceipts() {
    const { history } = useCanvasAssistantApiContext();
    return <CanvasInteractionHistory history={history} />;
}

function useRunActivityElapsed(active: boolean) {
    const [seconds, setSeconds] = useState(0);
    useEffect(() => {
        if (!active) return;
        const start = Date.now();
        setSeconds(0);
        const timer = window.setInterval(() => {
            setSeconds(Math.max(1, Math.floor((Date.now() - start) / 1000)));
        }, 1000);
        return () => window.clearInterval(timer);
    }, [active]);
    return seconds > 0 ? `${seconds}s` : undefined;
}

function RunActivityGroup({ indices }: { indices: readonly number[] }) {
    const parts = useAuiState((state) => state.message.parts);
    const activityStatus = useAuiState((state): RunActivityStatus => {
        const status = state.message.status;
        if (!status) return "complete";
        if (status.type === "running") return "running";
        if (status.type === "requires-action") return "requires-action";
        if (status.type === "complete") return "complete";
        if (status.type === "incomplete") {
            if (status.reason === "cancelled") return "cancelled";
            if (status.reason === "error") return "error";
            return "incomplete";
        }
        return "incomplete";
    });
    const hasTextOutput = parts.some((part) => part?.type === "text" && Boolean(part.text?.trim()));
    const messageRunning = activityStatus === "running";
    const elapsed = useRunActivityElapsed(messageRunning);
    const userToggledRef = useRef(false);
    const [open, setOpen] = useState(messageRunning && !hasTextOutput);

    const handleOpenChange = useCallback((next: boolean) => {
        userToggledRef.current = true;
        setOpen(next);
    }, []);

    const entries: RunActivityEntry[] = [];
    let waitingDecision = false;
    let reasoningCount = 0;
    let toolCount = 0;
    let failedToolCount = 0;
    let activeToolLabel: string | undefined;
    let singleToolLabel: string | undefined;

    for (const index of indices) {
        const part = parts[index];
        if (!part) continue;
        if (part.type === "reasoning") {
            const text = (part.text || "").trim();
            if (!text) continue;
            reasoningCount += 1;
            const streaming = part.status?.type === "running";
            entries.push({
                id: `commentary-${index}`,
                kind: "commentary",
                label: streaming ? "正在思考" : "思考过程",
                content: <ReasoningEntryContent text={text} streaming={streaming} />,
            });
            continue;
        }
        if (part.type === "tool-call") {
            const artifact = isCanvasAssistantToolArtifact(part.artifact) ? part.artifact : undefined;
            const event = artifact?.event;
            const label = canvasToolLabel(event?.name || part.toolName);
            toolCount += 1;
            singleToolLabel = label;
            if (event?.status === "failed") failedToolCount += 1;
            if (event?.status === "running") activeToolLabel = label;
            const waiting =
                Boolean(part.approval) ||
                Boolean(
                    event?.status === "pending" &&
                        (event.pendingCode === "waiting_approval" || event.pendingCode === "waiting_input"),
                );
            if (waiting) waitingDecision = true;
            entries.push({
                id: `tool-${part.toolCallId || index}`,
                kind: "tool",
                label,
                content: <MessagePrimitive.PartByIndex index={index} components={ACTIVITY_PART_COMPONENTS} />,
            });
        }
    }

    // 执行中且未出正文时自动展开；正文开始输出或执行结束后自动收起为单行摘要；异常/待确认时保持展开。
    useEffect(() => {
        if (userToggledRef.current) return;
        if (activityStatus === "error" || activityStatus === "requires-action" || waitingDecision) {
            setOpen(true);
            return;
        }
        if (messageRunning && !hasTextOutput) {
            setOpen(true);
            return;
        }
        if (hasTextOutput || activityStatus === "complete" || activityStatus === "cancelled") {
            setOpen(false);
        }
    }, [activityStatus, hasTextOutput, messageRunning, waitingDecision]);

    if (!entries.length) return null;

    const summaryParts: string[] = [];
    if (reasoningCount > 0) summaryParts.push("已思考");
    if (toolCount === 1 && singleToolLabel) summaryParts.push(singleToolLabel);
    else if (toolCount > 1) summaryParts.push(`调用 ${toolCount} 个工具`);

    const statusLabel =
        activityStatus === "running"
            ? waitingDecision
                ? "等待你的确认"
                : activeToolLabel
                  ? `正在${activeToolLabel}`
                  : reasoningCount > 0 && toolCount === 0
                    ? "正在思考"
                    : "正在处理"
            : activityStatus === "requires-action"
              ? "需要你的处理"
              : activityStatus === "complete"
                ? summaryParts.join(" · ") || "已完成"
                : activityStatus === "cancelled"
                  ? summaryParts.length
                      ? `已停止 · ${summaryParts.join(" · ")}`
                      : "已停止"
                  : activityStatus === "error"
                    ? failedToolCount > 0
                        ? `执行失败 · ${failedToolCount} 项失败`
                        : "执行失败"
                    : summaryParts.join(" · ") || "未完成";

    return (
        <div className="my-1">
            <RunActivity
                status={activityStatus}
                statusLabel={statusLabel}
                durationLabel={elapsed}
                entries={entries}
                open={open}
                onOpenChange={handleOpenChange}
            />
        </div>
    );
}

export const renderThreadRow: ComponentProps<typeof ThreadPrimitive.Row>["children"] = (info) => {
    if (info.type === "message") {
        if (info.message.role === "user") return <UserMessageRow message={info.message} />;
        if (info.message.role === "system") return <div className="py-1 text-xs opacity-60">系统消息</div>;
        return null;
    }
    if (info.type === "turn-end") {
        return <TurnEndRow message={info.message} />;
    }
    const part = info.part;
    if (part.type === "group-activity") return <RunActivityGroup indices={part.indices} />;
    if (part.type === "text") return <CanvasMarkdownText text={part.text || ""} />;
    if (part.type === "reasoning") {
        return (
            <div className="my-1 whitespace-pre-wrap text-[13px] leading-5 opacity-75">
                <Streamdown mode="static">{part.text || ""}</Streamdown>
            </div>
        );
    }
    if (part.type === "tool-call") return part.toolUI ?? null;
    if (part.type === "data") {
        if (part.name === "canvas-run-status")
            return <CanvasRunStatusDataUI data={part.data as { status?: CanvasAssistantMessage["status"]; activity?: string; pendingToolLabel?: string }} />;
        if (part.name === "canvas-memory-updates")
            return <CanvasMemoryUpdatesDataUI data={part.data as { updates: NonNullable<CanvasAssistantMessage["memoryUpdates"]> }} />;
        if (part.name === "canvas-protocol-issues")
            return <CanvasProtocolIssuesDataUI data={part.data as { issues: NonNullable<CanvasAssistantMessage["protocolIssues"]> }} />;
        return part.dataRendererUI ?? null;
    }
    return null;
};

export function SuggestionStrip() {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    // 直接追加普通用户文本，不通过 composer 组合或清空未发送的草稿。
    const aui = useAui();
    const hasSuggestions = useAuiState((state) => state.thread.suggestions.length > 0);
    const { hasPendingInteraction } = useCanvasAssistantApiContext();
    if (hasPendingInteraction || !hasSuggestions) return null;
    return (
        <div className="flex flex-wrap gap-1.5 px-1 py-2">
            <ThreadPrimitive.Suggestions>
                {({ suggestion }) => (
                    <button
                        type="button"
                        onClick={() => aui.thread().append(suggestion.prompt)}
                        className="group/sug inline-flex items-center gap-1 rounded-full border px-2.5 py-1 text-left text-xs transition hover:border-foreground/30 hover:text-foreground"
                        style={{
                            borderColor: theme.node.stroke,
                            background: `color-mix(in srgb, ${theme.node.text} 3%, transparent)`,
                            color: theme.node.muted,
                        }}
                    >
                        <span>{suggestion.prompt}</span>
                        <ArrowUpRight className="size-3 shrink-0 opacity-50 transition group-hover/sug:translate-x-0.5 group-hover/sug:-translate-y-0.5 group-hover/sug:opacity-90" aria-hidden="true" />
                    </button>
                )}
            </ThreadPrimitive.Suggestions>
        </div>
    );
}

export function WelcomeView() {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    return (
        <div className="flex h-full min-h-[220px] flex-col items-center justify-center px-8 text-center" style={{ color: theme.node.text }}>
            <div className="grid size-12 place-items-center rounded-xl" style={{ background: theme.node.fill }}>
                <Sparkles className="size-5" />
            </div>
            <div className="mt-4 text-base font-medium">从一个想法开始</div>
            <div className="mt-2 max-w-[280px] text-sm leading-6 opacity-55">描述故事、宣传片或现有素材，Agent 会与你沟通并直接操作当前画布</div>
            <SuggestionStrip />
        </div>
    );
}
