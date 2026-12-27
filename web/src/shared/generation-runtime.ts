import { assign, createActor, setup } from "xstate";

import { classifyGenerationRuntimeStatus, type GenerationRuntimeStatus } from "@/shared/lib/generation-task-status";
import { getActiveUserScope } from "@/shared/lib/user-scope";
import type { AssetStatePort, CanvasStatePort } from "@/shared/types/state-ports";

/**
 * 唯一生成任务运行时（shared 层，禁止 import 任何 feature 或任务 API）：
 * - 使用 xstate v5 状态机定义 loading / success / error / stopped 四态；
 * - 所有画布/工作台生成执行器通过端口注入（CanvasStatePort / AssetStatePort + 任务轮询端口）接入；
 * - 版本登记：每次 begin/rotate 递增版本，旧轮询结果因版本过期被丢弃；
 * - 落盘 ACK：只有当前版本且通过 `ack()` 完成副作用落盘后才锁定 success，之后错误结果不再降级；
 * - 取消：stop/cancel 中止当前轮询控制器并递增版本，旧请求返回不会覆盖新状态；
 * - 幂等：同一 effectKey 的落盘副作用只执行一次。
 */
type GenerationRuntimeEntry = {
    key: string;
    taskId?: string;
    status: GenerationRuntimeStatus;
    version: number;
    error?: string;
    updatedAt?: string;
    /** 已通过 ACK 落盘锁定成功。 */
    acked?: boolean;
};

type GenerationRuntimePorts = {
    canvas?: CanvasStatePort;
    asset?: AssetStatePort;
};

type GenerationRuntimeSettleInput = {
    status?: string;
    taskId?: string;
    error?: string;
};

/** 任务轮询能力端口：由画布/工作台注入各自的任务 API，运行时只负责状态机与版本/取消/ACK。 */
export type GenerationTaskPollPort<TRequest, TResult> = {
    poll(request: TRequest, signal: AbortSignal): Promise<TResult>;
    status?(result: TResult): string | undefined;
};

type GenerationRuntimePollResult<TResult> = {
    status: GenerationRuntimeStatus | "discarded";
    result?: TResult;
    error?: string;
};

type GenerationRuntimeRun = {
    entry: GenerationRuntimeEntry;
    controller: AbortController;
};

type GenerationRuntimeCompleteInput<TResult> = {
    key: string;
    version: number;
    taskId?: string;
    result: TResult;
    status?: (result: TResult) => string | undefined;
    /** 终态落盘/节点写入副作用；只有当前版本会执行，成功时经 ACK 幂等锁定。 */
    apply?: (result: TResult, entry: GenerationRuntimeEntry, signal?: AbortSignal) => Promise<void> | void;
    /** 幂等键：同一 effectKey 的落盘副作用只执行一次。 */
    effectKey?: string;
    /** 当前轮询/提交运行关联的取消信号。 */
    signal?: AbortSignal;
};

type RuntimeContext = {
    key: string;
    taskId?: string;
    version: number;
    error?: string;
    updatedAt?: string;
    acked: boolean;
};

type RuntimeEvent =
    | { type: "BEGIN"; version: number; taskId?: string; updatedAt: string }
    | { type: "BIND"; version: number; taskId: string; updatedAt: string }
    | { type: "SUCCESS"; version: number; taskId?: string; updatedAt: string; acked?: boolean }
    | { type: "ACK"; version: number; taskId?: string; updatedAt: string }
    | { type: "ERROR"; version: number; taskId?: string; error?: string; updatedAt: string }
    | { type: "STOP"; version: number; updatedAt: string };

const generationMachine = setup({
    types: {
        context: {} as RuntimeContext,
        events: {} as RuntimeEvent,
        input: {} as RuntimeContext,
    },
    guards: {
        /** 只有当前版本的事件才能推进状态机，过期版本（旧轮询/旧任务）一律丢弃。 */
        isCurrentVersion: ({ context, event }) => event.version === context.version,
        /** 停止会主动递增版本以废弃在途轮询，因此接受当前版本或紧邻的下一版本。 */
        isStopVersion: ({ context, event }) => event.version === context.version || event.version === context.version + 1,
    },
    actions: {
        beginLoading: assign(({ event }) => ({
            version: event.type === "BEGIN" ? event.version : 0,
            taskId: event.type === "BEGIN" ? event.taskId : undefined,
            error: undefined,
            updatedAt: event.updatedAt,
            acked: false,
        })),
        bindTaskId: assign(({ event }) => ({
            version: event.version,
            taskId: event.type === "BIND" ? event.taskId : undefined,
            updatedAt: event.updatedAt,
        })),
        markSuccess: assign(({ event }) => ({
            version: event.version,
            ...(event.type === "SUCCESS" || event.type === "ACK" ? { taskId: event.taskId } : {}),
            error: undefined,
            updatedAt: event.updatedAt,
            acked: event.type === "ACK" || (event.type === "SUCCESS" && event.acked === true),
        })),
        markError: assign(({ event }) => ({
            version: event.version,
            ...(event.type === "ERROR" ? { taskId: event.taskId } : {}),
            error: event.type === "ERROR" ? event.error : undefined,
            updatedAt: event.updatedAt,
            acked: false,
        })),
        markStopped: assign(({ event }) => ({
            version: event.version,
            updatedAt: event.updatedAt,
            error: undefined,
            acked: false,
        })),
    },
}).createMachine({
    id: "generation-runtime",
    initial: "loading",
    context: ({ input }) => ({ ...input }),
    states: {
        loading: {
            on: {
                BEGIN: { target: "loading", actions: "beginLoading" },
                BIND: { target: "loading", guard: "isCurrentVersion", actions: "bindTaskId" },
                SUCCESS: { target: "success", guard: "isCurrentVersion", actions: "markSuccess" },
                ACK: { target: "success", guard: "isCurrentVersion", actions: "markSuccess" },
                ERROR: { target: "error", guard: "isCurrentVersion", actions: "markError" },
                STOP: { target: "stopped", guard: "isStopVersion", actions: "markStopped" },
            },
        },
        success: {
            on: {
                // 已 ACK 落盘成功后，后续错误/停止结果不得把节点降级；
                // 仅允许显式开始新一轮生成（BEGIN）重新进入 loading。
                BEGIN: { target: "loading", actions: "beginLoading" },
                ACK: { target: "success", guard: "isCurrentVersion", actions: "markSuccess" },
                SUCCESS: { target: "success", guard: "isCurrentVersion", actions: "markSuccess" },
            },
        },
        error: {
            on: {
                BEGIN: { target: "loading", actions: "beginLoading" },
                SUCCESS: { target: "success", guard: "isCurrentVersion", actions: "markSuccess" },
                ACK: { target: "success", guard: "isCurrentVersion", actions: "markSuccess" },
                ERROR: { target: "error", guard: "isCurrentVersion", actions: "markError" },
                STOP: { target: "stopped", guard: "isStopVersion", actions: "markStopped" },
            },
        },
        stopped: {
            on: {
                BEGIN: { target: "loading", actions: "beginLoading" },
                STOP: { target: "stopped", guard: "isStopVersion", actions: "markStopped" },
            },
        },
    },
});

type EntryActor = ReturnType<typeof createActor<typeof generationMachine>>;

export type GenerationRuntimeRegistry = ReturnType<typeof createGenerationRuntime>;

type GenerationRuntimePollInput<TRequest, TResult> = {
    key: string;
    taskId: string;
    request: TRequest;
    taskPort: GenerationTaskPollPort<TRequest, TResult>;
    signal?: AbortSignal;
    /** 任务终态后的落盘副作用（节点/素材写入）；只有当前版本才会执行，成功后自动 ACK 锁定。 */
    onResult?: (result: TResult, entry: GenerationRuntimeEntry, signal: AbortSignal) => Promise<void> | void;
    /** 幂等键：同一 effectKey 的落盘只执行一次。 */
    effectKey?: string;
};

export function createGenerationRuntime(
    input: { ports?: GenerationRuntimePorts; entries?: GenerationRuntimeEntry[]; now?: () => string } = {},
) {
    const ports = input.ports ?? {};
    const now = input.now ?? (() => new Date().toISOString());
    const actors = new Map<string, EntryActor>();
    const runControllers = new Map<string, AbortController>();
    const pollControllers = new Map<string, AbortController>();
    const appliedEffects = new Set<string>();

    function createEntryActor(entry: GenerationRuntimeEntry): EntryActor {
        const actor = createActor(generationMachine, {
            input: {
                key: entry.key,
                taskId: entry.taskId,
                version: entry.version,
                error: entry.error,
                updatedAt: entry.updatedAt,
                acked: entry.acked === true,
            },
        });
        actor.start();
        if (entry.status === "success") actor.send({ type: "ACK", version: entry.version, taskId: entry.taskId, updatedAt: now() });
        else if (entry.status === "error") actor.send({ type: "ERROR", version: entry.version, taskId: entry.taskId, error: entry.error, updatedAt: now() });
        else if (entry.status === "stopped") actor.send({ type: "STOP", version: entry.version, updatedAt: now() });
        return actor;
    }

    function spawn(key: string, entry: GenerationRuntimeEntry) {
        const previous = actors.get(key);
        if (previous) previous.stop();
        const actor = createEntryActor(entry);
        actors.set(key, actor);
        return actor;
    }

    for (const entry of input.entries ?? []) spawn(entry.key, { ...entry });

    function read(actor: EntryActor): GenerationRuntimeEntry {
        const snapshot = actor.getSnapshot();
        return {
            key: snapshot.context.key,
            taskId: snapshot.context.taskId,
            status: snapshot.value as GenerationRuntimeStatus,
            version: snapshot.context.version,
            ...(snapshot.context.error !== undefined ? { error: snapshot.context.error } : {}),
            updatedAt: snapshot.context.updatedAt,
            acked: snapshot.context.acked,
        };
    }

    function get(key: string) {
        const actor = actors.get(key);
        return actor ? read(actor) : undefined;
    }

    function begin(key: string, taskId?: string): GenerationRuntimeEntry {
        const previous = get(key);
        const nextVersion = (previous?.version ?? 0) + 1;
        const nextTaskId = taskId ?? previous?.taskId;
        if (!previous) {
            const actor = spawn(key, { key, taskId: nextTaskId, status: "loading", version: nextVersion, updatedAt: now(), acked: false });
            return read(actor);
        }
        const actor = actors.get(key)!;
        actor.send({ type: "BEGIN", version: nextVersion, taskId: nextTaskId, updatedAt: now() });
        return read(actor);
    }

    function rotate(key: string) {
        const previous = get(key);
        return begin(key, previous?.taskId);
    }

    /**
     * 轮询入口使用：同一任务仍在 loading 时复用当前版本，避免重复轮询递增版本误丢结果；
     * 任务 ID 变化或上一轮已终态时重新 begin，自动淘汰旧版本。
     */
    function track(key: string, taskId: string): GenerationRuntimeEntry {
        const previous = get(key);
        if (previous && previous.taskId === taskId && previous.status === "loading") return previous;
        return begin(key, taskId);
    }

    /** 提交任务返回真实任务 ID 后绑定到当前版本（不递增版本，后续轮询复用同一轮生成）。 */
    function bindTaskId(key: string, version: number, taskId: string) {
        const actor = actors.get(key);
        const entry = get(key);
        if (!actor || !entry || entry.version !== version || entry.status !== "loading") return false;
        actor.send({ type: "BIND", version, taskId, updatedAt: now() });
        return true;
    }

    /** 开启一次任务提交运行并返回运行时托管的取消控制器（版本/取消均由运行时维护）。 */
    function beginRun(key: string, taskId?: string): GenerationRuntimeRun {
        const entry = begin(key, taskId);
        const previous = runControllers.get(key);
        if (previous) previous.abort();
        const controller = new AbortController();
        runControllers.set(key, controller);
        return { entry, controller };
    }

    function isCurrent(key: string, version: number) {
        return get(key)?.version === version;
    }

    function settle(key: string, version: number, outcome: GenerationRuntimeSettleInput): GenerationRuntimeEntry | undefined {
        const actor = actors.get(key);
        const entry = get(key);
        // 过期版本的结果一律丢弃，防止旧轮询写回新任务。
        if (!actor || !entry || entry.version !== version) return undefined;
        const status = outcome.status ? classifyGenerationRuntimeStatus(outcome.status) : "success";
        const updatedAt = now();
        if (status === "success") actor.send({ type: "SUCCESS", version, taskId: outcome.taskId ?? entry.taskId, updatedAt });
        else if (status === "stopped") actor.send({ type: "STOP", version, updatedAt });
        else if (status === "error") actor.send({ type: "ERROR", version, taskId: outcome.taskId ?? entry.taskId, error: outcome.error ?? entry.error, updatedAt });
        else return entry;
        return get(key);
    }

    /** 生成结果已通过 durable ACK 落盘：只有当前版本可锁定成功，重复 ACK 幂等返回 true。 */
    function commit(key: string, version: number, taskId?: string) {
        const entry = get(key);
        if (!entry || entry.version !== version) return false;
        if (entry.status === "success" && entry.acked) return true;
        actors.get(key)!.send({ type: "ACK", version, taskId: taskId ?? entry.taskId, updatedAt: now() });
        return get(key)?.status === "success";
    }

    /**
     * 幂等落盘 ACK：先执行落盘副作用再锁定 success；
     * 同一 effectKey 重复确认直接返回成功且不再执行副作用，避免重复写节点/素材。
     */
    async function ack(
        key: string,
        version: number,
        taskId: string | undefined,
        effect: () => Promise<void> | void,
        effectKey?: string,
    ): Promise<boolean> {
        const entry = get(key);
        if (!entry || entry.version !== version) return false;
        if (entry.status === "success" && entry.acked) return true;
        const scopedEffectKey = effectKey ? `${getActiveUserScope()}:${effectKey}` : undefined;
        if (scopedEffectKey && appliedEffects.has(scopedEffectKey)) return commit(key, version, taskId);
        await effect();
        if (scopedEffectKey) appliedEffects.add(scopedEffectKey);
        return commit(key, version, taskId);
    }

    function abortControllers(key: string) {
        runControllers.get(key)?.abort();
        runControllers.delete(key);
        pollControllers.get(key)?.abort();
        pollControllers.delete(key);
    }

    function stop(key: string) {
        const previous = get(key);
        if (!previous) return undefined;
        abortControllers(key);
        const actor = actors.get(key)!;
        actor.send({ type: "STOP", version: previous.version + 1, updatedAt: now() });
        return get(key);
    }

    function cancel(key: string) {
        return stop(key);
    }

    function isPolling(key: string) {
        return pollControllers.has(key);
    }

    /**
     * 运行时托管轮询占位：同一 key 已有在途轮询时返回 null，避免页面各自维护去重 Set。
     * 控制器由停止/取消统一中止；调用方必须在 finally 中 releasePoll。
     */
    function claimPoll(key: string, signal?: AbortSignal): AbortController | null {
        if (pollControllers.has(key)) return null;
        const controller = new AbortController();
        pollControllers.set(key, controller);
        if (signal) {
            if (signal.aborted) {
                if (pollControllers.get(key) === controller) pollControllers.delete(key);
                controller.abort(signal.reason);
                return controller;
            }
            signal.addEventListener("abort", () => controller.abort(signal.reason), { once: true });
        }
        return controller;
    }

    function releasePoll(key: string, controller: AbortController) {
        if (pollControllers.get(key) === controller) pollControllers.delete(key);
    }

    function settleTaskId(taskId: string, outcome: GenerationRuntimeSettleInput) {
        for (const actor of actors.values()) {
            const entry = read(actor);
            if (entry.taskId !== taskId) continue;
            return settle(entry.key, entry.version, outcome);
        }
        return undefined;
    }

    function snapshot() {
        return [...actors.values()].map(read);
    }

    /**
     * 统一终态结算入口：提交返回或轮询拿到终态后，由运行时统一做版本校验 → 落盘副作用 → ACK 成功锁定 / 失败结算。
     * 画布与工作台共用此入口，适配器只提供端口回调。
     */
    async function complete<TResult>(input: GenerationRuntimeCompleteInput<TResult>): Promise<GenerationRuntimePollResult<TResult>> {
        const entry = get(input.key);
        if (!entry || entry.version !== input.version) return { status: "discarded" };
        const rawStatus = input.status?.(input.result);
        const status = classifyGenerationRuntimeStatus(rawStatus);
        if (status === "loading") {
            // 非终态轮询也交给调用方写回实时状态（如画布节点进度），但不做 ACK/终态结算。
            await input.apply?.(input.result, get(input.key) ?? entry, input.signal);
            return { status: "loading", result: input.result };
        }
        if (status === "success") {
            await ack(input.key, input.version, input.taskId ?? entry.taskId, async () => { await input.apply?.(input.result, entry, input.signal); }, input.effectKey);
            const settled = get(input.key);
            return { status: settled?.status ?? "success", result: input.result };
        }
        // 失败/取消也必须把终态写回节点（无媒体失败任务不能永久 loading），再结算运行时状态。
        await input.apply?.(input.result, entry, input.signal);
        const settled = settle(input.key, input.version, {
            status: rawStatus,
            taskId: input.taskId ?? entry.taskId,
            error: extractResultError(input.result),
        });
        return { status: settled?.status ?? status, result: input.result };
    }

    async function pollOnce<TRequest, TResult>(pollInput: GenerationRuntimePollInput<TRequest, TResult>): Promise<GenerationRuntimePollResult<TResult>> {
        const { key, taskId, request, taskPort, signal, onResult, effectKey } = pollInput;
        // 同一 key 已存在在途轮询时直接丢弃重复触发，由运行时统一维护轮询控制器。
        if (pollControllers.has(key)) return { status: "discarded" };
        const entry = track(key, taskId);
        const controller = new AbortController();
        pollControllers.set(key, controller);
        const linkedSignal = signal ? AbortSignal.any([signal, controller.signal]) : controller.signal;
        try {
            const result = await taskPort.poll(request, linkedSignal);
            if (linkedSignal.aborted || controller.signal.aborted || !isCurrent(key, entry.version)) {
                return { status: "discarded" };
            }
            return await complete({
                key,
                version: entry.version,
                taskId,
                result,
                status: taskPort.status,
                apply: onResult ? (result, entry, applySignal) => onResult(result, entry, applySignal ?? linkedSignal) : undefined,
                effectKey,
                signal: linkedSignal,
            });
        } catch (error) {
            if (linkedSignal.aborted || controller.signal.aborted || (error instanceof DOMException && error.name === "AbortError")) {
                return { status: "discarded" };
            }
            if (!isCurrent(key, entry.version)) return { status: "discarded" };
            const message = error instanceof Error ? error.message : String(error ?? "轮询生成任务失败");
            const settled = settle(key, entry.version, { status: "failed", taskId, error: message });
            return { status: settled?.status ?? "error", error: message };
        } finally {
            if (pollControllers.get(key) === controller) pollControllers.delete(key);
        }
    }

    return {
        ports,
        get,
        begin,
        beginRun,
        bindTaskId,
        rotate,
        track,
        isCurrent,
        settle,
        commit,
        ack,
        complete,
        stop,
        cancel,
        isPolling,
        claimPoll,
        releasePoll,
        settleTaskId,
        snapshot,
        pollOnce,
    };
}

/** 从任意任务结果对象中提取可读错误信息（兼容 error 字符串/对象与 message 字段）。 */
function extractResultError(result: unknown): string | undefined {
    if (!result || typeof result !== "object") return undefined;
    const record = result as Record<string, unknown>;
    const raw = record.error;
    if (typeof raw === "string") return raw;
    if (raw && typeof raw === "object" && typeof (raw as { message?: unknown }).message === "string") {
        return (raw as { message: string }).message;
    }
    return typeof record.message === "string" ? record.message : undefined;
}
