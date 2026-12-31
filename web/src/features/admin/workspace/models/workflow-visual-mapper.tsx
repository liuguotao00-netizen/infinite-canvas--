import { useMemo, useRef, useState } from "react";
import {
    App,
    Button,
    Checkbox,
    Collapse,
    Empty,
    Flex,
    Input,
    InputNumber,
    Modal,
    Select,
    Slider,
    Space,
    Switch,
    Tag,
    Typography,
} from "antd";
import { Code2, FileUp, GitBranch, Plus, RefreshCw, Sparkles, Trash2 } from "lucide-react";

import { inspectAdminComfyBridge, inspectAdminRunningHub } from "@/features/admin/services/channels";
import { queryErrorMessage } from "@/shared/api/client";
import { workflowProviderFromProtocol } from "@/shared/lib/model-channel";
import {
    getCustomExposedWorkflowFields,
    workflowFieldDefaultValue,
    workflowFieldValueKey,
    type WorkflowContractConfig,
    type WorkflowFieldMapping,
} from "@/shared/lib/workflow-fields";

import {
    WORKFLOW_CONTROL_OPTIONS,
    WORKFLOW_SOURCE_OPTIONS,
    alignWorkflowFieldTypeToInt,
    buildFieldMappingFromInput,
    computeWorkflowGraphLayers,
    parseComfyWorkflowNodes,
    resolveWorkflowFieldControlType,
    translateComfyNodeType,
    type ComfyWorkflowNodeInput,
    type ParsedComfyWorkflowNode,
    type WorkflowControlType,
} from "./comfy-workflow-domain";

type WorkflowVisualMapperProps = {
    valueText: string;
    onChangeText: (next: string) => void;
    protocol?: string;
    capability?: string;
    channelId?: string;
    bridgeId?: string;
    channelBaseUrl?: string;
    modelKey?: string;
};

function isPlainObject(value: unknown): value is Record<string, unknown> {
    return Boolean(value) && typeof value === "object" && !Array.isArray(value);
}

function parseRootConfig(text: string): Record<string, unknown> {
    try {
        const parsed: unknown = JSON.parse(text || "{}");
        if (isPlainObject(parsed)) return parsed;
    } catch {
        // 忽略非法 JSON，回退默认骨架
    }
    return { version: 1 };
}

function readWorkflowContract(text: string): WorkflowContractConfig {
    const root = parseRootConfig(text);
    const raw = isPlainObject(root.workflow) ? (root.workflow as WorkflowContractConfig) : {};
    return {
        ...raw,
        kind: typeof raw.kind === "string" && raw.kind.trim() ? raw.kind : "workflow",
        fields: Array.isArray(raw.fields) ? (raw.fields as WorkflowFieldMapping[]) : [],
        workflowJson: isPlainObject(raw.workflowJson) ? raw.workflowJson : undefined,
    };
}

function formatInputPreview(value: unknown): string {
    if (typeof value === "boolean") return value ? "开启 (true)" : "关闭 (false)";
    if (typeof value === "number") return String(value);
    if (typeof value === "string") return value.length > 36 ? `${value.slice(0, 36)}…` : value || "（空字符串）";
    return JSON.stringify(value);
}

function fieldIdentity(nodeId: string, fieldName: string): string {
    return `${String(nodeId || "").trim()}:${String(fieldName || "").trim()}`;
}

/** 轻量 SVG 节点拓扑预览：展示中文节点名、连线流向与已暴露参数高亮。 */
function WorkflowDagPreview({
    workflowJson,
    exposedNodeIds,
}: {
    workflowJson?: Record<string, unknown>;
    exposedNodeIds: Set<string>;
}) {
    const layout = useMemo(() => computeWorkflowGraphLayers(workflowJson), [workflowJson]);
    if (!layout.nodes.length) {
        return (
            <Empty
                image={Empty.PRESENTED_IMAGE_SIMPLE}
                description="上传或粘贴 ComfyUI API JSON 后自动生成节点拓扑预览"
            />
        );
    }
    const nodeById = new Map(layout.nodes.map((n) => [n.nodeId, n]));
    return (
        <div className="overflow-x-auto rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] p-2">
            <svg
                width={layout.width}
                height={layout.height}
                viewBox={`0 0 ${layout.width} ${layout.height}`}
                className="block"
                role="img"
                aria-label="ComfyUI 工作流节点拓扑图"
            >
                <defs>
                    <marker
                        id="wf-dag-arrow"
                        markerWidth="8"
                        markerHeight="6"
                        refX="7"
                        refY="3"
                        orient="auto"
                    >
                        <path d="M0,0 L8,3 L0,6 Z" fill="var(--ant-color-text-quaternary)" />
                    </marker>
                </defs>
                {layout.edges.map((edge) => {
                    const from = nodeById.get(edge.fromNodeId);
                    const to = nodeById.get(edge.toNodeId);
                    if (!from || !to) return null;
                    const x1 = from.x + from.width;
                    const y1 = from.y + from.height / 2;
                    const x2 = to.x;
                    const y2 = to.y + to.height / 2;
                    const dx = Math.max(24, Math.abs(x2 - x1) * 0.45);
                    return (
                        <path
                            key={edge.id}
                            d={`M ${x1} ${y1} C ${x1 + dx} ${y1}, ${x2 - dx} ${y2}, ${x2} ${y2}`}
                            fill="none"
                            stroke="var(--ant-color-border)"
                            strokeWidth={1.5}
                            markerEnd="url(#wf-dag-arrow)"
                        />
                    );
                })}
                {layout.nodes.map((node) => {
                    const hasExposed = exposedNodeIds.has(node.nodeId);
                    return (
                        <g key={node.nodeId} transform={`translate(${node.x}, ${node.y})`}>
                            <rect
                                width={node.width}
                                height={node.height}
                                rx={8}
                                fill="var(--ant-color-bg-container)"
                                stroke={hasExposed ? "var(--ant-color-primary)" : "var(--ant-color-border)"}
                                strokeWidth={hasExposed ? 1.8 : 1}
                            />
                            <text
                                x={10}
                                y={22}
                                fontSize={12}
                                fontWeight={600}
                                fill="var(--ant-color-text)"
                            >
                                {node.chineseName.length > 13 ? `${node.chineseName.slice(0, 13)}…` : node.chineseName}
                            </text>
                            <text
                                x={10}
                                y={40}
                                fontSize={10}
                                fill="var(--ant-color-text-secondary)"
                            >
                                #{node.nodeId} · {node.inputCount} 个可配参数
                            </text>
                        </g>
                    );
                })}
            </svg>
        </div>
    );
}

/** 实时参数表单预览：直观展示画布用户在「工作流参数」弹层中看到的自定义参数。 */
function LiveCustomFieldsPreview({ fields }: { fields: WorkflowFieldMapping[] }) {
    const [previewValues, setPreviewValues] = useState<Record<string, unknown>>({});

    if (!fields.length) {
        return (
            <Typography.Text type="secondary" className="block text-xs">
                当前未配置需要用户在画布手动填写的自定义暴露参数（绑定了提示词/参考图等标准槽位的字段会自动从画布连线取值）。
            </Typography.Text>
        );
    }

    return (
        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            {fields.map((field) => {
                const key = workflowFieldValueKey(field);
                const control = resolveWorkflowFieldControlType(field);
                const fallback = workflowFieldDefaultValue(field);
                const value = Object.hasOwn(previewValues, key) ? previewValues[key] : fallback;
                const setVal = (next: unknown) => setPreviewValues((prev) => ({ ...prev, [key]: next }));
                const min = field.min !== undefined ? Number(field.min) : undefined;
                const max = field.max !== undefined ? Number(field.max) : undefined;
                const step = field.step !== undefined ? Number(field.step) : undefined;

                return (
                    <div
                        key={key}
                        className="rounded-md border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-bg-container)] p-2.5"
                    >
                        <Flex align="center" justify="space-between" gap={8} className="mb-1.5">
                            <span className="text-xs font-medium">{field.label || field.fieldName}</span>
                            {field.randomEnabled ? (
                                <Tag color="blue" className="!m-0 !text-[10px]">
                                    执行时自动随机
                                </Tag>
                            ) : (
                                <span className="font-mono text-[10px] opacity-50">
                                    #{field.nodeId}.{field.fieldName}
                                </span>
                            )}
                        </Flex>
                        {field.randomEnabled ? (
                            <Typography.Text type="secondary" className="text-xs">
                                已启用随机种子，每次运行由服务端自动生成安全随机值。
                            </Typography.Text>
                        ) : control === "boolean" ? (
                            <Switch size="small" checked={Boolean(value)} onChange={(checked) => setVal(checked)} />
                        ) : control === "select" ? (
                            <Select
                                size="small"
                                className="w-full"
                                value={value !== undefined ? String(value) : undefined}
                                options={(field.options || []).map((opt) => ({
                                    label: String(opt),
                                    value: String(opt),
                                }))}
                                onChange={(next) => setVal(next)}
                            />
                        ) : control === "slider" && Number.isFinite(min) && Number.isFinite(max) ? (
                            <Flex align="center" gap={8}>
                                <Slider
                                    className="flex-1"
                                    min={min}
                                    max={max}
                                    step={Number.isFinite(step) && step! > 0 ? step : 1}
                                    value={Number.isFinite(Number(value)) ? Number(value) : min}
                                    onChange={(next) => setVal(next)}
                                />
                                <InputNumber
                                    size="small"
                                    style={{ width: 72 }}
                                    min={min}
                                    max={max}
                                    step={Number.isFinite(step) && step! > 0 ? step : 1}
                                    value={Number.isFinite(Number(value)) ? Number(value) : min}
                                    onChange={(next) => setVal(next)}
                                />
                            </Flex>
                        ) : control === "number" ? (
                            <InputNumber
                                size="small"
                                className="!w-full"
                                min={Number.isFinite(min) ? min : undefined}
                                max={Number.isFinite(max) ? max : undefined}
                                step={Number.isFinite(step) && step! > 0 ? step : undefined}
                                value={Number.isFinite(Number(value)) ? Number(value) : undefined}
                                onChange={(next) => setVal(next)}
                            />
                        ) : control === "textarea" ? (
                            <Input.TextArea
                                rows={2}
                                size="small"
                                value={value !== undefined ? String(value) : ""}
                                onChange={(e) => setVal(e.target.value)}
                            />
                        ) : (
                            <Input
                                size="small"
                                value={value !== undefined ? String(value) : ""}
                                onChange={(e) => setVal(e.target.value)}
                            />
                        )}
                    </div>
                );
            })}
        </div>
    );
}

/**
 * 管理端 ComfyUI / RunningHub 可视化节点中文化映射器：
 * - 支持上传 `.json`、粘贴 ComfyUI API JSON，或调用后端 `/inspect` 探查解析；
 * - 提供轻量 SVG DAG 预览、中文节点输入勾选、已暴露字段精细配置、画布表单实时预览与高级 JSON 源码入口。
 */
export function WorkflowVisualMapper({
    valueText,
    onChangeText,
    protocol = "",
    capability = "image",
    channelId = "",
    bridgeId = "",
    channelBaseUrl = "",
    modelKey = "",
}: WorkflowVisualMapperProps) {
    const { message } = App.useApp();
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const [pasteModalOpen, setPasteModalOpen] = useState(false);
    const [pasteDraft, setPasteDraft] = useState("");
    const [inspecting, setInspecting] = useState(false);
    const [rawJsonDraft, setRawJsonDraft] = useState<string | null>(null);

    const provider = workflowProviderFromProtocol(protocol);
    const contract = useMemo(() => readWorkflowContract(valueText), [valueText]);
    const fields = useMemo(() => contract.fields || [], [contract.fields]);
    const parsedNodes = useMemo(() => parseComfyWorkflowNodes(contract.workflowJson), [contract.workflowJson]);

    const exposedFieldMap = useMemo(() => {
        const map = new Map<string, WorkflowFieldMapping>();
        for (const f of fields) {
            map.set(fieldIdentity(f.nodeId, f.fieldName), f);
        }
        return map;
    }, [fields]);

    const exposedNodeIds = useMemo(() => new Set(fields.map((f) => String(f.nodeId || "").trim())), [fields]);

    const customPreviewFields = useMemo(
        () => getCustomExposedWorkflowFields({ workflow: contract }),
        [contract],
    );

    const commitContract = (nextWorkflow: WorkflowContractConfig) => {
        const root = parseRootConfig(valueText);
        root.workflow = nextWorkflow;
        onChangeText(JSON.stringify(root, null, 2));
        setRawJsonDraft(null);
    };

    const importComfyWorkflowJson = (rawText: string) => {
        let parsed: unknown;
        try {
            parsed = JSON.parse(rawText);
        } catch {
            message.error("JSON 格式无效，请粘贴 ComfyUI 导出的 API 格式 JSON");
            return false;
        }
        if (!isPlainObject(parsed)) {
            message.error("工作流 JSON 根节点必须为对象（节点 ID -> 节点配置）");
            return false;
        }
        const nodes = parseComfyWorkflowNodes(parsed);
        if (!nodes.length) {
            message.warning("未识别到有效的 ComfyUI API 节点（需包含 class_type 与 inputs）");
            return false;
        }
        // 自动勾选带标准槽位建议的核心字段（提示词/参考图/种子）以便开箱即用，同时保留已有手动映射
        const nextFields = [...fields];
        const existingKeys = new Set(nextFields.map((f) => fieldIdentity(f.nodeId, f.fieldName)));
        for (const node of nodes) {
            for (const inp of node.inputs) {
                const id = fieldIdentity(node.nodeId, inp.fieldName);
                if (existingKeys.has(id)) continue;
                if (inp.suggestedSource || inp.randomRecommended) {
                    nextFields.push(buildFieldMappingFromInput(node, inp));
                    existingKeys.add(id);
                }
            }
        }
        commitContract({
            ...contract,
            kind: contract.kind || "workflow",
            workflowJson: parsed,
            fields: nextFields,
        });
        message.success(`已解析 ${nodes.length} 个 ComfyUI 节点`);
        return true;
    };

    const handleUploadFile = (file: File) => {
        const reader = new FileReader();
        reader.onload = () => {
            const text = typeof reader.result === "string" ? reader.result : "";
            importComfyWorkflowJson(text);
        };
        reader.onerror = () => message.error("读取工作流 JSON 文件失败");
        reader.readAsText(file, "utf-8");
    };

    const handleInspectUpstream = async () => {
        setInspecting(true);
        try {
            if (provider === "comfyui") {
                if (!bridgeId.trim()) {
                    message.warning("当前渠道尚未绑定 Comfy Bridge，请先在渠道配置中关联 Bridge 或直接上传本地 JSON");
                    return;
                }
                const result = await inspectAdminComfyBridge({
                    bridgeId: bridgeId.trim(),
                    workflowId: contract.workflowId || modelKey || "",
                    workflowJson: contract.workflowJson,
                    capability,
                });
                commitContract({
                    ...contract,
                    workflowJson: result.workflowJson || contract.workflowJson,
                    workflowGraph: result.workflowGraph || contract.workflowGraph,
                    fields: Array.isArray(result.fields)
                        ? (result.fields as WorkflowFieldMapping[])
                        : contract.fields,
                });
                message.success("已通过 Comfy Bridge 完成工作流探查解析");
            } else if (provider === "runninghub") {
                const wfId = String(contract.workflowId || modelKey || "").trim();
                if (!wfId) {
                    message.warning("请先填写工作流 ID（或模型标识）后再执行 RunningHub 探查");
                    return;
                }
                const result = await inspectAdminRunningHub({
                    channel: { id: channelId || undefined, baseUrl: channelBaseUrl || undefined },
                    input: {
                        baseUrl: channelBaseUrl || undefined,
                        kind: contract.kind || "workflow",
                        workflowId: wfId,
                        capability,
                    },
                });
                commitContract({
                    ...contract,
                    kind: result.kind || contract.kind || "workflow",
                    workflowId: result.workflowId || wfId,
                    title: result.title || contract.title,
                    workflowJson: result.workflowJson || contract.workflowJson,
                    fields: Array.isArray(result.fields)
                        ? (result.fields as WorkflowFieldMapping[])
                        : contract.fields,
                });
                message.success("已完成 RunningHub 工作流字段探查");
            }
        } catch (error) {
            message.error(queryErrorMessage(error, "探查工作流失败") || "探查工作流失败");
        } finally {
            setInspecting(false);
        }
    };

    const toggleExposeInput = (node: ParsedComfyWorkflowNode, input: ComfyWorkflowNodeInput, checked: boolean) => {
        const key = fieldIdentity(node.nodeId, input.fieldName);
        if (checked) {
            if (exposedFieldMap.has(key)) return;
            commitContract({
                ...contract,
                fields: [...fields, buildFieldMappingFromInput(node, input)],
            });
        } else {
            commitContract({
                ...contract,
                fields: fields.filter((f) => fieldIdentity(f.nodeId, f.fieldName) !== key),
            });
        }
    };

    const updateFieldAt = (index: number, patch: Partial<WorkflowFieldMapping>) => {
        const next = fields.map((item, idx) => (idx === index ? { ...item, ...patch } : item));
        commitContract({ ...contract, fields: next });
    };

    const removeFieldAt = (index: number) => {
        commitContract({ ...contract, fields: fields.filter((_, idx) => idx !== index) });
    };

    const addManualField = () => {
        const next: WorkflowFieldMapping = {
            id: `manual:${Date.now()}`,
            nodeId: "",
            fieldName: "",
            fieldType: "STRING",
            label: "自定义参数",
            role: "text",
            source: "",
            enabled: true,
        };
        commitContract({ ...contract, fields: [...fields, next] });
    };

    const currentRawJson = rawJsonDraft ?? JSON.stringify(contract, null, 2);

    return (
        <div className="space-y-4">
            {/* 1. 顶部工作流导入与探查工具栏 */}
            <div className="rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] p-3">
                <Flex align="center" justify="space-between" gap={12} wrap="wrap">
                    <Space size={8} wrap>
                        <input
                            ref={fileInputRef}
                            type="file"
                            accept=".json,application/json"
                            className="hidden"
                            onChange={(e) => {
                                const file = e.target.files?.[0];
                                if (file) handleUploadFile(file);
                                e.target.value = "";
                            }}
                        />
                        <Button
                            size="small"
                            icon={<FileUp size={13} />}
                            onClick={() => fileInputRef.current?.click()}
                        >
                            上传 API JSON
                        </Button>
                        <Button
                            size="small"
                            icon={<Code2 size={13} />}
                            onClick={() => {
                                setPasteDraft(contract.workflowJson ? JSON.stringify(contract.workflowJson, null, 2) : "");
                                setPasteModalOpen(true);
                            }}
                        >
                            粘贴工作流 JSON
                        </Button>
                        {provider === "comfyui" || provider === "runninghub" ? (
                            <Button
                                size="small"
                                type="primary"
                                ghost
                                loading={inspecting}
                                icon={<RefreshCw size={13} />}
                                onClick={() => void handleInspectUpstream()}
                            >
                                {provider === "comfyui" ? "从 Comfy Bridge 探查" : "探查 RunningHub 字段"}
                            </Button>
                        ) : null}
                    </Space>
                    <Space size={8} wrap>
                        <Select
                            size="small"
                            style={{ width: 120 }}
                            value={contract.kind || "workflow"}
                            options={[
                                { value: "workflow", label: "工作流 (workflow)" },
                                { value: "app", label: "应用 (app)" },
                            ]}
                            onChange={(kind) => commitContract({ ...contract, kind })}
                        />
                        <Input
                            size="small"
                            style={{ width: 180 }}
                            placeholder="工作流 ID（可选）"
                            value={contract.workflowId || ""}
                            onChange={(e) => commitContract({ ...contract, workflowId: e.target.value })}
                        />
                    </Space>
                </Flex>
            </div>

            {/* 2. 轻量 SVG DAG 节点拓扑预览 */}
            <div>
                <Flex align="center" justify="space-between" className="mb-1.5">
                    <Space size={6}>
                        <GitBranch size={14} />
                        <span className="text-xs font-semibold">节点拓扑预览</span>
                        <Tag className="!m-0 !text-[11px]">{parsedNodes.length} 个节点</Tag>
                    </Space>
                    <Typography.Text type="secondary" className="text-[11px]">
                        蓝框表示已勾选暴露参数的节点
                    </Typography.Text>
                </Flex>
                <WorkflowDagPreview workflowJson={contract.workflowJson} exposedNodeIds={exposedNodeIds} />
            </div>

            {/* 3. 按中文节点名分组的可折叠输入勾选列表 */}
            {parsedNodes.length > 0 ? (
                <div>
                    <Flex align="center" justify="space-between" className="mb-1.5">
                        <span className="text-xs font-semibold">节点参数中文化映射（勾选即暴露）</span>
                        <Typography.Text type="secondary" className="text-[11px]">
                            已自动过滤节点连线，仅展示可配置标量参数
                        </Typography.Text>
                    </Flex>
                    <Collapse
                        size="small"
                        items={parsedNodes
                            .filter((node) => node.inputs.length > 0)
                            .map((node) => {
                                const exposedCount = node.inputs.filter((inp) =>
                                    exposedFieldMap.has(fieldIdentity(node.nodeId, inp.fieldName)),
                                ).length;
                                return {
                                    key: node.nodeId,
                                    label: (
                                        <Flex align="center" justify="space-between" gap={8} className="pr-2">
                                            <Space size={6} wrap>
                                                <span className="text-xs font-medium">{node.chineseName}</span>
                                                <Typography.Text type="secondary" className="font-mono text-[11px]">
                                                    #{node.nodeId} · {node.classType}
                                                </Typography.Text>
                                            </Space>
                                            <Tag color={exposedCount > 0 ? "blue" : "default"} className="!m-0 !text-[11px]">
                                                已暴露 {exposedCount}/{node.inputs.length}
                                            </Tag>
                                        </Flex>
                                    ),
                                    children: (
                                        <div className="grid grid-cols-1 gap-2 md:grid-cols-2">
                                            {node.inputs.map((inp) => {
                                                const checked = exposedFieldMap.has(fieldIdentity(node.nodeId, inp.fieldName));
                                                return (
                                                    <div
                                                        key={inp.fieldName}
                                                        className="flex items-start justify-between gap-2 rounded border border-[var(--ant-color-border-secondary)] px-2.5 py-1.5"
                                                    >
                                                        <Checkbox
                                                            checked={checked}
                                                            onChange={(e) => toggleExposeInput(node, inp, e.target.checked)}
                                                        >
                                                            <div className="leading-tight">
                                                                <div className="text-xs font-medium">{inp.label}</div>
                                                                <div className="font-mono text-[11px] opacity-55">
                                                                    {inp.fieldName} = {formatInputPreview(inp.rawValue)}
                                                                </div>
                                                            </div>
                                                        </Checkbox>
                                                        {inp.suggestedSource ? (
                                                            <Tag color="geekblue" className="!m-0 shrink-0 !text-[10px]">
                                                                推荐:{inp.suggestedSource}
                                                            </Tag>
                                                        ) : null}
                                                    </div>
                                                );
                                            })}
                                        </div>
                                    ),
                                };
                            })}
                    />
                </div>
            ) : null}

            {/* 4. 已暴露字段配置表 */}
            <div>
                <Flex align="center" justify="space-between" className="mb-2">
                    <Space size={6}>
                        <span className="text-xs font-semibold">已暴露字段配置（{fields.length}）</span>
                        <Typography.Text type="secondary" className="text-[11px]">
                            未绑定标准槽位的字段会自动展示在画布「工作流参数」弹层中
                        </Typography.Text>
                    </Space>
                    <Button size="small" icon={<Plus size={12} />} onClick={addManualField}>
                        手动新增字段
                    </Button>
                </Flex>

                {fields.length === 0 ? (
                    <div className="rounded-lg border border-dashed border-[var(--ant-color-border)] p-4 text-center">
                        <Typography.Text type="secondary" className="text-xs">
                            暂未暴露任何参数，请从上方节点列表勾选或点击「手动新增字段」。
                        </Typography.Text>
                    </div>
                ) : (
                    <div className="space-y-2">
                        {fields.map((field, idx) => {
                            const controlType = resolveWorkflowFieldControlType(field);
                            const isNumeric = controlType === "number" || controlType === "slider";
                            const isIntField = String(field.fieldType || "").trim().toUpperCase() === "INT";
                            return (
                                <div
                                    key={`${field.nodeId}:${field.fieldName}:${idx}`}
                                    className="rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-bg-container)] p-2.5"
                                >
                                    <div className="grid grid-cols-1 gap-2 md:grid-cols-12">
                                        <div className="md:col-span-2">
                                            <div className="mb-0.5 text-[11px] opacity-60">节点 ID / 类型</div>
                                            <Input
                                                size="small"
                                                placeholder="nodeId"
                                                value={field.nodeId}
                                                onChange={(e) => updateFieldAt(idx, { nodeId: e.target.value })}
                                            />
                                            {field.classType ? (
                                                <div className="mt-0.5 truncate text-[10px] opacity-55">
                                                    {translateComfyNodeType(field.classType)}
                                                </div>
                                            ) : null}
                                        </div>
                                        <div className="md:col-span-2">
                                            <div className="mb-0.5 text-[11px] opacity-60">原始字段名</div>
                                            <Input
                                                size="small"
                                                className="font-mono"
                                                placeholder="fieldName"
                                                value={field.fieldName}
                                                onChange={(e) => updateFieldAt(idx, { fieldName: e.target.value })}
                                            />
                                        </div>
                                        <div className="md:col-span-2">
                                            <div className="mb-0.5 text-[11px] opacity-60">中文展示名</div>
                                            <Input
                                                size="small"
                                                placeholder="展示名"
                                                value={field.label || ""}
                                                onChange={(e) => updateFieldAt(idx, { label: e.target.value })}
                                            />
                                        </div>
                                        <div className="md:col-span-2">
                                            <div className="mb-0.5 text-[11px] opacity-60">控件类型</div>
                                            <Select
                                                size="small"
                                                className="w-full"
                                                value={controlType}
                                                options={WORKFLOW_CONTROL_OPTIONS.map((opt) => ({
                                                    value: opt.value,
                                                    label: opt.label,
                                                }))}
                                                onChange={(nextControl: WorkflowControlType) => {
                                                    const matched = WORKFLOW_CONTROL_OPTIONS.find((o) => o.value === nextControl);
                                                    const keepInt =
                                                        isIntField && (nextControl === "number" || nextControl === "slider");
                                                    updateFieldAt(idx, {
                                                        role: nextControl,
                                                        fieldType: keepInt ? "INT" : matched?.fieldType || field.fieldType,
                                                    });
                                                }}
                                            />
                                        </div>
                                        <div className="md:col-span-3">
                                            <div className="mb-0.5 text-[11px] opacity-60">画布标准槽位绑定</div>
                                            <Select
                                                size="small"
                                                className="w-full"
                                                showSearch
                                                optionFilterProp="label"
                                                value={field.source || ""}
                                                options={WORKFLOW_SOURCE_OPTIONS.map((opt) => ({
                                                    value: opt.value,
                                                    label: opt.label,
                                                }))}
                                                onChange={(source) => updateFieldAt(idx, { source })}
                                            />
                                        </div>
                                        <div className="flex items-end justify-end gap-1 md:col-span-1">
                                            <Switch
                                                size="small"
                                                checked={field.enabled !== false}
                                                onChange={(enabled) => updateFieldAt(idx, { enabled })}
                                            />
                                            <Button
                                                size="small"
                                                type="text"
                                                danger
                                                icon={<Trash2 size={13} />}
                                                onClick={() => removeFieldAt(idx)}
                                            />
                                        </div>
                                    </div>

                                    {/* 第二行：默认值、数值区间/步进、下拉选项与随机种子开关 */}
                                    <div className="mt-2 flex flex-wrap items-center gap-3 border-t border-[var(--ant-color-border-secondary)] pt-2 text-xs">
                                        <Space size={6}>
                                            <span className="opacity-60">默认值</span>
                                            {controlType === "boolean" ? (
                                                <Switch
                                                    size="small"
                                                    checked={Boolean(field.fieldValue)}
                                                    onChange={(val) => updateFieldAt(idx, { fieldValue: val })}
                                                />
                                            ) : isNumeric ? (
                                                <InputNumber
                                                    size="small"
                                                    style={{ width: 96 }}
                                                    precision={isIntField ? 0 : undefined}
                                                    value={
                                                        field.fieldValue !== undefined && field.fieldValue !== ""
                                                            ? Number(field.fieldValue)
                                                            : undefined
                                                    }
                                                    onChange={(val) => updateFieldAt(idx, { fieldValue: val ?? undefined })}
                                                />
                                            ) : (
                                                <Input
                                                    size="small"
                                                    style={{ width: 150 }}
                                                    value={field.fieldValue !== undefined ? String(field.fieldValue) : ""}
                                                    onChange={(e) => updateFieldAt(idx, { fieldValue: e.target.value })}
                                                />
                                            )}
                                        </Space>

                                        {isNumeric ? (
                                            <>
                                                <Space size={4}>
                                                    <span className="opacity-60">类型</span>
                                                    <Select<"INT" | "NUMBER">
                                                        size="small"
                                                        style={{ width: 112 }}
                                                        value={isIntField ? "INT" : "NUMBER"}
                                                        options={[
                                                            { value: "INT", label: "整数 (INT)" },
                                                            { value: "NUMBER", label: "数值 (NUMBER)" },
                                                        ]}
                                                        onChange={(nextType) => {
                                                            if (nextType === "INT") {
                                                                updateFieldAt(idx, alignWorkflowFieldTypeToInt(field));
                                                            } else {
                                                                updateFieldAt(idx, { fieldType: "NUMBER" });
                                                            }
                                                        }}
                                                    />
                                                </Space>
                                                <Space size={4}>
                                                    <span className="opacity-60">最小</span>
                                                    <InputNumber
                                                        size="small"
                                                        style={{ width: 76 }}
                                                        precision={isIntField ? 0 : undefined}
                                                        value={field.min !== undefined ? Number(field.min) : undefined}
                                                        onChange={(val) => updateFieldAt(idx, { min: val ?? undefined })}
                                                    />
                                                </Space>
                                                <Space size={4}>
                                                    <span className="opacity-60">最大</span>
                                                    <InputNumber
                                                        size="small"
                                                        style={{ width: 92 }}
                                                        precision={isIntField ? 0 : undefined}
                                                        value={field.max !== undefined ? Number(field.max) : undefined}
                                                        onChange={(val) => updateFieldAt(idx, { max: val ?? undefined })}
                                                    />
                                                </Space>
                                                <Space size={4}>
                                                    <span className="opacity-60">步进</span>
                                                    <InputNumber
                                                        size="small"
                                                        style={{ width: 68 }}
                                                        min={isIntField ? 1 : undefined}
                                                        precision={isIntField ? 0 : undefined}
                                                        value={field.step !== undefined ? Number(field.step) : undefined}
                                                        onChange={(val) => updateFieldAt(idx, { step: val ?? undefined })}
                                                    />
                                                </Space>
                                                <Checkbox
                                                    checked={Boolean(field.randomEnabled)}
                                                    onChange={(e) => updateFieldAt(idx, { randomEnabled: e.target.checked })}
                                                >
                                                    <span className="text-xs">自动随机种子</span>
                                                </Checkbox>
                                            </>
                                        ) : null}

                                        {controlType === "select" ? (
                                            <Space size={6} className="min-w-[220px] flex-1">
                                                <span className="shrink-0 opacity-60">选项（逗号分隔）</span>
                                                <Input
                                                    size="small"
                                                    placeholder="euler, dpmpp_2m, uni_pc"
                                                    value={Array.isArray(field.options) ? field.options.map(String).join(", ") : ""}
                                                    onChange={(e) =>
                                                        updateFieldAt(idx, {
                                                            options: e.target.value
                                                                .split(/[,，\n]+/)
                                                                .map((s) => s.trim())
                                                                .filter(Boolean),
                                                        })
                                                    }
                                                />
                                            </Space>
                                        ) : null}
                                    </div>
                                </div>
                            );
                        })}
                    </div>
                )}
            </div>

            {/* 5. 实时生成的画布参数表单预览 */}
            <div className="rounded-lg border border-[var(--ant-color-border-secondary)] bg-[var(--ant-color-fill-quaternary)] p-3">
                <Space size={6} className="mb-2">
                    <Sparkles size={13} />
                    <span className="text-xs font-semibold">画布自定义参数表单实时预览</span>
                    <Tag className="!m-0 !text-[11px]">{customPreviewFields.length} 项</Tag>
                </Space>
                <LiveCustomFieldsPreview fields={customPreviewFields} />
            </div>

            {/* 6. 底部折叠的高级 JSON 源码入口 */}
            <Collapse
                size="small"
                items={[
                    {
                        key: "raw-json",
                        label: (
                            <Space size={6}>
                                <Code2 size={13} />
                                <span className="text-xs">高级 JSON 源码（capabilityConfig.workflow）</span>
                            </Space>
                        ),
                        children: (
                            <div className="space-y-2">
                                <Input.TextArea
                                    rows={12}
                                    className="font-mono text-xs"
                                    value={currentRawJson}
                                    onChange={(e) => setRawJsonDraft(e.target.value)}
                                />
                                <Flex justify="end" gap={8}>
                                    {rawJsonDraft !== null ? (
                                        <Button size="small" onClick={() => setRawJsonDraft(null)}>
                                            还原
                                        </Button>
                                    ) : null}
                                    <Button
                                        size="small"
                                        type="primary"
                                        disabled={rawJsonDraft === null}
                                        onClick={() => {
                                            try {
                                                const parsed: unknown = JSON.parse(currentRawJson || "{}");
                                                if (!isPlainObject(parsed)) {
                                                    message.error("workflow 合同必须为 JSON 对象");
                                                    return;
                                                }
                                                commitContract(parsed as WorkflowContractConfig);
                                                message.success("已应用工作流 JSON 源码");
                                            } catch {
                                                message.error("JSON 语法错误，无法应用");
                                            }
                                        }}
                                    >
                                        应用源码
                                    </Button>
                                </Flex>
                            </div>
                        ),
                    },
                ]}
            />

            {/* 粘贴 ComfyUI API JSON 弹窗 */}
            <Modal
                title="粘贴 ComfyUI API 工作流 JSON"
                open={pasteModalOpen}
                width={680}
                okText="解析工作流"
                cancelText="取消"
                onCancel={() => setPasteModalOpen(false)}
                onOk={() => {
                    if (importComfyWorkflowJson(pasteDraft)) {
                        setPasteModalOpen(false);
                    }
                }}
            >
                <Typography.Paragraph type="secondary" className="!mb-2 text-xs">
                    请在 ComfyUI 菜单开启 Dev Mode 后点击「Save (API Format)」导出 JSON 并粘贴到下方。
                </Typography.Paragraph>
                <Input.TextArea
                    rows={14}
                    className="font-mono text-xs"
                    placeholder='{"3": {"class_type": "KSampler", "inputs": {"seed": 12345, "steps": 20, "cfg": 7}}}'
                    value={pasteDraft}
                    onChange={(e) => setPasteDraft(e.target.value)}
                />
            </Modal>
        </div>
    );
}
