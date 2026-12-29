import { BookOpen, PackagePlus, Plus, RefreshCw, Upload } from "lucide-react";
import { Alert, App, Button, Card, Col, Flex, Row, Space, Statistic, Tabs, Tag, Typography, theme } from "antd";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useMemo, useState } from "react";

import {
    createAdminKnowledgeEntry,
    deleteAdminKnowledgeEntry,
    fetchAdminKnowledgeEntries,
    fetchAdminKnowledgeStats,
    importAdminKnowledgeEntries,
    resyncAdminKnowledgeSources,
    reviewAdminKnowledgeEntry,
    toggleAdminKnowledgeSource,
    updateAdminKnowledgeEntry,
    type AdminKnowledgeEntryPage,
    type AdminKnowledgeEntryPayload,
    type AdminKnowledgeEntryQuery,
    type AdminKnowledgeImportPayload,
    type AdminKnowledgeImportResponse,
    type AdminKnowledgeResyncResult,
    type AdminKnowledgeStats,
} from "@/features/admin";
import { queryErrorMessage } from "@/shared/api/client";
import { useUserStore } from "@/shared/stores/use-user-store";
import type { KnowledgeEntryItem, KnowledgeReviewStatus, KnowledgeSourceItem } from "@/shared/types/knowledge";

import { getKnowledgeDomainMeta, KNOWLEDGE_DOMAINS } from "./knowledge-domains";
import { KnowledgeCategoriesTab } from "./knowledge-categories-tab";
import { KnowledgeEntriesTab } from "./knowledge-entries-tab";
import { KnowledgeEntryModal } from "./knowledge-entry-modal";
import { KnowledgeImportModal } from "./knowledge-import-modal";
import { KnowledgeSourcesTab } from "./knowledge-sources-tab";

type KnowledgeTabKey = "sources" | "entries" | "categories";

export default function AdminKnowledgePage() {
    const { token: antToken } = theme.useToken();
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const userId = useUserStore((state) => state.user?.id ?? "");

    const [activeTab, setActiveTab] = useState<KnowledgeTabKey>("sources");
    const [keyword, setKeyword] = useState("");
    const [domain, setDomain] = useState<string | undefined>(undefined);
    const [reviewStatus, setReviewStatus] = useState<KnowledgeReviewStatus | undefined>(undefined);
    const [sourceId, setSourceId] = useState<string | undefined>(undefined);
    const [expiredOnly, setExpiredOnly] = useState(false);
    const [page, setPage] = useState(1);
    const [limit, setLimit] = useState(20);

    const [modalOpen, setModalOpen] = useState(false);
    const [importModalOpen, setImportModalOpen] = useState(false);
    const [editingEntry, setEditingEntry] = useState<KnowledgeEntryItem | null>(null);
    const [togglingSourceId, setTogglingSourceId] = useState<string | null>(null);
    const [reviewingEntryId, setReviewingEntryId] = useState<string | null>(null);
    const [deletingEntryId, setDeletingEntryId] = useState<string | null>(null);

    const entryQueryParams: AdminKnowledgeEntryQuery = {
        keyword: keyword || undefined,
        domain,
        reviewStatus,
        sourceId,
        expiredOnly,
        page,
        limit,
    };

    const statsQuery = useQuery<AdminKnowledgeStats>({
        queryKey: ["admin", "knowledge", "stats", userId],
        queryFn: ({ signal }) => fetchAdminKnowledgeStats(signal),
        enabled: Boolean(userId),
    });

    const entriesQuery = useQuery<AdminKnowledgeEntryPage>({
        queryKey: [
            "admin",
            "knowledge",
            "entries",
            userId,
            keyword,
            domain ?? "",
            reviewStatus ?? "",
            sourceId ?? "",
            expiredOnly,
            page,
            limit,
        ],
        queryFn: ({ signal }) => fetchAdminKnowledgeEntries(entryQueryParams, signal),
        enabled: Boolean(userId),
    });

    const invalidateKnowledge = () => queryClient.invalidateQueries({ queryKey: ["admin", "knowledge"] });

    const resyncMutation = useMutation<AdminKnowledgeResyncResult, unknown, void>({
        mutationFn: () => resyncAdminKnowledgeSources(),
        onSuccess: async (result) => {
            if (result.skipped) {
                const shortHash = result.bundleHash ? result.bundleHash.slice(0, 8) : "-";
                message.info(`内置知识包已是最新版本（${shortHash}），无需重复写入`);
            } else {
                message.success(
                    `补齐完成：新增源 ${result.sourcesInserted}、更新源 ${result.sourcesUpdated}、新增条目 ${result.entriesInserted}、更新条目 ${result.entriesUpdated}`,
                );
            }
            await invalidateKnowledge();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "补齐内置知识包失败");
            if (text) message.error(text);
        },
    });

    const toggleSourceMutation = useMutation({
        mutationFn: ({ source, enabled }: { source: KnowledgeSourceItem; enabled: boolean }) =>
            toggleAdminKnowledgeSource(source.id, enabled),
        onMutate: ({ source }) => {
            setTogglingSourceId(source.id);
        },
        onSuccess: async (_, { source, enabled }) => {
            message.success(`已${enabled ? "启用" : "停用"}知识源「${source.name}」`);
            await invalidateKnowledge();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "更新知识源状态失败");
            if (text) message.error(text);
        },
        onSettled: () => {
            setTogglingSourceId(null);
        },
    });

    const saveEntryMutation = useMutation({
        mutationFn: ({ payload, editingId }: { payload: AdminKnowledgeEntryPayload; editingId?: string }) =>
            editingId ? updateAdminKnowledgeEntry(editingId, payload) : createAdminKnowledgeEntry(payload),
        onSuccess: async (_, { editingId }) => {
            message.success(editingId ? "知识条目已更新" : "知识条目已创建");
            setModalOpen(false);
            setEditingEntry(null);
            await invalidateKnowledge();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "保存知识条目失败");
            if (text) message.error(text);
        },
    });

    const reviewEntryMutation = useMutation({
        mutationFn: ({ entry, status }: { entry: KnowledgeEntryItem; status: KnowledgeReviewStatus }) =>
            reviewAdminKnowledgeEntry(entry.id, status),
        onMutate: ({ entry }) => {
            setReviewingEntryId(entry.id);
        },
        onSuccess: async (_, { status }) => {
            const textMap: Record<KnowledgeReviewStatus, string> = {
                approved: "已审核通过",
                rejected: "已标记为拒绝",
                pending: "已退回待审核",
            };
            message.success(textMap[status]);
            await invalidateKnowledge();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "更新审核状态失败");
            if (text) message.error(text);
        },
        onSettled: () => {
            setReviewingEntryId(null);
        },
    });

    const deleteEntryMutation = useMutation({
        mutationFn: (entry: KnowledgeEntryItem) => deleteAdminKnowledgeEntry(entry.id),
        onMutate: (entry) => {
            setDeletingEntryId(entry.id);
        },
        onSuccess: async (_, entry) => {
            message.success(`已删除知识条目「${entry.title}」`);
            await invalidateKnowledge();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "删除知识条目失败");
            if (text) message.error(text);
        },
        onSettled: () => {
            setDeletingEntryId(null);
        },
    });

    const importEntriesMutation = useMutation<AdminKnowledgeImportResponse, unknown, AdminKnowledgeImportPayload>({
        mutationFn: (payload) => importAdminKnowledgeEntries(payload),
        onSuccess: async (result) => {
            message.success(`导入完成：新增 ${result.imported} 条，去重跳过 ${result.duplicates} 条`);
            await invalidateKnowledge();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "批量导入系统知识包失败");
            if (text) message.error(text);
        },
    });

    const stats = statsQuery.data;
    const sources = stats?.sources || [];
    const entries = entriesQuery.data?.items || [];
    const totalEntries = entriesQuery.data?.total ?? 0;

    const approvalRate = useMemo(() => {
        if (!stats || stats.entryCount <= 0) return 0;
        return Math.round((stats.approvedCount / stats.entryCount) * 100);
    }, [stats]);

    /** 汇总 KB01–KB10 与短剧/品牌覆盖计数，同时保留后端返回的其余未注册领域键。 */
    const domainCoverageItems = useMemo(() => {
        const rawCoverage = stats?.domainCoverage || {};
        const normalizedCount = new Map<string, number>();
        const extraKeys: string[] = [];

        for (const [key, count] of Object.entries(rawCoverage)) {
            const meta = getKnowledgeDomainMeta(key);
            const canonical = meta.value || key;
            normalizedCount.set(canonical, (normalizedCount.get(canonical) || 0) + count);
            if (!KNOWLEDGE_DOMAINS.some((item) => item.value === canonical) && !extraKeys.includes(canonical)) {
                extraKeys.push(canonical);
            }
        }

        const primary = KNOWLEDGE_DOMAINS.map((item) => ({
            key: item.value,
            label: item.label,
            color: item.color,
            count: normalizedCount.get(item.value) || 0,
        }));
        const extras = extraKeys.map((key) => {
            const meta = getKnowledgeDomainMeta(key);
            return {
                key,
                label: meta.label,
                color: meta.color,
                count: normalizedCount.get(key) || 0,
            };
        });
        return [...primary, ...extras];
    }, [stats?.domainCoverage]);

    const categoryCoverageItems = useMemo(
        () =>
            Object.entries(stats?.categoryCoverage || {})
                .filter(([name, count]) => Boolean(name.trim()) && count > 0)
                .sort((a, b) => b[1] - a[1])
                .slice(0, 12),
        [stats?.categoryCoverage],
    );

    const statsError = statsQuery.isError ? queryErrorMessage(statsQuery.error, "读取知识库统计失败") : "";
    const entriesError = entriesQuery.isError ? queryErrorMessage(entriesQuery.error, "读取知识条目列表失败") : "";
    const isRefreshing = statsQuery.isFetching || entriesQuery.isFetching;

    const handleRefreshAll = () => {
        void Promise.all([
            statsQuery.refetch(),
            entriesQuery.refetch(),
            queryClient.invalidateQueries({ queryKey: ["admin", "knowledge", "categories"] }),
        ]);
    };

    const handleFilterByDomain = (targetDomain: string) => {
        setDomain((prev) => (prev === targetDomain ? undefined : targetDomain));
        setPage(1);
        setActiveTab("entries");
    };

    const handleResetFilters = () => {
        setKeyword("");
        setDomain(undefined);
        setReviewStatus(undefined);
        setSourceId(undefined);
        setExpiredOnly(false);
        setPage(1);
    };

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                        <Flex align="center" gap={10}>
                            <BookOpen size={20} style={{ color: antToken.colorPrimary }} />
                            <div>
                                <Typography.Title level={4} style={{ margin: 0 }}>
                                    知识库管理
                                </Typography.Title>
                                <Typography.Text type="secondary" className="!text-xs">
                                    统一治理系统内置知识包、GitHub 溯源版本与人工维护条目，保障 Agent 检索精准可控。
                                </Typography.Text>
                            </div>
                        </Flex>
                        <Space wrap>
                            <Button icon={<RefreshCw size={14} />} loading={isRefreshing} onClick={handleRefreshAll}>
                                刷新
                            </Button>
                            <Button
                                icon={<PackagePlus size={14} />}
                                loading={resyncMutation.isPending}
                                onClick={() => resyncMutation.mutate()}
                            >
                                补齐内置包
                            </Button>
                            <Button icon={<Upload size={14} />} onClick={() => setImportModalOpen(true)}>
                                批量导入
                            </Button>
                            <Button
                                type="primary"
                                icon={<Plus size={14} />}
                                onClick={() => {
                                    setEditingEntry(null);
                                    setModalOpen(true);
                                }}
                            >
                                新建条目
                            </Button>
                        </Space>
                    </Flex>
                </Card>

                {statsError ? <Alert type="error" showIcon title="统计加载失败" description={statsError} /> : null}
                {entriesError ? <Alert type="error" showIcon title="条目加载失败" description={entriesError} /> : null}

                <Row gutter={[12, 12]}>
                    <Col xs={24} sm={12} xl={6}>
                        <Card variant="borderless" loading={statsQuery.isPending}>
                            <Statistic title="知识条目与来源数" value={stats?.entryCount ?? 0} suffix="条" />
                            <Typography.Text type="secondary" className="!text-xs">
                                共 {stats?.sourceCount ?? 0} 个知识源 · 最近去重 {stats?.lastSyncDuplicateCount ?? 0} 条
                            </Typography.Text>
                        </Card>
                    </Col>
                    <Col xs={24} sm={12} xl={6}>
                        <Card variant="borderless" loading={statsQuery.isPending}>
                            <Statistic
                                title="有效条数"
                                value={stats?.approvedCount ?? 0}
                                suffix="条"
                                styles={{ content: { color: antToken.colorSuccess } }}
                            />
                            <Typography.Text type="secondary" className="!text-xs">
                                已审核通过占比 {approvalRate}%
                            </Typography.Text>
                        </Card>
                    </Col>
                    <Col xs={24} sm={12} xl={6}>
                        <Card
                            variant="borderless"
                            hoverable
                            loading={statsQuery.isPending}
                            onClick={() => {
                                setReviewStatus("pending");
                                setExpiredOnly(false);
                                setPage(1);
                                setActiveTab("entries");
                            }}
                        >
                            <Statistic
                                title="待审核"
                                value={stats?.pendingCount ?? 0}
                                suffix="条"
                                styles={{ content: { color: (stats?.pendingCount ?? 0) > 0 ? antToken.colorWarning : undefined } }}
                            />
                            <Typography.Text type="secondary" className="!text-xs">
                                点击快捷查看待审核条目
                            </Typography.Text>
                        </Card>
                    </Col>
                    <Col xs={24} sm={12} xl={6}>
                        <Card
                            variant="borderless"
                            hoverable
                            loading={statsQuery.isPending}
                            onClick={() => {
                                setExpiredOnly(true);
                                setReviewStatus(undefined);
                                setPage(1);
                                setActiveTab("entries");
                            }}
                        >
                            <Statistic
                                title="已拒绝与已过期"
                                value={(stats?.rejectedCount ?? 0) + (stats?.expiredCount ?? 0)}
                                suffix="条"
                                styles={{
                                    content: {
                                        color:
                                            (stats?.rejectedCount ?? 0) + (stats?.expiredCount ?? 0) > 0
                                                ? antToken.colorError
                                                : undefined,
                                    },
                                }}
                            />
                            <Typography.Text type="secondary" className="!text-xs">
                                已拒绝 {stats?.rejectedCount ?? 0} · 已过期 {stats?.expiredCount ?? 0}（点击看过期）
                            </Typography.Text>
                        </Card>
                    </Col>
                </Row>

                <Card variant="borderless" size="small">
                    <Flex vertical gap={10}>
                        <Flex justify="space-between" align="center" wrap="wrap" gap={8}>
                            <Typography.Text strong>KB01–KB10 与通用领域覆盖率</Typography.Text>
                            <Typography.Text type="secondary" className="!text-xs">
                                点击任意领域标签可直达对应知识条目筛选
                            </Typography.Text>
                        </Flex>
                        <Flex wrap="wrap" gap={8}>
                            {domainCoverageItems.map((item) => {
                                const selected = domain === item.key && activeTab === "entries";
                                return (
                                    <Tag
                                        key={item.key}
                                        color={selected ? antToken.colorPrimary : item.count > 0 ? item.color : "default"}
                                        className="!m-0 cursor-pointer select-none"
                                        onClick={() => handleFilterByDomain(item.key)}
                                    >
                                        {item.label}（{item.count}）
                                    </Tag>
                                );
                            })}
                        </Flex>
                        {categoryCoverageItems.length > 0 ? (
                            <Flex wrap="wrap" gap={6} align="center">
                                <Typography.Text type="secondary" className="!text-xs">
                                    热门品类覆盖：
                                </Typography.Text>
                                {categoryCoverageItems.map(([category, count]) => (
                                    <Tag key={category} className="!m-0">
                                        {category} {count}
                                    </Tag>
                                ))}
                            </Flex>
                        ) : null}
                    </Flex>
                </Card>

                <Tabs
                    activeKey={activeTab}
                    onChange={(key) => setActiveTab(key as KnowledgeTabKey)}
                    items={[
                        {
                            key: "sources",
                            label: `知识源（${stats?.sourceCount ?? sources.length}）`,
                            children: (
                                <KnowledgeSourcesTab
                                    sources={sources}
                                    loading={statsQuery.isPending || statsQuery.isFetching}
                                    togglingSourceId={togglingSourceId}
                                    onToggleSource={(source, enabled) => toggleSourceMutation.mutate({ source, enabled })}
                                />
                            ),
                        },
                        {
                            key: "entries",
                            label: `知识条目（${totalEntries}）`,
                            children: (
                                <KnowledgeEntriesTab
                                    sources={sources}
                                    entries={entries}
                                    total={totalEntries}
                                    loading={entriesQuery.isPending || entriesQuery.isFetching}
                                    page={page}
                                    limit={limit}
                                    keyword={keyword}
                                    domain={domain}
                                    reviewStatus={reviewStatus}
                                    sourceId={sourceId}
                                    expiredOnly={expiredOnly}
                                    reviewingEntryId={reviewingEntryId}
                                    deletingEntryId={deletingEntryId}
                                    onKeywordChange={(next) => {
                                        setKeyword(next);
                                        setPage(1);
                                    }}
                                    onDomainChange={(next) => {
                                        setDomain(next);
                                        setPage(1);
                                    }}
                                    onReviewStatusChange={(next) => {
                                        setReviewStatus(next);
                                        setPage(1);
                                    }}
                                    onSourceIdChange={(next) => {
                                        setSourceId(next);
                                        setPage(1);
                                    }}
                                    onExpiredOnlyChange={(next) => {
                                        setExpiredOnly(next);
                                        setPage(1);
                                    }}
                                    onResetFilters={handleResetFilters}
                                    onPageChange={(nextPage, nextLimit) => {
                                        if (nextLimit !== limit) {
                                            setLimit(nextLimit);
                                            setPage(1);
                                            return;
                                        }
                                        setPage(nextPage);
                                    }}
                                    onReviewEntry={(entry, status) => reviewEntryMutation.mutate({ entry, status })}
                                    onEditEntry={(entry) => {
                                        setEditingEntry(entry);
                                        setModalOpen(true);
                                    }}
                                    onDeleteEntry={(entry) => deleteEntryMutation.mutate(entry)}
                                />
                            ),
                        },
                        {
                            key: "categories",
                            label: "行业品类",
                            children: <KnowledgeCategoriesTab userId={userId} enabled={activeTab === "categories"} />,
                        },
                    ]}
                />
            </Flex>

            <KnowledgeEntryModal
                open={modalOpen}
                entry={editingEntry}
                sources={sources}
                submitting={saveEntryMutation.isPending}
                onCancel={() => {
                    setModalOpen(false);
                    setEditingEntry(null);
                }}
                onSubmit={async (payload, editingId) => {
                    await saveEntryMutation.mutateAsync({ payload, editingId });
                }}
            />

            <KnowledgeImportModal
                open={importModalOpen}
                sources={sources}
                submitting={importEntriesMutation.isPending}
                onCancel={() => setImportModalOpen(false)}
                onSubmit={(payload) => importEntriesMutation.mutateAsync(payload)}
            />
        </main>
    );
}
