import { useState } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Dropdown, InputNumber, Modal, Tooltip } from "antd";
import { ChevronDown, Eye, ShieldCheck, Zap } from "lucide-react";
import {
    DEFAULT_CANVAS_AGENT_MAX_CREDITS,
    DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS,
    MAX_CANVAS_AGENT_CREDITS,
} from "@/features/canvas/lib/canvas-agent-config";
import {
    getAgentPermission,
    updateAgentPermission,
    type CanvasAgentPermissionMode,
} from "@/features/canvas/services/api/agent-control";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { formatCredits } from "@/shared/lib/credit-ledger";
import { useUserStore } from "@/shared/stores/use-user-store";
import { useThemeStore } from "@/shared/stores/use-theme-store";

const PERMISSION_MODES: {
    value: CanvasAgentPermissionMode;
    label: string;
    description: string;
    icon: typeof Eye;
    pillClass: string;
    iconClass: string;
}[] = [
    {
        value: "read_only",
        label: "只读",
        description: "仅分析与讨论，禁止修改画布和生成",
        icon: Eye,
        pillClass: "bg-amber-500/12 text-amber-800 dark:bg-amber-400/15 dark:text-amber-300",
        iconClass: "text-amber-700 dark:text-amber-400",
    },
    {
        value: "request_approval",
        label: "审批",
        description: "画布修改与每次收费生成都先展示报价并等待确认",
        icon: ShieldCheck,
        pillClass: "bg-blue-500/12 text-blue-800 dark:bg-blue-400/15 dark:text-blue-300",
        iconClass: "text-blue-600 dark:text-blue-400",
    },
    {
        value: "auto",
        label: "自动",
        description: "画布修改自动执行；收费生成在已设置的每轮积分与可选任务/视频上限内自动授权，超限回到审批",
        icon: Zap,
        pillClass: "bg-emerald-500/12 text-emerald-800 dark:bg-emerald-400/15 dark:text-emerald-300",
        iconClass: "text-emerald-600 dark:text-emerald-400",
    },
];

const MAX_POSITIVE_LIMIT = 9999;
const MIN_CREDITS_LIMIT = 1;

function normalizeCredits(value: number | null | undefined) {
    if (typeof value !== "number" || !Number.isFinite(value) || value <= 0) return DEFAULT_CANVAS_AGENT_MAX_CREDITS;
    return Math.min(MAX_CANVAS_AGENT_CREDITS, Math.max(MIN_CREDITS_LIMIT, value));
}

function normalizeLimit(value: number | null | undefined) {
    if (typeof value !== "number" || !Number.isFinite(value)) return 0;
    return Math.min(MAX_POSITIVE_LIMIT, Math.max(0, Math.floor(value)));
}

function confirmedBudgetSummary(creditsMicrocredits: number, tasks: number, videoSeconds: number) {
    const effectiveCredits = creditsMicrocredits > 0 ? creditsMicrocredits : DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS;
    const parts: string[] = [`≤ ${formatCredits(effectiveCredits)} 积分/轮`];
    if (tasks > 0) parts.push(`任务 ≤ ${tasks}`);
    if (videoSeconds > 0) parts.push(`视频 ≤ ${videoSeconds} 秒`);
    return parts.join(" · ");
}

const DRAFT_PERMISSION_HINT = "添加内容创建画布后可修改权限";

/** 会话执行权限胶囊：三档模式 + 会话每轮预算上限（积分必填 > 0，任务数/视频秒数 0 表示不限制）。 */
export function CanvasPermissionControl({
    projectId,
    conversationId,
    isDraftProject = false,
}: {
    projectId: string;
    conversationId: string;
    isDraftProject?: boolean;
}) {
    const account = useUserStore((state) => state.user?.id);
    const [budgetOpen, setBudgetOpen] = useState(false);
    const [budgetInput, setBudgetInput] = useState<number | null>(DEFAULT_CANVAS_AGENT_MAX_CREDITS);
    const [taskInput, setTaskInput] = useState<number | null>(0);
    const [videoSecondsInput, setVideoSecondsInput] = useState<number | null>(0);
    const client = useQueryClient();
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const queryKey = ["canvas-permission", account, projectId, conversationId];
    const permission = useQuery({
        queryKey,
        enabled: Boolean(account && conversationId && projectId && !isDraftProject),
        queryFn: ({ signal }) => getAgentPermission(projectId, conversationId, signal),
    });
    const changePermission = useMutation({
        mutationFn: (input: {
            mode: CanvasAgentPermissionMode;
            maxCreditsMicrocredits: number;
            maxGenerationTasks: number;
            maxVideoSeconds: number;
        }) => {
            if (isDraftProject) throw new Error(DRAFT_PERMISSION_HINT);
            if (!permission.data || !account || account !== useUserStore.getState().user?.id) throw new Error("请刷新权限");
            return updateAgentPermission({ projectId, conversationId, version: permission.data.version, ...input });
        },
        onSettled: () => Promise.all([
            client.invalidateQueries({ queryKey }),
            client.invalidateQueries({ queryKey: ["canvas-actions", account, projectId, conversationId] }),
        ]),
    });
    if (!account) return null;
    const current = PERMISSION_MODES.find((item) => item.value === permission.data?.mode) || PERMISSION_MODES[1];
    const Icon = current.icon;
    if (isDraftProject) {
        return (
            <Tooltip title={DRAFT_PERMISSION_HINT}>
                <span className="inline-flex">
                    <button
                        type="button"
                        className={`inline-flex !h-7 shrink-0 cursor-not-allowed items-center gap-1 rounded-lg !border-0 !px-2 text-xs font-medium opacity-60 ${current.pillClass}`}
                        style={{ color: theme.node.text }}
                        disabled
                        aria-label={`执行权限：${current.label}，${DRAFT_PERMISSION_HINT}`}
                        title={DRAFT_PERMISSION_HINT}
                    >
                        <Icon className={`size-3.5 shrink-0 ${current.iconClass}`} aria-hidden="true" />
                        <span className="@max-[340px]:hidden">{current.label}</span>
                        <ChevronDown className="size-3 shrink-0 opacity-50" aria-hidden="true" />
                    </button>
                </span>
            </Tooltip>
        );
    }
    const confirmedBudget = permission.data?.maxCreditsMicrocredits ?? DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS;
    const confirmedTasks = permission.data?.maxGenerationTasks ?? 0;
    const confirmedVideoSeconds = permission.data?.maxVideoSeconds ?? 0;
    const budgetSummary = confirmedBudgetSummary(confirmedBudget, confirmedTasks, confirmedVideoSeconds);
    const error = changePermission.error || permission.error;
    const items = [
        ...PERMISSION_MODES.map((mode) => ({
            key: mode.value,
            label: (
                <div className="min-w-[240px] py-0.5">
                    <div className="flex items-center justify-between gap-2 text-xs font-medium">
                        <span>{mode.label}</span>
                        {mode.value === "auto" ? (
                            <span className="text-[11px] font-normal opacity-55">{budgetSummary}</span>
                        ) : null}
                    </div>
                    <div className="text-[11px] opacity-60">{mode.description}</div>
                </div>
            ),
        })),
        { type: "divider" as const },
        {
            key: "set-budget",
            label: (
                <div className="min-w-[240px] py-0.5 text-xs">
                    <div className="font-medium">设置会话预算</div>
                    <div className="text-[11px] opacity-60">
                        {`当前 ${budgetSummary}（任务/视频 0 表示不限制）`}
                    </div>
                </div>
            ),
        },
    ];
    const openBudgetModal = () => {
        // 打开弹窗时重置旧变更错误，防止上一次模式切换或保存失败的报错残留在新弹窗中。
        changePermission.reset();
        setBudgetInput(confirmedBudget > 0 ? Number(formatCredits(confirmedBudget)) : DEFAULT_CANVAS_AGENT_MAX_CREDITS);
        setTaskInput(confirmedTasks);
        setVideoSecondsInput(confirmedVideoSeconds);
        setBudgetOpen(true);
    };
    const saveBudget = () => {
        if (!permission.data) return;
        const credits = normalizeCredits(budgetInput);
        const tasks = normalizeLimit(taskInput);
        const videoSeconds = normalizeLimit(videoSecondsInput);
        setBudgetInput(credits);
        setTaskInput(tasks);
        setVideoSecondsInput(videoSeconds);
        changePermission.mutate(
            {
                mode: current.value,
                maxCreditsMicrocredits: Math.round(credits * 1_000_000),
                maxGenerationTasks: tasks,
                maxVideoSeconds: videoSeconds,
            },
            { onSuccess: () => setBudgetOpen(false) },
        );
    };
    return (
        <>
            <Dropdown
                trigger={["click"]}
                placement="topLeft"
                menu={{
                    selectedKeys: [current.value],
                    selectable: true,
                    items,
                    onClick: ({ key }) => {
                        if (key === "set-budget") {
                            openBudgetModal();
                            return;
                        }
                        const nextMode = key as CanvasAgentPermissionMode;
                        if (nextMode !== current.value) {
                            const nextCredits = nextMode === "read_only"
                                ? confirmedBudget
                                : (confirmedBudget > 0 ? confirmedBudget : DEFAULT_CANVAS_AGENT_SESSION_CREDITS_MICROCREDITS);
                            changePermission.mutate({
                                mode: nextMode,
                                maxCreditsMicrocredits: nextCredits,
                                maxGenerationTasks: confirmedTasks,
                                maxVideoSeconds: confirmedVideoSeconds,
                            });
                        }
                    },
                }}
            >
                <button
                    type="button"
                    className={`inline-flex !h-7 shrink-0 cursor-pointer items-center gap-1 rounded-lg !border-0 !px-2 text-xs font-medium disabled:cursor-not-allowed disabled:opacity-60 ${error ? "bg-red-500/12 text-red-600 dark:bg-red-500/15 dark:text-red-400" : current.pillClass}`}
                    style={error ? undefined : { color: theme.node.text }}
                    disabled={!permission.data || changePermission.isPending}
                    aria-label={`执行权限：${current.label}，点击切换`}
                    title={error ? "权限未更新，请刷新核对" : `执行权限：${current.label}，点击切换`}
                >
                    <Icon className={`size-3.5 shrink-0 ${error ? "text-red-600 dark:text-red-400" : current.iconClass}`} aria-hidden="true" />
                    <span className="@max-[340px]:hidden">{current.label}</span>
                    <ChevronDown className="size-3 shrink-0 opacity-50" aria-hidden="true" />
                </button>
            </Dropdown>
            <Modal
                open={budgetOpen}
                title="设置会话预算"
                centered
                width={440}
                okText="保存预算"
                cancelText="取消"
                confirmLoading={changePermission.isPending}
                onCancel={() => setBudgetOpen(false)}
                onOk={saveBudget}
            >
                <div className="pt-1">
                    <p className="mb-2 text-xs leading-5 opacity-60">
                        自动模式与外部会话生效：本轮积分上限必填且大于 0；生成任务数与视频秒数设为 0 表示不限制。
                    </p>
                    <div className="divide-y" style={{ borderColor: theme.node.stroke }}>
                        <div className="flex items-center justify-between gap-4 py-2.5">
                            <div>
                                <div className="text-sm font-medium">本轮积分上限</div>
                                <div className="mt-0.5 text-xs opacity-55">单轮最多消耗积分（默认 200）</div>
                            </div>
                            <InputNumber
                                className="!w-28"
                                min={MIN_CREDITS_LIMIT}
                                max={MAX_CANVAS_AGENT_CREDITS}
                                step={1}
                                value={budgetInput}
                                onChange={(value) => setBudgetInput(typeof value === "number" ? value : null)}
                                onBlur={() => setBudgetInput((currentValue) => normalizeCredits(currentValue))}
                            />
                        </div>
                        <div className="flex items-center justify-between gap-4 py-2.5" style={{ borderColor: theme.node.stroke }}>
                            <div>
                                <div className="text-sm font-medium">最大生成任务数</div>
                                <div className="mt-0.5 text-xs opacity-55">0 表示不限制</div>
                            </div>
                            <InputNumber
                                className="!w-28"
                                min={0}
                                max={MAX_POSITIVE_LIMIT}
                                precision={0}
                                value={taskInput}
                                onChange={(value) => setTaskInput(typeof value === "number" ? value : null)}
                                onBlur={() => setTaskInput((currentValue) => normalizeLimit(currentValue))}
                            />
                        </div>
                        <div className="flex items-center justify-between gap-4 py-2.5" style={{ borderColor: theme.node.stroke }}>
                            <div>
                                <div className="text-sm font-medium">最大视频秒数</div>
                                <div className="mt-0.5 text-xs opacity-55">0 表示不限制</div>
                            </div>
                            <InputNumber
                                className="!w-28"
                                min={0}
                                max={MAX_POSITIVE_LIMIT}
                                precision={0}
                                value={videoSecondsInput}
                                onChange={(value) => setVideoSecondsInput(typeof value === "number" ? value : null)}
                                onBlur={() => setVideoSecondsInput((currentValue) => normalizeLimit(currentValue))}
                            />
                        </div>
                    </div>
                    {changePermission.error ? (
                        <div role="alert" className="mt-2 text-xs text-red-500">预算保存失败，请刷新权限后重试</div>
                    ) : null}
                </div>
            </Modal>
        </>
    );
}
