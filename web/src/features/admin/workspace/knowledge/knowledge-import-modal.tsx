import { FileCode2, FileText, FileUp, X } from "lucide-react";
import { Alert, AutoComplete, Button, Col, Flex, Form, Input, Modal, Radio, Row, Select, Space, Tag, Typography, theme } from "antd";
import { type ChangeEvent, useEffect, useRef, useState } from "react";

import type { AdminKnowledgeImportPayload, AdminKnowledgeImportResponse } from "@/features/admin";
import type { KnowledgeReviewStatus, KnowledgeSourceItem } from "@/shared/types/knowledge";

import { KNOWLEDGE_DOMAIN_OPTIONS, KNOWLEDGE_ENTRY_TYPE_OPTIONS } from "./knowledge-domains";

type ImportFormat = AdminKnowledgeImportPayload["format"];

type KnowledgeImportFormValues = {
    format: ImportFormat;
    sourceId?: string;
    sourceName?: string;
    defaultDomain?: string;
    defaultEntryType?: string;
    defaultCategory?: string;
    defaultReviewStatus: KnowledgeReviewStatus;
    content: string;
};

type KnowledgeImportModalProps = {
    open: boolean;
    sources: KnowledgeSourceItem[];
    submitting: boolean;
    onCancel: () => void;
    onSubmit: (payload: AdminKnowledgeImportPayload) => Promise<AdminKnowledgeImportResponse>;
};

const IMPORT_REVIEW_STATUS_OPTIONS: Array<{ value: KnowledgeReviewStatus; label: string }> = [
    { value: "pending", label: "待审核（推荐）" },
    { value: "approved", label: "直接生效" },
];

const JSON_PLACEHOLDER = `[
  {
    "title": "美妆主图高点击率构图规范",
    "guidance": "主体占画面 55%-65%，单图不超过 2 个卖点。",
    "knowledgeDomain": "KB01",
    "entryType": "platform_rule",
    "category": "美妆个护",
    "platforms": ["淘宝", "小红书"],
    "tags": ["主图", "构图"]
  }
]`;

const MARKDOWN_PLACEHOLDER = `## 美妆主图首屏构图要点
主体居中偏下，占画面 55%-65%，背景保持干净通透，避免遮挡品牌 Logo。

## 详情页卖点拆解节奏
首屏抛出核心功效结论，第二屏呈现成分机理，第三屏用实测数据建立信任。`;

/** 离线批量导入 JSON / Markdown 系统知识包弹窗，支持本地文件读取、直接粘贴与结果摘要回显。 */
export function KnowledgeImportModal({ open, sources, submitting, onCancel, onSubmit }: KnowledgeImportModalProps) {
    const { token: antToken } = theme.useToken();
    const [form] = Form.useForm<KnowledgeImportFormValues>();
    const fileInputRef = useRef<HTMLInputElement | null>(null);
    const inFlightRef = useRef(false);

    const [loadedFileName, setLoadedFileName] = useState<string | null>(null);
    const [fileReadError, setFileReadError] = useState<string | null>(null);
    const [importResult, setImportResult] = useState<AdminKnowledgeImportResponse | null>(null);

    const currentFormat = Form.useWatch("format", form) ?? "json";
    const selectedSourceId = Form.useWatch("sourceId", form);

    useEffect(() => {
        if (!open) return;
        form.resetFields();
        form.setFieldsValue({
            format: "json",
            sourceId: undefined,
            sourceName: "",
            defaultDomain: "KB01",
            defaultEntryType: "platform_rule",
            defaultCategory: "",
            defaultReviewStatus: "pending",
            content: "",
        });
        setLoadedFileName(null);
        setFileReadError(null);
        setImportResult(null);
    }, [form, open]);

    const sourceOptions = sources.map((item) => ({
        value: item.id,
        label: `${item.name}（${item.sourceType === "builtin" ? "内置" : "手动"}）`,
    }));

    /** 读取用户选择的本地 .json / .md / .txt 文件内容并写入正文框，同时按扩展名同步格式。 */
    const handleFileChange = async (event: ChangeEvent<HTMLInputElement>) => {
        const file = event.target.files?.[0];
        event.target.value = "";
        if (!file) return;

        setFileReadError(null);
        try {
            const text = await file.text();
            const lowerName = file.name.toLowerCase();
            if (lowerName.endsWith(".json")) {
                form.setFieldValue("format", "json");
            } else if (lowerName.endsWith(".md") || lowerName.endsWith(".markdown")) {
                form.setFieldValue("format", "markdown");
            }
            form.setFieldValue("content", text);
            setLoadedFileName(file.name);
            setImportResult(null);
        } catch {
            setFileReadError(`读取文件「${file.name}」失败，请确认文件可读或直接粘贴文本内容。`);
        }
    };

    const handleOk = async () => {
        if (inFlightRef.current || submitting) return;
        inFlightRef.current = true;
        try {
            const values = await form.validateFields();
            const trimmedSourceId = values.sourceId?.trim() || undefined;
            const trimmedSourceName = trimmedSourceId ? undefined : values.sourceName?.trim() || undefined;
            const payload: AdminKnowledgeImportPayload = {
                format: values.format,
                content: values.content.trim(),
                sourceId: trimmedSourceId,
                sourceName: trimmedSourceName,
                defaultDomain: values.defaultDomain?.trim() || undefined,
                defaultEntryType: values.defaultEntryType?.trim() || undefined,
                defaultCategory: values.defaultCategory?.trim() || undefined,
                defaultReviewStatus: values.defaultReviewStatus,
            };
            const result = await onSubmit(payload);
            setImportResult(result);
        } catch {
            // 校验错误由表单项提示，接口错误由外层 mutation onError 提示。
        } finally {
            inFlightRef.current = false;
        }
    };

    return (
        <Modal
            title="批量导入系统知识包"
            open={open}
            width={780}
            confirmLoading={submitting}
            okText="开始导入"
            cancelText={importResult ? "完成关闭" : "取消"}
            destroyOnHidden
            onCancel={() => {
                if (submitting) return;
                onCancel();
            }}
            onOk={() => void handleOk()}
        >
            <Flex vertical gap={12}>
                <Form<KnowledgeImportFormValues>
                    form={form}
                    layout="vertical"
                    requiredMark={false}
                    initialValues={{
                        format: "json",
                        defaultDomain: "KB01",
                        defaultEntryType: "rule",
                        defaultReviewStatus: "pending",
                    }}
                >
                    <Form.Item name="format" label="导入格式" rules={[{ required: true, message: "请选择导入格式" }]}>
                        <Radio.Group
                            optionType="button"
                            buttonStyle="solid"
                            onChange={() => {
                                setFileReadError(null);
                                setImportResult(null);
                            }}
                        >
                            <Radio.Button value="json">
                                <Space size={6}>
                                    <FileCode2 size={14} />
                                    <span>JSON 知识包</span>
                                </Space>
                            </Radio.Button>
                            <Radio.Button value="markdown">
                                <Space size={6}>
                                    <FileText size={14} />
                                    <span>Markdown 文档拆条</span>
                                </Space>
                            </Radio.Button>
                        </Radio.Group>
                    </Form.Item>

                    <Row gutter={12}>
                        <Col xs={24} sm={12}>
                            <Form.Item
                                name="sourceId"
                                label="目标知识源（可选）"
                                extra="留空由服务端归入「平台人工精编知识库」，或在右侧指定新名称"
                            >
                                <Select
                                    allowClear
                                    showSearch
                                    optionFilterProp="label"
                                    placeholder="选择既有系统知识源（可留空）"
                                    options={sourceOptions}
                                    onChange={(nextValue) => {
                                        if (nextValue) {
                                            form.setFieldValue("sourceName", "");
                                        }
                                    }}
                                />
                            </Form.Item>
                        </Col>
                        <Col xs={24} sm={12}>
                            <Form.Item
                                name="sourceName"
                                label="新知识源名称（可选）"
                                extra={selectedSourceId ? "已选择既有知识源，无需填写新名称" : "未选既有源时生效，留空则归入默认精编库"}
                            >
                                <Input
                                    disabled={Boolean(selectedSourceId)}
                                    placeholder="留空则归入「平台人工精编知识库」"
                                    maxLength={80}
                                />
                            </Form.Item>
                        </Col>
                    </Row>

                    <Row gutter={12}>
                        <Col xs={24} sm={12}>
                            <Form.Item name="defaultDomain" label="默认知识域">
                                <Select
                                    allowClear
                                    showSearch
                                    optionFilterProp="label"
                                    placeholder="选择 KB01–KB10 或短剧/品牌"
                                    options={KNOWLEDGE_DOMAIN_OPTIONS}
                                />
                            </Form.Item>
                        </Col>
                        <Col xs={24} sm={12}>
                            <Form.Item
                                name="defaultReviewStatus"
                                label="默认审核状态"
                                rules={[{ required: true, message: "请选择默认审核状态" }]}
                            >
                                <Select options={IMPORT_REVIEW_STATUS_OPTIONS} />
                            </Form.Item>
                        </Col>
                    </Row>

                    <Row gutter={12}>
                        <Col xs={24} sm={12}>
                            <Form.Item name="defaultEntryType" label="默认条目类型（可选）">
                                <AutoComplete
                                    allowClear
                                    placeholder="例如：rule / playbook / checklist"
                                    options={KNOWLEDGE_ENTRY_TYPE_OPTIONS}
                                    filterOption={(inputValue, option) =>
                                        `${option?.value ?? ""} ${option?.label ?? ""}`
                                            .toLowerCase()
                                            .includes(inputValue.trim().toLowerCase())
                                    }
                                />
                            </Form.Item>
                        </Col>
                        <Col xs={24} sm={12}>
                            <Form.Item name="defaultCategory" label="默认品类（可选）">
                                <Input placeholder="例如：美妆个护、3C 数码、服饰鞋包" maxLength={80} />
                            </Form.Item>
                        </Col>
                    </Row>

                    <Flex justify="space-between" align="center" wrap="wrap" gap={8} style={{ marginBottom: 8 }}>
                        <Space size={8} wrap>
                            <input
                                ref={fileInputRef}
                                type="file"
                                accept=".json,.md,.txt,application/json,text/markdown,text/plain"
                                aria-label="选择本地知识包文件"
                                style={{ display: "none" }}
                                onChange={(event) => void handleFileChange(event)}
                            />
                            <Button
                                size="small"
                                icon={<FileUp size={14} />}
                                onClick={() => fileInputRef.current?.click()}
                            >
                                读取本地文件（.json / .md / .txt）
                            </Button>
                            {loadedFileName ? (
                                <Tag
                                    color="processing"
                                    className="!m-0"
                                    closable
                                    closeIcon={<X size={12} />}
                                    onClose={() => setLoadedFileName(null)}
                                >
                                    已读取：{loadedFileName}
                                </Tag>
                            ) : null}
                        </Space>
                        <Typography.Text type="secondary" className="!text-xs">
                            {currentFormat === "json"
                                ? "支持 JSON 条目数组或 { entries: [...] } 对象，缺省字段自动套用上方默认值"
                                : "按 Markdown 标题（# / ## / ###）自动拆条入库，缺省字段套用上方默认值"}
                        </Typography.Text>
                    </Flex>

                    {fileReadError ? (
                        <Alert type="error" showIcon title={fileReadError} style={{ marginBottom: 12 }} />
                    ) : null}

                    <Form.Item
                        name="content"
                        label="导入内容"
                        rules={[
                            {
                                validator: (_, value?: string) => {
                                    const text = (value || "").trim();
                                    if (!text) {
                                        return Promise.reject(new Error("请先选择本地文件或粘贴知识包内容"));
                                    }
                                    if (form.getFieldValue("format") === "json") {
                                        try {
                                            JSON.parse(text);
                                        } catch {
                                            return Promise.reject(new Error("JSON 格式不合法，请检查引号、逗号与括号"));
                                        }
                                    }
                                    return Promise.resolve();
                                },
                            },
                        ]}
                    >
                        <Input.TextArea
                            rows={9}
                            placeholder={currentFormat === "json" ? JSON_PLACEHOLDER : MARKDOWN_PLACEHOLDER}
                            style={{
                                fontFamily: antToken.fontFamilyCode,
                                fontSize: 12,
                            }}
                        />
                    </Form.Item>
                </Form>

                {importResult ? (
                    <Alert
                        type={importResult.errors && importResult.errors.length > 0 ? "warning" : "success"}
                        showIcon
                        title={`导入完成 · 目标知识源：${importResult.sourceName}`}
                        description={
                            <Flex vertical gap={8}>
                                <Space size={8} wrap>
                                    <Tag color="success" className="!m-0">
                                        新增 {importResult.imported} 条
                                    </Tag>
                                    <Tag color="default" className="!m-0">
                                        去重跳过 {importResult.duplicates} 条
                                    </Tag>
                                    {importResult.skipped > 0 ? (
                                        <Tag color="warning" className="!m-0">
                                            忽略无效 {importResult.skipped} 条
                                        </Tag>
                                    ) : null}
                                </Space>
                                {importResult.errors && importResult.errors.length > 0 ? (
                                    <div
                                        style={{
                                            maxHeight: 140,
                                            overflowY: "auto",
                                            padding: 8,
                                            borderRadius: antToken.borderRadiusSM,
                                            backgroundColor: antToken.colorFillAlter,
                                            border: `1px solid ${antToken.colorBorderSecondary}`,
                                        }}
                                    >
                                        <Typography.Text strong className="!text-xs">
                                            异常提示（共 {importResult.errors.length} 条）：
                                        </Typography.Text>
                                        <ul style={{ margin: "4px 0 0", paddingLeft: 18 }}>
                                            {importResult.errors.map((errText, index) => (
                                                <li key={`${index}-${errText}`} className="text-xs">
                                                    {errText}
                                                </li>
                                            ))}
                                        </ul>
                                    </div>
                                ) : null}
                            </Flex>
                        }
                    />
                ) : null}
            </Flex>
        </Modal>
    );
}
