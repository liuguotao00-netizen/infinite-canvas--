import { Check, Clock, ExternalLink, Pencil, RotateCcw, Search, Trash2, X } from "lucide-react";
import { Button, Card, Checkbox, Flex, Input, Popconfirm, Select, Space, Table, Tag, Tooltip, Typography, theme, type TableColumnsType } from "antd";
import { useEffect, useState } from "react";

import { formatDateTime } from "@/features/admin/lib/format";
import type { KnowledgeEntryItem, KnowledgeReviewStatus, KnowledgeSourceItem } from "@/shared/types/knowledge";

import {
    getKnowledgeDomainMeta,
    isKnowledgeEntryExpired,
    KNOWLEDGE_DOMAIN_OPTIONS,
    KNOWLEDGE_REVIEW_STATUS_META,
    KNOWLEDGE_REVIEW_STATUS_OPTIONS,
    safeExternalHttpUrl,
} from "./knowledge-domains";

type KnowledgeEntriesTabProps = {
    sources: KnowledgeSourceItem[];
    entries: KnowledgeEntryItem[];
    total: number;
    loading: boolean;
    page: number;
    limit: number;
    keyword: string;
    domain?: string;
    reviewStatus?: KnowledgeReviewStatus;
    sourceId?: string;
    expiredOnly: boolean;
    reviewingEntryId: string | null;
    deletingEntryId: string | null;
    onKeywordChange: (keyword: string) => void;
    onDomainChange: (domain?: string) => void;
    onReviewStatusChange: (status?: KnowledgeReviewStatus) => void;
    onSourceIdChange: (sourceId?: string) => void;
    onExpiredOnlyChange: (expiredOnly: boolean) => void;
    onResetFilters: () => void;
    onPageChange: (page: number, limit: number) => void;
    onReviewEntry: (entry: KnowledgeEntryItem, status: KnowledgeReviewStatus) => void;
    onEditEntry: (entry: KnowledgeEntryItem) => void;
    onDeleteEntry: (entry: KnowledgeEntryItem) => void;
};

/** 知识条目治理表：支持多维筛选、服务端分页、展开查看指导原文、行内快捷审核与编辑删除。 */
export function KnowledgeEntriesTab({
    sources,
    entries,
    total,
    loading,
    page,
    limit,
    keyword,
    domain,
    reviewStatus,
    sourceId,
    expiredOnly,
    reviewingEntryId,
    deletingEntryId,
    onKeywordChange,
    onDomainChange,
    onReviewStatusChange,
    onSourceIdChange,
    onExpiredOnlyChange,
    onResetFilters,
    onPageChange,
    onReviewEntry,
    onEditEntry,
    onDeleteEntry,
}: KnowledgeEntriesTabProps) {
    const { token } = theme.useToken();
    const [keywordDraft, setKeywordDraft] = useState(keyword);

    useEffect(() => {
        setKeywordDraft(keyword);
    }, [keyword]);

    const sourceOptions = sources.map((item) => ({
        value: item.id,
        label: item.name,
    }));

    const sourceNameMap = new Map(sources.map((item) => [item.id, item.name]));

    const columns: TableColumnsType<KnowledgeEntryItem> = [
        {
            title: "标题与摘要",
            dataIndex: "title",
            key: "title",
            width: 280,
            render: (_, record) => {
                const expired = isKnowledgeEntryExpired(record.validUntil);
                const resolvedSource = record.sourceName || sourceNameMap.get(record.sourceId);
                return (
                    <Flex vertical gap={4} className="min-w-0">
                        <Space size={6} wrap>
                            <Typography.Text strong>{record.title}</Typography.Text>
                            {expired ? (
                                <Tag color="error" className="!m-0">
                                    已过期
                                </Tag>
                            ) : null}
                        </Space>
                        {record.summary || record.guidance ? (
                            <Typography.Text type="secondary" className="!text-xs" ellipsis={{ tooltip: record.summary || record.guidance }}>
                                {record.summary || record.guidance}
                            </Typography.Text>
                        ) : null}
                        {resolvedSource ? (
                            <Typography.Text type="secondary" className="!text-[11px]">
                                来源：{resolvedSource}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                );
            },
        },
        {
            title: "知识域 / 类型",
            key: "domain",
            width: 170,
            render: (_, record) => {
                const domainMeta = getKnowledgeDomainMeta(record.knowledgeDomain);
                return (
                    <Flex vertical gap={4}>
                        <Space size={4} wrap>
                            <Tag color={domainMeta.color} className="!m-0">
                                {domainMeta.shortLabel}
                            </Tag>
                            {record.entryType ? <Tag className="!m-0">{record.entryType}</Tag> : null}
                        </Space>
                        {record.category ? (
                            <Typography.Text type="secondary" className="!text-xs">
                                品类：{record.category}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                );
            },
        },
        {
            title: "适用平台与标签",
            key: "tags",
            width: 200,
            render: (_, record) => {
                const platforms = record.platforms || [];
                const tags = record.tags || [];
                if (platforms.length === 0 && tags.length === 0) {
                    return <Typography.Text type="secondary">-</Typography.Text>;
                }
                const visibleTags = tags.slice(0, 3);
                const restTagCount = Math.max(0, tags.length - visibleTags.length);
                return (
                    <Space size={[4, 4]} wrap>
                        {platforms.map((platform) => (
                            <Tag key={`p-${platform}`} color="blue" className="!m-0">
                                {platform}
                            </Tag>
                        ))}
                        {visibleTags.map((tag) => (
                            <Tag key={`t-${tag}`} className="!m-0">
                                {tag}
                            </Tag>
                        ))}
                        {restTagCount > 0 ? (
                            <Tooltip title={tags.slice(3).join("、")}>
                                <Tag className="!m-0">+{restTagCount}</Tag>
                            </Tooltip>
                        ) : null}
                    </Space>
                );
            },
        },
        {
            title: "审核状态",
            dataIndex: "reviewStatus",
            key: "reviewStatus",
            width: 120,
            render: (status: KnowledgeReviewStatus, record) => {
                const meta = KNOWLEDGE_REVIEW_STATUS_META[status] || { label: status, color: "default" };
                return (
                    <Flex vertical gap={2}>
                        <div>
                            <Tag color={meta.color} className="!m-0">
                                {meta.label}
                            </Tag>
                        </div>
                        {record.trustLevel ? (
                            <Typography.Text type="secondary" className="!text-[11px]">
                                可信度：{record.trustLevel}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                );
            },
        },
        {
            title: "有效期 / 更新时间",
            key: "time",
            width: 175,
            render: (_, record) => {
                const expired = isKnowledgeEntryExpired(record.validUntil);
                return (
                    <Flex vertical gap={2}>
                        <Typography.Text type={expired ? "danger" : "secondary"} className="!text-xs">
                            有效期：{record.validUntil ? formatDateTime(record.validUntil) : "长期有效"}
                        </Typography.Text>
                        <Typography.Text type="secondary" className="!text-[11px]">
                            更新：{formatDateTime(record.updatedAt)}
                        </Typography.Text>
                    </Flex>
                );
            },
        },
        {
            title: "操作",
            key: "actions",
            width: 196,
            fixed: "right",
            render: (_, record) => {
                const isReviewing = reviewingEntryId === record.id;
                const isDeleting = deletingEntryId === record.id;
                return (
                    <Space size={2} wrap={false}>
                        <Tooltip title="审核通过">
                            <Button
                                type="text"
                                size="small"
                                aria-label={`通过条目 ${record.title}`}
                                icon={<Check size={14} />}
                                loading={isReviewing}
                                disabled={record.reviewStatus === "approved" || isDeleting}
                                onClick={() => onReviewEntry(record, "approved")}
                            />
                        </Tooltip>
                        <Tooltip title="审核拒绝">
                            <Button
                                type="text"
                                size="small"
                                danger
                                aria-label={`拒绝条目 ${record.title}`}
                                icon={<X size={14} />}
                                loading={isReviewing}
                                disabled={record.reviewStatus === "rejected" || isDeleting}
                                onClick={() => onReviewEntry(record, "rejected")}
                            />
                        </Tooltip>
                        <Tooltip title="退回待审核">
                            <Button
                                type="text"
                                size="small"
                                aria-label={`设为待审 ${record.title}`}
                                icon={<Clock size={14} />}
                                loading={isReviewing}
                                disabled={record.reviewStatus === "pending" || isDeleting}
                                onClick={() => onReviewEntry(record, "pending")}
                            />
                        </Tooltip>
                        <Tooltip title="编辑条目">
                            <Button
                                type="text"
                                size="small"
                                aria-label={`编辑条目 ${record.title}`}
                                icon={<Pencil size={14} />}
                                disabled={isReviewing || isDeleting}
                                onClick={() => onEditEntry(record)}
                            />
                        </Tooltip>
                        <Popconfirm
                            title="确认删除该知识条目？"
                            description={`删除「${record.title}」后将无法恢复，请谨慎操作。`}
                            okText="删除"
                            okButtonProps={{ danger: true }}
                            cancelText="取消"
                            onConfirm={() => onDeleteEntry(record)}
                        >
                            <Tooltip title="删除条目">
                                <Button
                                    type="text"
                                    size="small"
                                    danger
                                    aria-label={`删除条目 ${record.title}`}
                                    icon={<Trash2 size={14} />}
                                    loading={isDeleting}
                                    disabled={isReviewing}
                                />
                            </Tooltip>
                        </Popconfirm>
                    </Space>
                );
            },
        },
    ];

    return (
        <Card variant="borderless">
            <Flex vertical gap={12}>
                <Flex wrap="wrap" gap={10} align="center">
                    <Input.Search
                        allowClear
                        style={{ width: 250 }}
                        placeholder="搜索标题、指导内容、标签"
                        aria-label="搜索知识条目"
                        value={keywordDraft}
                        enterButton={<Search size={14} />}
                        onChange={(event) => {
                            const next = event.target.value;
                            setKeywordDraft(next);
                            if (next === "") onKeywordChange("");
                        }}
                        onSearch={(value) => onKeywordChange(value.trim())}
                    />
                    <Select
                        allowClear
                        showSearch
                        optionFilterProp="label"
                        placeholder="全部知识域"
                        aria-label="按知识域筛选"
                        style={{ width: 170 }}
                        value={domain}
                        options={KNOWLEDGE_DOMAIN_OPTIONS}
                        onChange={(value) => onDomainChange(value || undefined)}
                    />
                    <Select
                        allowClear
                        placeholder="审核状态"
                        aria-label="按审核状态筛选"
                        style={{ width: 130 }}
                        value={reviewStatus}
                        options={KNOWLEDGE_REVIEW_STATUS_OPTIONS}
                        onChange={(value) => onReviewStatusChange(value || undefined)}
                    />
                    <Select
                        allowClear
                        showSearch
                        optionFilterProp="label"
                        placeholder="全部知识源"
                        aria-label="按知识源筛选"
                        style={{ width: 190 }}
                        value={sourceId}
                        options={sourceOptions}
                        onChange={(value) => onSourceIdChange(value || undefined)}
                    />
                    <Checkbox checked={expiredOnly} onChange={(event) => onExpiredOnlyChange(event.target.checked)}>
                        仅看已过期
                    </Checkbox>
                    <Button icon={<RotateCcw size={14} />} onClick={onResetFilters}>
                        重置
                    </Button>
                </Flex>

                <Table<KnowledgeEntryItem>
                    rowKey="id"
                    size="middle"
                    loading={loading}
                    columns={columns}
                    dataSource={entries}
                    scroll={{ x: 1120 }}
                    locale={{ emptyText: "暂无匹配的知识条目" }}
                    pagination={{
                        current: page,
                        pageSize: limit,
                        total,
                        showSizeChanger: true,
                        pageSizeOptions: [10, 20, 50, 100],
                        showTotal: (value) => `共 ${value} 条`,
                        onChange: onPageChange,
                    }}
                    expandable={{
                        expandedRowRender: (record) => {
                            const safeSourceUrl = safeExternalHttpUrl(record.sourceUrl);
                            return (
                                <Flex vertical gap={8} className="py-1">
                                    <Typography.Text strong className="!text-xs">
                                        完整指导内容
                                    </Typography.Text>
                                    <div
                                        className="whitespace-pre-wrap break-words rounded-md p-3 text-sm leading-relaxed"
                                        style={{
                                            background: token.colorFillAlter,
                                            border: `1px solid ${token.colorBorderSecondary}`,
                                        }}
                                    >
                                        {record.guidance || "（暂无内容）"}
                                    </div>
                                    <Space size={12} wrap>
                                        {record.languages?.length ? (
                                            <Typography.Text type="secondary" className="!text-xs">
                                                语言：{record.languages.join(" / ")}
                                            </Typography.Text>
                                        ) : null}
                                        {record.verifiedAt ? (
                                            <Typography.Text type="secondary" className="!text-xs">
                                                核验时间：{formatDateTime(record.verifiedAt)}
                                            </Typography.Text>
                                        ) : null}
                                        {safeSourceUrl ? (
                                            <Typography.Link
                                                href={safeSourceUrl}
                                                target="_blank"
                                                rel="noopener noreferrer"
                                                className="inline-flex items-center gap-1 text-xs"
                                            >
                                                <span>来源链接</span>
                                                <ExternalLink size={12} />
                                            </Typography.Link>
                                        ) : null}
                                    </Space>
                                </Flex>
                            );
                        },
                    }}
                />
            </Flex>
        </Card>
    );
}
