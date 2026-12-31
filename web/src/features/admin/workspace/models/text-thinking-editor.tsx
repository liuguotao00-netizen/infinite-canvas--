import { Input, InputNumber, Select, Segmented } from "antd";
import type { ReactNode } from "react";

import { THINKING_LEVEL_LABELS, THINKING_LEVELS, type TextThinkingConfig, thinkingPresetConfig, thinkingPresets } from "./text-thinking-presets";

function Field({ label, children }: { label: string; children: ReactNode }) {
    return (
        <label className="admin-capability-field">
            <span className="admin-capability-field-label">{label}</span>
            {children}
        </label>
    );
}

type TextThinkingEditorProps = {
    value?: TextThinkingConfig;
    disabled?: boolean;
    onChange: (value: TextThinkingConfig | undefined) => void;
};

const thinkingModeOptions = [
    { label: "档位", value: "levels" },
    { label: "开关", value: "toggle" },
    { label: "常开", value: "always" },
    { label: "关闭", value: "none" },
];

const switchOptions = [
    { label: "省略字段", value: "omit" },
    { label: "不写入", value: "none" },
    { label: "thinking.type", value: "thinking-type" },
    { label: "enable 标记", value: "enable-flag" },
    { label: "budget 归零", value: "budget-zero" },
    { label: "effort 省略 off", value: "effort-none" },
];

const intensityOptions = [
    { label: "不映射", value: "none" },
    { label: "effort", value: "effort" },
    { label: "Token 预算", value: "budget" },
    { label: "Gemini level", value: "gemini-level" },
    { label: "模型后缀", value: "model-suffix" },
];

export function TextThinkingEditor({ value, disabled, onChange }: TextThinkingEditorProps) {
    const preset = thinkingPresets.find((item) => item.id === value?.preset);
    const levels = value?.levels?.length ? value.levels : [];
    const enabledLevels = value?.mode === "always" ? THINKING_LEVELS.filter((level) => level !== "off") : THINKING_LEVELS;

    return (
        <section className="admin-capability-block space-y-3">
            <div className="admin-capability-block-title">思考等级</div>
            <Field label="预设">
                <Select
                    className="w-full"
                    allowClear
                    disabled={disabled}
                    placeholder="未配置（沿用旧行为）"
                    value={value?.preset || (value ? "custom" : undefined)}
                    options={[...thinkingPresets.map((item) => ({ label: item.label, value: item.id })), { label: "自定义", value: "custom" }]}
                    onChange={(id) => {
                        if (!id) onChange(undefined);
                        else if (id === "custom") {
                            onChange({
                                ...(value || { mode: "levels", levels: ["off", "low", "medium", "high"], switch: { kind: "omit" }, intensity: { kind: "effort" } }),
                                preset: undefined,
                            });
                        } else onChange(thinkingPresetConfig(id));
                    }}
                />
            </Field>
            {preset ? <p className="text-xs text-foreground/45">{preset.label}：可按型号微调档位与协议映射。</p> : null}
            {value ? (
                <>
                    <Field label="思考模式">
                        <Segmented
                            block
                            disabled={disabled}
                            value={value.mode || "levels"}
                            options={thinkingModeOptions}
                            onChange={(mode) => {
                                const nextLevels = mode === "always" ? levels.filter((level) => level !== "off") : levels;
                                onChange({
                                    ...value,
                                    mode: String(mode),
                                    levels: nextLevels.length ? nextLevels : value.levels,
                                    switch: mode === "always" && value.switch?.kind === "omit" ? { kind: "none" } : value.switch,
                                });
                            }}
                        />
                    </Field>
                    {value.mode !== "none" ? (
                        <>
                            <Field label="支持的档位">
                                <Select
                                    mode="multiple"
                                    className="w-full"
                                    disabled={disabled}
                                    value={levels}
                                    options={enabledLevels.map((level) => ({ label: THINKING_LEVEL_LABELS[level] || level, value: level }))}
                                    onChange={(next) => onChange({ ...value, levels: next })}
                                />
                            </Field>
                            <Field label="默认档位">
                                <Select
                                    className="w-full"
                                    disabled={disabled}
                                    allowClear
                                    placeholder="不发送（交给上游默认）"
                                    value={value.default || undefined}
                                    options={levels.map((level) => ({ label: THINKING_LEVEL_LABELS[level] || level, value: level }))}
                                    onChange={(next) => onChange({ ...value, default: next || "" })}
                                />
                            </Field>
                            <details className="space-y-3">
                                <summary className="cursor-pointer text-xs text-foreground/60">高级协议映射</summary>
                                <Field label="开关写法">
                                    <Select
                                        className="w-full"
                                        disabled={disabled}
                                        value={value.switch?.kind || "omit"}
                                        options={switchOptions}
                                        onChange={(kind) => onChange({ ...value, switch: { ...value.switch, kind } })}
                                    />
                                </Field>
                                {value.switch?.kind === "thinking-type" ? (
                                    <Field label="开启时 thinking.type">
                                        <Select
                                            className="w-full"
                                            disabled={disabled}
                                            value={value.switch?.onValue || "enabled"}
                                            options={["enabled", "auto", "adaptive"].map((item) => ({ label: item, value: item }))}
                                            onChange={(onValue) => onChange({ ...value, switch: { ...value.switch, onValue } })}
                                        />
                                    </Field>
                                ) : null}
                                <Field label="强度写法">
                                    <Select
                                        className="w-full"
                                        disabled={disabled}
                                        value={value.intensity?.kind || "effort"}
                                        options={intensityOptions}
                                        onChange={(kind) => onChange({ ...value, intensity: { ...value.intensity, kind } })}
                                    />
                                </Field>
                                {value.intensity?.kind === "effort" || value.intensity?.kind === "budget" ? (
                                    <Field label="写入字段">
                                        <Input
                                            disabled={disabled}
                                            placeholder="如 reasoning_effort / reasoning.effort / output_config.effort（留空自动）"
                                            value={value.intensity?.field || ""}
                                            onChange={(event) => onChange({ ...value, intensity: { ...value.intensity, field: event.target.value } })}
                                        />
                                    </Field>
                                ) : null}
                                {value.intensity?.kind === "effort" || value.intensity?.kind === "gemini-level" || value.intensity?.kind === "model-suffix"
                                    ? levels
                                          .filter((level) => level !== "off")
                                          .map((level) => (
                                              <Field
                                                  key={level}
                                                  label={`${THINKING_LEVEL_LABELS[level] || level} · ${value.intensity?.kind === "model-suffix" ? "模型后缀" : "上游取值"}`}
                                              >
                                                  <Input
                                                      disabled={disabled}
                                                      placeholder={`留空默认发送 ${level}`}
                                                      value={value.intensity?.values?.[level] || ""}
                                                      onChange={(event) => {
                                                          const nextValues = { ...(value.intensity?.values || {}) };
                                                          const trimmed = event.target.value.trim();
                                                          if (trimmed) nextValues[level] = trimmed;
                                                          else delete nextValues[level];
                                                          onChange({ ...value, intensity: { ...value.intensity, values: nextValues } });
                                                      }}
                                                  />
                                              </Field>
                                          ))
                                    : null}
                                {value.intensity?.kind === "budget"
                                    ? levels
                                          .filter((level) => level !== "off")
                                          .map((level) => (
                                              <Field key={level} label={`${THINKING_LEVEL_LABELS[level] || level} · Token 预算`}>
                                                  <InputNumber
                                                      className="w-full"
                                                      disabled={disabled}
                                                      min={1024}
                                                      placeholder="留空按输出上限比例"
                                                      value={value.intensity?.budgets?.[level]}
                                                      onChange={(budget) => {
                                                          const budgets = { ...(value.intensity?.budgets || {}) };
                                                          if (budget == null) delete budgets[level];
                                                          else budgets[level] = budget;
                                                          onChange({ ...value, intensity: { ...value.intensity, budgets } });
                                                      }}
                                                  />
                                              </Field>
                                          ))
                                    : null}
                            </details>
                        </>
                    ) : null}
                </>
            ) : null}
        </section>
    );
}