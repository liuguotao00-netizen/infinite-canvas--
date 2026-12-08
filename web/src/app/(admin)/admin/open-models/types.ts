export type OpenModelsSection = "models" | "workflows";

export const OPEN_MODELS_PAGE_SIZE_OPTIONS = ["20", "50", "100"] as const;

export const OPEN_MODELS_SECTION_OPTIONS: { label: string; value: OpenModelsSection }[] = [
    { label: "系统可用模型", value: "models" },
    { label: "系统可用工作流", value: "workflows" },
];