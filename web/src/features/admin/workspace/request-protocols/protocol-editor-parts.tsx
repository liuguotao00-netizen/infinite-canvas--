
import { QuestionCircleOutlined } from "@ant-design/icons";
import { Alert, App, Button, Input, Modal, Select, Tooltip } from "antd";
import { Plus, Trash2 } from "lucide-react";

import { type RequestProtocolOperation } from "@/features/admin/services/api/request-protocols";
import { isProtocolObject, requestExpressionSource, requestSourceExpression, requestSources } from "./protocol-form";

/** 协议编辑器辅助块：标题/步骤标签与请求映射面板，主编辑器只保留整体编排。 */
export const pretty = (value: unknown) => JSON.stringify(value, null, 2);
export const tabLabel = (step: number, label: string) => (
    <span className="protocol-tab-label">
        <span className="protocol-tab-step">{step}</span>
        <span>{label}</span>
    </span>
);

export function ProtocolPanelTitle({ title, tip, as = "h3" }: { title: string; tip?: string; as?: "h3" | "h4" }) {
    const Heading = as;
    return (
        <Heading className="protocol-panel-title">
            <span>{title}</span>
            {tip ? (
                <Tooltip title={tip}>
                    <QuestionCircleOutlined className="protocol-panel-title-tip" aria-label={tip} />
                </Tooltip>
            ) : null}
        </Heading>
    );
}


export function RequestMappings({ operation, onChange, disabled, onAdvanced }: { operation: RequestProtocolOperation; onChange: (operation: RequestProtocolOperation) => void; disabled: boolean; onAdvanced: () => void }) {
    const { message } = App.useApp();
    const body = isProtocolObject(operation.body) ? operation.body : {};
    if (Object.keys(body).some((key) => key.startsWith("$")) || (operation.body !== undefined && !isProtocolObject(operation.body))) {
        return <Alert type="info" title="当前请求使用高级参数映射" description={<Button onClick={onAdvanced}>编辑完整 JSON，保留原有表达式</Button>} />;
    }
    const entries = Object.entries(body);
    const update = (index: number, field: string, expression: unknown) => {
        if (entries.some(([key], at) => at !== index && key === field)) {
            message.error("目标参数名不能重复");
            return;
        }
        onChange({ ...operation, body: Object.fromEntries(entries.map((entry, at) => (at === index ? [field, expression] : entry))) });
    };
    return (
        <div className="protocol-mapping-block">
            <div className="protocol-section-heading">
                <div>
                    <ProtocolPanelTitle as="h4" title="请求参数映射" tip="左侧填写供应商字段名，右侧选择业务数据来源。参考素材映射为地址列表；对象、条件、固定值和嵌套结构可在高级 JSON 中设置。" />
                </div>
                <Button
                    size="small"
                    disabled={disabled}
                    icon={<Plus size={14} />}
                    onClick={() => {
                        let field = "field_" + (entries.length + 1);
                        while (Object.hasOwn(body, field)) field += "_";
                        onChange({ ...operation, body: { ...body, [field]: requestSourceExpression("model") } });
                    }}
                >
                    添加参数
                </Button>
            </div>
            <div className="protocol-mapping-head">
                <span>供应商参数名</span>
                <span>取值来源</span>
                <span />
            </div>
            {entries.map(([field, expression], index) => (
                <div className="protocol-mapping-row" key={index}>
                    <Input aria-label={"参数 " + (index + 1) + " 名称"} value={field} disabled={disabled} onChange={(event) => update(index, event.target.value, expression)} />
                    <Select
                        aria-label={"参数 " + (index + 1) + " 来源"}
                        value={requestExpressionSource(expression)}
                        disabled={disabled}
                        options={[...requestSources, { value: "advanced", label: "高级表达式（保留）", disabled: true }]}
                        onChange={(source) => update(index, field, requestSourceExpression(source))}
                    />
                    <Button type="text" aria-label={"删除参数 " + (index + 1)} disabled={disabled} icon={<Trash2 size={15} />} onClick={() => onChange({ ...operation, body: Object.fromEntries(entries.filter((_, at) => at !== index)) })} />
                </div>
            ))}
        </div>
    );
}

/** 高级 JSON 编辑弹窗：直接编辑完整协议定义，应用后仍需重新校验才能发布。 */
export function ProtocolAdvancedJsonModal({
    open,
    value,
    readOnly,
    onChange,
    onClose,
    onApply,
}: {
    open: boolean;
    value: string;
    readOnly: boolean;
    onChange: (value: string) => void;
    onClose: () => void;
    onApply: (value: string) => void;
}) {
    return (
        <Modal open={open} title="高级 JSON · 完整协议定义" width={900} onCancel={onClose} okText={readOnly ? "关闭" : "应用到表单"} cancelText="取消" onOk={() => onApply(value)}>
            <p className="protocol-hint">高级修改保留完整映射；应用后需重新校验，再发布新版本。</p>
            <Input.TextArea aria-label="完整协议 JSON" className="protocol-json" rows={22} readOnly={readOnly} value={value} onChange={(event) => onChange(event.target.value)} />
        </Modal>
    );
}
