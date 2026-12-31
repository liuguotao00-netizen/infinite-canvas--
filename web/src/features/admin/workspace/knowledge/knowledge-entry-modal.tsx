import { AutoComplete, Col, DatePicker, Form, Input, Modal, Row, Select } from "antd";
import dayjs, { type Dayjs } from "dayjs";
import { useEffect, useRef } from "react";

import type { AdminKnowledgeEntryPayload } from "@/features/admin";
import type { KnowledgeEntryItem, KnowledgeReviewStatus, KnowledgeSourceItem } from "@/shared/types/knowledge";

import {
    KNOWLEDGE_DOMAIN_OPTIONS,
    KNOWLEDGE_ENTRY_TYPE_OPTIONS,
    KNOWLEDGE_PLATFORM_OPTIONS,
    KNOWLEDGE_REVIEW_STATUS_OPTIONS,
    KNOWLEDGE_TRUST_LEVEL_OPTIONS,
    safeExternalHttpUrl,
} from "./knowledge-domains";

type KnowledgeEntryFormValues = {
    sourceId?: string;
    title: string;
    knowledgeDomain: string;
    entryType: string;
    category?: string;
    platforms?: string[];
    tags?: string[];
    guidance: string;
    reviewStatus: KnowledgeReviewStatus;
    trustLevel?: string;
    sourceUrl?: string;
    validUntil?: Dayjs | null;
};

type KnowledgeEntryModalProps = {
    open: boolean;
    entry: KnowledgeEntryItem | null;
    sources: KnowledgeSourceItem[];
    submitting: boolean;
    onCancel: () => void;
    onSubmit: (payload: AdminKnowledgeEntryPayload, editingId?: string) => Promise<void>;
};

/** 新建或编辑系统知识条目弹窗，内建同步防重入锁与表单协议校验。 */
export function KnowledgeEntryModal({ open, entry, sources, submitting, onCancel, onSubmit }: KnowledgeEntryModalProps) {
    const [form] = Form.useForm<KnowledgeEntryFormValues>();
    const inFlightRef = useRef(false);

    useEffect(() => {
        if (!open) return;
        if (entry) {
            form.setFieldsValue({
                sourceId: entry.sourceId || undefined,
                title: entry.title,
                knowledgeDomain: entry.knowledgeDomain,
                entryType: entry.entryType,
                category: entry.category || "",
                platforms: entry.platforms || [],
                tags: entry.tags || [],
                guidance: entry.guidance,
                reviewStatus: entry.reviewStatus,
                trustLevel: entry.trustLevel || undefined,
                sourceUrl: entry.sourceUrl || "",
                validUntil: entry.validUntil ? dayjs(entry.validUntil) : null,
            });
            return;
        }
        form.resetFields();
        form.setFieldsValue({
            knowledgeDomain: "KB01",
            entryType: "platform_rule",
            reviewStatus: "approved",
            trustLevel: "first_party",
            platforms: [],
            tags: [],
            validUntil: null,
        });
    }, [entry, form, open]);

    const sourceOptions = sources.map((item) => ({
        value: item.id,
        label: `${item.name}（${item.sourceType === "builtin" ? "内置" : "手动"}）`,
    }));

    const handleOk = async () => {
        if (inFlightRef.current || submitting) return;
        inFlightRef.current = true;
        try {
            const values = await form.validateFields();
            const clearedValidUntil = Boolean(entry?.validUntil) && !values.validUntil;
            const payload: AdminKnowledgeEntryPayload = {
                sourceId: values.sourceId || undefined,
                title: values.title.trim(),
                knowledgeDomain: values.knowledgeDomain.trim(),
                entryType: values.entryType.trim(),
                guidance: values.guidance.trim(),
                category: values.category?.trim() || undefined,
                platforms: (values.platforms || []).map((item) => item.trim()).filter(Boolean),
                tags: (values.tags || []).map((item) => item.trim()).filter(Boolean),
                reviewStatus: values.reviewStatus,
                trustLevel: values.trustLevel || undefined,
                sourceUrl: values.sourceUrl?.trim() || undefined,
                validUntil: values.validUntil ? values.validUntil.toISOString() : undefined,
                ...(clearedValidUntil ? { clearValidUntil: true } : {}),
            };
            await onSubmit(payload, entry?.id);
        } catch {
            // 校验错误由表单项提示，接口错误由外层 mutation onError 提示。
        } finally {
            inFlightRef.current = false;
        }
    };

    return (
        <Modal
            title={entry ? "编辑系统知识条目" : "新建系统知识条目"}
            open={open}
            width={760}
            confirmLoading={submitting}
            okText={entry ? "保存修改" : "立即创建"}
            cancelText="取消"
            destroyOnHidden
            onCancel={() => {
                if (submitting) return;
                onCancel();
            }}
            onOk={() => void handleOk()}
        >
            <Form<KnowledgeEntryFormValues> form={form} layout="vertical" requiredMark={false}>
                <Form.Item name="title" label="条目标题" rules={[{ required: true, message: "请输入条目标题" }]}>
                    <Input placeholder="例如：美妆主图高点击率构图与光影规范" maxLength={160} />
                </Form.Item>

                <Row gutter={12}>
                    <Col xs={24} sm={12}>
                        <Form.Item name="knowledgeDomain" label="知识域" rules={[{ required: true, message: "请选择知识域" }]}>
                            <Select showSearch optionFilterProp="label" placeholder="选择 KB01–KB10 或通用领域" options={KNOWLEDGE_DOMAIN_OPTIONS} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12}>
                        <Form.Item name="entryType" label="条目类型" rules={[{ required: true, message: "请输入或选择条目类型" }]}>
                            <AutoComplete
                                placeholder="例如：platform_rule / photography / visual_style"
                                options={KNOWLEDGE_ENTRY_TYPE_OPTIONS}
                                filterOption={(inputValue, option) =>
                                    `${option?.value ?? ""} ${option?.label ?? ""}`.toLowerCase().includes(inputValue.trim().toLowerCase())
                                }
                            />
                        </Form.Item>
                    </Col>
                </Row>

                <Row gutter={12}>
                    <Col xs={24} sm={12}>
                        <Form.Item name="sourceId" label="所属知识源（可选）">
                            <Select allowClear showSearch optionFilterProp="label" placeholder="默认归入系统手动知识源" options={sourceOptions} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12}>
                        <Form.Item name="category" label="品类（可选）">
                            <Input placeholder="例如：美妆个护、3C 数码、服饰鞋包" maxLength={80} />
                        </Form.Item>
                    </Col>
                </Row>

                <Row gutter={12}>
                    <Col xs={24} sm={12}>
                        <Form.Item name="platforms" label="适用平台标签">
                            <Select
                                mode="tags"
                                allowClear
                                tokenSeparators={[",", "，"]}
                                placeholder="选择或输入适用平台（如淘宝、小红书）"
                                options={KNOWLEDGE_PLATFORM_OPTIONS}
                            />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={12}>
                        <Form.Item name="tags" label="检索标签">
                            <Select mode="tags" allowClear tokenSeparators={[",", "，"]} placeholder="输入检索关键词后回车添加" />
                        </Form.Item>
                    </Col>
                </Row>

                <Form.Item name="guidance" label="指导内容" rules={[{ required: true, message: "请输入指导内容" }]}>
                    <Input.TextArea rows={6} placeholder="填写可直接注入 Agent 规划与生成链路的结构化规则、执行要点或避坑清单" />
                </Form.Item>

                <Row gutter={12}>
                    <Col xs={24} sm={8}>
                        <Form.Item name="reviewStatus" label="审核状态" rules={[{ required: true, message: "请选择审核状态" }]}>
                            <Select options={KNOWLEDGE_REVIEW_STATUS_OPTIONS} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                        <Form.Item name="trustLevel" label="可信度（可选）">
                            <Select allowClear placeholder="选择可信度级别" options={KNOWLEDGE_TRUST_LEVEL_OPTIONS} />
                        </Form.Item>
                    </Col>
                    <Col xs={24} sm={8}>
                        <Form.Item name="validUntil" label="有效期（可选）">
                            <DatePicker showTime allowClear className="w-full" placeholder="留空表示长期有效" />
                        </Form.Item>
                    </Col>
                </Row>

                <Form.Item
                    name="sourceUrl"
                    label="来源链接（可选）"
                    rules={[
                        {
                            validator: (_, value?: string) => {
                                if (!value || !value.trim()) return Promise.resolve();
                                return safeExternalHttpUrl(value)
                                    ? Promise.resolve()
                                    : Promise.reject(new Error("仅支持 http:// 或 https:// 协议链接"));
                            },
                        },
                    ]}
                >
                    <Input placeholder="https://..." />
                </Form.Item>
            </Form>
        </Modal>
    );
}
