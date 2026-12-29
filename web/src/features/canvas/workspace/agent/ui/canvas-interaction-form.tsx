import { useEffect, useMemo, useRef, useState } from "react";
import { Check, Pencil } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import type { CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";
import { useStableCanvasSelectableNodes } from "../hooks/use-stable-canvas-selectable-nodes";

type WorkField = NonNullable<CanvasAgentWork["form"]>["fields"][number];

type StepOptionItem = {
    id: string;
    label: string;
    hint?: string;
    numericValue?: number;
};

const DURATION_PRESETS: ReadonlyArray<{ value: number; label: string; hint: string }> = [
    { value: 15, label: "15 秒", hint: "快节奏短视频 / 信息流" },
    { value: 30, label: "30 秒", hint: "标准广告 / 品牌宣传片" },
    { value: 45, label: "45 秒", hint: "完整起承转合剧情" },
    { value: 60, label: "60 秒", hint: "长叙事 / 情绪短片" },
];

function isDurationNumberField(field: WorkField) {
    if (field.kind !== "number" && field.kind !== "parameter") return false;
    return /时长|秒|duration|second/i.test(`${field.id} ${field.label}`);
}

function parsePresetNumber(raw: string): number | null {
    const trimmed = raw.trim();
    if (!trimmed) return null;
    const direct = Number(trimmed);
    if (Number.isFinite(direct)) return direct;
    // 支持带单位的数字预设选项（例如 "15秒"、"30 s"、"1.5x"、"720p"）。
    const leadingMatch = /^(-?\d+(?:\.\d+)?)\s*(?:秒|s|sec|secs|seconds|分|分钟|min|x|倍|px|p|张|个|帧|fps|%|℃|度)?$/i.exec(trimmed);
    if (!leadingMatch) return null;
    const parsed = Number(leadingMatch[1]);
    return Number.isFinite(parsed) ? parsed : null;
}

function buildNumberPresets(field: WorkField): StepOptionItem[] {
    if (field.options?.length) {
        return field.options.flatMap((raw) => {
            const parsed = parsePresetNumber(raw);
            return parsed !== null ? [{ id: String(parsed), label: raw, numericValue: parsed }] : [];
        });
    }
    if (!isDurationNumberField(field)) return [];
    return DURATION_PRESETS
        .filter((preset) => (field.min === undefined || preset.value >= field.min) && (field.max === undefined || preset.value <= field.max))
        .map((preset) => ({
            id: String(preset.value),
            label: preset.label,
            hint: preset.hint,
            numericValue: preset.value,
        }));
}

function isFieldValid(field: WorkField, value: unknown): boolean {
    if (field.kind === "number" || field.kind === "parameter") {
        if (value === undefined || value === null || value === "") return false;
        const parsed = typeof value === "number" ? value : Number(value);
        if (!Number.isFinite(parsed)) return false;
        if (field.min !== undefined && parsed < field.min) return false;
        if (field.max !== undefined && parsed > field.max) return false;
        return true;
    }
    if (field.kind === "multiple") {
        return Array.isArray(value) && value.map(String).filter(Boolean).length > 0;
    }
    return typeof value === "string" && value.trim().length > 0;
}

function formatSummaryValue(field: WorkField, value: unknown, nodeTitles: ReadonlyMap<string, string>): string {
    if (value === undefined || value === null || value === "") return "";
    if (field.kind === "multiple") {
        const list = Array.isArray(value) ? value.map(String).filter(Boolean) : [];
        return list.join("、");
    }
    if (field.kind === "number" || field.kind === "parameter") {
        const text = String(value);
        return isDurationNumberField(field) ? `${text} 秒` : text;
    }
    if (field.kind === "node" || field.kind === "asset") {
        return nodeTitles.get(String(value)) || String(value);
    }
    const text = String(value).trim();
    return text.length > 18 ? `${text.slice(0, 17)}…` : text;
}

/** 统一分步结构化问卷：所有题型均采用通栏单列步进交互，单选/预设值点选自动推进，不构成任何付款授权。 */
export function CanvasInteractionForm({
    projectId,
    form,
    pending,
    error,
    onSubmit,
    onReject,
}: {
    projectId: string;
    form: NonNullable<CanvasAgentWork["form"]>;
    pending: boolean;
    error?: Error | null;
    onSubmit: (answers: Record<string, unknown>) => void | Promise<void>;
    onReject: () => void | Promise<void>;
}) {
    const colorTheme = useThemeStore((state) => state.theme);
    const theme = canvasThemes[colorTheme];
    const nodes = useStableCanvasSelectableNodes(projectId);
    const nodeTitles = useMemo(() => new Map(nodes.map((node) => [node.id, node.title || "未命名节点"])), [nodes]);

    const [stepIndex, setStepIndex] = useState(0);
    const [answers, setAnswers] = useState<Record<string, unknown>>({});
    const [customOpenByField, setCustomOpenByField] = useState<Record<string, boolean>>({});
    const customInputRef = useRef<HTMLInputElement | null>(null);
    const textAreaRef = useRef<HTMLTextAreaElement | null>(null);

    const fields = form.fields;
    const totalSteps = fields.length;
    const clampedIndex = Math.min(stepIndex, Math.max(0, totalSteps - 1));
    const currentField = fields[clampedIndex];
    const isLastStep = clampedIndex >= totalSteps - 1;
    const isDark = colorTheme === "dark";

    useEffect(() => {
        if (!currentField) return;
        if (currentField.kind === "text") {
            textAreaRef.current?.focus();
        }
    }, [currentField?.id, currentField?.kind]);

    if (!currentField) return null;

    const currentValue = answers[currentField.id];
    const isNumeric = currentField.kind === "number" || currentField.kind === "parameter";
    const isNodePicker = currentField.kind === "node" || currentField.kind === "asset";
    const isMultiple = currentField.kind === "multiple";
    const isDuration = isDurationNumberField(currentField);
    const customOpen = Boolean(customOpenByField[currentField.id]);

    const optionItems: StepOptionItem[] = isNodePicker
        ? nodes
            .filter((node) => currentField.kind === "node" || node.assetSelectable)
            .map((node) => ({ id: node.id, label: node.title || "未命名节点" }))
        : isNumeric
            ? buildNumberPresets(currentField)
            : (currentField.options || []).map((option) => ({ id: option, label: option }));

    const hasChoiceList = currentField.kind === "single" || isMultiple || isNodePicker || (isNumeric && optionItems.length > 0);
    const canAllowCustom = (currentField.kind === "single" || (isNumeric && optionItems.length > 0)) && !isNodePicker;

    const serializeAnswers = (draft: Record<string, unknown>): Record<string, unknown> | null => {
        const result: Record<string, unknown> = {};
        for (const field of fields) {
            const value = draft[field.id];
            if (!isFieldValid(field, value)) return null;
            if (field.kind === "number" || field.kind === "parameter") {
                result[field.id] = typeof value === "number" ? value : Number(value);
            } else if (field.kind === "multiple") {
                result[field.id] = (value as unknown[]).map(String).filter(Boolean);
            } else {
                result[field.id] = String(value).trim();
            }
        }
        return result;
    };

    const advanceWithAnswers = (nextAnswers: Record<string, unknown>) => {
        if (!isFieldValid(currentField, nextAnswers[currentField.id])) return;
        if (!isLastStep) {
            setStepIndex((index) => Math.min(totalSteps - 1, index + 1));
            return;
        }
        const payload = serializeAnswers(nextAnswers);
        if (payload) {
            void Promise.resolve(onSubmit(payload)).catch(() => undefined);
        }
    };

    const setFieldValue = (fieldId: string, value: unknown) => {
        setAnswers((current) => ({ ...current, [fieldId]: value }));
    };

    const handlePickSingleOption = (option: StepOptionItem) => {
        if (pending) return;
        const nextVal = isNumeric && option.numericValue !== undefined ? option.numericValue : option.id;
        const nextAnswers = { ...answers, [currentField.id]: nextVal };
        setAnswers(nextAnswers);
        setCustomOpenByField((current) => ({ ...current, [currentField.id]: false }));
        advanceWithAnswers(nextAnswers);
    };

    const handleToggleMultiOption = (optionId: string) => {
        if (pending) return;
        const currentList = Array.isArray(currentValue) ? currentValue.map(String) : [];
        const nextList = currentList.includes(optionId)
            ? currentList.filter((item) => item !== optionId)
            : [...currentList, optionId];
        setFieldValue(currentField.id, nextList);
    };

    const currentValid = isFieldValid(currentField, currentValue);
    const showPrimaryAction = !hasChoiceList || isMultiple || customOpen || currentValid || (isNodePicker && optionItems.length === 0);

    const fieldBg = isDark ? "rgba(255, 255, 255, 0.05)" : "#f4f4f5";
    const activeBg = isDark ? "#f4f4f6" : "#18181b";
    const activeText = isDark ? "#09090b" : "#ffffff";
    const softInputClass =
        "w-full rounded-xl border border-black/[0.08] bg-black/[0.04] text-xs text-foreground outline-none transition-[background-color,border-color,box-shadow] placeholder:text-muted-foreground hover:bg-black/[0.06] focus:border-black/25 focus:bg-white focus:shadow-[0_0_0_3px_rgba(24,24,27,0.06)] disabled:opacity-50 dark:border-white/[0.08] dark:bg-white/[0.05] dark:hover:bg-white/[0.08] dark:focus:border-white/25 dark:focus:bg-[#18181d] dark:focus:shadow-[0_0_0_3px_rgba(255,255,255,0.06)]";

    const completedCrumbs = fields
        .slice(0, clampedIndex)
        .map((field, index) => ({
            index,
            text: formatSummaryValue(field, answers[field.id], nodeTitles),
        }))
        .filter((item) => Boolean(item.text));

    return (
        <div className="min-w-0 p-1 text-xs" style={{ color: theme.node.text }}>
            {totalSteps > 1 ? (
                <div className="flex items-center justify-between gap-2">
                    <div className="flex items-center gap-2">
                        <span className="tabular-nums font-medium" style={{ color: theme.node.muted }}>
                            第 {clampedIndex + 1} / {totalSteps} 步
                        </span>
                        <div className="flex items-center gap-1" aria-hidden="true">
                            {fields.map((field, index) => (
                                <span
                                    key={field.id}
                                    className="h-1 w-5 rounded-full transition-colors"
                                    style={{
                                        background: index <= clampedIndex
                                            ? theme.node.text
                                            : (isDark ? "rgba(255, 255, 255, 0.14)" : "rgba(24, 24, 27, 0.12)"),
                                    }}
                                />
                            ))}
                        </div>
                    </div>
                    <button
                        type="button"
                        disabled={clampedIndex === 0 || pending}
                        onClick={() => setStepIndex((index) => Math.max(0, index - 1))}
                        className={`cursor-pointer rounded-md px-1.5 py-0.5 text-xs transition-opacity hover:opacity-100 disabled:cursor-default ${clampedIndex === 0 ? "invisible" : "opacity-75"}`}
                        style={{ color: theme.node.muted }}
                    >
                        上一步
                    </button>
                </div>
            ) : null}

            {completedCrumbs.length ? (
                <div className="mt-1.5 flex flex-wrap items-center gap-1.5 text-xs" style={{ color: theme.node.muted }}>
                    {completedCrumbs.map((crumb, idx) => (
                        <span key={crumb.index} className="inline-flex items-center gap-1.5">
                            {idx > 0 ? <span className="opacity-45">·</span> : null}
                            <button
                                type="button"
                                disabled={pending}
                                onClick={() => setStepIndex(crumb.index)}
                                title="点击修改这一步"
                                className="max-w-[180px] cursor-pointer truncate transition-colors hover:underline"
                                style={{ color: theme.node.label }}
                            >
                                {crumb.text}
                            </button>
                        </span>
                    ))}
                </div>
            ) : null}

            <div className={totalSteps > 1 ? "mt-3" : "mt-0.5"}>
                <div className="text-[13.5px] font-medium leading-5" style={{ color: theme.node.text }}>
                    {currentField.label}
                </div>

                {hasChoiceList ? (
                    <div className="mt-2.5 space-y-1.5">
                        {optionItems.length ? optionItems.map((option, index) => {
                            const selected = isMultiple
                                ? Array.isArray(currentValue) && currentValue.map(String).includes(option.id)
                                : !customOpen && String(currentValue ?? "") === option.id;
                            return (
                                <button
                                    key={option.id}
                                    type="button"
                                    disabled={pending}
                                    aria-pressed={selected}
                                    onClick={() => (isMultiple ? handleToggleMultiOption(option.id) : handlePickSingleOption(option))}
                                    className="flex w-full cursor-pointer items-center justify-between gap-3 rounded-lg px-3 py-2 text-left text-xs transition-colors hover:brightness-95 disabled:cursor-not-allowed disabled:opacity-50 dark:hover:brightness-110"
                                    style={{
                                        background: selected ? activeBg : fieldBg,
                                        color: selected ? activeText : theme.node.text,
                                    }}
                                >
                                    <span className="flex min-w-0 items-center gap-2">
                                        {isMultiple ? (
                                            <span
                                                className="inline-flex size-4 shrink-0 items-center justify-center rounded border"
                                                style={{
                                                    borderColor: selected ? activeText : theme.node.stroke,
                                                }}
                                            >
                                                {selected ? <Check className="size-3" aria-hidden="true" /> : null}
                                            </span>
                                        ) : null}
                                        <span className="truncate font-medium">{option.label}</span>
                                        {option.hint ? (
                                            <span className="truncate opacity-55">{option.hint}</span>
                                        ) : null}
                                    </span>
                                    <span className="shrink-0 tabular-nums opacity-45">{index + 1}</span>
                                </button>
                            );
                        }) : (
                            <p className="py-1 text-xs opacity-60">{isNodePicker ? "当前画布暂无可选节点" : "暂无预设选项"}</p>
                        )}

                        {canAllowCustom ? (
                            <>
                                <button
                                    type="button"
                                    disabled={pending}
                                    onClick={() => {
                                        setCustomOpenByField((current) => ({ ...current, [currentField.id]: true }));
                                        setFieldValue(currentField.id, "");
                                        window.requestAnimationFrame(() => customInputRef.current?.focus());
                                    }}
                                    className="flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-3 py-2 text-left text-xs transition-colors hover:brightness-95 disabled:opacity-50 dark:hover:brightness-110"
                                    style={{
                                        background: customOpen ? activeBg : fieldBg,
                                        color: customOpen ? activeText : theme.node.muted,
                                    }}
                                >
                                    <span>其他，我想自己输入…</span>
                                    <Pencil className="size-3.5 shrink-0 opacity-60" aria-hidden="true" />
                                </button>
                                {customOpen ? (
                                    <div className="relative pt-0.5">
                                        <input
                                            ref={customInputRef}
                                            type={isNumeric ? "number" : "text"}
                                            min={isNumeric ? currentField.min : undefined}
                                            max={isNumeric ? currentField.max : undefined}
                                            step={isNumeric ? "any" : undefined}
                                            aria-label="自定义回答"
                                            placeholder={isDuration ? "输入目标秒数，按回车继续" : isNumeric ? "请输入数值" : "输入你的自定义想法…"}
                                            disabled={pending}
                                            className={`${softInputClass} h-9 px-3 ${isDuration ? "pr-9 tabular-nums" : ""}`}
                                            value={currentValue === undefined || currentValue === null ? "" : String(currentValue)}
                                            onChange={(event) =>
                                                setFieldValue(
                                                    currentField.id,
                                                    isNumeric
                                                        ? (event.target.value === "" ? "" : event.target.valueAsNumber)
                                                        : event.target.value,
                                                )
                                            }
                                            onKeyDown={(event) => {
                                                if (event.key === "Enter" && !event.nativeEvent.isComposing && !pending) {
                                                    event.preventDefault();
                                                    advanceWithAnswers(answers);
                                                }
                                            }}
                                        />
                                        {isDuration ? (
                                            <span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-xs" style={{ color: theme.node.muted }}>
                                                秒
                                            </span>
                                        ) : null}
                                    </div>
                                ) : null}
                            </>
                        ) : null}
                    </div>
                ) : isNumeric ? (
                    <div className="relative mt-2.5">
                        <input
                            type="number"
                            min={currentField.min}
                            max={currentField.max}
                            step="any"
                            aria-label={currentField.label}
                            placeholder={isDuration ? "请输入时长（秒）" : "请输入数值"}
                            disabled={pending}
                            className={`${softInputClass} h-9 px-3 tabular-nums ${isDuration ? "pr-9" : ""}`}
                            value={currentValue === undefined || currentValue === null ? "" : String(currentValue)}
                            onChange={(event) => setFieldValue(currentField.id, event.target.value === "" ? "" : event.target.valueAsNumber)}
                            onKeyDown={(event) => {
                                if (event.key === "Enter" && !event.nativeEvent.isComposing && !pending) {
                                    event.preventDefault();
                                    advanceWithAnswers(answers);
                                }
                            }}
                        />
                        {isDuration ? (
                            <span className="pointer-events-none absolute right-3 top-1/2 -translate-y-1/2 text-xs" style={{ color: theme.node.muted }}>
                                秒
                            </span>
                        ) : null}
                    </div>
                ) : (
                    <div className="relative mt-2.5">
                        <textarea
                            ref={textAreaRef}
                            rows={2}
                            aria-label={currentField.label}
                            placeholder="一句话描述即可，按 Enter 提交"
                            disabled={pending}
                            className={`${softInputClass} block min-h-[68px] resize-none px-3 py-2.5 leading-5`}
                            value={typeof currentValue === "string" ? currentValue : ""}
                            onChange={(event) => setFieldValue(currentField.id, event.target.value)}
                            onKeyDown={(event) => {
                                if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing && !pending) {
                                    event.preventDefault();
                                    advanceWithAnswers(answers);
                                }
                            }}
                        />
                        <span className="pointer-events-none absolute bottom-2 right-2.5 text-[11px] opacity-45" style={{ color: theme.node.muted }}>
                            {isLastStep ? "Enter 提交" : "Enter 下一步"}
                        </span>
                    </div>
                )}
            </div>

            <div className="mt-3.5 flex items-center justify-between gap-2 border-t pt-2.5" style={{ borderColor: theme.node.stroke }}>
                <button
                    type="button"
                    className="h-8 cursor-pointer rounded-lg px-1.5 text-xs opacity-75 transition-opacity hover:opacity-100 disabled:cursor-not-allowed disabled:opacity-40"
                    style={{ color: theme.node.muted }}
                    disabled={pending}
                    onClick={() => void onReject()}
                >
                    跳过此问题
                </button>
                {showPrimaryAction ? (
                    <button
                        type="button"
                        disabled={pending || !currentValid}
                        onClick={() => advanceWithAnswers(answers)}
                        className="inline-flex h-8 cursor-pointer items-center justify-center rounded-lg px-3.5 text-xs font-medium transition-opacity disabled:cursor-not-allowed disabled:opacity-35"
                        style={{ background: activeBg, color: activeText }}
                    >
                        {pending ? "提交中…" : isLastStep ? "提交回答" : "下一步"}
                    </button>
                ) : null}
            </div>

            {error ? <p role="alert" className="mt-2 text-xs leading-4 text-red-500">{error.message}</p> : null}
        </div>
    );
}
