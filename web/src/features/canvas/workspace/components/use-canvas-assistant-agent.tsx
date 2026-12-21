"use client";

import { type ReactNode, useEffect } from "react";
import { Cpu, Gauge } from "lucide-react";
import { AutoComplete, Button, Dropdown } from "antd";

import { nanoid } from "nanoid";





import { LOGIN_REQUIRED_MESSAGE } from "@/shared/auth/auth-gate";



import { fetchSystemAgentSkillFile } from "@/shared/api/agent-skills";
import { analyzeCanvasVideo } from "@/features/canvas/services/api/canvas-video-analysis";
import { downloadRemoteMedia, resolveMediaUrl } from "@/shared/media/file-storage";
import { imageToDataUrl } from "@/shared/media/image-storage";

import { useAgentSkillStore } from "@/shared/stores/use-agent-skill-store";


import { useUserStore } from "@/shared/stores/use-user-store";
import { runCanvasAgent } from "../agent/canvas-agent-runtime";
import { useCodexAgent } from "../agent/use-codex-agent";

import type { CanvasAgentAction, CanvasAgentToolResult } from "../agent/canvas-agent-tools";
import { CanvasNodeType, type CanvasAgentSkillSelection, type CanvasAssistantMessage, type CanvasAssistantQuestion, type CanvasAssistantReference } from "@/shared/types/canvas";

import { composePromptWithSkillMentions } from "../utils/canvas-resource-references";




import type { CanvasAssistantState } from "./use-canvas-assistant-state";
import type { useCanvasAssistantSessionActions } from "./use-canvas-assistant-session-actions";
import { createSession } from "./canvas-assistant-helpers";


type CanvasAssistantAgentContext = CanvasAssistantState & ReturnType<typeof useCanvasAssistantSessionActions>;

/** Agent / Codex 执行链路：工具执行、人工确认、消息发送与初始请求消费。 */
export function useCanvasAssistantAgent(state: CanvasAssistantAgentContext) {
    const { canvasId, nodes, messages, activeSession, mode, abortRef, pendingDeleteRef, videoNodesRef, isRunning, setIsRunning, appMessage, onExecuteAction, onAgentConfigChange, setView, setReplyPreview, prompt, composerReferenceIds, resolveReferences, initialRequest, consumedInitialRequestRef, onInitialRequestConsumed, setCodexConfirmations, commitSessions, updateSession, updateMessage, appendMessage, settleDeleteConfirmation, activeSessionIdRef, sessionsRef, drafts, lastSessionIds, setPrompt, setComposerReferenceIds, setRemovedReferenceIds, setCheckedChatIds, setDeleteChatIds, theme, effectiveConfig, isAiConfigReady, cleanupImages, selectedSkills, setSelectedSkills, setPendingDelete, agentConfig, view, followMessagesRef, resolvedActiveSessionId, messageListRef, displayedMessages, composerReferences, selectedNodeIds, getAgentContext } = state;

    // 删除会话前先归档 Codex 线程，并确保当前模式始终保留一个可用会话。
    const removeSessions = async (ids: string[]) => {
        const removing = sessionsRef.current.filter((session) => (session.provider || "api") === mode && ids.includes(session.id));
        await Promise.all(removing.filter((session) => session.codexThreadId).map((session) => codex.archive(session.codexThreadId!, session.codexServiceId)));
        const next = sessionsRef.current.filter((session) => !removing.some((item) => item.id === session.id));
        let selected = next.find((session) => session.id === activeSessionIdRef.current)
            || next.find((session) => (session.provider || "api") === mode);
        if (!selected) { selected = createSession(mode); next.unshift(selected); }
        commitSessions(next, selected.id);
        if (!next.some((session) => (session.provider || "api") === mode && session.messages.length)) {
            const draft = drafts.current[mode];
            if (draft?.skills === selectedSkills) draft.skills = [];
            setSelectedSkills((current) => current === selectedSkills ? [] : current);
        }
        cleanupImages({ sessions: next });
        setCheckedChatIds((previous) => previous.filter((id) => !ids.includes(id)));
    };

    const executeCanvasTool = async (action: CanvasAgentAction, messageReferenceNodeIds: string[], activeSkills: CanvasAgentSkillSelection[], provider: "api" | "codex", signal: AbortSignal): Promise<CanvasAgentToolResult> => {
        signal.throwIfAborted();
        if (action.name === "read_skill_file") {
            const skillId = typeof action.arguments.skillId === "string" ? action.arguments.skillId : "";
            const filePath = typeof action.arguments.path === "string" ? action.arguments.path : "";
            const activeSkill = activeSkills.find((skill) => skill.id === skillId && skill.source === "system");
            if (!activeSkill) return { ok: false, code: "skill_not_active", message: "只能读取当前激活的系统 Skill 文件" };
            try {
                const file = await fetchSystemAgentSkillFile(skillId, filePath);
                return { ok: true, skillId, path: file.path, content: file.content };
            } catch (error) {
                return { ok: false, code: "skill_file_not_found", message: error instanceof Error ? error.message : "Skill 文件读取失败" };
            }
        }
        if (action.name !== "delete_node") return onExecuteAction(action, messageReferenceNodeIds, signal);
        const nodeId = typeof action.arguments.nodeId === "string" ? action.arguments.nodeId : "";
        const node = nodes.find((item) => item.id === nodeId);
        let confirmed: boolean;
        if (provider === "codex") {
            confirmed = await confirmCodex(
                `删除「${node?.title || "未命名节点"}」？`,
                <div className="text-xs opacity-55">相关连线将一并清理。删除节点不会停止正在运行的生成任务，任务仍可能继续计费。如需停止请先取消任务。</div>,
                signal, "确认删除", "取消", true,
            );
        } else {
            const cancel = () => settleDeleteConfirmation(false);
            signal.addEventListener("abort", cancel, { once: true });
            confirmed = await new Promise<boolean>((resolve) => {
                pendingDeleteRef.current?.resolve(false);
                const pending = { title: node?.title || "未命名节点", resolve };
                pendingDeleteRef.current = pending;
                setPendingDelete(pending);
            });
            signal.removeEventListener("abort", cancel);
        }
        signal.throwIfAborted();
        return confirmed ? onExecuteAction(action, messageReferenceNodeIds, signal) : { ok: false, code: "delete_cancelled", message: "用户取消删除，原节点已保留" };
    };

    const confirmCodex = (title: string, content: ReactNode, signal: AbortSignal, okText = "允许一次", cancelText = "拒绝", danger = false) => new Promise<boolean>((resolve) => {
        const finish = (allowed: boolean) => { signal.removeEventListener("abort", cancel); setCodexConfirmations((current) => current.filter((item) => item !== confirmation)); resolve(allowed); };
        const cancel = () => finish(false);
        const confirmation = { id: nanoid(), title, content, actions: [{ label: cancelText, onClick: cancel }, { label: okText, danger, onClick: () => finish(true) }] };
        setCodexConfirmations((current) => [...current, confirmation]);
        signal.addEventListener("abort", cancel, { once: true });
        if (signal.aborted) cancel();
    });
    const codex = useCodexAgent({
        canvasId,
        onBootstrap: () => { if (mode === "api") switchMode(); else setView("chat"); },
        readVideo: async (nodeId, signal) => {
            const node = videoNodesRef.current.get(nodeId);
            const metadata = node?.metadata;
            if (node?.type !== CanvasNodeType.Video || (!metadata?.content && !metadata?.storageKey)) {
                throw new Error("请选择当前画布上已有视频的节点");
            }
            const token = (useUserStore.getState().user?.id ?? "");
            const source = await resolveMediaUrl(metadata.storageKey, metadata.content || "", metadata.mimeType || "video/mp4");
            signal.throwIfAborted();
            if (!source) throw new Error("找不到原视频");
            const video = await downloadRemoteMedia(source, { signal, direct: true }).catch((error) => {
                const url = new URL(source, location.href);
                if (signal.aborted || !(error instanceof TypeError) ||
                    !["http:", "https:"].includes(url.protocol) || url.origin === location.origin) throw error;
                return url.href;
            });
            if ((useUserStore.getState().user?.id ?? "") !== token) throw new Error("登录状态已变化，请重新发起视频分析");
            return video;
        },
        executeTool: async (action, signal) => {
            if (action.name === "arrange_nodes" && !(await confirmCodex("允许 Codex 整理画布？", <pre className="whitespace-pre-wrap break-words text-xs">{JSON.stringify(action.arguments, null, 2)}</pre>, signal))) return { ok: false, code: "action_not_requested", message: "未允许整理画布" };
            return executeCanvasTool(action, [], [], "codex", signal);
        },
        onApproval: async ({ method, params }, signal) => {
            if (method === "mcpServer/elicitation/request") {
                const detail = typeof params.message === "string" ? params.message.trim() : "";
                appMessage.info(`Codex 工具请求了额外信息${detail ? `（${detail}）` : ""}，本次请求已取消`);
                return { action: "decline", content: null };
            }
            const questions = method === "item/tool/requestUserInput"
                ? params.questions as Array<{ id: string; question: string; options?: Array<{ label: string; description?: string }> }> : null;
            const answers: Record<string, { answers: string[] }> = {};
            const accepted = await confirmCodex(
                questions ? "Codex 需要补充信息" : "Codex 请求授权",
                questions ? <div className="space-y-3">{questions.map((question) => <div key={question.id}>
                    <div className="mb-1 text-sm">{question.question}</div>
                    <AutoComplete className="w-full" aria-label={question.question} options={question.options?.map((option) => ({ value: option.label, label: option.description ? `${option.label}：${option.description}` : option.label }))} onChange={(value) => { answers[question.id] = { answers: [value] }; }} />
                </div>)}</div> : <pre className="whitespace-pre-wrap break-words text-xs">{JSON.stringify(params, null, 2)}</pre>,
                signal, questions ? "提交" : "允许一次", questions ? "取消" : "拒绝",
            );
            return questions ? { answers: accepted ? answers : {} } : method === "item/permissions/requestApproval"
                ? { permissions: accepted ? params.permissions || {} : {}, scope: "turn" }
                : { decision: accepted ? "accept" : "decline" };
        },
    });
    const switchMode = () => {
        if (isRunning) return;
        const next = mode === "api" ? "codex" : "api";
        if (activeSessionIdRef.current) lastSessionIds.current[mode] = activeSessionIdRef.current;
        drafts.current[mode] = { prompt, references: composerReferenceIds, skills: selectedSkills };
        const nextSessions = sessionsRef.current.filter((session) => (session.provider || "api") === next);
        commitSessions(sessionsRef.current, nextSessions.find((session) => session.id === lastSessionIds.current[next])?.id || nextSessions[0]?.id || null);
        onAgentConfigChange({ mode: next });
        setView("chat");
        setPrompt(drafts.current[next]?.prompt || "");
        setComposerReferenceIds(drafts.current[next]?.references || []);
        setRemovedReferenceIds(new Set());
        setSelectedSkills(drafts.current[next]?.skills || []);
        setCheckedChatIds([]);
        setDeleteChatIds([]);
    };
    const codexModel = codex.models.find((item) => item.model === agentConfig.codexModel) || codex.models.find((item) => item.isDefault) || codex.models[0];
    const effortLabels: Record<string, string> = { none: "不推理", minimal: "最低", low: "低", medium: "中", high: "高", xhigh: "极高", max: "最大", ultra: "超高" };
    const codexEffort = agentConfig.codexEffort || codexModel?.defaultReasoningEffort;
    const showCodexConnection = mode === "codex" && (view === "connect" || (view === "chat" && codex.status !== "ready"));
    useEffect(() => {
        followMessagesRef.current = true;
    }, [resolvedActiveSessionId, view, showCodexConnection]);
    useEffect(() => {
        if (view !== "chat" || showCodexConnection) return;
        const frame = window.requestAnimationFrame(() => {
            const element = messageListRef.current;
            if (element && followMessagesRef.current) element.scrollTop = element.scrollHeight;
        });
        return () => window.cancelAnimationFrame(frame);
    }, [displayedMessages, view, showCodexConnection, resolvedActiveSessionId]);
    const codexControls = mode === "codex" ? (
        <>
            <Dropdown trigger={["click"]} placement="topLeft" disabled={isRunning || !codex.models.length} menu={{ selectable: true, selectedKeys: codexModel ? [codexModel.model] : [], items: codex.models.map((item) => ({ key: item.model, label: item.displayName })), onClick: ({ key }) => onAgentConfigChange({ codexModel: key, codexEffort: undefined }) }}>
                <Button type="text" className="!h-9 !min-w-8 !shrink-0 !px-2" style={{ color: theme.node.text }} icon={<Cpu className="size-4" />} aria-label="选择 Codex 模型"><span className="hidden max-w-28 truncate @[660px]:inline">{codexModel?.displayName || "选择模型"}</span></Button>
            </Dropdown>
            <Dropdown trigger={["click"]} placement="topLeft" disabled={isRunning || !codexModel?.supportedReasoningEfforts.length} menu={{ selectable: true, selectedKeys: codexEffort ? [codexEffort] : [], items: codexModel?.supportedReasoningEfforts.map((item) => ({ key: item.reasoningEffort, label: effortLabels[item.reasoningEffort] || item.reasoningEffort })), onClick: ({ key }) => onAgentConfigChange({ codexEffort: key }) }}>
                <Button type="text" className="!h-9 !min-w-8 !shrink-0 !px-2" style={{ color: theme.node.text }} icon={<Gauge className="size-4" />} aria-label="选择 Codex 推理强度"><span className="hidden @[660px]:inline">{effortLabels[codexEffort || ""] || codexEffort}</span></Button>
            </Dropdown>
        </>
    ) : undefined;

    const sendMessage = async (text: string, savedReferences?: CanvasAssistantReference[], skillOverride?: CanvasAgentSkillSelection[] | null, showSelectedSkills = skillOverride === undefined && selectedSkills.length > 0) => {
        if (abortRef.current) return;
        if (mode === "codex" && codex.status !== "ready") { setView("connect"); appMessage.info("请先连接本地 Codex 服务"); return; }
        const session = activeSession || createSession(mode);
        const activeSkills = skillOverride !== undefined ? skillOverride || [] : selectedSkills.length ? selectedSkills : session.activeSkills || [];
        let activeSkillContents: Array<{ id: string; source: CanvasAgentSkillSelection["source"]; name: string; content: string; hasFiles?: boolean }> = [];

        if (activeSkills.length) {
            const skillStore = useAgentSkillStore.getState();
            if (!skillStore.systemSkills.length && !skillStore.userSkills.length) {
                try {
                    await skillStore.loadSkills();
                } catch (error) {
                    appMessage.error(error instanceof Error ? error.message : "Skill 加载失败");
                    return;
                }
            }
            const availableSkills = [...useAgentSkillStore.getState().systemSkills, ...useAgentSkillStore.getState().userSkills];
            const latestSkills = activeSkills.map((selected) => availableSkills.find((skill) => skill.id === selected.id && skill.source === selected.source && skill.enabled));
            const unavailableSkill = activeSkills.find((_, index) => !latestSkills[index]);
            if (unavailableSkill) {
                appMessage.error(`Skill「${unavailableSkill.name}」已不可用，请重新选择`);
                return;
            }
            activeSkillContents = latestSkills.map((skill) => ({ id: skill!.id, source: skill!.source, name: skill!.name, content: skill!.content, hasFiles: skill!.hasFiles }));
        }

        if (!activeSession) commitSessions([session, ...sessionsRef.current], session.id);
        updateSession(session.id, (current) => ({
            ...current,
            activeSkills,
            updatedAt: new Date().toISOString(),
        }));

        const references = savedReferences || composerReferences;
        const messageReferenceNodeIds = references.map((reference) => reference.id);
        const wireText = composePromptWithSkillMentions(text, activeSkills);
        const userMessage: CanvasAssistantMessage = { id: nanoid(), role: "user", text: wireText, references, skills: activeSkills, skillsSelected: showSelectedSkills, status: "success" };
        const assistantId = nanoid();
        let reasoning = "";
        let questions: CanvasAssistantQuestion[] | undefined;
        followMessagesRef.current = true;
        appendMessage(session.id, userMessage);
        appendMessage(session.id, { id: assistantId, role: "assistant", text: "", status: "thinking" });
        setPrompt("");
        setComposerReferenceIds([]);
        setSelectedSkills([]);
        setRemovedReferenceIds(new Set(selectedNodeIds));

        const requestConfig = {
            ...effectiveConfig,
            model: effectiveConfig.textModel || effectiveConfig.model,
            apiMode: agentConfig.textApiMode,
            textStreaming: agentConfig.textStreaming === true,
            textReasoningEnabled: agentConfig.textReasoningEnabled === true,
            activeChannelId: effectiveConfig.textChannelId || effectiveConfig.activeChannelId,
            textChannelId: effectiveConfig.textChannelId,
        };
        const jsonToolFallbackKey = [requestConfig.apiMode || "chat", requestConfig.textChannelId || requestConfig.activeChannelId, requestConfig.model].join("|");
        if (mode === "api" && !isAiConfigReady(requestConfig, requestConfig.model)) {
            updateMessage(session.id, assistantId, {
                text: "全局文本模型尚未配置完成。请先从应用原有的全局配置入口选择文本模型和渠道，然后再继续。",
                status: "error",
                activity: undefined,
            });
            return;
        }

        const controller = new AbortController();
        const initialUser = useUserStore.getState().user, initialToken = initialUser?.id ?? "";
        const videoAnalysisSkill = activeSkillContents.some(({ content }) => /\banalyze_video\b/.test(content));
        const enableVideoAnalysis = mode === "api" &&
            Boolean(initialToken && initialUser && initialUser.role !== "guest") &&
            (references.some(({ type }) => type === CanvasNodeType.Video) || videoAnalysisSkill);
        let stopWatchingVideoAccount: (() => void) | undefined;
        abortRef.current = controller;
        setIsRunning(true);
        try {
            const modelReferences = await Promise.all(
                references.map(async (reference) => {
                    if (!reference.dataUrl) return reference;
                    try {
                        return { ...reference, dataUrl: await imageToDataUrl(reference) };
                    } catch {
                        return reference;
                    }
                }),
            );
            const run = mode === "codex" ? (input: Parameters<typeof runCanvasAgent>[0]) => codex.run({
                ...input, threadId: session.codexThreadId, serviceId: session.codexServiceId, model: codexModel?.model, effort: codexEffort,
                skillsSelected: input.skillsSelected || skillOverride !== undefined,
                onThread: (codexThreadId, codexServiceId) => updateSession(session.id, (current) => ({ ...current, codexThreadId, codexServiceId })),
                onText: (text) => updateMessage(session.id, assistantId, { text }),
            }) : runCanvasAgent;
            const result = await run({
                config: requestConfig,
                initialState: session.agentState,
                protocolMessages: session.protocolMessages,
                userText: text,
                references: modelReferences,
                activeSkillContents,
                ...(enableVideoAnalysis ? { enableVideoAnalysis: true } : {}),
                skillsSelected: userMessage.skillsSelected,
                contextCheckpoint: session.contextCheckpoint,
                preferredJsonMode: session.jsonToolFallbackKey === jsonToolFallbackKey ? session.jsonToolFallbackMode || "structured-json" : undefined,
                getContext: getAgentContext,
                executeAction: async (action, signal = controller.signal) => {
                    if (action.name === "present_choices") {
                        signal.throwIfAborted();
                        const next = action.arguments.questions as CanvasAssistantQuestion[];
                        if (!next.length) return { ok: false, code: "invalid_choices", message: "每道题至少需要两个选项" };
                        questions = next;
                        updateMessage(session.id, assistantId, { questions: next });
                        return { ok: true };
                    }
                    if (mode !== "api" || action.name !== "analyze_video") {
                        return executeCanvasTool(action, messageReferenceNodeIds, activeSkills, mode, signal);
                    }
                    signal.throwIfAborted();
                    const { nodeId, question, startMs, endMs, detailed } = action.arguments as {
                        nodeId: string; question: string; startMs?: number; endMs?: number; detailed?: boolean;
                    };
                    if (!enableVideoAnalysis || (!videoAnalysisSkill && !messageReferenceNodeIds.includes(nodeId))) {
                        return { ok: false, code: "video_reference_required", message: "请引用需要分析的视频" };
                    }
                    const node = videoNodesRef.current.get(nodeId);
                    const metadata = node?.metadata;
                    if (node?.type !== CanvasNodeType.Video || (!metadata?.content && !metadata?.storageKey)) {
                        return { ok: false, code: "video_required", message: "请选择当前画布上已有视频的节点" };
                    }
                    const user = useUserStore.getState().user, token = user?.id ?? "";
                    if (!token || !user || user.role === "guest") {
                        return { ok: false, code: "login_required", message: LOGIN_REQUIRED_MESSAGE };
                    }
                    if (token !== initialToken) {
                        return { ok: false, code: "login_changed", message: "登录状态已变化，请重新发起视频分析" };
                    }
                    stopWatchingVideoAccount ??= useUserStore.subscribe((state) => {
                        if ((state.user?.id ?? "") !== token) controller.abort(new DOMException("登录状态已变化", "AbortError"));
                    });
                    return analyzeCanvasVideo({
                        config: requestConfig,
                        signal,
                        nodeId,
                        source: metadata.content || "",
                        storageKey: metadata.storageKey,
                        question,
                        startMs,
                        endMs,
                        detailed,
                    });
                },
                signal: controller.signal,
                onEvent: (event) => updateMessage(session.id, assistantId, { status: event.status, activity: event.label }),
                onText: mode === "api" && requestConfig.textStreaming
                    ? (text) => setReplyPreview(text ? { id: assistantId, text } : null)
                    : undefined,
                onReasoning: (delta) => {
                    reasoning += delta;
                    updateMessage(session.id, assistantId, { reasoning });
                },
                onContextUsage: (usage) => updateSession(session.id, (current) => ({ ...current, contextUsage: usage })),
                onCheckpoint: (checkpoint) =>
                    updateSession(session.id, (current) => ({
                        ...current,
                        agentState: checkpoint.state,
                        protocolMessages: checkpoint.protocolMessages,
                        contextCheckpoint: checkpoint.contextCheckpoint,
                        jsonToolFallbackKey: checkpoint.jsonFallbackMode ? jsonToolFallbackKey : undefined,
                        jsonToolFallbackMode: checkpoint.jsonFallbackMode,
                        updatedAt: new Date().toISOString(),
                    })),
            });
            updateSession(session.id, (current) => ({
                ...current,
                agentState: result.state,
                protocolMessages: result.protocolMessages,
                contextCheckpoint: result.contextCheckpoint,
                jsonToolFallbackKey: result.jsonFallbackMode ? jsonToolFallbackKey : undefined,
                jsonToolFallbackMode: result.jsonFallbackMode,
                messages: current.messages.map((message) =>
                    message.id === assistantId ? {
                        ...message,
                        text: controller.signal.aborted ? message.text : result.reply,
                        questions: controller.signal.aborted ? message.questions : questions ?? message.questions,
                        status: "success",
                        activity: undefined,
                    } : message,
                ),
                updatedAt: new Date().toISOString(),
            }));
        } catch (error) {
            const stopped = error instanceof Error && error.name === "AbortError";
            updateMessage(session.id, assistantId, {
                ...(stopped || controller.signal.aborted ? {} : { text: error instanceof Error ? error.message : "Agent 执行失败" }),
                status: stopped ? "waiting" : "error",
                activity: undefined,
            });
        } finally {
            setReplyPreview(null);
            stopWatchingVideoAccount?.();
            if (abortRef.current === controller) abortRef.current = null;
            setIsRunning(false);
        }
    };

    useEffect(() => {
        if (!initialRequest || consumedInitialRequestRef.current === initialRequest) return;
        consumedInitialRequestRef.current = initialRequest;
        onInitialRequestConsumed?.();
        void sendMessage(initialRequest.prompt, initialRequest.references, initialRequest.skills, initialRequest.skills.length > 0);
    }, [initialRequest, onInitialRequestConsumed]);

    const submit = async (nextPrompt = prompt, referenceIds = composerReferenceIds) => {
        const text = nextPrompt.trim();
        if ((!text && !selectedSkills.length) || isRunning) return;
        await sendMessage(text, resolveReferences(referenceIds));
    };

    const retryMessage = (message: CanvasAssistantMessage) => {
        const index = messages.findIndex((item) => item.id === message.id);
        const user = messages.slice(0, index).findLast((item) => item.role === "user");
        if (user) void sendMessage(user.text, user.references, user.skills || [], user.skillsSelected);
    };


    return {
        executeCanvasTool, confirmCodex, codex, switchMode, codexModel, codexEffort, codexControls,
        showCodexConnection, sendMessage, submit, retryMessage, removeSessions,
    };
}
