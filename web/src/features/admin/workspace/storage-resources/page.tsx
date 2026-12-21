"use client";

import { adminProTableOptions } from "@/features/admin/lib/protable-config";
import { DeleteOutlined, DownloadOutlined, ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Alert, App, Button, Card, Col, Flex, Input, Modal, Row, Select, Space, Statistic, Tag, Tooltip, Typography } from "antd";
import { ImageOff, Music2, Play, ZoomIn } from "lucide-react";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import { useEffect, useState } from "react";

import { formatStorageBytes } from "@/shared/lib/storage-format";
import { queryErrorMessage, requestBlob } from "@/shared/api/client";
import { withResourceProxy } from "@/shared/api/resources";
import {
    deleteAdminStorageObjects,
    fetchAdminStorageObjects,
    fetchAdminStorageStats,
    type AdminStorageObject,
    type AdminStorageStats,
} from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";
import { formatLocaleTime } from "@/features/admin/lib/format";


import { kindOptions, statusOptions, providerOptions, optionValues, normalizeOption, positiveInt, normalizePageSize, fileName, kindLabel, statusLabel, statusColor, providerLabel, isReady, resourceFileUrl, resourceSpec,  providerBytes } from "./storage-resource-utils";

export default function AdminStorageResourcesPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const navigate = useNavigate();
    const pathname = useLocation().pathname;
    const [searchParams] = useSearchParams();
    const keyword = searchParams.get("keyword") || searchParams.get("filter") || "";
    const userQuery = searchParams.get("userId") || searchParams.get("user") || "";
    const kind = normalizeOption(searchParams.get("kind"), optionValues.kind);
    const status = normalizeOption(searchParams.get("status"), optionValues.status);
    const provider = normalizeOption(searchParams.get("provider"), optionValues.provider);
    const page = positiveInt(searchParams.get("page"), 1);
    const pageSize = normalizePageSize(searchParams.get("pageSize"));
    const [keywordDraft, setKeywordDraft] = useState(keyword);
    const [userDraft, setUserDraft] = useState(userQuery);
    const queryClient = useQueryClient();
    const [selected, setSelected] = useState<string[]>([]);
    const [previewing, setPreviewing] = useState<AdminStorageObject | null>(null);
    const [downloadingId, setDownloadingId] = useState("");

    const updateUrl = (patch: Record<string, string | number>) => {
        const next = new URLSearchParams(typeof window === "undefined" ? searchParams.toString() : window.location.search);
        Object.entries(patch).forEach(([key, value]) => {
            const text = String(value);
            const isDefault =
                ((key === "keyword" || key === "userId" || key === "user") && text === "") ||
                ((key === "kind" || key === "status" || key === "provider") && (text === "all" || text === "")) ||
                (key === "page" && text === "1") ||
                (key === "pageSize" && text === "20");
            if (isDefault) next.delete(key);
            else next.set(key, text);
        });
        if ("userId" in patch) next.delete("user");
        const query = next.toString();
        navigate(query ? `${pathname}?${query}` : pathname, { replace: true });
    };

    useEffect(() => setKeywordDraft(keyword), [keyword]);
    useEffect(() => setUserDraft(userQuery), [userQuery]);

    useEffect(() => {
        if (keywordDraft === keyword) return;
        const timer = window.setTimeout(() => updateUrl({ keyword: keywordDraft, page: 1 }), 300);
        return () => window.clearTimeout(timer);
    }, [keywordDraft]);

    useEffect(() => {
        if (userDraft === userQuery) return;
        const timer = window.setTimeout(() => updateUrl({ userId: userDraft, page: 1 }), 300);
        return () => window.clearTimeout(timer);
    }, [userDraft]);

    const statsQuery = useQuery({
        queryKey: ["admin", "storage-stats", token],
        queryFn: ({ signal }) => fetchAdminStorageStats(signal),
        enabled: Boolean(token),
        retry: false,
    });

    const objectsQuery = useQuery({
        queryKey: ["admin", "storage-objects", token, keyword, userQuery, kind, status, provider, page, pageSize],
        queryFn: ({ signal }) =>
            fetchAdminStorageObjects(
                {
                    keyword: keyword || undefined,
                    userId: userQuery || undefined,
                    user: userQuery || undefined,
                    kind: kind === "all" ? undefined : kind,
                    status: status === "all" ? undefined : status,
                    provider: provider === "all" ? undefined : provider,
                    page,
                    pageSize,
                },
                signal,
            ),
        enabled: Boolean(token),
        retry: false,
    });

    useEffect(() => {
        const statsText = queryErrorMessage(statsQuery.error, "读取存储统计失败");
        if (statsText) message.error(statsText);
    }, [message, statsQuery.error, statsQuery.isError]);

    useEffect(() => {
        const objectsText = queryErrorMessage(objectsQuery.error, "读取存储资源失败");
        if (objectsText) message.error(objectsText);
    }, [message, objectsQuery.error, objectsQuery.isError]);

    const items: AdminStorageObject[] = objectsQuery.data?.items || [];
    const total = objectsQuery.data?.total || 0;
    const loading = objectsQuery.isFetching;
    const stats: AdminStorageStats | null = statsQuery.data ?? null;

    const deleteMutation = useMutation({
        mutationFn: (ids: string[]) => deleteAdminStorageObjects(ids),
        onSuccess: (result) => {
            const deleted = result.deleted || [];
            const blocked = result.blocked || [];
            setSelected([]);
            void queryClient.invalidateQueries({ queryKey: ["admin", "storage-objects"] });
            void queryClient.invalidateQueries({ queryKey: ["admin", "storage-stats"] });
            if (deleted.length > 0) message.success(`已删除 ${deleted.length} 个资源`);
            if (blocked.length > 0) {
                modal.warning({
                    title: deleted.length > 0 ? "部分资源未删除" : "资源未删除",
                    content: <DeleteBlockedSummary blocked={blocked} />,
                    okText: "知道了",
                });
            }
        },
        onError: (error) => message.error(error instanceof Error ? error.message : "删除资源失败"),
    });
    const deleting = deleteMutation.isPending;

    const download = async (item: AdminStorageObject) => {
        const url = withResourceProxy(resourceFileUrl(item, true));
        if (!url) return;
        setDownloadingId(item.id);
        try {
            if (url.startsWith("/api/")) {
                const blob = await requestBlob(url);
                const href = URL.createObjectURL(blob);
                const anchor = document.createElement("a");
                anchor.href = href;
                anchor.download = fileName(item.objectKey) || item.id;
                anchor.click();
                window.setTimeout(() => URL.revokeObjectURL(href), 1000);
                return;
            }
            const anchor = document.createElement("a");
            anchor.href = url;
            anchor.target = "_blank";
            anchor.rel = "noreferrer";
            anchor.click();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "下载资源失败");
        } finally {
            window.setTimeout(() => setDownloadingId(""), 400);
        }
    };

    const confirmDelete = (ids: string[]) => {
        const uniqueIds = Array.from(new Set(ids)).slice(0, 100);
        if (uniqueIds.length === 0) return;
        modal.confirm({
            title: uniqueIds.length > 1 ? `删除选中的 ${uniqueIds.length} 个资源？` : "删除这个资源？",
            content: "仍被画布、素材或任务引用的资源会跳过。无引用的资源会硬删记录，并由后台任务清理物理文件。",
            okText: uniqueIds.length > 1 ? "检查并删除" : "确认删除",
            cancelText: "取消",
            okButtonProps: { danger: true },
            onOk: () => deleteMutation.mutateAsync(uniqueIds),
        });
    };

    const columns: ProColumns<AdminStorageObject>[] = [
        {
            title: "预览",
            width: 68,
            render: (_, item) => <StoragePreviewCell item={item} onPreview={setPreviewing} />,
        },
        {
            title: "资源",
            width: 240,
            render: (_, item) => {
                const name = fileName(item.objectKey);
                return (
                    <div className="min-w-0">
                        <div className="truncate font-medium" title={item.objectKey || item.id}>
                            {name || item.id}
                        </div>
                        {name ? <div className="truncate text-xs text-zinc-500">{item.id}</div> : null}
                    </div>
                );
            },
        },
        {
            title: "状态",
            dataIndex: "status",
            width: 100,
            render: (_, item) => <Tag color={statusColor(item.status)}>{statusLabel(item.status)}</Tag>,
        },
        {
            title: "用户",
            width: 180,
            render: (_, item) => {
                const id = item.userId || item.createdBy || "";
                const name = item.userName || "";
                return (
                    <div className="min-w-0">
                        <div className="truncate">{name || id || "-"}</div>
                        {name && id ? <div className="truncate text-xs text-zinc-500">{id}</div> : null}
                    </div>
                );
            },
        },
        { title: "类型", dataIndex: "kind", width: 90, render: (_, item) => <Tag>{kindLabel(item.kind)}</Tag> },
        { title: "存储", width: 120, render: (_, item) => providerLabel(item.provider || item.vendor || item.providerId) },
        { title: "大小", width: 110, render: (_, item) => formatStorageBytes(item.size ?? item.bytes ?? 0) },
        { title: "规格", width: 130, render: (_, item) => resourceSpec(item) },
        { title: "创建时间", dataIndex: "createdAt", width: 170, render: (_, item) => formatLocaleTime(item.createdAt) },
        {
            title: "操作",
            width: 170,
            fixed: "right",
            render: (_, item) => {
                const ready = isReady(item);
                return (
                    <Space size={4}>
                        <Button size="small" icon={<DownloadOutlined />} disabled={!ready} loading={downloadingId === item.id} onClick={() => download(item)}>
                            下载
                        </Button>
                        <Button size="small" danger icon={<DeleteOutlined />} disabled={deleting} onClick={() => confirmDelete([item.id])}>
                            删除
                        </Button>
                    </Space>
                );
            },
        },
    ];

    const distribution = providerBytes(stats);
    const pending = Number(stats?.offload?.pending) || 0;
    const failed = Number(stats?.offload?.failed) || 0;
    const recordCount = stats?.resourceCount ?? stats?.objectCount ?? 0;
    const logicalBytes = stats?.logicalBytes ?? stats?.bytes ?? 0;
    const physicalBytes = stats?.physicalBytes ?? stats?.bytes ?? 0;

    return (
        <main className="p-3 md:p-6">
            <Card variant="borderless">
                <Flex vertical gap={16}>
                    <div>
                        <Typography.Title level={4} style={{ margin: 0 }}>
                            存储资源
                        </Typography.Title>
                        <Typography.Paragraph type="secondary" style={{ marginBottom: 0 }}>
                            全站资源索引。删除前检查业务引用；预览和下载仅对已就绪资源开放。
                        </Typography.Paragraph>
                    </div>
                    <Row gutter={[16, 16]}>
                        <Col xs={12} xl={6}>
                            <Statistic title="资源记录" value={recordCount} suffix={stats?.readyCount != null ? `/ 可用 ${stats.readyCount}` : undefined} />
                        </Col>
                        <Col xs={12} xl={6}>
                            <Statistic title="逻辑体积" value={formatStorageBytes(logicalBytes)} />
                        </Col>
                        <Col xs={12} xl={6}>
                            <Statistic title="实际可用体积" value={formatStorageBytes(physicalBytes)} />
                        </Col>
                        <Col xs={12} xl={6}>
                            <Statistic title="存储分布" value={formatStorageBytes(distribution.remote)} suffix={`本地 ${formatStorageBytes(distribution.local)}`} />
                        </Col>
                    </Row>
                    {pending > 0 || failed > 0 ? <OffloadAlert offload={stats?.offload} pending={pending} failed={failed} /> : null}
                    <Flex wrap gap={12} justify="space-between">
                        <Space wrap>
                            <Input
                                allowClear
                                prefix={<SearchOutlined />}
                                placeholder="资源 ID 或对象路径"
                                style={{ width: 220 }}
                                value={keywordDraft}
                                onChange={(event) => setKeywordDraft(event.target.value)}
                            />
                            <Input
                                allowClear
                                placeholder="用户名 / 用户 ID"
                                style={{ width: 200 }}
                                value={userDraft}
                                onChange={(event) => setUserDraft(event.target.value)}
                            />
                            <Select options={kindOptions} value={kind} style={{ width: 120 }} onChange={(value) => updateUrl({ kind: value, page: 1 })} />
                            <Select options={statusOptions} value={status} style={{ width: 120 }} onChange={(value) => updateUrl({ status: value, page: 1 })} />
                            <Select options={providerOptions} value={provider} style={{ width: 150 }} onChange={(value) => updateUrl({ provider: value, page: 1 })} />
                            <Tooltip title="刷新">
                                <Button icon={<ReloadOutlined />} onClick={() => { void objectsQuery.refetch(); void statsQuery.refetch(); }} aria-label="刷新" />
                            </Tooltip>
                        </Space>
                        <Button danger icon={<DeleteOutlined />} disabled={selected.length === 0 || deleting} onClick={() => confirmDelete(selected)}>
                            批量删除{selected.length ? ` (${selected.length})` : ""}
                        </Button>
                    </Flex>
                    <ProTable<AdminStorageObject>
                        rowKey="id"
                        search={false}
                        options={adminProTableOptions()}
                        loading={loading}
                        columns={columns}
                        dataSource={items}
                        scroll={{ x: 1400 }}
                        rowSelection={{
                            selectedRowKeys: selected,
                            preserveSelectedRowKeys: true,
                            onChange: (keys) => {
                                const next = keys.map(String);
                                if (next.length > 100) message.warning("单次最多选择 100 个资源");
                                setSelected(next.slice(0, 100));
                            },
                        }}
                        pagination={{
                            current: page,
                            pageSize,
                            total,
                            showSizeChanger: true,
                            pageSizeOptions: [20, 50, 100],
                            onChange: (nextPage, nextSize) => updateUrl({ page: nextSize !== pageSize ? 1 : nextPage, pageSize: nextSize }),
                        }}
                    />
                </Flex>
                <Modal
                    title={previewing ? fileName(previewing.objectKey) || "资源预览" : "资源预览"}
                    open={Boolean(previewing)}
                    width={880}
                    onCancel={() => setPreviewing(null)}
                    destroyOnHidden
                    footer={
                        previewing ? (
                            <Button icon={<DownloadOutlined />} loading={downloadingId === previewing.id} onClick={() => download(previewing)}>
                                下载原文件
                            </Button>
                        ) : null
                    }
                >
                    {previewing ? <ResourcePreview resource={previewing} /> : null}
                </Modal>
            </Card>
        </main>
    );
}

function StoragePreviewCell({ item, onPreview }: { item: AdminStorageObject; onPreview: (item: AdminStorageObject) => void }) {
    const rawUrl = resourceFileUrl(item);
    const mime = item.mimeType || "";
    const kind = item.kind || "";
    const isImage = kind === "image" || mime.startsWith("image/");
    const isVideo = kind === "video" || mime.startsWith("video/");
    const isAudio = kind === "audio" || mime.startsWith("audio/");
    const previewable = Boolean(rawUrl) && isReady(item) && (isImage || isVideo || isAudio);
    const [failed, setFailed] = useState(false);
    useEffect(() => setFailed(false), [rawUrl]);
    if (!previewable) return <span className="text-zinc-400 dark:text-zinc-500">—</span>;
    const label = isVideo ? "视频" : isAudio ? "音频" : "图片";
    return (
        <button
            type="button"
            className="relative h-10 w-10 overflow-hidden rounded-md border border-zinc-200 bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-800"
            title={`预览${label}`}
            aria-label={`预览${label}`}
            onClick={() => onPreview(item)}
        >
            {isImage ? (
                failed ? (
                    <span className="flex h-full w-full items-center justify-center text-zinc-400 dark:text-zinc-500">
                        <ImageOff size={16} aria-hidden="true" />
                    </span>
                ) : (
                    <img src={rawUrl} alt={fileName(item.objectKey) || "资源预览"} className="h-full w-full object-cover" onError={() => setFailed(true)} />
                )
            ) : (
                <span className="flex h-full w-full items-center justify-center bg-zinc-900 text-white">
                    {isAudio ? <Music2 size={14} /> : <Play size={14} fill="currentColor" />}
                </span>
            )}
            <span className="pointer-events-none absolute inset-0 flex items-center justify-center bg-black/0 text-white opacity-0 transition hover:bg-black/35 hover:opacity-100">
                {isVideo ? <Play size={14} fill="currentColor" /> : isAudio ? <Music2 size={14} /> : <ZoomIn size={16} />}
            </span>
        </button>
    );
}

function DeleteBlockedSummary({ blocked }: { blocked: Array<{ id: string; reason?: string; references?: Array<{ kind?: string; id?: string; title?: string }> }> }) {
    return (
        <div className="max-h-72 space-y-3 overflow-y-auto pr-1 text-sm">
            {blocked.map((item) => (
                <div key={item.id} className="rounded-md border border-zinc-200 px-3 py-2 dark:border-zinc-700">
                    <div className="break-all text-zinc-700 dark:text-zinc-200">{item.id}</div>
                    {item.reason ? <div className="mt-1 text-zinc-500">{item.reason}</div> : null}
                    {(item.references || []).length > 0 ? (
                        <div className="mt-1 text-xs text-zinc-400">
                            {(item.references || [])
                                .slice(0, 4)
                                .map((reference) => `${reference.kind || "引用"}「${reference.title || reference.id || ""}」`)
                                .join("、")}
                            {(item.references || []).length > 4 ? ` 等 ${(item.references || []).length} 处` : ""}
                        </div>
                    ) : null}
                </div>
            ))}
        </div>
    );
}

function ResourcePreview({ resource }: { resource: AdminStorageObject }) {
    const rawUrl = resourceFileUrl(resource);
    const mime = resource.mimeType || "";
    const kind = resource.kind || "";
    const previewable = Boolean(rawUrl) && (kind === "image" || kind === "video" || kind === "audio" || mime.startsWith("image/") || mime.startsWith("video/") || mime.startsWith("audio/"));
    const [failed, setFailed] = useState(false);
    useEffect(() => setFailed(false), [rawUrl]);
    if (!rawUrl) return <div className="py-10 text-center text-sm text-zinc-500">没有可预览的地址。</div>;
    if (previewable) {
        if (failed) return <div className="py-10 text-center text-sm text-zinc-500">媒体读取失败，请稍后重试。</div>;
        if (kind === "image" || mime.startsWith("image/")) return <img className="mx-auto max-h-[65vh] max-w-full object-contain" src={rawUrl} alt={fileName(resource.objectKey) || "资源预览"} onError={() => setFailed(true)} />;
        if (kind === "video" || mime.startsWith("video/")) return <video className="mx-auto max-h-[65vh] max-w-full bg-black" src={rawUrl} controls playsInline onError={() => setFailed(true)} />;
        return (
            <div className="py-12">
                <audio className="w-full" src={rawUrl} controls onError={() => setFailed(true)} />
            </div>
        );
    }
    return <div className="rounded-md border border-zinc-200 px-5 py-10 text-center text-sm text-zinc-500 dark:border-zinc-700">该文件类型不支持内嵌预览，请下载后查看。</div>;
}

function OffloadAlert({ offload, pending, failed }: { offload?: AdminStorageStats["offload"]; pending: number; failed: number }) {
    const parts = [`${pending.toLocaleString()} 个作品（${formatStorageBytes(offload?.pendingBytes || 0)}）等待同步到对象存储`];
    if (offload?.oldestPending) parts.push(`最早一条保存于 ${formatLocaleTime(offload.oldestPending)}`);
    if (offload?.lastErrorCode) parts.push(`最近错误 ${offload.lastErrorCode}`);
    const failedText = failed > 0 ? `另有 ${failed.toLocaleString()} 个作品同步失败，请按任务排查。` : "";
    return <Alert type={failed > 0 ? "error" : "warning"} showIcon message="对象存储写入失败，部分作品暂存在服务器" description={`${parts.join("；")}。用户访问不受影响，存储恢复后会自动同步。${failedText}`} />;
}
