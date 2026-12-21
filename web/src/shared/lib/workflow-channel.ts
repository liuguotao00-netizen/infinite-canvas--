type WorkflowFieldMapping = {
    id?: string;
    nodeId: string;
    classType?: string;
    fieldName: string;
    fieldType?: string;
    label?: string;
    role?: string;
    safeToOverride?: boolean;
    optionsSource?: "workflow" | "manual" | "preset";
    source?: string;
    sourceIndex?: number;
    imageOrder?: number;
    fieldValue?: unknown;
    value?: unknown;
    default?: unknown;
    defaultValue?: unknown;
    enabled?: boolean;
    required?: boolean;
    randomEnabled?: boolean;
    sourceAutomatic?: boolean;
    options?: unknown[];
    min?: unknown;
    max?: unknown;
    step?: unknown;
};

type WorkflowGraphPreview = {
    nodes: Array<{ id: string; title?: string; classType?: string }>;
    edges: Array<{ from: string; to: string }>;
};
