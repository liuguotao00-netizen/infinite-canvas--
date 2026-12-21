export type TextThinkingConfig = {
    preset?: string;
    mode?: string;
    levels?: string[];
    default?: string;
    switch?: { kind?: string; onValue?: string };
    intensity?: { kind?: string; field?: string; values?: Record<string, string>; budgets?: Record<string, number> };
};

export const THINKING_LEVEL_LABELS: Record<string, string> = {
    off: "关闭",
    minimal: "极低",
    low: "低",
    medium: "中",
    high: "高",
    max: "最高",
};

export const THINKING_LEVELS = Object.keys(THINKING_LEVEL_LABELS);

export const thinkingPresets: Array<{ id: string; label: string; config: Record<string, unknown> }> = [
    { id: "openai-gpt5", label: "OpenAI GPT-5.x", config: { mode: "levels", levels: ["off", "minimal", "low", "medium", "high", "max"], switch: { kind: "effort-none" }, intensity: { kind: "effort", values: { max: "xhigh" } } } },
    { id: "openai-o", label: "OpenAI o 系列", config: { mode: "always", levels: ["low", "medium", "high"], default: "medium", switch: { kind: "none" }, intensity: { kind: "effort" } } },
    { id: "claude-adaptive", label: "Claude 自适应", config: { mode: "always", levels: ["low", "medium", "high", "max"], switch: { kind: "none" }, intensity: { kind: "effort", field: "output_config.effort" } } },
    { id: "claude-budget", label: "Claude 预算", config: { mode: "levels", levels: ["off", "low", "medium", "high"], default: "off", switch: { kind: "omit" }, intensity: { kind: "budget", field: "thinking.budget_tokens" } } },
    { id: "gemini-3-pro", label: "Gemini 3 Pro", config: { mode: "always", levels: ["low", "high"], switch: { kind: "none" }, intensity: { kind: "gemini-level" } } },
    { id: "gemini-3-flash", label: "Gemini 3 Flash", config: { mode: "always", levels: ["minimal", "low", "medium", "high"], switch: { kind: "none" }, intensity: { kind: "gemini-level" } } },
    { id: "gemini-2.5", label: "Gemini 2.5", config: { mode: "levels", levels: ["off", "low", "medium", "high"], switch: { kind: "budget-zero" }, intensity: { kind: "budget" } } },
    { id: "deepseek", label: "DeepSeek", config: { mode: "levels", levels: ["off", "low", "high", "max"], switch: { kind: "thinking-type" }, intensity: { kind: "effort", field: "reasoning_effort" } } },
    { id: "qwen-hybrid", label: "Qwen 混合思考", config: { mode: "toggle", levels: ["off", "medium"], switch: { kind: "enable-flag" }, intensity: { kind: "none" } } },
    { id: "qwen-budget", label: "Qwen 预算", config: { mode: "levels", levels: ["off", "low", "medium", "high"], switch: { kind: "enable-flag" }, intensity: { kind: "budget", field: "thinking_budget" } } },
    { id: "thinking-type-toggle", label: "豆包 / Kimi / GLM 开关", config: { mode: "toggle", levels: ["off", "medium"], switch: { kind: "thinking-type" }, intensity: { kind: "none" } } },
    { id: "openrouter", label: "OpenRouter", config: { mode: "levels", levels: ["off", "minimal", "low", "medium", "high", "max"], switch: { kind: "effort-none" }, intensity: { kind: "effort", field: "reasoning.effort" } } },
    { id: "model-suffix", label: "模型名后缀", config: { mode: "toggle", levels: ["off", "medium"], default: "off", switch: { kind: "omit" }, intensity: { kind: "model-suffix", values: { medium: "-thinking" } } } },
];

export function buildTextThinkingConfig(current: Record<string, unknown> | undefined): TextThinkingConfig | undefined {
    if (!current || typeof current !== "object") return undefined;
    const presetId = String(current.preset || "").trim();
    const preset = thinkingPresets.find((item) => item.id === presetId);
    if (preset) {
        return { preset: preset.id, ...preset.config, ...Object.fromEntries(Object.entries(current).filter(([key]) => key !== "preset")) } as TextThinkingConfig;
    }
    const mode = String(current.mode || "").trim();
    if (!mode) return undefined;
    return { ...current, mode } as TextThinkingConfig;
}

export function thinkingPresetConfig(presetId: string): TextThinkingConfig | undefined {
    const preset = thinkingPresets.find((item) => item.id === presetId);
    if (!preset) return undefined;
    return { preset: preset.id, ...preset.config } as TextThinkingConfig;
}