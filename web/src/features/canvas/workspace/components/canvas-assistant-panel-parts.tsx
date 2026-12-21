"use client";

import { type CSSProperties, type ReactNode, useMemo, useState } from "react";
import { Brain, ChevronRight, Clapperboard, Copy, Group, Image as ImageIcon, LoaderCircle, Music2, Pencil, RotateCcw, Settings2, Trash2, Type, Video } from "lucide-react";
import { Button } from "antd";


import ReactMarkdown, { type Components, type ExtraProps } from "react-markdown";
import remarkGfm from "remark-gfm";

import { useCopyText } from "@/shared/hooks/use-copy-text";


import { canvasThemes } from "@/shared/lib/canvas-theme";
import { ResourceImage } from "@/shared/components/media/resource-media";
import { cn } from "@/shared/lib/utils";







import { useThemeStore } from "@/shared/stores/use-theme-store";





import { CanvasNodeType, type CanvasAgentSkillSelection, type CanvasAssistantMessage, type CanvasAssistantQuestion, type CanvasAssistantSession, type CanvasNodeData } from "@/shared/types/canvas";
import { isCanvasImageNodeType } from "../utils/canvas-panorama";
import { canvasNodePrompt } from "../utils/canvas-resource-references";
import { assistantToPromptReference } from "./canvas-assistant-composer";

import { CanvasPromptChipInput } from "./canvas-prompt-chip-input";



const ASSISTANT_NODE_TYPE_META = {
    [CanvasNodeType.Image]: { Icon: ImageIcon, label: "图片" },
    [CanvasNodeType.Panorama]: { Icon: ImageIcon, label: "全景图" },
    [CanvasNodeType.Video]: { Icon: Video, label: "视频" },
    [CanvasNodeType.Audio]: { Icon: Music2, label: "音频" },
    [CanvasNodeType.Text]: { Icon: Type, label: "文本" },
    [CanvasNodeType.Config]: { Icon: Settings2, label: "生成配置" },
    [CanvasNodeType.Director]: { Icon: Clapperboard, label: "导演台" },
    [CanvasNodeType.Group]: { Icon: Group, label: "组" },
};
const ASSISTANT_NODE_STATUS_COLOR: Record<string, string> = {
    success: "#22c55e",
    loading: "#f59e0b",
    error: "#ef4444",
};

import type { PanelCardAction } from "./canvas-assistant-types";

export function AssistantPanelCard({ title, children, actions }: { title: string; children: ReactNode; actions: PanelCardAction[] }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    return <section className="mx-2 overflow-hidden rounded-xl border" style={{ background: theme.node.fill, borderColor: theme.node.stroke }} aria-label={title}>
        <div className="min-w-0 px-3 py-2.5">
            <div className="break-words text-sm font-medium">{title}</div>
            <div className="mt-1">{children}</div>
        </div>
        <div className="flex border-t" style={{ borderColor: theme.node.stroke }}>
            {actions.map((action, index) => <button key={action.label} type="button" className={cn("h-9 min-w-0 flex-1 cursor-pointer bg-transparent text-sm", index > 0 && "border-l", action.danger && "font-medium")} style={{ borderColor: theme.node.stroke, color: action.danger ? "#ef4444" : theme.node.text }} onClick={action.onClick}>{action.label}</button>)}
        </div>
    </section>;
}

const ASSISTANT_MARKDOWN_COMPONENTS: Components = {
    a: ({ node: _node, ...props }) => <a {...props} target="_blank" rel="noreferrer" className="font-medium underline underline-offset-4" />,
};

function AssistantMarkdown({ children, components }: { children: string; components: Components }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];

    return (
        <div
            className={cn(
                "min-w-0 whitespace-normal break-words",
                "[&_p]:my-2 [&_p:first-child]:mt-0 [&_p:last-child]:mb-0",
                "[&_h1]:mb-2 [&_h1]:mt-4 [&_h1]:text-lg [&_h1]:font-semibold [&_h1:first-child]:mt-0",
                "[&_h2]:mb-2 [&_h2]:mt-4 [&_h2]:text-base [&_h2]:font-semibold [&_h2:first-child]:mt-0",
                "[&_h3]:mb-1.5 [&_h3]:mt-3 [&_h3]:font-semibold [&_h3:first-child]:mt-0",
                "[&_h4]:my-2 [&_h4]:font-semibold",
                "[&_ul]:my-2 [&_ul]:list-disc [&_ul]:pl-5 [&_ol]:my-2 [&_ol]:list-decimal [&_ol]:pl-5 [&_li]:my-1",
                "[&_blockquote]:my-2 [&_blockquote]:border-l-2 [&_blockquote]:border-[color:var(--agent-markdown-border)] [&_blockquote]:pl-3 [&_blockquote]:opacity-80",
                "[&_hr]:my-3 [&_hr]:border-0 [&_hr]:border-t [&_hr]:border-[color:var(--agent-markdown-border)]",
                "[&_code]:rounded [&_code]:bg-[var(--agent-markdown-surface)] [&_code]:px-1.5 [&_code]:py-0.5 [&_code]:font-mono [&_code]:text-[0.85em]",
                "[&_pre]:my-2 [&_pre]:overflow-x-auto [&_pre]:rounded-lg [&_pre]:bg-[var(--agent-markdown-surface)] [&_pre]:p-3",
                "[&_pre_code]:bg-transparent [&_pre_code]:p-0",
                "[&_table]:my-2 [&_table]:w-full [&_table]:border-collapse [&_th]:border-b [&_th]:border-[color:var(--agent-markdown-border)] [&_th]:px-2 [&_th]:py-1.5 [&_th]:text-left [&_td]:border-b [&_td]:border-[color:var(--agent-markdown-border)] [&_td]:px-2 [&_td]:py-1.5",
            )}
            style={
                {
                    "--agent-markdown-surface": theme.toolbar.itemHover,
                    "--agent-markdown-border": theme.node.stroke,
                } as CSSProperties
            }
        >
            <ReactMarkdown remarkPlugins={[remarkGfm]} components={components} skipHtml>
                {children}
            </ReactMarkdown>
        </div>
    );
}

function getAssistantCanvasNode(node: ExtraProps["node"], text: string, nodeById: ReadonlyMap<string, CanvasNodeData>) {
    return node?.position?.start.line === node?.position?.end.line ? nodeById.get(text.trim()) : undefined;
}

function AssistantChoiceCard({ questions, onSubmit }: { questions: CanvasAssistantQuestion[]; onSubmit: (text: string) => Promise<void> }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [questionIndex, setQuestionIndex] = useState(0);
    const [answers, setAnswers] = useState<Record<number, number>>({});
    const { question, options } = questions[questionIndex];
    const allAnswered = questions.every((_, index) => answers[index] !== undefined);

    return (
        <form className="my-2 grid w-full gap-1 rounded-2xl border p-2.5 text-sm" style={{ background: theme.node.panel, borderColor: theme.node.stroke, "--choice-hover": theme.toolbar.itemHover, "--choice-active": theme.toolbar.activeBg, "--choice-number-bg": theme.node.text, "--choice-number-text": theme.node.panel } as CSSProperties}
            onSubmit={(event) => {
                event.preventDefault();
                if (allAnswered) void onSubmit(questions.map((group, index) => group.options[answers[index]]).join("\n"));
            }}
        >
            <div className="mb-1 flex items-start justify-between gap-2 px-2">
                <span className="min-w-0 break-words font-medium">{question}</span>
                {questions.length > 1 ? (
                    <div className="flex shrink-0 items-center gap-1 text-xs">
                        <button type="button" aria-label="上一题" disabled={questionIndex === 0} className="cursor-pointer disabled:cursor-default disabled:opacity-30" onClick={() => setQuestionIndex(questionIndex - 1)}><ChevronRight className="size-4 rotate-180" /></button>
                        <span aria-live="polite">{questionIndex + 1}/{questions.length}</span>
                        <button type="button" aria-label="下一题" disabled={questionIndex === questions.length - 1} className="cursor-pointer disabled:cursor-default disabled:opacity-30" onClick={() => setQuestionIndex(questionIndex + 1)}><ChevronRight className="size-4" /></button>
                    </div>
                ) : null}
            </div>
            {options.map((option, index) => (
                <label key={index} className="flex cursor-pointer items-start gap-2 rounded-lg px-2 py-1.5 leading-5 hover:not-has-checked:bg-[var(--choice-hover)] has-checked:bg-[var(--choice-active)] has-checked:inset-ring-1 has-checked:inset-ring-[var(--choice-number-bg)] has-focus-visible:outline">
                    <input type="radio" name="choice" className="peer sr-only" checked={answers[questionIndex] === index} onChange={() => setAnswers((previous) => ({ ...previous, [questionIndex]: index }))} />
                    <span aria-hidden="true" className="mt-0.5 grid h-4 min-w-4 shrink-0 place-items-center rounded-sm bg-[var(--choice-active)] px-0.5 text-[11px] leading-none peer-checked:bg-[var(--choice-number-bg)] peer-checked:text-[color:var(--choice-number-text)]">{index + 1}</span>
                    <span className="min-w-0 whitespace-pre-wrap [overflow-wrap:anywhere]">{option}</span>
                </label>
            ))}
            <button type="submit" disabled={!allAnswered} className="mt-2! h-[26px] w-11 justify-self-end cursor-pointer rounded-lg text-xs! font-medium disabled:cursor-default disabled:opacity-40" style={{ background: theme.node.text, color: theme.node.panel }}>发送</button>
        </form>
    );
}

export function AssistantMessages({ messages, nodeById, onFocusNode, onRetry, onSubmitChoice }: { messages: CanvasAssistantMessage[]; nodeById: ReadonlyMap<string, CanvasNodeData>; onFocusNode: (nodeId: string) => void; onRetry: (message: CanvasAssistantMessage) => void; onSubmitChoice?: (text: string) => Promise<void> }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const copyText = useCopyText();
    const markdownComponents = useMemo<Components>(() => ({
        ...ASSISTANT_MARKDOWN_COMPONENTS,
        code: ({ node, className, children, ...props }) => {
            const canvasNode = getAssistantCanvasNode(node, String(children), nodeById);
            if (canvasNode) {
                const { Icon, label: typeLabel } = ASSISTANT_NODE_TYPE_META[canvasNode.type];
                const hasImage = isCanvasImageNodeType(canvasNode.type) && canvasNode.metadata?.content;
                return (
                    <span className="my-1 flex w-full min-w-0 items-center rounded-lg transition-opacity hover:opacity-80" style={{ background: theme.toolbar.itemHover }}>
                        <button type="button" onClick={() => onFocusNode(canvasNode.id)} className="flex min-w-0 flex-1 items-center gap-3 px-2 py-2 text-left outline-none" title={`定位到画布节点：${canvasNode.title || typeLabel}`}>
                            <span className="grid size-10 shrink-0 place-items-center overflow-hidden rounded-md">
                                {hasImage ? <ResourceImage storageKey={canvasNode.metadata?.storageKey} src={canvasNode.metadata?.content || ""} alt={canvasNode.title || typeLabel} className="size-full object-cover" /> : <Icon className="size-5 opacity-60" />}
                            </span>
                            <span className="min-w-0 flex-1 space-y-0.5">
                                <span className="block truncate text-sm font-medium leading-snug">{canvasNode.title || `${typeLabel}节点`}</span>
                                <span className="block truncate text-xs leading-snug opacity-50">{canvasNode.type === CanvasNodeType.Text ? canvasNodePrompt(canvasNode) : typeLabel}</span>
                            </span>
                            {canvasNode.metadata?.status && canvasNode.metadata.status !== "idle" ? <span className="size-1.5 shrink-0 rounded-full" style={{ background: ASSISTANT_NODE_STATUS_COLOR[canvasNode.metadata.status] || "transparent" }} /> : null}
                        </button>
                    </span>
                );
            }
            return <code {...props} className={className}>{children}</code>;
        },
    }), [nodeById, onFocusNode, theme]);
    let previousUserSkills: CanvasAgentSkillSelection[] = [];

    return (
        <>
            {messages.map((message) => {
                const submitChoice = message.role === "assistant" && message === messages.at(-1) && (message.status === "success" || message.status === "waiting") ? onSubmitChoice : undefined;
                const questions = submitChoice ? message.questions : undefined;
                const running = message.status === "thinking" || message.status === "running";
                const reasoning = message.reasoning?.trim();
                const showSkills = message.skillsSelected ?? Boolean(message.skills?.length && !sameSkillSelections(message.skills, previousUserSkills));
                if (message.role === "user") previousUserSkills = message.skills || [];
                return (
                    <div key={message.id} className={cn("flex flex-col gap-2", message.role === "user" ? "items-end" : "items-start")}>
                        {running ? (
                            <div className="w-full text-sm">
                                <div role="status" className="flex items-center gap-1.5 opacity-75">
                                    <span className="inline-flex motion-safe:animate-spin" aria-hidden="true"><LoaderCircle className="size-3.5" /></span>
                                    {message.activity || "思考中…"}
                                </div>
                                {reasoning ? (
                                    <div className="relative mt-1.5 h-20 overflow-hidden leading-5 opacity-65">
                                        <div className="absolute inset-x-0 bottom-0 min-h-full whitespace-pre-wrap [overflow-wrap:anywhere]">{reasoning}</div>
                                    </div>
                                ) : null}
                            </div>
                        ) : reasoning ? (
                            <details className="group w-full text-[13px] opacity-75 motion-safe:[interpolate-size:allow-keywords] details-content:h-0 details-content:overflow-clip open:details-content:h-auto motion-safe:details-content:transition-[height,content-visibility] motion-safe:details-content:transition-discrete">
                                <summary className="group/title flex! w-fit cursor-pointer list-none items-center gap-1.5 text-sm [&::-webkit-details-marker]:hidden">
                                    <Brain className="size-3.5" /> 思考过程
                                    <ChevronRight className="size-3 opacity-0 motion-safe:transition-opacity group-hover/title:opacity-100 group-open:rotate-90 group-open:opacity-100" aria-hidden="true" />
                                </summary>
                                <div className="mt-1.5 whitespace-pre-wrap leading-5 [overflow-wrap:anywhere]">{reasoning}</div>
                            </details>
                        ) : null}
                        {message.text || questions?.length || (message.role === "user" && showSkills && message.skills?.length) ? (
                            <div
                                className={cn("max-w-[88%] whitespace-pre-wrap rounded-2xl py-2 text-sm leading-6", message.role === "user" && "px-3")}
                                style={
                                    message.role === "user"
                                        ? { background: theme.toolbar.activeBg, color: theme.toolbar.activeText }
                                        : { color: theme.node.text }
                                }
                            >
                                {message.role === "assistant" ? (
                                    <AssistantMarkdown components={markdownComponents}>{message.text}</AssistantMarkdown>
                                ) : <UserMessageContent message={message} showSkills={showSkills} />}
                                {submitChoice && questions?.length ? <AssistantChoiceCard questions={questions} onSubmit={submitChoice} /> : null}
                            </div>
                        ) : null}
                        {!running && message.text ? (
                            <div className={cn("flex gap-1", message.role === "assistant" && "-mt-3")}>
                                <Button shape="circle" size="small" style={{ borderColor: theme.node.stroke }} icon={<Copy className="size-3.5" />} onClick={() => copyText(message.text, "消息已复制")} title="复制" />
                                {message.role === "assistant" ? <Button shape="circle" size="small" style={{ borderColor: theme.node.stroke }} icon={<RotateCcw className="size-3.5" />} onClick={() => onRetry(message)} title="重试" /> : null}
                            </div>
                        ) : null}
                    </div>
                );
            })}
        </>
    );
}

export function AssistantHistory({
    sessions,
    activeSession,
    checkedIds,
    onToggleChecked,
    onOpen,
    onRename,
    onDelete,
}: {
    sessions: CanvasAssistantSession[];
    activeSession: CanvasAssistantSession | null;
    checkedIds: string[];
    onToggleChecked: (id: string, checked: boolean) => void;
    onOpen: (id: string) => void;
    onRename: (id: string, title: string) => void;
    onDelete: (id: string) => void;
}) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const [editingId, setEditingId] = useState<string | null>(null);

    return (
        <div className="space-y-1">
            {sessions.map((session) => (
                <div key={session.id} className="group flex items-center gap-2 rounded-lg px-2 py-1.5 transition" style={session.id === activeSession?.id ? { background: theme.node.fill } : undefined}>
                    <input type="checkbox" className="size-4" style={{ accentColor: theme.node.text }} checked={checkedIds.includes(session.id)} onChange={(event) => onToggleChecked(session.id, event.target.checked)} />
                    <div className="min-w-0 flex-1 text-sm">
                        {editingId === session.id ? (
                            <input
                                autoFocus
                                defaultValue={session.title}
                                onBlur={(event) => {
                                    const title = event.currentTarget.value.trim();
                                    if (title && title !== session.title) onRename(session.id, title);
                                    setEditingId(null);
                                }}
                                onKeyDown={(event) => event.key === "Enter" && event.currentTarget.blur()}
                                className="block w-full rounded-sm bg-transparent outline-none"
                                style={{ color: theme.node.text, boxShadow: `inset 0 0 0 1px ${theme.node.muted}` }}
                            />
                        ) : (
                            <button type="button" className="block w-full text-left" onClick={() => onOpen(session.id)}>
                                <span className="block truncate">{session.title}</span>
                            </button>
                        )}
                        <span className="block text-xs opacity-50">{session.messages.length} 条消息</span>
                    </div>
                    <Button type="text" shape="circle" size="small" className="opacity-0 transition group-hover:opacity-100" icon={<Pencil className="size-3.5" />} onClick={() => setEditingId(session.id)} title="重命名" />
                    <Button type="text" shape="circle" size="small" className="opacity-0 transition group-hover:opacity-100" icon={<Trash2 className="size-3.5" />} onClick={() => onDelete(session.id)} title="删除" />
                </div>
            ))}
        </div>
    );
}

function UserMessageContent({ message, showSkills }: { message: CanvasAssistantMessage; showSkills: boolean }) {
    const references = useMemo(() => message.references?.map(assistantToPromptReference) || [], [message.references]);
    return <CanvasPromptChipInput value={message.text} references={references} skills={showSkills ? message.skills : undefined} onChange={ignorePromptChange} readOnly />;
}

function ignorePromptChange() {}

function sameSkillSelections(left: CanvasAgentSkillSelection[] = [], right: CanvasAgentSkillSelection[] = []) {
    return left.length === right.length && left.every((skill, index) => skill.id === right[index]?.id && skill.source === right[index]?.source);
}

