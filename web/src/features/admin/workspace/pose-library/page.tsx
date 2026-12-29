import {
    FileJson,
    Pencil,
    PersonStanding,
    Plus,
    RefreshCw,
    Search,
    Trash2,
} from "lucide-react";
import {
    Alert,
    App,
    Button,
    Card,
    Empty,
    Flex,
    Image,
    Input,
    Popconfirm,
    Select,
    Space,
    Switch,
    Table,
    Tag,
    Tooltip,
    Typography,
    theme,
    type TableColumnsType,
} from "antd";
import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useEffect, useMemo, useRef, useState } from "react";

import {
    bulkAdminPoseLibraryItems,
    createAdminPoseLibraryItem,
    deleteAdminPoseLibraryItem,
    fetchAdminPoseLibrary,
    importAdminPoseLibrary,
    previewAdminPoseLibraryImport,
    syncPoseLibraryImages,
    updateAdminPoseLibraryItem,
    type AdminPoseLibraryBulkPayload,
    type AdminPoseLibraryCreateInput,
    type AdminPoseLibraryImportPayload,
    type AdminPoseLibraryImportPreviewPayload,
    type AdminPoseLibraryQuery,
    type AdminPoseLibraryUpdatePayload,
} from "@/features/admin";
import { isAbortError, queryErrorMessage } from "@/shared/api/client";
import { poseLibraryFileUrl } from "@/shared/api/pose-library";
import { useUserStore } from "@/shared/stores/use-user-store";
import type {
    AdminPoseLibraryItem,
    AdminPoseLibraryPageResponse,
    AdminPoseLibrarySystem,
    PoseLibraryBulkAction,
    PoseLibraryItemStatus,
    PoseLibraryStats,
} from "@/shared/types/pose-library";

import { PoseCreateModal } from "./pose-create-modal";
import { PoseImportModal } from "./pose-import-modal";
import { PoseOverviewSection, type PoseSyncProgressState } from "./pose-overview-section";
import { PoseSystemsPanel } from "./pose-systems-panel";

const SYNC_BATCH_SIZE = 12;

const STATUS_META: Record<PoseLibraryItemStatus, { label: string; color: string }> = {
    ready: { label: "已同步就绪", color: "success" },
    pending: { label: "待同步", color: "warning" },
    failed: { label: "同步失败", color: "error" },
};

const STATUS_FILTER_OPTIONS = [
    { value: "ready", label: "已同步就绪" },
    { value: "pending", label: "待同步" },
    { value: "failed", label: "同步失败" },
];

export default function AdminPoseLibraryPage() {
    const { token: antToken } = theme.useToken();
    const { message, modal } = App.useApp();
    const queryClient = useQueryClient();
    const userId = useUserStore((state) => state.user?.id ?? "");

    const [keywordDraft, setKeywordDraft] = useState("");
    const [keyword, setKeyword] = useState("");
    const [source, setSource] = useState<string | undefined>(undefined);
    const [system, setSystem] = useState<string | undefined>(undefined);
    const [status, setStatus] = useState<PoseLibraryItemStatus | undefined>(undefined);
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(50);

    const [createModalOpen, setCreateModalOpen] = useState(false);
    const [editingItem, setEditingItem] = useState<AdminPoseLibraryItem | null>(null);
    const [importModalOpen, setImportModalOpen] = useState(false);
    const [togglingId, setTogglingId] = useState<string | null>(null);
    const [deletingId, setDeletingId] = useState<string | null>(null);
    const [bulkBusyKey, setBulkBusyKey] = useState<string | null>(null);

    const [syncProgress, setSyncProgress] = useState<PoseSyncProgressState | null>(null);
    const [liveStats, setLiveStats] = useState<PoseLibraryStats | null>(null);
    const syncAbortRef = useRef<AbortController | null>(null);

    // 卸载时自动中止未完成的同步循环，避免悬空状态更新。
    useEffect(() => {
        return () => {
            syncAbortRef.current?.abort();
        };
    }, []);

    // 关键词防抖提交，同时支持回车立即检索。
    useEffect(() => {
        const timer = window.setTimeout(() => {
            const next = keywordDraft.trim();
            if (next !== keyword) {
                setKeyword(next);
                setPage(1);
            }
        }, 250);
        return () => window.clearTimeout(timer);
    }, [keyword, keywordDraft]);

    const queryParams: AdminPoseLibraryQuery = {
        keyword: keyword || undefined,
        source,
        system,
        status,
        page,
        pageSize,
    };

    const listQuery = useQuery<AdminPoseLibraryPageResponse>({
        queryKey: ["admin", "pose-library", userId, keyword, source ?? "", system ?? "", status ?? "", page, pageSize],
        queryFn: ({ signal }) => fetchAdminPoseLibrary(queryParams, signal),
        enabled: Boolean(userId),
        placeholderData: keepPreviousData,
    });

    const invalidateList = () => queryClient.invalidateQueries({ queryKey: ["admin", "pose-library"] });

    const createMutation = useMutation({
        mutationFn: (input: AdminPoseLibraryCreateInput) => createAdminPoseLibraryItem(input),
        onSuccess: async () => {
            message.success("姿势图已上传并入库就绪");
            setCreateModalOpen(false);
            await invalidateList();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "上传姿势图失败");
            if (text) message.error(text);
        },
    });

    const updateMutation = useMutation({
        mutationFn: ({ id, payload }: { id: string; payload: AdminPoseLibraryUpdatePayload }) =>
            updateAdminPoseLibraryItem(id, payload),
        onSuccess: async (_, variables) => {
            if (variables.payload.enabled !== undefined && Object.keys(variables.payload).length === 1) {
                message.success(variables.payload.enabled ? "已启用该姿势" : "已停用该姿势");
            } else {
                message.success("姿势条目已更新");
                setEditingItem(null);
            }
            await invalidateList();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "更新姿势条目失败");
            if (text) message.error(text);
        },
        onSettled: () => {
            setTogglingId(null);
        },
    });

    const deleteMutation = useMutation({
        mutationFn: (id: string) => deleteAdminPoseLibraryItem(id),
        onMutate: (id) => {
            setDeletingId(id);
        },
        onSuccess: async () => {
            message.success("姿势条目已删除");
            await invalidateList();
        },
        onError: (error) => {
            const text = queryErrorMessage(error, "删除姿势条目失败");
            if (text) message.error(text);
        },
        onSettled: () => {
            setDeletingId(null);
        },
    });

    const bulkMutation = useMutation({
        mutationFn: (payload: AdminPoseLibraryBulkPayload) => bulkAdminPoseLibraryItems(payload),
        onMutate: (payload) => {
            setBulkBusyKey(`${payload.sourceKey}:${payload.system}`);
        },
        onSuccess: async (result, payload) => {
            const verbMap: Record<PoseLibraryBulkAction, string> = {
                enable: "启用",
                disable: "停用",
                resync: "重置为待同步",
                delete: "删除",
            };
            message.success(`体系「${payload.system}」已${verbMap[payload.action]} ${result.affected} 条`);
            await invalidateList();
        },
        onError: (error, payload) => {
            const verbMap: Record<PoseLibraryBulkAction, string> = {
                enable: "启用",
                disable: "停用",
                resync: "重新同步",
                delete: "删除",
            };
            const text = queryErrorMessage(error, `批量${verbMap[payload.action]}失败`);
            if (text) message.error(text);
        },
        onSettled: () => {
            setBulkBusyKey(null);
        },
    });

    const data = listQuery.data;
    const stats = (syncProgress?.running && liveStats) ? liveStats : data?.stats;
    const sources = data?.sources ?? [];
    const systems = data?.systems ?? [];
    const items = data?.items ?? [];
    const total = data?.total ?? 0;

    const sourceNameMap = useMemo(() => new Map(sources.map((entry) => [entry.key, entry.name || entry.key])), [sources]);

    const systemFilterOptions = useMemo(
        () =>
            Array.from(new Set(systems.map((entry) => entry.system).filter(Boolean))).map((name) => ({
                value: name,
                label: name,
            })),
        [systems],
    );

    const readyPercent = useMemo(() => {
        if (!stats || stats.total <= 0) return 0;
        return Math.round((stats.ready / stats.total) * 100);
    }, [stats]);

    const hasFilters = Boolean(keyword || source || system || status);
    const listError = listQuery.isError ? queryErrorMessage(listQuery.error, "加载姿势参考库失败") : "";

    /** 循环按每批 12 条执行同步，实时回报进度与最近错误，支持随时中止。 */
    const runSync = async (retryFailed: boolean) => {
        if (syncAbortRef.current) return;
        const controller = new AbortController();
        syncAbortRef.current = controller;
        const progress: PoseSyncProgressState = { running: true, succeeded: 0, failed: 0 };
        setSyncProgress({ ...progress });
        let retry = retryFailed;

        try {
            while (!controller.signal.aborted) {
                const result = await syncPoseLibraryImages(
                    { limit: SYNC_BATCH_SIZE, retryFailed: retry },
                    controller.signal,
                );
                retry = false;
                progress.succeeded += result.succeeded;
                progress.failed += result.failed;
                if (result.failures && result.failures.length > 0) {
                    const first = result.failures[0];
                    progress.lastError = `${first.name}：${first.message}`;
                }
                setLiveStats(result.stats);
                setSyncProgress({ ...progress });
                if (result.processed === 0 || result.stats.pending === 0) break;
            }
            if (controller.signal.aborted) {
                progress.aborted = true;
                message.info(`已停止同步：本次已成功 ${progress.succeeded} 张${progress.failed ? `，失败 ${progress.failed} 张` : ""}`);
            } else {
                message.success(`同步完成：成功 ${progress.succeeded} 张${progress.failed ? `，失败 ${progress.failed} 张` : ""}`);
            }
        } catch (error) {
            if (controller.signal.aborted || isAbortError(error)) {
                progress.aborted = true;
                message.info(`已停止同步：本次已成功 ${progress.succeeded} 张${progress.failed ? `，失败 ${progress.failed} 张` : ""}`);
            } else {
                const text = queryErrorMessage(error, "图片同步失败");
                if (text) {
                    progress.lastError = text;
                    message.error(text);
                }
            }
        } finally {
            syncAbortRef.current = null;
            setSyncProgress({ ...progress, running: false });
            setLiveStats(null);
            await invalidateList();
        }
    };

    const handleStopSync = () => {
        syncAbortRef.current?.abort();
    };

    const handleBulkAction = (action: PoseLibraryBulkAction, target: AdminPoseLibrarySystem) => {
        const execute = () => {
            void bulkMutation.mutateAsync({
                action,
                sourceKey: target.sourceKey,
                system: target.system,
            });
        };
        if (action !== "delete") {
            execute();
            return;
        }
        modal.confirm({
            title: `确认删除体系「${target.system}」的 ${target.total} 条姿势？`,
            content: "将同步清理本站托管的姿势原图与缩略图；用户画布中已复制使用的个人资源不受影响，需要时可重新导入。",
            okText: "确认删除",
            okButtonProps: { danger: true },
            cancelText: "取消",
            onOk: () =>
                bulkMutation.mutateAsync({
                    action: "delete",
                    sourceKey: target.sourceKey,
                    system: target.system,
                }),
        });
    };

    const handleResetFilters = () => {
        setKeywordDraft("");
        setKeyword("");
        setSource(undefined);
        setSystem(undefined);
        setStatus(undefined);
        setPage(1);
    };

    const columns: TableColumnsType<AdminPoseLibraryItem> = [
        {
            title: "姿势预览与信息",
            key: "info",
            width: 340,
            render: (_, record) => {
                const sourceLabel = sourceNameMap.get(record.sourceKey) || record.sourceKey;
                return (
                    <Flex align="center" gap={12} className="min-w-0">
                        {record.status === "ready" ? (
                            <Image
                                width={44}
                                height={58}
                                src={poseLibraryFileUrl(record.id, "thumb", record.version)}
                                preview={{ src: poseLibraryFileUrl(record.id, "image", record.version) }}
                                alt={record.name}
                                style={{
                                    objectFit: "contain",
                                    borderRadius: antToken.borderRadiusSM,
                                    background: antToken.colorFillQuaternary,
                                    flexShrink: 0,
                                }}
                            />
                        ) : (
                            <Flex
                                align="center"
                                justify="center"
                                style={{
                                    width: 44,
                                    height: 58,
                                    borderRadius: antToken.borderRadiusSM,
                                    background: antToken.colorFillQuaternary,
                                    color: antToken.colorTextTertiary,
                                    flexShrink: 0,
                                }}
                            >
                                —
                            </Flex>
                        )}
                        <Flex vertical gap={2} className="min-w-0 flex-1">
                            <Flex align="center" gap={6} wrap="wrap">
                                <Typography.Text strong ellipsis={{ tooltip: record.name }}>
                                    {record.name}
                                </Typography.Text>
                                {record.code ? <Tag className="!m-0">{record.code}</Tag> : null}
                            </Flex>
                            <Typography.Text type="secondary" className="!text-xs" ellipsis>
                                {[record.system, record.category, sourceLabel].filter(Boolean).join(" · ")}
                            </Typography.Text>
                            {record.keywords ? (
                                <Typography.Text type="secondary" className="!text-[11px]" ellipsis={{ tooltip: record.keywords }}>
                                    关键词：{record.keywords}
                                </Typography.Text>
                            ) : null}
                        </Flex>
                    </Flex>
                );
            },
        },
        {
            title: "视角",
            dataIndex: "angle",
            key: "angle",
            width: 90,
            align: "center",
            render: (angle: string) => <Tag className="!m-0">{angle || "—"}</Tag>,
        },
        {
            title: "同步状态",
            key: "status",
            width: 150,
            render: (_, record) => {
                const meta = STATUS_META[record.status] ?? { label: record.status, color: "default" };
                return (
                    <Flex vertical gap={2}>
                        <div>
                            <Tooltip title={record.errorMessage || undefined}>
                                <Tag color={meta.color} className="!m-0">
                                    {meta.label}
                                </Tag>
                            </Tooltip>
                        </div>
                        {record.status === "failed" && record.errorMessage ? (
                            <Typography.Text type="danger" className="!text-[11px]" ellipsis={{ tooltip: record.errorMessage }}>
                                {record.errorMessage}
                            </Typography.Text>
                        ) : null}
                    </Flex>
                );
            },
        },
        {
            title: "启用",
            key: "enabled",
            width: 84,
            align: "center",
            render: (_, record) => (
                <Switch
                    size="small"
                    checked={record.enabled}
                    loading={togglingId === record.id}
                    aria-label={`启用 ${record.name}`}
                    onChange={(checked) => {
                        setTogglingId(record.id);
                        updateMutation.mutate({ id: record.id, payload: { enabled: checked } });
                    }}
                />
            ),
        },
        {
            title: "操作",
            key: "actions",
            width: 140,
            align: "center",
            render: (_, record) => (
                <Space size={4}>
                    <Button
                        size="small"
                        type="link"
                        icon={<Pencil size={13} />}
                        onClick={() => setEditingItem(record)}
                    >
                        编辑
                    </Button>
                    <Popconfirm
                        title={`确认删除「${record.name}」？`}
                        description="将同时删除本站托管的原图与缩略图，用户已复制到画布的副本不受影响。"
                        okText="确认删除"
                        cancelText="取消"
                        okButtonProps={{ danger: true, loading: deletingId === record.id }}
                        onConfirm={() => deleteMutation.mutate(record.id)}
                    >
                        <Button size="small" type="link" danger icon={<Trash2 size={13} />}>
                            删除
                        </Button>
                    </Popconfirm>
                </Space>
            ),
        },
    ];

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16}>
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                        <Flex align="center" gap={10}>
                            <PersonStanding size={20} style={{ color: antToken.colorPrimary }} />
                            <div>
                                <Typography.Title level={4} style={{ margin: 0 }}>
                                    姿势库
                                </Typography.Title>
                                <Typography.Text type="secondary" className="!text-xs">
                                    画布「姿势库」的数据来源。代码仓库不带任何姿势图片：站长导入元数据后，把图片同步到本站对象存储。
                                </Typography.Text>
                            </div>
                        </Flex>
                        <Space wrap>
                            <Button
                                icon={<RefreshCw size={14} />}
                                loading={listQuery.isFetching && !syncProgress?.running}
                                onClick={() => void listQuery.refetch()}
                            >
                                刷新
                            </Button>
                            <Button icon={<Plus size={14} />} onClick={() => setCreateModalOpen(true)}>
                                新增姿势
                            </Button>
                            <Button type="primary" icon={<FileJson size={14} />} onClick={() => setImportModalOpen(true)}>
                                导入数据
                            </Button>
                        </Space>
                    </Flex>
                </Card>

                {listError ? <Alert type="error" showIcon title="加载失败" description={listError} /> : null}

                <PoseOverviewSection
                    loading={listQuery.isPending}
                    stats={stats}
                    readyPercent={readyPercent}
                    syncBatchSize={SYNC_BATCH_SIZE}
                    syncProgress={syncProgress}
                    onSelectStatus={(nextStatus) => {
                        setStatus(nextStatus);
                        setPage(1);
                    }}
                    onStartSync={(retryFailed) => void runSync(retryFailed)}
                    onStopSync={handleStopSync}
                />

                <PoseSystemsPanel
                    systems={systems}
                    sourceNameMap={sourceNameMap}
                    bulkBusyKey={bulkBusyKey}
                    onBulkAction={handleBulkAction}
                />

                <Card variant="borderless">
                    <Flex vertical gap={12}>
                        <Flex wrap="wrap" gap={8} align="center">
                            <Input
                                allowClear
                                style={{ width: 240 }}
                                prefix={<Search size={14} style={{ color: antToken.colorTextTertiary }} />}
                                placeholder="搜索名称、编号、分类或关键词"
                                aria-label="搜索姿势"
                                value={keywordDraft}
                                onChange={(event) => setKeywordDraft(event.target.value)}
                                onPressEnter={() => {
                                    setKeyword(keywordDraft.trim());
                                    setPage(1);
                                }}
                            />
                            <Select
                                allowClear
                                style={{ width: 180 }}
                                placeholder="全部来源"
                                aria-label="按来源筛选"
                                value={source}
                                options={sources.map((entry) => ({
                                    value: entry.key,
                                    label: entry.name || entry.key,
                                }))}
                                onChange={(value) => {
                                    setSource(value);
                                    setPage(1);
                                }}
                            />
                            <Select
                                allowClear
                                showSearch
                                optionFilterProp="label"
                                style={{ width: 200 }}
                                placeholder="全部体系"
                                aria-label="按体系筛选"
                                value={system}
                                options={systemFilterOptions}
                                onChange={(value) => {
                                    setSystem(value);
                                    setPage(1);
                                }}
                            />
                            <Select
                                allowClear
                                style={{ width: 140 }}
                                placeholder="全部状态"
                                aria-label="按状态筛选"
                                value={status}
                                options={STATUS_FILTER_OPTIONS}
                                onChange={(value) => {
                                    setStatus(value);
                                    setPage(1);
                                }}
                            />
                            {hasFilters ? (
                                <Button onClick={handleResetFilters}>重置筛选</Button>
                            ) : null}
                        </Flex>

                        <Table<AdminPoseLibraryItem>
                            rowKey="id"
                            size="small"
                            loading={listQuery.isLoading}
                            dataSource={items}
                            columns={columns}
                            scroll={{ x: 880 }}
                            locale={{
                                emptyText: (
                                    <Empty
                                        image={Empty.PRESENTED_IMAGE_SIMPLE}
                                        description={
                                            hasFilters
                                                ? "没有匹配的姿势，调整筛选条件后重试"
                                                : "还没有导入姿势。点击右上角「导入数据」，上传 ai-pose-gallery-zh 的 data/pose-zh.json"
                                        }
                                    />
                                ),
                            }}
                            pagination={{
                                current: page,
                                pageSize,
                                total,
                                showSizeChanger: true,
                                pageSizeOptions: [20, 50, 100],
                                showTotal: (count) => `共 ${count} 条姿势`,
                                onChange: (nextPage, nextSize) => {
                                    setPage(nextSize !== pageSize ? 1 : nextPage);
                                    setPageSize(nextSize);
                                },
                            }}
                        />
                    </Flex>
                </Card>
            </Flex>

            <PoseCreateModal
                open={createModalOpen || Boolean(editingItem)}
                item={editingItem}
                systems={systems}
                submitting={createMutation.isPending || updateMutation.isPending}
                onCancel={() => {
                    setCreateModalOpen(false);
                    setEditingItem(null);
                }}
                onCreate={async (input) => {
                    await createMutation.mutateAsync(input);
                }}
                onUpdate={async (id, payload) => {
                    await updateMutation.mutateAsync({ id, payload });
                }}
            />

            <PoseImportModal
                open={importModalOpen}
                onCancel={() => setImportModalOpen(false)}
                onPreview={(payload: AdminPoseLibraryImportPreviewPayload) => previewAdminPoseLibraryImport(payload)}
                onImport={(payload: AdminPoseLibraryImportPayload) => importAdminPoseLibrary(payload)}
                onImported={(result) => {
                    setImportModalOpen(false);
                    message.success(
                        `导入完成：新增 ${result.created}，更新 ${result.updated}${result.skipped ? `，跳过 ${result.skipped}` : ""}。接下来点击「同步图片」。`,
                    );
                    if (result.invalid?.length) {
                        message.warning(result.invalid.join("；"));
                    }
                    void invalidateList();
                }}
            />
        </main>
    );
}
