import { ExternalLink, FolderTree, RefreshCw, Search } from "lucide-react";
import { Alert, Breadcrumb, Button, Card, Flex, Input, Space, Table, Tag, Typography, theme, type TableColumnsType } from "antd";
import { useQuery } from "@tanstack/react-query";
import { useMemo, useState } from "react";

import {
    fetchAdminKnowledgeCategories,
    type AdminKnowledgeCategoryPageResponse,
    type AdminKnowledgeCategoryQuery,
    type KnowledgeCategoryCoverage,
    type KnowledgeCategoryMatch,
    type KnowledgeCategoryNode,
    type KnowledgeCategoryPlaybook,
    type KnowledgeCategorySourceMeta,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";

import { safeExternalHttpUrl } from "./knowledge-domains";

type KnowledgeCategoriesTabProps = {
    userId: string;
    enabled: boolean;
};

type CategoryFactEntry = [label: string, value: string, isCode?: boolean];

/** 展开行单栏键值卡片：复用 Ant Design 语义 token 适配浅/深色主题。 */
function CategoryDetailPanel({ title, entries }: { title: string; entries: CategoryFactEntry[] }) {
    const { token } = theme.useToken();
    return (
        <div
            className="rounded-md p-3"
            style={{
                background: token.colorFillAlter,
                border: `1px solid ${token.colorBorderSecondary}`,
            }}
        >
            <Typography.Text strong className="!text-xs">
                {title}
            </Typography.Text>
            <dl className="mt-2 mb-0 grid gap-2">
                {entries.map(([label, value, isCode]) => (
                    <div key={label} className="grid grid-cols-[72px_1fr] items-start gap-2 text-xs leading-relaxed">
                        <dt className="m-0" style={{ color: token.colorTextSecondary }}>
                            {label}
                        </dt>
                        <dd className="m-0 min-w-0 break-words" style={{ color: token.colorText }}>
                            {isCode ? (
                                <Typography.Text code className="!text-xs">
                                    {value || "—"}
                                </Typography.Text>
                            ) : (
                                value || "—"
                            )}
                        </dd>
                    </div>
                ))}
            </dl>
        </div>
    );
}

/** 构造展开行左栏「行业场景」与右栏「创作方法」字段列表。 */
function buildExpandedFacts(node: KnowledgeCategoryNode, playbook: KnowledgeCategoryPlaybook): {
    sceneFacts: CategoryFactEntry[];
    methodFacts: CategoryFactEntry[];
} {
    return {
        sceneFacts: [
            ["分类 ID", node.id, true],
            ["场景", playbook.scene],
            ["观察重点", playbook.focus],
        ],
        methodFacts: [
            ["字体", playbook.typography],
            ["排版", playbook.layout],
            ["叙事", playbook.story],
        ],
    };
}

/** 行业品类治理标签页：支持顶级行业下钻、面包屑回退、中英文/ID 搜索及展开查看细分行业创作方法。 */
export function KnowledgeCategoriesTab({ userId, enabled }: KnowledgeCategoriesTabProps) {
    const [parent, setParent] = useState("");
    const [query, setQuery] = useState("");
    const [searchDraft, setSearchDraft] = useState("");
    const [page, setPage] = useState(1);
    const [limit, setLimit] = useState(40);

    const queryParams: AdminKnowledgeCategoryQuery = {
        parent: parent || undefined,
        query: query || undefined,
        page,
        limit,
    };

    const categoriesQuery = useQuery<AdminKnowledgeCategoryPageResponse>({
        queryKey: ["admin", "knowledge", "categories", userId, parent, query, page, limit],
        queryFn: ({ signal }) => fetchAdminKnowledgeCategories(queryParams, signal),
        enabled: enabled && Boolean(userId),
    });

    const data = categoriesQuery.data;
    const coverage: KnowledgeCategoryCoverage | undefined = data?.coverage;
    const source: KnowledgeCategorySourceMeta | undefined = coverage?.source;
    const safeSourceUrl = safeExternalHttpUrl(source?.url);

    // 后端返回的 lineage 为「当前节点 -> 父节点 -> 根节点」，展示面包屑时反转为从顶级行业到当前节点。
    const lineagePath = useMemo(() => (data?.lineage ?? []).slice().reverse(), [data?.lineage]);

    const openCategory = (nextParent: string) => {
        setParent(nextParent);
        setQuery("");
        setSearchDraft("");
        setPage(1);
    };

    const handleSearch = (rawValue: string) => {
        const trimmed = rawValue.trim();
        setSearchDraft(trimmed);
        setQuery(trimmed);
        setParent("");
        setPage(1);
    };

    const errorText = categoriesQuery.isError ? queryErrorMessage(categoriesQuery.error, "读取行业品类目录失败") : "";

    const columns: TableColumnsType<KnowledgeCategoryMatch> = [
        {
            title: "行业 / 品类 / 子品类",
            key: "node",
            render: (_, record) => {
                const { node } = record;
                const canDrillDown = node.children > 0;
                return (
                    <Flex vertical gap={2} className="min-w-0">
                        <div>
                            {canDrillDown ? (
                                <Button
                                    type="link"
                                    size="small"
                                    className="!h-auto !p-0 !font-medium"
                                    onClick={() => openCategory(node.id)}
                                >
                                    {node.name}
                                </Button>
                            ) : (
                                <Typography.Text strong>{node.name}</Typography.Text>
                            )}
                        </div>
                        <Typography.Text type="secondary" className="!text-xs break-words">
                            {node.path}
                        </Typography.Text>
                        <Typography.Text type="secondary" className="!text-xs break-words">
                            {node.pathEn}
                        </Typography.Text>
                    </Flex>
                );
            },
        },
        {
            title: "下级分类",
            key: "children",
            width: 156,
            render: (_, { node }) => (
                <Flex vertical gap={2}>
                    <Typography.Text className="!text-xs">{node.children.toLocaleString()} 个直接下级</Typography.Text>
                    <Typography.Text type="secondary" className="!text-xs">
                        共 {node.descendants.toLocaleString()} 个后代
                    </Typography.Text>
                </Flex>
            ),
        },
        {
            title: "创作方法",
            key: "method",
            width: 240,
            render: (_, record) => {
                const isSpecific = record.methodScope === "specific";
                const groupLabel = record.group || record.playbook?.group;
                return (
                    <Flex vertical gap={4} className="min-w-0">
                        <Space size={6} wrap>
                            <Tag color={isSpecific ? "blue" : "default"} className="!m-0">
                                {isSpecific ? "细分专属" : "祖先继承"}
                            </Tag>
                            {groupLabel ? (
                                <Tag color="cyan" className="!m-0">
                                    {groupLabel}
                                </Tag>
                            ) : null}
                        </Space>
                        <Typography.Text type="secondary" className="!text-xs">
                            方法祖先：{record.methodAncestorId || "—"}
                        </Typography.Text>
                    </Flex>
                );
            },
        },
    ];

    const breadcrumbItems = [
        {
            key: "root",
            title: (
                <Button type="link" size="small" className="!h-auto !px-1" onClick={() => openCategory("")}>
                    全部行业
                </Button>
            ),
        },
        ...lineagePath.map((node) => ({
            key: node.id,
            title: (
                <Button type="link" size="small" className="!h-auto !px-1" onClick={() => openCategory(node.id)}>
                    {node.name}
                </Button>
            ),
        })),
        ...(query
            ? [
                  {
                      key: "search-query",
                      title: (
                          <Typography.Text type="secondary" className="!text-xs">
                              搜索：{query}
                          </Typography.Text>
                      ),
                  },
              ]
            : []),
    ];

    return (
        <Card variant="borderless">
            <Flex vertical gap={12}>
                {errorText ? <Alert type="error" showIcon title="行业品类加载失败" description={errorText} /> : null}

                <Flex align="center" wrap="wrap" gap={8} className="text-xs">
                    <Typography.Text className="!text-xs">
                        <strong>{source ? source.roots.toLocaleString() : "—"}</strong> 个顶级行业
                    </Typography.Text>
                    <Typography.Text type="secondary">·</Typography.Text>
                    <Typography.Text className="!text-xs">
                        <strong>{source ? source.nodes.toLocaleString() : "—"}</strong> 个分类节点
                    </Typography.Text>
                    <Typography.Text type="secondary">·</Typography.Text>
                    <Typography.Text className="!text-xs">
                        <strong>{source ? source.leaves.toLocaleString() : "—"}</strong> 个叶级子品类
                    </Typography.Text>
                    <Typography.Text type="secondary">·</Typography.Text>
                    <Typography.Text className="!text-xs">
                        <strong>{coverage ? coverage.industryMethods.toLocaleString() : "—"}</strong> 套行业方法 /{" "}
                        <strong>{coverage ? coverage.specializedAncestors.toLocaleString() : "—"}</strong> 个细分祖先
                    </Typography.Text>
                    {safeSourceUrl && source ? (
                        <>
                            <Typography.Text type="secondary">·</Typography.Text>
                            <Typography.Link
                                href={safeSourceUrl}
                                target="_blank"
                                rel="noopener noreferrer"
                                className="inline-flex items-center gap-1 !text-xs"
                            >
                                <span>
                                    Shopify {source.version} · {source.license || "MIT"}
                                </span>
                                <ExternalLink size={12} className="shrink-0" />
                            </Typography.Link>
                        </>
                    ) : null}
                </Flex>

                <Alert
                    type="info"
                    showIcon
                    title="分类目录完整覆盖，子品类优先使用最近上级的细分创作方法"
                    description={coverage?.coverageBoundary || undefined}
                />

                <Flex justify="space-between" align="center" wrap="wrap" gap={10}>
                    <Space wrap size={8}>
                        <Input.Search
                            allowClear
                            style={{ width: 340, maxWidth: "100%" }}
                            placeholder="搜索中文、英文品类或分类 ID"
                            aria-label="搜索行业品类"
                            value={searchDraft}
                            enterButton={<Search size={14} />}
                            onChange={(event) => {
                                const next = event.target.value;
                                setSearchDraft(next);
                                if (next === "" && query !== "") {
                                    setQuery("");
                                    setPage(1);
                                }
                            }}
                            onSearch={handleSearch}
                        />
                        <Button icon={<FolderTree size={14} />} onClick={() => openCategory("")}>
                            全部行业
                        </Button>
                    </Space>
                    <Button
                        icon={<RefreshCw size={14} />}
                        loading={categoriesQuery.isFetching}
                        onClick={() => void categoriesQuery.refetch()}
                    >
                        刷新
                    </Button>
                </Flex>

                <Breadcrumb items={breadcrumbItems} />

                <Table<KnowledgeCategoryMatch>
                    rowKey={(record) => record.node.id}
                    size="middle"
                    loading={categoriesQuery.isPending || categoriesQuery.isFetching}
                    columns={columns}
                    dataSource={data?.nodes ?? []}
                    scroll={{ x: 820 }}
                    locale={{ emptyText: "暂无匹配的行业品类" }}
                    pagination={{
                        current: page,
                        pageSize: limit,
                        total: data?.total ?? 0,
                        showSizeChanger: true,
                        pageSizeOptions: [20, 40, 60, 100],
                        showTotal: (value) => `共 ${value.toLocaleString()} 条`,
                        onChange: (nextPage, nextLimit) => {
                            if (nextLimit !== limit) {
                                setLimit(nextLimit);
                                setPage(1);
                                return;
                            }
                            setPage(nextPage);
                        },
                    }}
                    expandable={{
                        expandedRowRender: ({ node, playbook }) => {
                            const { sceneFacts, methodFacts } = buildExpandedFacts(node, playbook);
                            return (
                                <div className="grid gap-4 py-1 lg:grid-cols-2">
                                    <CategoryDetailPanel title="行业场景" entries={sceneFacts} />
                                    <CategoryDetailPanel title="创作方法" entries={methodFacts} />
                                </div>
                            );
                        },
                    }}
                />
            </Flex>
        </Card>
    );
}
