import { Copy, ExternalLink, Eye, Pencil, Plus, RefreshCw, Search, Trash2 } from "lucide-react";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Button, Card, Flex, Form, Image, Input, InputNumber, Modal, Select, Space, Tag, Tooltip, Typography } from "antd";
import { useEffect, useMemo, useRef, useState } from "react";

import { BRAND_LOGO_URL } from "@/shared/constant/brand";
import { useCopyText } from "@/shared/hooks/use-copy-text";
import { MAX_PROMPT_CATEGORY_LEVEL, promptCategorySelectOptions, type Prompt } from "@/shared/api/prompts";
import { PromptCategoryPanel } from "./prompt-category-panel";
import { PromptSyncDrawer } from "./prompt-sync-drawer";
import { useAdminPrompts } from "./use-admin-prompts";

type SubmittingModal = "savePrompt" | "saveCategory" | "deletePrompt" | "deleteCategory" | "batchDelete" | null;

/** 仅允许 http:/https: 协议的外部链接，拦截 javascript:/data: 等危险协议。 */
function safeHttpExternalUrl(raw?: string | null): string | null {
    const trimmed = raw?.trim();
    if (!trimmed) return null;
    try {
        const parsed = new URL(trimmed);
        if (parsed.protocol === "http:" || parsed.protocol === "https:") {
            return parsed.href;
        }
        return null;
    } catch {
        return null;
    }
}

export default function AdminPromptsPage() {
    const {
        categories,
        prompts,
        tags,
        keyword,
        category,
        tag,
        page,
        pageSize,
        total,
        isLoading,
        searchPrompts,
        changeCategory,
        changeTag,
        changePage,
        changePageSize,
        resetFilters,
        refreshPrompts,
        createCategory,
        deleteCategory,
        savePrompt: saveAdminPrompt,
        deletePrompt,
        deletePrompts,
    } = useAdminPrompts();
    const copyText = useCopyText();
    const [form] = Form.useForm<Partial<Prompt> & { tagText?: string }>();
    const [categoryForm] = Form.useForm<{ name: string; category?: string; parentId?: string; sortOrder?: number }>();
    const [keywordText, setKeywordText] = useState(keyword);
    const [editingPrompt, setEditingPrompt] = useState<Partial<Prompt> | null>(null);
    const [detailPrompt, setDetailPrompt] = useState<Prompt | null>(null);
    const [deletingPrompt, setDeletingPrompt] = useState<Prompt | null>(null);
    const [selectedPromptIds, setSelectedPromptIds] = useState<string[]>([]);
    const [isBatchDeleteOpen, setIsBatchDeleteOpen] = useState(false);
    const [isCategoryOpen, setIsCategoryOpen] = useState(false);
    const [isSyncOpen, setIsSyncOpen] = useState(false);
    const [deletingCategory, setDeletingCategory] = useState<string | null>(null);
    const [submittingModal, setSubmittingModal] = useState<SubmittingModal>(null);
    const modalInFlightRef = useRef(false);

    const runModalAction = async (kind: Exclude<SubmittingModal, null>, task: () => Promise<void>) => {
        if (modalInFlightRef.current) return;
        modalInFlightRef.current = true;
        setSubmittingModal(kind);
        try {
            await task();
        } catch {
            // 校验失败或接口报错由表单/mutation onError 提示，此处仅释放锁避免未捕获拒绝。
        } finally {
            modalInFlightRef.current = false;
            setSubmittingModal(null);
        }
    };

    const selectedCategory = category || "";
    const defaultCategory = selectedCategory || categories[0]?.category || "";
    const categoryName = (value: string) => categories.find((item) => item.category === value)?.name || value;
    const editableCategoryOptions = useMemo(() => promptCategorySelectOptions(categories), [categories]);
    const parentCategoryOptions = useMemo(
        () => [{ label: "无（一级分类）", value: "" }, ...promptCategorySelectOptions(categories, { maxLevel: MAX_PROMPT_CATEGORY_LEVEL - 1 })],
        [categories],
    );
    const tagOptions = tags.map((item: string) => ({ label: item, value: item }));
    const safeDetailGithubUrl = safeHttpExternalUrl(detailPrompt?.githubUrl);

    useEffect(() => {
        if (editingPrompt) form.setFieldsValue({ ...editingPrompt, tagText: editingPrompt.tags?.join(", ") || "" });
    }, [editingPrompt, form]);

    useEffect(() => setKeywordText(keyword), [keyword]);

    const openCreateCategory = (parentId = "") => {
        categoryForm.setFieldsValue({ parentId, sortOrder: 0, name: undefined, category: undefined });
        setIsCategoryOpen(true);
    };

    const savePrompt = () =>
        runModalAction("savePrompt", async () => {
            const value = await form.validateFields();
            await saveAdminPrompt({
                ...editingPrompt,
                ...value,
                category: value.category || defaultCategory,
                tags: (value.tagText || "")
                    .split(",")
                    .map((item) => item.trim())
                    .filter(Boolean),
            });
            setEditingPrompt(null);
        });

    const saveCategory = () =>
        runModalAction("saveCategory", async () => {
            const value = await categoryForm.validateFields();
            await createCategory({
                name: value.name.trim(),
                category: value.category?.trim() || undefined,
                parentId: value.parentId || undefined,
                sortOrder: value.sortOrder,
            });
            categoryForm.resetFields();
            setIsCategoryOpen(false);
        });

    const confirmDeletePrompt = () =>
        runModalAction("deletePrompt", async () => {
            if (!deletingPrompt) return;
            await deletePrompt(deletingPrompt.id);
            setDeletingPrompt(null);
        });

    const confirmDeleteCategory = () =>
        runModalAction("deleteCategory", async () => {
            if (!deletingCategory) return;
            await deleteCategory(deletingCategory);
            if (category === deletingCategory) changeCategory("");
            setDeletingCategory(null);
        });

    const batchDeletePrompts = () =>
        runModalAction("batchDelete", async () => {
            await deletePrompts(selectedPromptIds);
            setSelectedPromptIds([]);
            setIsBatchDeleteOpen(false);
        });

    const columns: ProColumns<Prompt>[] = [
        {
            title: "封面",
            dataIndex: "coverUrl",
            width: 88,
            render: (_, item) => <Image src={item.coverUrl || BRAND_LOGO_URL} alt={item.title} width={56} height={42} style={{ objectFit: "cover", borderRadius: 6 }} preview={{ mask: "放大" }} fallback={BRAND_LOGO_URL} />,
        },
        {
            title: "标题",
            dataIndex: "title",
            width: 260,
            render: (_, item) => (
                <Typography.Link strong ellipsis style={{ maxWidth: 260, display: "block" }} onClick={() => setDetailPrompt(item)}>
                    {item.title}
                </Typography.Link>
            ),
        },
        {
            title: "分类",
            dataIndex: "category",
            width: 150,
            render: (_, item) => <Typography.Text type="secondary">{categoryName(item.category)}</Typography.Text>,
        },
        {
            title: "标签",
            dataIndex: "tags",
            width: 180,
            render: (_, item) => (
                <Space size={[4, 4]} wrap>
                    {(item.tags || []).slice(0, 3).map((tag) => (
                        <Tag key={tag}>{tag}</Tag>
                    ))}
                </Space>
            ),
        },
        {
            title: "操作",
            key: "actions",
            width: 112,
            render: (_, item) => (
                <Space size={4}>
                    <Tooltip title="详情">
                        <Button type="text" size="small" aria-label="查看详情" icon={<Eye size={14} />} onClick={() => setDetailPrompt(item)} />
                    </Tooltip>
                    <Tooltip title="编辑">
                        <Button type="text" size="small" aria-label="编辑提示词" icon={<Pencil size={14} />} onClick={() => setEditingPrompt(item)} />
                    </Tooltip>
                    <Tooltip title="删除">
                        <Button danger type="text" size="small" aria-label="删除提示词" icon={<Trash2 size={14} />} onClick={() => setDeletingPrompt(item)} />
                    </Tooltip>
                </Space>
            ),
        },
    ];

    return (
        <main className="p-3 md:p-6" style={{ height: "100%", minHeight: 0 }}>
            <Flex gap={16} style={{ height: "100%", minHeight: 0 }} align="stretch">
                <PromptCategoryPanel
                    categories={categories}
                    selectedCategory={selectedCategory}
                    onSelect={changeCategory}
                    onCreate={openCreateCategory}
                    onDelete={setDeletingCategory}
                />

                <Flex vertical gap={16} style={{ flex: 1, minWidth: 0 }}>
                    <Card variant="borderless">
                        <Flex gap={12} wrap="wrap" align="center">
                            <Input.Search
                                style={{ width: 320 }}
                                value={keywordText}
                                placeholder="搜索标题或提示词"
                                allowClear
                                enterButton={<Search size={14} />}
                                onSearch={() => searchPrompts(keywordText)}
                                onChange={(event) => setKeywordText(event.target.value)}
                            />
                            <Select style={{ minWidth: 220 }} mode="multiple" allowClear maxTagCount="responsive" value={tag} onChange={changeTag} options={tagOptions} placeholder="全部标签" />
                            <Button
                                onClick={() => {
                                    setKeywordText("");
                                    resetFilters();
                                }}
                            >
                                重置
                            </Button>
                            <Button type="primary" icon={<Search size={14} />} onClick={() => searchPrompts(keywordText)}>
                                查询
                            </Button>
                        </Flex>
                    </Card>

                    <ProTable<Prompt>
                        rowKey="id"
                        columns={columns}
                        dataSource={prompts}
                        loading={isLoading}
                        search={false}
                        defaultSize="middle"
                        tableLayout="fixed"
                        cardProps={{ variant: "borderless" }}
                        headerTitle={
                            <Space>
                                <Typography.Text strong>{selectedCategory ? categoryName(selectedCategory) : "全部提示词"}</Typography.Text>
                                <Tag>{total} 条</Tag>
                            </Space>
                        }
                        options={false}
                        rowSelection={{ selectedRowKeys: selectedPromptIds, onChange: (keys) => setSelectedPromptIds(keys.map(String)) }}
                        toolBarRender={() => [
                            <Tooltip key="refresh" title="刷新">
                                <Button
                                    icon={<RefreshCw size={14} />}
                                    loading={isLoading}
                                    onClick={() => void refreshPrompts()}
                                    aria-label="刷新提示词列表"
                                />
                            </Tooltip>,
                            <Button key="sync" icon={<RefreshCw size={14} />} onClick={() => setIsSyncOpen(true)}>
                                外部同步
                            </Button>,
                            <Button key="batch-delete" danger icon={<Trash2 size={14} />} disabled={!selectedPromptIds.length} onClick={() => setIsBatchDeleteOpen(true)}>
                                批量删除{selectedPromptIds.length ? ` ${selectedPromptIds.length}` : ""}
                            </Button>,
                            <Button key="add" type="primary" icon={<Plus size={14} />} disabled={!categories.length} onClick={() => setEditingPrompt({ category: defaultCategory, tags: [] })}>
                                新增
                            </Button>,
                        ]}
                        pagination={{
                            current: page,
                            pageSize,
                            total,
                            showSizeChanger: true,
                            pageSizeOptions: [10, 20, 50, 100],
                            showTotal: (value) => `共 ${value} 条`,
                            onChange: (nextPage, nextPageSize) => (nextPageSize !== pageSize ? changePageSize(nextPageSize) : changePage(nextPage)),
                        }}
                    />
                </Flex>
            </Flex>

            <Modal
                title={editingPrompt?.id ? "编辑提示词" : "新增提示词"}
                open={Boolean(editingPrompt)}
                width={720}
                confirmLoading={submittingModal === "savePrompt"}
                onCancel={() => {
                    if (submittingModal === "savePrompt") return;
                    setEditingPrompt(null);
                }}
                onOk={() => void savePrompt()}
                okText="保存"
                cancelText="取消"
                destroyOnHidden
            >
                <Form form={form} layout="vertical" requiredMark={false}>
                    <Form.Item name="title" label="标题" rules={[{ required: true, message: "请输入标题" }]}>
                        <Input />
                    </Form.Item>
                    <Form.Item name="category" label="分类" rules={[{ required: true, message: "请选择分类" }]}>
                        <Select options={editableCategoryOptions} />
                    </Form.Item>
                    <Form.Item name="coverUrl" label="封面 URL">
                        <Input />
                    </Form.Item>
                    <Form.Item name="tagText" label="标签，用逗号分隔">
                        <Input />
                    </Form.Item>
                    <Form.Item name="prompt" label="提示词" rules={[{ required: true, message: "请输入提示词" }]}>
                        <Input.TextArea rows={6} />
                    </Form.Item>
                </Form>
            </Modal>

            <Modal
                title="新建分类"
                open={isCategoryOpen}
                confirmLoading={submittingModal === "saveCategory"}
                onCancel={() => {
                    if (submittingModal === "saveCategory") return;
                    categoryForm.resetFields();
                    setIsCategoryOpen(false);
                }}
                onOk={() => void saveCategory()}
                okText="创建"
                cancelText="取消"
                destroyOnHidden
            >
                <Form form={categoryForm} layout="vertical" requiredMark={false} initialValues={{ parentId: "", sortOrder: 0 }}>
                    <Form.Item name="name" label="名称" rules={[{ required: true, message: "请输入分类名称" }]}>
                        <Input placeholder="例如：人像摄影" />
                    </Form.Item>
                    <Form.Item name="category" label="编码（可选）" extra="留空时默认使用名称">
                        <Input placeholder="例如：portrait" />
                    </Form.Item>
                    <Form.Item name="parentId" label="父分类" extra={`最多 ${MAX_PROMPT_CATEGORY_LEVEL} 级`}>
                        <Select options={parentCategoryOptions} allowClear placeholder="无（一级分类）" />
                    </Form.Item>
                    <Form.Item name="sortOrder" label="排序">
                        <InputNumber className="w-full" min={0} />
                    </Form.Item>
                </Form>
            </Modal>

            <Modal title="提示词详情" open={Boolean(detailPrompt)} width={760} onCancel={() => setDetailPrompt(null)} footer={<Button onClick={() => setDetailPrompt(null)}>关闭</Button>}>
                {detailPrompt ? (
                    <Flex vertical gap={14}>
                        <Flex gap={14} align="start">
                            <Image src={detailPrompt.coverUrl || BRAND_LOGO_URL} alt={detailPrompt.title} width={116} height={84} style={{ objectFit: "cover", borderRadius: 8 }} preview={{ mask: "放大" }} fallback={BRAND_LOGO_URL} />
                            <Flex vertical gap={8} style={{ minWidth: 0 }}>
                                <Typography.Title level={5} style={{ margin: 0 }}>
                                    {detailPrompt.title}
                                </Typography.Title>
                                <Space wrap>
                                    <Tag>{categoryName(detailPrompt.category)}</Tag>
                                    {(detailPrompt.tags || []).map((tag) => (
                                        <Tag key={tag}>{tag}</Tag>
                                    ))}
                                </Space>
                            </Flex>
                        </Flex>
                        {detailPrompt.preview ? (
                            <Typography.Paragraph type="secondary" style={{ margin: 0 }}>
                                {detailPrompt.preview}
                            </Typography.Paragraph>
                        ) : null}
                        <Input.TextArea value={detailPrompt.prompt} rows={8} readOnly />
                        <Space>
                            <Button icon={<Copy size={14} />} onClick={() => copyText(detailPrompt.prompt)}>
                                复制提示词
                            </Button>
                            {safeDetailGithubUrl ? (
                                <Button icon={<ExternalLink size={14} />} href={safeDetailGithubUrl} target="_blank" rel="noopener noreferrer">
                                    远程源
                                </Button>
                            ) : null}
                        </Space>
                    </Flex>
                ) : null}
            </Modal>

            <Modal
                title="删除提示词"
                open={Boolean(deletingPrompt)}
                confirmLoading={submittingModal === "deletePrompt"}
                onCancel={() => {
                    if (submittingModal === "deletePrompt") return;
                    setDeletingPrompt(null);
                }}
                onOk={() => void confirmDeletePrompt()}
                okText="删除"
                okButtonProps={{ danger: true }}
                cancelText="取消"
            >
                确定删除「{deletingPrompt?.title}」吗？删除后会从当前分类中删除。
            </Modal>

            <Modal
                title="删除分类"
                open={Boolean(deletingCategory)}
                confirmLoading={submittingModal === "deleteCategory"}
                onCancel={() => {
                    if (submittingModal === "deleteCategory") return;
                    setDeletingCategory(null);
                }}
                onOk={() => void confirmDeleteCategory()}
                okText="删除"
                okButtonProps={{ danger: true }}
                cancelText="取消"
            >
                确定删除分类「{categoryName(deletingCategory || "")}」吗？将同时删除其子分类及分类下全部提示词。
            </Modal>

            <Modal
                title="批量删除提示词"
                open={isBatchDeleteOpen}
                confirmLoading={submittingModal === "batchDelete"}
                onCancel={() => {
                    if (submittingModal === "batchDelete") return;
                    setIsBatchDeleteOpen(false);
                }}
                onOk={() => void batchDeletePrompts()}
                okText="删除"
                okButtonProps={{ danger: true }}
                cancelText="取消"
            >
                确定删除已选中的 {selectedPromptIds.length} 条提示词吗？删除后会从当前分类中删除。
            </Modal>
            <PromptSyncDrawer open={isSyncOpen} onClose={() => setIsSyncOpen(false)} onSynced={() => void refreshPrompts()} />
        </main>
    );
}
