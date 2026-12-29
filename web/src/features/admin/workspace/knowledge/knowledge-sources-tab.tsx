import { ExternalLink, FileCheck2, Search } from "lucide-react";
import { Alert, Card, Flex, Input, Space, Switch, Table, Tag, Tooltip, Typography, theme, type TableColumnsType } from "antd";
import { useMemo, useState } from "react";

import { formatDateTime } from "@/features/admin/lib/format";
import type { KnowledgeSourceItem } from "@/shared/types/knowledge";

import { buildKnowledgeCommitUrl, getKnowledgeDomainMeta, safeExternalHttpUrl } from "./knowledge-domains";

type KnowledgeSourcesTabProps = {
    sources: KnowledgeSourceItem[];
    loading: boolean;
    togglingSourceId: string | null;
    onToggleSource: (source: KnowledgeSourceItem, enabled: boolean) => void;
};

/** 知识源治理列表：支持按关键字筛选、查看 GitHub 固定 commit、展开许可证全文与启停控制。 */
export function KnowledgeSourcesTab({ sources, loading, togglingSourceId, onToggleSource }: KnowledgeSourcesTabProps) {
    const { token } = theme.useToken();
    const [keyword, setKeyword] = useState("");

    const filteredSources = useMemo(() => {
        const q = keyword.trim().toLowerCase();
        if (!q) return sources;
        return sources.filter((item) => {
            const domainMeta = getKnowledgeDomainMeta(item.domain);
            const haystack = [
                item.name,
                item.description,
                item.domain,
                domainMeta.label,
                item.repository,
                item.repoUrl,
                item.license,
                item.commitRef,
                item.version,
            ]
                .filter(Boolean)
                .join(" ")
                .toLowerCase();
            return haystack.includes(q);
        });
    }, [keyword, sources]);

    const columns: TableColumnsType<KnowledgeSourceItem> = [
        {
            title: "知识源",
            dataIndex: "name",
            key: "name",
            width: 290,
            render: (_, record) => {
                const domainMeta = getKnowledgeDomainMeta(record.domain);
                return (
                    <Flex vertical gap={4} className="min-w-0">
                        <Space size={6} wrap>
                            <Typography.Text strong>{record.name}</Typography.Text>
                            <Tag color={record.sourceType === "builtin" ? "processing" : "default"} className="!m-0">
                                {record.sourceType === "builtin" ? "内置包" : "手动"}
                            </Tag>
                            {record.domain ? (
                                <Tag color={domainMeta.color} className="!m-0">
                                    {domainMeta.shortLabel}
                                </Tag>
                            ) : null}
                        </Space>
                        {record.description ? (
                            <Typography.Text type="secondary" className="!text-xs" ellipsis={{ tooltip: record.description }}>
                                {record.description}
                            </Typography.Text>
                        ) : null}
                        {record.errorMessage ? (
                            <Typography.Text type="danger" className="!text-xs" ellipsis={{ tooltip: record.errorMessage }}>
                                异常：{record.errorMessage}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                );
            },
        },
        {
            title: "仓库与固定版本",
            key: "commit",
            width: 240,
            render: (_, record) => {
                const repoHref = safeExternalHttpUrl(record.repoUrl);
                const commitHref = buildKnowledgeCommitUrl(record.repoUrl, record.commitRef);
                const shortCommit = record.commitRef ? record.commitRef.slice(0, 7) : "";
                return (
                    <Flex vertical gap={4} className="min-w-0">
                        {repoHref ? (
                            <Typography.Link
                                href={commitHref || repoHref}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="inline-flex items-center gap-1 text-xs"
                            >
                                <span className="truncate">{record.repository || record.repoUrl}</span>
                                <ExternalLink size={12} className="shrink-0" />
                            </Typography.Link>
                        ) : (
                            <Typography.Text type="secondary" className="!text-xs">
                                {record.repository || "本地维护源"}
                            </Typography.Text>
                        )}
                        <Space size={6} wrap>
                            {shortCommit ? (
                                <Tooltip title={`完整提交哈希：${record.commitRef}`}>
                                    <Typography.Text code copyable={{ text: record.commitRef }} className="!text-xs">
                                        {shortCommit}
                                    </Typography.Text>
                                </Tooltip>
                            ) : null}
                            {record.version ? (
                                <Tag className="!m-0" color="default">
                                    v{record.version.replace(/^v/i, "")}
                                </Tag>
                            ) : null}
                        </Space>
                    </Flex>
                );
            },
        },
        {
            title: "许可证",
            dataIndex: "license",
            key: "license",
            width: 150,
            render: (_, record) => (
                <Flex vertical gap={2}>
                    <Space size={4}>
                        <Tag icon={<FileCheck2 size={12} className="mr-1 inline align-text-bottom" />} color={record.license ? "cyan" : "default"} className="!m-0">
                            {record.license || "未声明"}
                        </Tag>
                    </Space>
                    {record.licenseText ? (
                        <Typography.Text type="secondary" className="!text-[11px]">
                            展开行可看原文
                        </Typography.Text>
                    ) : null}
                </Flex>
            ),
        },
        {
            title: "条目数",
            dataIndex: "entryCount",
            key: "entryCount",
            width: 110,
            render: (_, record) => (
                <Flex vertical gap={2}>
                    <Typography.Text strong>{record.entryCount}</Typography.Text>
                    {record.duplicateCount > 0 ? (
                        <Typography.Text type="secondary" className="!text-xs">
                            去重 {record.duplicateCount}
                        </Typography.Text>
                    ) : null}
                </Flex>
            ),
        },
        {
            title: "最近同步",
            dataIndex: "lastSyncedAt",
            key: "lastSyncedAt",
            width: 170,
            render: (value?: string) => <Typography.Text type="secondary">{formatDateTime(value)}</Typography.Text>,
        },
        {
            title: "启用状态",
            dataIndex: "status",
            key: "status",
            width: 120,
            fixed: "right",
            render: (_, record) => {
                const enabled = record.status === "active";
                return (
                    <Space size={8}>
                        <Switch
                            size="small"
                            checked={enabled}
                            loading={togglingSourceId === record.id}
                            aria-label={`切换知识源 ${record.name} 状态`}
                            onChange={(checked) => onToggleSource(record, checked)}
                        />
                        <Typography.Text type={enabled ? undefined : "secondary"} className="!text-xs">
                            {enabled ? "已启用" : "已停用"}
                        </Typography.Text>
                    </Space>
                );
            },
        },
    ];

    return (
        <Card variant="borderless">
            <Flex vertical gap={12}>
                <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
                    <Input
                        allowClear
                        prefix={<Search size={14} />}
                        placeholder="搜索知识源名称、仓库、知识域或许可证"
                        aria-label="搜索知识源"
                        style={{ width: 320 }}
                        value={keyword}
                        onChange={(event) => setKeyword(event.target.value)}
                    />
                    <Typography.Text type="secondary" className="!text-xs">
                        显示 {filteredSources.length} / {sources.length} 个知识源（点击行首 + 号可展开许可证全文）
                    </Typography.Text>
                </Flex>

                <Table<KnowledgeSourceItem>
                    rowKey="id"
                    size="middle"
                    loading={loading}
                    columns={columns}
                    dataSource={filteredSources}
                    scroll={{ x: 1020 }}
                    pagination={false}
                    locale={{ emptyText: "暂无匹配的知识源" }}
                    expandable={{
                        rowExpandable: (record) => Boolean(record.licenseText || record.errorMessage),
                        expandedRowRender: (record) => (
                            <Flex vertical gap={10} className="py-1">
                                {record.errorMessage ? (
                                    <Alert type="error" showIcon title="最近同步异常" description={record.errorMessage} />
                                ) : null}
                                {record.licenseText ? (
                                    <div>
                                        <Typography.Text strong className="!text-xs">
                                            许可证全文（{record.license || "未声明"}）
                                        </Typography.Text>
                                        <pre
                                            className="mt-2 max-h-64 overflow-auto whitespace-pre-wrap break-words rounded-md p-3 text-xs leading-relaxed"
                                            style={{
                                                background: token.colorFillAlter,
                                                border: `1px solid ${token.colorBorderSecondary}`,
                                                color: token.colorText,
                                            }}
                                        >
                                            {record.licenseText}
                                        </pre>
                                    </div>
                                ) : null}
                            </Flex>
                        ),
                    }}
                />
            </Flex>
        </Card>
    );
}
