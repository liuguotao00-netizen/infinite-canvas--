/**
 * 工作流合同字段映射类型与纯函数（L1 零 React/DOM）：
 * - 与后端 `internal/modules/settings/dto/workflow.go` 的 `WorkflowFieldMapping` 契约对齐；
 * - 供管理端可视化映射器、画布配置节点参数表单与任务提交统一复用。
 */

export type WorkflowFieldMapping = {
    id?: string;
    nodeId: string;
    classType?: string;
    fieldName: string;
    fieldType?: string;
    label?: string;
    role?: string;
    safeToOverride?: boolean;
    optionsSource?: string;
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
    min?: number | string;
    max?: number | string;
    step?: number | string;
};

export type WorkflowContractConfig = {
    kind?: "workflow" | "app" | string;
    workflowId?: string;
    title?: string;
    workflowJson?: Record<string, unknown>;
    workflowGraph?: Record<string, unknown>;
    fields?: WorkflowFieldMapping[];
    [key: string]: unknown;
};

function isRecord(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

/** 构造后端 `ResolveWorkflowFields` 约定的字段值键名：`field:<nodeId>:<fieldName>`。 */
export function workflowFieldValueKey(field: Pick<WorkflowFieldMapping, "nodeId" | "fieldName">): string {
    return `field:${String(field.nodeId || "").trim()}:${String(field.fieldName || "").trim()}`;
}

/** 从模型能力配置中提取规范化的工作流合同对象。 */
function extractWorkflowContract(capabilityConfig: Record<string, unknown> | null | undefined): WorkflowContractConfig | null {
    if (!isRecord(capabilityConfig)) return null;
    const raw = capabilityConfig.workflow;
    if (!isRecord(raw)) return null;
    return raw as WorkflowContractConfig;
}

/** 提取字段配置的默认值（优先级与后端 `firstWorkflowValue` 保持一致）。 */
export function workflowFieldDefaultValue(field: WorkflowFieldMapping): unknown {
    const candidates = [field.fieldValue, field.value, field.defaultValue, field.default];
    for (const candidate of candidates) {
        if (candidate === undefined || candidate === null) continue;
        if (typeof candidate === "string" && candidate.trim() === "") continue;
        return candidate;
    }
    return undefined;
}

/**
 * 筛选工作流中需要用户手动填写的自定义暴露参数：
 * - `enabled !== false`
 * - `source` 为空（未绑定 `prompt`/`referenceImage`/`size` 等标准画布槽位）
 * - 具备合法非空 `nodeId` 与 `fieldName`
 */
export function getCustomExposedWorkflowFields(
    capabilityConfig: Record<string, unknown> | null | undefined,
): WorkflowFieldMapping[] {
    const contract = extractWorkflowContract(capabilityConfig);
    if (!contract || !Array.isArray(contract.fields)) return [];
    const result: WorkflowFieldMapping[] = [];
    for (const item of contract.fields) {
        if (!isRecord(item)) continue;
        const field = item as WorkflowFieldMapping;
        if (field.enabled === false) continue;
        if (String(field.source || "").trim() !== "") continue;
        const nodeId = String(field.nodeId || "").trim();
        const fieldName = String(field.fieldName || "").trim();
        if (!nodeId || !fieldName) continue;
        result.push({ ...field, nodeId, fieldName });
    }
    return result;
}

/**
 * 按后端 `ResolveWorkflowFields` 契约组装 `fieldValues` 字典：
 * - 键名固定为 `field:<nodeId>:<fieldName>`；
 * - 跳过开启 `randomEnabled` 的字段（由后端在执行期生成安全随机数）；
 * - 仅写入用户显式填写且非空的自定义值，未填写时由后端回退到工作流默认值。
 */
export function buildWorkflowFieldValuesPayload(
    fields: readonly WorkflowFieldMapping[],
    values: Record<string, unknown> | null | undefined,
): Record<string, unknown> | undefined {
    if (!fields.length || !isRecord(values)) return undefined;
    const payload: Record<string, unknown> = {};
    for (const field of fields) {
        if (field.enabled === false || field.randomEnabled) continue;
        if (String(field.source || "").trim() !== "") continue;
        const key = workflowFieldValueKey(field);
        if (!Object.hasOwn(values, key)) continue;
        const raw = values[key];
        if (raw === undefined || raw === null) continue;
        if (typeof raw === "string" && raw.trim() === "") continue;
        payload[key] = raw;
    }
    return Object.keys(payload).length > 0 ? payload : undefined;
}
