import { useMemo, useState } from "react";
import { Check, CircleHelp, Hash, Layers, ListChecks, Type } from "lucide-react";

import { QuestionFlow, type QuestionFlowStep } from "@/features/canvas/workspace/assistant-ui/elements/question-flow";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useCanvasStore } from "@/features/canvas";
import type { CanvasAgentWork } from "@/features/canvas/types/canvas-agent-work";

type WorkField = NonNullable<CanvasAgentWork["form"]>["fields"][number];

function formFieldIcon(kind: WorkField["kind"]) {
    const iconClass = "size-3.5 shrink-0 opacity-70";
    if (kind === "number" || kind === "parameter") return <Hash className={iconClass} aria-hidden="true" />;
    if (kind === "text") return <Type className={iconClass} aria-hidden="true" />;
    if (kind === "node" || kind === "asset") return <Layers className={iconClass} aria-hidden="true" />;
    if (kind === "multiple") return <ListChecks className={iconClass} aria-hidden="true" />;
    return <CircleHelp className={iconClass} aria-hidden="true" />;
}

/** 结构化表单：单选即推进或提交，多选显式提交，统一采用卡片选项并支持自由输入；任何选择都不构成付款授权。 */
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
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    const nodes = useCanvasStore((state) => state.projects.find((project) => project.id === projectId)?.nodes) || [];
    const [answers, setAnswers] = useState<Record<string, unknown>>({});
    const [customInputFields, setCustomInputFields] = useState<Record<string, boolean>>({});
    const choiceOnly = form.fields.length > 0 && form.fields.every((field) => field.kind === "single" || field.kind === "multiple");
    const steps = useMemo<QuestionFlowStep[]>(() => form.fields.map((field) => ({
        id: field.id,
        question: field.label,
        selectionMode: field.kind === "multiple" ? "multiple" : "single",
        options: (field.options || []).map((option) => ({ id: option, label: option })),
    })), [form.fields]);

    const handleChoiceComplete = async (selected: Record<string, string[]>) => {
        const result: Record<string, unknown> = {};
        for (const field of form.fields) {
            const values = selected[field.id] || [];
            if (field.kind === "multiple") result[field.id] = values;
            else if (values[0] !== undefined) result[field.id] = values[0];
        }
        await onSubmit(result);
    };

    const setField = (field: WorkField, value: unknown) => setAnswers((current) => ({ ...current, [field.id]: value }));
    const toggleMultiOption = (field: WorkField, option: string) => {
        const current = Array.isArray(answers[field.id]) ? (answers[field.id] as string[]) : [];
        const next = current.includes(option) ? current.filter((item) => item !== option) : [...current, option];
        setField(field, next);
    };
    const submitMixed = async () => {
        const result: Record<string, unknown> = {};
        for (const field of form.fields) {
            const value = answers[field.id];
            if (field.kind === "number" || field.kind === "parameter") {
                const parsed = typeof value === "number" ? value : Number(value);
                if (!Number.isFinite(parsed)) return;
                result[field.id] = parsed;
            } else if (field.kind === "multiple") {
                const values = Array.isArray(value) ? value.map(String).filter(Boolean) : [];
                if (!values.length) return;
                result[field.id] = values;
            } else {
                if (typeof value !== "string" || !value.trim()) return;
                result[field.id] = value.trim();
            }
        }
        await onSubmit(result);
    };

    const inputClass = "mt-1.5 block h-9 w-full rounded-lg border bg-transparent px-2.5 text-xs outline-none focus-visible:ring-1 disabled:opacity-60";
    const inputStyle = { borderColor: theme.node.stroke, color: theme.node.text };
    const buttonClass = "inline-flex min-h-8 items-center justify-center rounded-lg px-3 text-xs font-medium transition-opacity disabled:opacity-45 [@media(pointer:coarse)]:min-h-10";

    return (
        <div className="min-w-0 space-y-2 text-xs" style={{ color: theme.node.text }}>
            {choiceOnly ? (
                <QuestionFlow
                    steps={steps}
                    allowCustomInput
                    completeLabel={pending ? "提交中…" : "提交回答"}
                    onComplete={handleChoiceComplete}
                    className="max-w-none rounded-none border-0 bg-transparent p-0 shadow-none dark:bg-transparent"
                />
            ) : (
                <form className="space-y-3" onSubmit={(event) => { event.preventDefault(); void submitMixed().catch(() => undefined); }}>
                    {form.fields.map((field) => {
                        const value = answers[field.id];
                        const numeric = field.kind === "number" || field.kind === "parameter";
                        if (numeric || field.kind === "text") {
                            return (
                                <label key={field.id} className="block">
                                    <span className="inline-flex items-center gap-1.5 text-[12.5px] font-medium leading-4">
                                        {formFieldIcon(field.kind)}
                                        <span>{field.label}</span>
                                    </span>
                                    <input
                                        required
                                        type={numeric ? "number" : "text"}
                                        min={field.min}
                                        max={field.max}
                                        step="any"
                                        placeholder={numeric ? "请输入数值" : "请输入内容"}
                                        className={inputClass}
                                        style={inputStyle}
                                        value={value === undefined || value === null ? "" : String(value)}
                                        onChange={(event) => setField(field, numeric ? event.target.valueAsNumber : event.target.value)}
                                    />
                                </label>
                            );
                        }
                        const isNodePicker = field.kind === "node" || field.kind === "asset";
                        const optionItems = isNodePicker
                            ? nodes
                                .filter((node) => field.kind === "node" || (node.metadata?.assetId && node.metadata.status === "success"))
                                .map((node) => ({ id: node.id, label: node.title || "未命名节点" }))
                            : (field.options || []).map((option) => ({ id: option, label: option }));
                        const isMultiple = field.kind === "multiple";
                        const selectedList = isMultiple
                            ? (Array.isArray(value) ? value.map(String) : [])
                            : (typeof value === "string" && value ? [value] : []);
                        const customOpen = Boolean(customInputFields[field.id]);

                        return (
                            <fieldset key={field.id} className="space-y-1.5">
                                <legend className="inline-flex items-center gap-1.5 text-[12.5px] font-medium leading-4">
                                    {formFieldIcon(field.kind)}
                                    <span>{field.label}</span>
                                </legend>
                                {optionItems.length ? (
                                    <div className="flex flex-wrap gap-1.5">
                                        {optionItems.map((option) => {
                                            const active = selectedList.includes(option.id);
                                            return (
                                                <button
                                                    key={option.id}
                                                    type="button"
                                                    disabled={pending}
                                                    aria-pressed={active}
                                                    onClick={() => {
                                                        if (isMultiple) {
                                                            toggleMultiOption(field, option.id);
                                                        } else {
                                                            setCustomInputFields((curr) => ({ ...curr, [field.id]: false }));
                                                            setField(field, option.id);
                                                        }
                                                    }}
                                                    className="inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1.5 text-left text-xs transition-colors disabled:opacity-50"
                                                    style={{
                                                        borderColor: active ? theme.node.text : theme.node.stroke,
                                                        background: active
                                                            ? `color-mix(in srgb, ${theme.node.text} 10%, transparent)`
                                                            : "transparent",
                                                        color: theme.node.text,
                                                    }}
                                                >
                                                    {active ? <Check className="size-3 shrink-0" aria-hidden="true" /> : null}
                                                    <span className="max-w-44 truncate">{option.label}</span>
                                                </button>
                                            );
                                        })}
                                        {!isNodePicker && !isMultiple ? (
                                            <button
                                                type="button"
                                                disabled={pending}
                                                onClick={() => {
                                                    setCustomInputFields((curr) => ({ ...curr, [field.id]: true }));
                                                    setField(field, "");
                                                }}
                                                className="inline-flex items-center rounded-lg border border-dashed px-2.5 py-1.5 text-xs opacity-70 transition hover:opacity-100"
                                                style={{ borderColor: theme.node.stroke, color: theme.node.muted }}
                                            >
                                                其他…
                                            </button>
                                        ) : null}
                                    </div>
                                ) : (
                                    <p className="text-xs opacity-60">{isNodePicker ? "当前画布暂无可选节点" : "暂无预设选项"}</p>
                                )}
                                {customOpen ? (
                                    <input
                                        type="text"
                                        placeholder="输入你的自定义想法…"
                                        className={inputClass}
                                        style={inputStyle}
                                        value={typeof value === "string" ? value : ""}
                                        onChange={(event) => setField(field, event.target.value)}
                                    />
                                ) : null}
                            </fieldset>
                        );
                    })}
                    <div className="flex items-center justify-between gap-2 pt-1">
                        <button type="button" className="min-h-8 px-1.5 text-xs transition-opacity hover:opacity-100 disabled:opacity-40" style={{ color: theme.node.muted }} disabled={pending} onClick={() => void onReject()}>跳过此问题</button>
                        <button type="submit" className={buttonClass} style={{ background: theme.node.text, color: theme.canvas.background }} disabled={pending}>{pending ? "提交中…" : "提交回答"}</button>
                    </div>
                </form>
            )}
            {choiceOnly ? (
                <div className="flex items-center justify-start px-2">
                    <button type="button" className="min-h-7 text-xs opacity-70 transition-opacity hover:opacity-100 disabled:opacity-40" style={{ color: theme.node.muted }} disabled={pending} onClick={() => void onReject()}>跳过此问题</button>
                </div>
            ) : null}
            {error ? <p role="alert" className="px-2 text-xs leading-4 text-red-500">{error.message}</p> : null}
        </div>
    );
}
