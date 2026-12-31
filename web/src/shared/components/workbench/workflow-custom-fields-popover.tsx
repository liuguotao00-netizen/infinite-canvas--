import { useMemo, useState } from "react";
import { Button, Flex, Input, InputNumber, Popover, Select, Slider, Switch, Tag, Typography, type PopoverProps } from "antd";
import { RotateCcw, SlidersHorizontal } from "lucide-react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import {
    workflowFieldDefaultValue,
    workflowFieldValueKey,
    type WorkflowFieldMapping,
} from "@/shared/lib/workflow-fields";
import { useThemeStore } from "@/shared/stores/use-theme-store";

type WorkflowCustomFieldsPopoverProps = {
    fields: readonly WorkflowFieldMapping[];
    values?: Record<string, unknown>;
    onChange: (nextValues: Record<string, unknown>) => void;
    buttonClassName?: string;
    placement?: PopoverProps["placement"];
};

type ControlKind = "slider" | "number" | "select" | "boolean" | "textarea" | "text";

function resolveControlKind(field: WorkflowFieldMapping): ControlKind {
    const role = String(field.role || "").trim().toLowerCase();
    if (role === "slider" || role === "number" || role === "select" || role === "boolean" || role === "textarea" || role === "text") {
        if (role === "slider" && (field.min === undefined || field.max === undefined)) return "number";
        return role;
    }
    const ft = String(field.fieldType || "").trim().toUpperCase();
    if (ft === "BOOLEAN" || ft === "BOOL") return "boolean";
    if (ft === "LIST" || ft === "SELECT" || (Array.isArray(field.options) && field.options.length > 0)) return "select";
    if (ft === "NUMBER" || ft === "INT" || ft === "FLOAT") {
        if (field.min !== undefined && field.max !== undefined && !field.randomEnabled) return "slider";
        return "number";
    }
    const nameLower = String(field.fieldName || "").toLowerCase();
    if (nameLower === "text" || nameLower === "prompt" || nameLower === "negative") return "textarea";
    return "text";
}

function isIntegerField(field: WorkflowFieldMapping): boolean {
    return String(field.fieldType || "").trim().toUpperCase() === "INT";
}

/**
 * 全站共享工作流自定义暴露参数 Popover（纯受控组件，归属 shared/components/workbench）：
 * - 按工作流合同中的自定义暴露字段动态渲染滑块 / 整数 / 小数 / 下拉 / 开关 / 文本输入；
 * - 值按后端 `ResolveWorkflowFields` 契约键名 `field:<nodeId>:<fieldName>` 输出，
 *   供画布 Config/媒体节点、图片工作台与视频工作台单源复用（严守 `禁 workbench -> canvas`）。
 */
export function WorkflowCustomFieldsPopover({
    fields,
    values,
    onChange,
    buttonClassName,
    placement = "topRight",
}: WorkflowCustomFieldsPopoverProps) {
    const [open, setOpen] = useState(false);
    const theme = canvasThemes[useThemeStore((state) => state.theme)];

    const configuredCount = useMemo(() => {
        if (!values) return 0;
        let count = 0;
        for (const field of fields) {
            if (field.randomEnabled) continue;
            const key = workflowFieldValueKey(field);
            if (Object.hasOwn(values, key) && values[key] !== undefined && values[key] !== "") {
                count += 1;
            }
        }
        return count;
    }, [fields, values]);

    if (!fields.length) return null;

    const updateFieldValue = (field: WorkflowFieldMapping, nextVal: unknown) => {
        const key = workflowFieldValueKey(field);
        const next: Record<string, unknown> = { ...(values || {}) };
        if (nextVal === undefined || nextVal === null || (typeof nextVal === "string" && nextVal === "")) {
            delete next[key];
        } else if (isIntegerField(field) && typeof nextVal === "number" && Number.isFinite(nextVal)) {
            next[key] = Math.round(nextVal);
        } else {
            next[key] = nextVal;
        }
        onChange(next);
    };

    const handleResetDefaults = () => {
        const next: Record<string, unknown> = { ...(values || {}) };
        for (const field of fields) {
            delete next[workflowFieldValueKey(field)];
        }
        onChange(next);
    };

    const content = (
        <div
            className="w-[340px] max-h-[420px] space-y-3 overflow-y-auto pr-1"
            style={{ color: theme.node.text }}
            onMouseDown={(event) => event.stopPropagation()}
            onPointerDown={(event) => event.stopPropagation()}
            onWheel={(event) => event.stopPropagation()}
        >
            <Flex align="center" justify="space-between" gap={8}>
                <span className="text-xs font-semibold">工作流参数（{fields.length}）</span>
                {configuredCount > 0 ? (
                    <Button
                        size="small"
                        type="text"
                        icon={<RotateCcw className="size-3" />}
                        onClick={handleResetDefaults}
                    >
                        恢复默认
                    </Button>
                ) : null}
            </Flex>

            <div className="space-y-3">
                {fields.map((field) => {
                    const key = workflowFieldValueKey(field);
                    const control = resolveControlKind(field);
                    const intField = isIntegerField(field);
                    const defaultValue = workflowFieldDefaultValue(field);
                    const currentValue = values && Object.hasOwn(values, key) ? values[key] : defaultValue;
                    const min = field.min !== undefined ? Number(field.min) : undefined;
                    const max = field.max !== undefined ? Number(field.max) : undefined;
                    const rawStep = field.step !== undefined ? Number(field.step) : undefined;
                    const step =
                        rawStep !== undefined && Number.isFinite(rawStep) && rawStep > 0
                            ? intField
                                ? Math.max(1, Math.round(rawStep))
                                : rawStep
                            : intField
                              ? 1
                              : undefined;

                    return (
                        <div key={key} className="space-y-1">
                            <Flex align="center" justify="space-between" gap={6}>
                                <span className="truncate text-xs font-medium">{field.label || field.fieldName}</span>
                                {field.randomEnabled ? (
                                    <Tag color="blue" className="!m-0 !text-[10px]">
                                        自动随机
                                    </Tag>
                                ) : null}
                            </Flex>

                            {field.randomEnabled ? (
                                <Typography.Text type="secondary" className="block text-[11px]">
                                    执行时由服务端自动生成随机值
                                </Typography.Text>
                            ) : control === "boolean" ? (
                                <Switch
                                    size="small"
                                    checked={Boolean(currentValue)}
                                    onChange={(checked) => updateFieldValue(field, checked)}
                                />
                            ) : control === "select" ? (
                                <Select
                                    size="small"
                                    className="w-full"
                                    value={currentValue !== undefined ? String(currentValue) : undefined}
                                    options={(field.options || []).map((opt) => ({
                                        label: String(opt),
                                        value: String(opt),
                                    }))}
                                    onChange={(next) => updateFieldValue(field, next)}
                                />
                            ) : control === "slider" && Number.isFinite(min) && Number.isFinite(max) ? (
                                <Flex align="center" gap={8}>
                                    <Slider
                                        className="flex-1"
                                        min={min}
                                        max={max}
                                        step={step ?? 1}
                                        value={Number.isFinite(Number(currentValue)) ? Number(currentValue) : min}
                                        onChange={(next) => updateFieldValue(field, next)}
                                    />
                                    <InputNumber
                                        size="small"
                                        style={{ width: 72 }}
                                        min={min}
                                        max={max}
                                        step={step ?? 1}
                                        precision={intField ? 0 : undefined}
                                        value={Number.isFinite(Number(currentValue)) ? Number(currentValue) : min}
                                        onChange={(next) => updateFieldValue(field, next)}
                                    />
                                </Flex>
                            ) : control === "number" ? (
                                <InputNumber
                                    size="small"
                                    className="!w-full"
                                    min={Number.isFinite(min) ? min : undefined}
                                    max={Number.isFinite(max) ? max : undefined}
                                    step={step}
                                    precision={intField ? 0 : undefined}
                                    value={Number.isFinite(Number(currentValue)) ? Number(currentValue) : undefined}
                                    onChange={(next) => updateFieldValue(field, next)}
                                />
                            ) : control === "textarea" ? (
                                <Input.TextArea
                                    rows={2}
                                    size="small"
                                    value={currentValue !== undefined ? String(currentValue) : ""}
                                    onChange={(e) => updateFieldValue(field, e.target.value)}
                                />
                            ) : (
                                <Input
                                    size="small"
                                    value={currentValue !== undefined ? String(currentValue) : ""}
                                    onChange={(e) => updateFieldValue(field, e.target.value)}
                                />
                            )}
                        </div>
                    );
                })}
            </div>
        </div>
    );

    return (
        <Popover
            trigger="click"
            placement={placement}
            open={open}
            onOpenChange={setOpen}
            content={content}
        >
            <button
                type="button"
                className={
                    buttonClassName ||
                    "inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border px-2 text-[11px]"
                }
                style={{
                    background: theme.node.fill,
                    borderColor: configuredCount > 0 ? "var(--ant-color-primary)" : theme.node.stroke,
                    color: theme.node.text,
                }}
                onMouseDown={(event) => event.stopPropagation()}
            >
                <SlidersHorizontal className="size-3.5" />
                <span>工作流参数</span>
                {configuredCount > 0 ? (
                    <span className="font-medium text-[var(--ant-color-primary)]">({configuredCount})</span>
                ) : null}
            </button>
        </Popover>
    );
}
