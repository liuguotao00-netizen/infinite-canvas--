import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";

import { useConfigStore } from "@/shared/stores/use-config-store";
import type { CanvasAgentActionCard as ActionCard, CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import { resolveCanvasInteraction, type CanvasApprovalRunProjection } from "../core/canvas-approval-policy";
import { CanvasInteractionHistory, projectInteractionHistory } from "./canvas-interaction-history";
import { CanvasInteractionCard } from "./canvas-interaction-card";
import type { CanvasInteractionController } from "../hooks/use-canvas-interaction";

const scope = { account: "u1", projectId: "p1", conversationId: "c1", runtime: "api" as const };
let previousConfigState: ReturnType<typeof useConfigStore.getState> | null = null;

beforeEach(() => {
    previousConfigState = useConfigStore.getState();
    const channels = [
        {
            id: "ch-1",
            name: "主渠道",
            baseUrl: "",
            timeout: 60000,
            remark: "",
            enabled: true,
            models: ["video-model", "image-model"],
            modelCosts: [
                {
                    model: "video-model",
                    displayName: "视频模型",
                    capability: "video" as const,
                    capabilityConfig: {
                        version: 1,
                        video: {
                            operations: ["text_to_video", "image_to_video"],
                            defaultOperation: "text_to_video",
                            ratios: ["16:9", "9:16"],
                            defaultRatio: "16:9",
                            resolutions: ["720p", "1080p"],
                            defaultResolution: "720p",
                            duration: { selection: "enum" as const, values: [5, 10], default: 5 },
                            generateAudio: { supported: true, default: false },
                        },
                    },
                },
                {
                    model: "image-model",
                    displayName: "图片模型",
                    capability: "image" as const,
                    capabilityConfig: {
                        version: 1,
                        image: {
                            size: { parameter: "aspectRatio" as const, values: ["1:1", "16:9"], default: "1:1", allowCustom: false },
                            resolution: { supported: true, values: ["1K", "2K"], default: "1K" },
                            quality: { supported: true, values: ["standard", "high"], default: "standard" },
                            transparentBackground: { supported: false, default: false },
                            maxOutputs: 4,
                        },
                    },
                },
            ],
        },
    ];
    useConfigStore.setState({
        publicSettings: {
            auth: previousConfigState.publicSettings?.auth ?? {
                allowRegister: true,
                sms: { enabled: false },
                legal: { termsUrl: "", privacyUrl: "" },
            },
            site: previousConfigState.publicSettings?.site ?? {
                homeBanners: [],
            },
            features: {
                ...previousConfigState.publicSettings?.features,
                frontendModelsEnabled: false,
                creditsEnabled: true,
            },
            modelChannel: {
                systemPrompt: previousConfigState.publicSettings?.modelChannel?.systemPrompt ?? "",
                systemPrompts: previousConfigState.publicSettings?.modelChannel?.systemPrompts ?? {
                    image: "",
                    video: "",
                    text: "",
                    workflow: "",
                    workflowAgent: "",
                },
                ...(previousConfigState.publicSettings?.modelChannel?.displayGroupOrder
                    ? { displayGroupOrder: previousConfigState.publicSettings.modelChannel.displayGroupOrder }
                    : {}),
                channels,
            },
        },
        config: {
            ...previousConfigState.config,
            publicChannels: channels,
        },
    });
});

afterEach(() => {
    if (previousConfigState) {
        useConfigStore.setState(previousConfigState);
        previousConfigState = null;
    }
});

function card(overrides: Partial<ActionCard> = {}): ActionCard {
    return {
        intent: {
            projectId: "p1", conversationId: "c1", runtime: "api", runId: "run-1", callId: "call-1",
            tool: "generate_video", stage: "media", version: 1, digest: "digest-1", revision: 2,
            command: JSON.stringify({
                operations: [{ type: "create_node", node: { id: "draft-1", title: "洗衣粉广告" } }],
                request: { NodeID: "draft-1", Prompt: "生成一支洗衣粉广告视频", Options: { seconds: 5, size: "720p" } },
                price: { model: "video-model", amountMicrocredits: 2_000_000, version: 1, channel: "ch-1" },
            }),
            ...overrides.intent,
        },
        approval: { approvalId: "ap-1", state: "pending", expiresAt: "2030-01-01T00:00:00Z", ...overrides.approval },
        attempt: { state: "waiting", ...overrides.attempt },
    };
}

function runProjection(waiting: NonNullable<CanvasAgentWork["waiting"]>, toolEvents: CanvasApprovalRunProjection["toolEvents"], overrides: Partial<CanvasApprovalRunProjection> = {}): CanvasApprovalRunProjection {
    return {
        runId: waiting.runId, projectId: "p1", conversationId: "c1",
        waitingCall: { waitingCallId: waiting.id, runtime: "api", kind: "approval", callId: waiting.callId, tool: waiting.tool, formId: waiting.formId, formVersion: waiting.formVersion, status: "waiting" },
        toolEvents,
        ...overrides,
    };
}

function controller(work: CanvasAgentWork | undefined, actions: ActionCard[] | undefined, run?: CanvasApprovalRunProjection | null): CanvasInteractionController {
    const resolution = resolveCanvasInteraction({ scope, work, actions, run });
    return {
        account: "u1",
        scope,
        work,
        form: work?.form,
        waiting: work?.waiting,
        actions: actions || [],
        resolution,
        workLoading: false,
        actionsLoading: false,
        workError: null,
        actionsError: null,
        submitAnswers: vi.fn().mockResolvedValue(undefined),
        answerPending: false,
        answerError: null,
        acknowledge: vi.fn().mockResolvedValue(undefined),
        acknowledgePending: false,
        acknowledgeError: null,
        requote: vi.fn().mockResolvedValue(card()),
        requotePending: false,
        requoteError: null,
        submitDecision: vi.fn().mockResolvedValue(card()),
        decisionPending: false,
        decisionUnknown: false,
        recheckDecision: vi.fn().mockResolvedValue(undefined),
        enableSessionAutoPermission: vi.fn().mockResolvedValue(undefined),
        approvalBusy: false,
        reread: vi.fn().mockResolvedValue(undefined),
        resync: vi.fn().mockResolvedValue(undefined),
        readFacts: () => ({ account: "u1", projectId: "p1", conversationId: "c1", work, actions, run: run || null }),
        checkPendingDecision: () => ({ allowed: true }),
    };
}

describe("CanvasInteractionCard", () => {
    test("待回答表单提交走数据控制器，不激活审批", async () => {
        const form = { id: "f1", version: 2, state: "waiting_input", fields: [{ id: "title", label: "标题", kind: "text" }], expires: "2030-01-01T00:00:00Z" };
        const waiting = { id: "w1", runtime: "api", kind: "form", runId: "r1", callId: "c1", tool: "present_choices", formId: "f1", formVersion: 2, status: "waiting", canResume: false };
        const ctrl = controller({ version: 3, form, waiting }, []);
        const onDecide = vi.fn();
        render(<CanvasInteractionCard controller={ctrl} onDecide={onDecide} />);
        fireEvent.change(screen.getByRole("textbox"), { target: { value: "洗衣粉广告" } });
        fireEvent.click(screen.getByRole("button", { name: "提交回答" }));
        await waitFor(() => expect(ctrl.submitAnswers).toHaveBeenCalledWith({ answers: { title: "洗衣粉广告" } }));
        expect(onDecide).not.toHaveBeenCalled();
    });

    test("已回答表单仅在原等待继续阶段短暂显示回执，完成后不长期固定", () => {
        const form = { id: "f1", version: 2, state: "answered", fields: [{ id: "color", label: "颜色", kind: "single", options: ["蓝", "红"] }], answers: { color: "蓝" }, expires: "2030-01-01T00:00:00Z" };
        const waiting = { id: "w1", runtime: "api", kind: "form", runId: "r1", callId: "c1", tool: "present_choices", formId: "f1", formVersion: 2, status: "resuming", canResume: false };
        const { container, rerender } = render(<CanvasInteractionCard controller={controller({ version: 4, form, waiting: { ...waiting, status: "resuming" } }, [])} onDecide={vi.fn()} />);
        expect(container.firstChild).toBeNull();
        render(<CanvasInteractionHistory history={projectInteractionHistory(controller({ version: 4, form, waiting }, []), [])} />);
        expect(screen.getByText(/回答已保存/)).toBeTruthy();
        expect(screen.getByText(/颜色：蓝/)).toBeTruthy();
        expect(screen.queryByRole("button", { name: "提交回答" })).toBeNull();
        rerender(<CanvasInteractionCard controller={controller({ version: 4, form, waiting: { ...waiting, status: "resumed" } }, [])} onDecide={vi.fn()} />);
        expect(container.firstChild).toBeNull();
        const completed = render(<CanvasInteractionCard controller={controller({ version: 4, form }, [])} onDecide={vi.fn()} />);
        expect(completed.container.firstChild).toBeNull();
    });

    test("已完成画布审批仅以只读审批记录展示，不再渲染旧版双轨撤销按钮", () => {
        const completedCard = card({
            intent: { ...card().intent, tool: "update_node", stage: "canvas", command: JSON.stringify({ operations: [{ type: "patch_node", id: "n1", patch: { title: "新标题" } }] }) },
            approval: { approvalId: "ap-completed-inline", state: "approved", expiresAt: "2030-01-01T00:00:00Z" },
            attempt: { state: "completed" },
        });
        const fixedApi = render(<CanvasInteractionCard controller={controller({ version: 3 }, [completedCard])} onDecide={vi.fn()} />);
        expect(fixedApi.container.firstChild).toBeNull();
        const codex = { ...scope, runtime: "external" as const };
        const actions = [{ ...completedCard, intent: { ...completedCard.intent, runtime: "external" } }];
        const work = { version: 3, steps: [{ id: "x", state: "failed", title: "失败" }, { id: "y", state: "ready", title: "无人处理" }] };
        const ctrl = { ...controller(work, actions), scope: codex, resolution: resolveCanvasInteraction({ scope: codex, work, actions }) };
        const fixedExternal = render(<CanvasInteractionCard controller={ctrl} onDecide={vi.fn()} />);
        expect(fixedExternal.container.firstChild).toBeNull();
        render(<CanvasInteractionHistory history={projectInteractionHistory(ctrl, [])} />);
        fireEvent.click(screen.getByText(/审批记录/));
        expect(screen.getByText(/已批准 · 已完成/)).toBeTruthy();
        expect(screen.queryByRole("button", { name: "撤销此次画布修改" })).toBeNull();
    });

    test("仅当权威 waiting、唯一 actions 卡与可信 Run 投影全部匹配时才渲染唯一待批卡", () => {
        const pending = card();
        const waiting = { id: "w2", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false };
        const toolEvents = [{ id: "call-1", name: "generate_video", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w2", formVersion: 1 }];
        const ctrl = controller({ version: 3, waiting }, [pending], runProjection(waiting, toolEvents));
        const onDecide = vi.fn().mockResolvedValue(undefined);
        render(<CanvasInteractionCard controller={ctrl} onDecide={onDecide} />);
        // 标题、费用、默认展开的权威能力规格（5s）与实时倒计时始终可见，不出现 JSON/内部 digest。
        expect(screen.getByRole("heading", { name: "生成视频 · 洗衣粉广告" })).toBeTruthy();
        expect(screen.getByText(/费用上限：本次最多 2 积分/)).toBeTruthy();
        expect(screen.getAllByText(/5s|5 秒/).length).toBeGreaterThan(0);
        const countdown = document.querySelector("[data-approval-countdown]");
        expect(countdown).toBeTruthy();
        expect(countdown?.textContent).toMatch(/\d{2}:\d{2}/);
        expect(document.body.textContent).not.toContain("digest-1");
        fireEvent.click(screen.getByRole("button", { name: "确认并付费" }));
        expect(onDecide).toHaveBeenCalledTimes(1);
        expect(onDecide.mock.calls[0]?.[0]).toMatchObject({ kind: "pending", identity: { approvalId: "ap-1", callId: "call-1" } });
        expect(onDecide.mock.calls[0]?.[1]).toBe("approved");
    });

    test("校验不一致时显示同步/只读状态且零决定按钮，可重新同步", () => {
        const pending = card();
        const waiting = { id: "w2", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false };
        const onDecide = vi.fn();
        const ctrl = controller({ version: 3, waiting }, [pending], runProjection(waiting, []));
        render(<CanvasInteractionCard controller={ctrl} onDecide={onDecide} />);
        expect(screen.getAllByText(/正在核对 Run 工具投影/).length).toBeGreaterThan(0);
        expect(screen.queryByRole("button", { name: "确认并付费" })).toBeNull();
        expect(screen.queryByRole("button", { name: "暂不执行" })).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "重新同步" }));
        expect(ctrl.resync).toHaveBeenCalled();
        expect(onDecide).not.toHaveBeenCalled();
    });

    test("报价缺失时明确提示并禁用批准，不把未知金额显示成 0", () => {
        const broken = card({ intent: { ...card().intent, command: JSON.stringify({ operations: [{ type: "create_node", node: { id: "draft-1", title: "视频" } }], request: { NodeID: "draft-1", Prompt: "x" }, price: {} }) } });
        const waiting = { id: "w2", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false };
        const toolEvents = [{ id: "call-1", name: "generate_video", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w2", formVersion: 1 }];
        render(<CanvasInteractionCard controller={controller({ version: 3, waiting }, [broken], runProjection(waiting, toolEvents))} onDecide={vi.fn()} />);
        expect(screen.getAllByText(/报价信息不完整，无法确认付费/).length).toBeGreaterThan(0);
        expect(screen.queryByText(/本次最多 0 积分/)).toBeNull();
        expect(screen.getByRole("button", { name: "确认并付费" }).hasAttribute("disabled")).toBe(true);
    });

    test("核对原操作使用统一卡片回调，未知结果仅提供重新核对", async () => {
        const recoverCard = card({
            intent: { ...card().intent, tool: "update_node", stage: "canvas", command: JSON.stringify({ operations: [{ type: "patch_node", id: "n1", patch: { title: "新标题" } }] }) },
            approval: { approvalId: "ap-recover", state: "approved", expiresAt: "2030-01-01T00:00:00Z" },
            attempt: { state: "unconfirmed" },
        });
        const onDecide = vi.fn().mockRejectedValue(new Error("网络超时"));
        const ctrl = controller({ version: 3 }, [recoverCard]);
        const { rerender } = render(<CanvasInteractionCard controller={ctrl} onDecide={onDecide} />);
        fireEvent.click(screen.getByRole("button", { name: "核对原操作" }));
        expect(onDecide).toHaveBeenCalledTimes(1);
        expect(onDecide.mock.calls[0]?.[0]).toMatchObject({ kind: "recoverable" });
        expect(onDecide.mock.calls[0]?.[1]).toBe("observe");
        await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("网络超时"));

        const unknown = { ...ctrl, decisionUnknown: true, decisionUnknownReason: "提交结果待核对，请核对原审批状态后再决定" };
        rerender(<CanvasInteractionCard controller={unknown} onDecide={onDecide} />);
        expect(screen.queryByRole("button", { name: "核对原操作" })).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "重新核对" }));
        expect(ctrl.recheckDecision).toHaveBeenCalled();
    });

    test("空闲检查点与全部已完成步骤不占位", () => {
        const work: CanvasAgentWork = {
            version: 2,
            checkpoint: { version: 1, hash: "h", canvasRevision: 1, pendingTodos: [], unansweredForms: [], taskIds: [] },
            steps: [{ id: "s1", title: "已完成", stage: "canvas", state: "completed" }],
        };
        const { container } = render(<CanvasInteractionCard controller={controller(work, [])} onDecide={vi.fn()} />);
        expect(container.firstChild).toBeNull();
    });

    test("高危删除与付费媒体审批隐藏“本会话自动允许”；普通画布编辑经上层回调切换且报错不静默", async () => {
        // 1. 付费媒体审批隐藏“本会话自动允许”
        const mediaPending = card();
        const mediaWaiting = { id: "w-media", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false };
        const mediaTools = [{ id: "call-1", name: "generate_video", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w-media", formVersion: 1 }];
        const { unmount: unmountMedia } = render(<CanvasInteractionCard controller={controller({ version: 3, waiting: mediaWaiting }, [mediaPending], runProjection(mediaWaiting, mediaTools))} onDecide={vi.fn()} />);
        expect(screen.queryByRole("button", { name: "本会话自动允许" })).toBeNull();
        unmountMedia();

        // 2. 删除节点高危操作隐藏“本会话自动允许”
        const deletePending = card({
            intent: { ...card().intent, tool: "delete_node", stage: "canvas", command: JSON.stringify({ operations: [{ type: "delete_node", id: "n1" }] }) },
        });
        const deleteWaiting = { id: "w-del", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "delete_node", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false };
        const deleteTools = [{ id: "call-1", name: "delete_node", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w-del", formVersion: 1 }];
        const { unmount: unmountDelete } = render(<CanvasInteractionCard controller={controller({ version: 3, waiting: deleteWaiting }, [deletePending], runProjection(deleteWaiting, deleteTools))} onDecide={vi.fn()} />);
        expect(screen.queryByRole("button", { name: "本会话自动允许" })).toBeNull();
        unmountDelete();

        // 3. 普通画布修改提供“本会话自动允许”，经 controller 回调执行且失败显式展示 alert 不静默
        const editPending = card({
            intent: { ...card().intent, tool: "update_node", stage: "canvas", command: JSON.stringify({ operations: [{ type: "patch_node", id: "n1", patch: { title: "新标题" } }] }) },
        });
        const editWaiting = { id: "w-edit", runtime: "api", kind: "approval", runId: "run-1", callId: "call-1", tool: "update_node", formId: "ap-1", formVersion: 1, status: "waiting", canResume: false };
        const editTools = [{ id: "call-1", name: "update_node", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w-edit", formVersion: 1 }];
        const ctrl = controller({ version: 3, waiting: editWaiting }, [editPending], runProjection(editWaiting, editTools));
        ctrl.enableSessionAutoPermission = vi.fn().mockRejectedValueOnce(new Error("权限升级接口 500"));
        const onDecide = vi.fn().mockResolvedValue(undefined);
        render(<CanvasInteractionCard controller={ctrl} onDecide={onDecide} />);
        fireEvent.click(screen.getByRole("button", { name: "本会话自动允许" }));
        await waitFor(() => expect(onDecide).toHaveBeenCalledTimes(1));
        await waitFor(() => expect(ctrl.enableSessionAutoPermission).toHaveBeenCalledTimes(1));
        await waitFor(() => expect(screen.getByRole("alert").textContent).toContain("权限升级接口 500"));
    });

    test("表单跳过/回答回执与已完成审批回执按原工具调用归位内联，不再倒挂在对话最底部", () => {
        const skippedForm = { id: "f-skip", version: 1, state: "rejected", fields: [{ id: "kind", label: "内容类型", kind: "single" }], expires: "2030-01-01T00:00:00Z" };
        const approvedVideo = card({
            intent: { ...card().intent, runId: "run-1", callId: "call-video", tool: "generate_video", stage: "media" },
            approval: { approvalId: "ap-video", state: "approved", expiresAt: "2030-01-01T00:00:00Z" },
            attempt: { state: "completed" },
        });
        const messages = [{
            id: "msg-1",
            role: "assistant" as const,
            text: "任务已提交，正在生成。",
            runId: "run-1",
            toolEvents: [
                { id: "call-form", name: "present_choices", status: "completed" as const, outcome: "answered" as const, formId: "f-skip" },
                // 终态工具事件未重复带 approvalId 时，仍应按唯一 callId + tool 归位
                { id: "call-video", name: "generate_video", status: "completed" as const, outcome: "submitted" as const },
            ],
        }];
        const ctrl = controller({ version: 5, form: skippedForm }, [approvedVideo]);
        const history = projectInteractionHistory(ctrl, messages);

        expect(history.answerHost).toEqual({ messageId: "msg-1", callId: "call-form" });
        expect(history.receipts[0]?.messageId).toBe("msg-1");

        // 底部兜底区域应彻底为空，不再倒挂在最终回答之下
        const tail = render(<CanvasInteractionHistory history={history} />);
        expect(tail.container.firstChild).toBeNull();

        // 在各自原工具行内联渲染
        const formInline = render(<CanvasInteractionHistory history={history} messageId="msg-1" event={messages[0]!.toolEvents![0]} />);
        expect(formInline.getByText("已跳过问题")).toBeTruthy();

        const approvalInline = render(<CanvasInteractionHistory history={history} messageId="msg-1" event={messages[0]!.toolEvents![1]} />);
        expect(approvalInline.getByText(/已批准 · 已完成/)).toBeTruthy();
    });

    test("调参重报价按权威能力目录更新视频清晰度与图片质量，原本为空时保持不传", async () => {
        const waiting = { id: "w-rq", runtime: "api", kind: "approval" as const, runId: "run-1", callId: "call-1", tool: "generate_video", formId: "ap-1", formVersion: 1, status: "waiting" as const, canResume: false };
        const toolEvents = [{ id: "call-1", name: "generate_video", status: "pending" as const, pendingCode: "waiting_approval" as const, approvalId: "ap-1", waitingCallId: "w-rq", formVersion: 1 }];

        // 1. 视频审批卡原本有 vquality=1080p，通过共享 ContractVideoSettingsPanel 切换为 720p 并重报价
        const videoWithQuality = card({
            intent: {
                ...card().intent,
                command: JSON.stringify({
                    operations: [{ type: "create_node", node: { id: "draft-1", title: "广告" } }],
                    args: { prompt: "生成视频", vquality: "1080p", size: "16:9" },
                    request: { NodeID: "draft-1", Prompt: "生成视频", Options: { seconds: 5, size: "16:9", vquality: "1080p" } },
                    price: { model: "video-model", amountMicrocredits: 2_000_000, version: 1, channel: "ch-1" },
                }),
            },
        });
        const ctrl1 = controller({ version: 3, waiting }, [videoWithQuality], runProjection(waiting, toolEvents));
        const { unmount: unmount1 } = render(<CanvasInteractionCard controller={ctrl1} onDecide={vi.fn()} />);
        // 调参区默认展开，且严禁向用户透出内部路由标识字段
        expect(screen.queryByText("高级模型标识")).toBeNull();
        expect(screen.queryByText("逻辑模型")).toBeNull();
        expect(screen.queryByText("模型 key")).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "720p" }));
        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));
        await waitFor(() => expect(ctrl1.requote).toHaveBeenCalledTimes(1));
        expect((ctrl1.requote as ReturnType<typeof vi.fn>).mock.calls[0]?.[0]?.args?.vquality).toBe("720p");
        unmount1();

        // 2. 视频审批卡原本无 vquality，未改动直接提交 -> args 不携带 vquality 键
        const videoWithoutQuality = card({
            intent: {
                ...card().intent,
                command: JSON.stringify({
                    operations: [{ type: "create_node", node: { id: "draft-1", title: "广告" } }],
                    args: { prompt: "生成视频" },
                    request: { NodeID: "draft-1", Prompt: "生成视频", Options: { seconds: 5 } },
                    price: { model: "video-model", amountMicrocredits: 2_000_000, version: 1, channel: "ch-1" },
                }),
            },
        });
        const ctrl2 = controller({ version: 3, waiting }, [videoWithoutQuality], runProjection(waiting, toolEvents));
        const { unmount: unmount2 } = render(<CanvasInteractionCard controller={ctrl2} onDecide={vi.fn()} />);
        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));
        await waitFor(() => expect(ctrl2.requote).toHaveBeenCalledTimes(1));
        expect("vquality" in ((ctrl2.requote as ReturnType<typeof vi.fn>).mock.calls[0]?.[0]?.args || {})).toBe(false);
        unmount2();

        // 3. 图片审批卡原本有 quality=high，按能力合同切为 standard 后提交；原本为空时不传
        const imgWaiting = { ...waiting, tool: "generate_image" };
        const imgTools = [{ ...toolEvents[0]!, name: "generate_image" }];
        const imageWithQuality = card({
            intent: {
                ...card().intent,
                tool: "generate_image",
                command: JSON.stringify({
                    operations: [{ type: "create_node", node: { id: "draft-img", title: "海报" } }],
                    args: { prompt: "生成海报", quality: "high" },
                    request: { NodeID: "draft-img", Prompt: "生成海报", Options: { quality: "high", count: 1 } },
                    price: { model: "image-model", amountMicrocredits: 1_000_000, version: 1, channel: "ch-1" },
                }),
            },
        });
        const ctrl3 = controller({ version: 3, waiting: imgWaiting }, [imageWithQuality], runProjection(imgWaiting, imgTools));
        const { unmount: unmount3 } = render(<CanvasInteractionCard controller={ctrl3} onDecide={vi.fn()} />);
        fireEvent.click(screen.getByRole("button", { name: /标准|standard/i }));
        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));
        await waitFor(() => expect(ctrl3.requote).toHaveBeenCalledTimes(1));
        expect((ctrl3.requote as ReturnType<typeof vi.fn>).mock.calls[0]?.[0]?.args?.quality).toBe("standard");
        unmount3();

        const imageWithoutQuality = card({
            intent: {
                ...card().intent,
                tool: "generate_image",
                command: JSON.stringify({
                    operations: [{ type: "create_node", node: { id: "draft-img", title: "海报" } }],
                    args: { prompt: "生成海报" },
                    request: { NodeID: "draft-img", Prompt: "生成海报", Options: { count: 1 } },
                    price: { model: "image-model", amountMicrocredits: 1_000_000, version: 1, channel: "ch-1" },
                }),
            },
        });
        const ctrl4 = controller({ version: 3, waiting: imgWaiting }, [imageWithoutQuality], runProjection(imgWaiting, imgTools));
        render(<CanvasInteractionCard controller={ctrl4} onDecide={vi.fn()} />);
        fireEvent.click(screen.getByRole("button", { name: "更新报价并重新确认" }));
        await waitFor(() => expect(ctrl4.requote).toHaveBeenCalledTimes(1));
        expect("quality" in ((ctrl4.requote as ReturnType<typeof vi.fn>).mock.calls[0]?.[0]?.args || {})).toBe(false);
    });
});
