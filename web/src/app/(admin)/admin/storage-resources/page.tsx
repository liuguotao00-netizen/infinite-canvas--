"use client";

import { DeleteOutlined, DownloadOutlined, EyeOutlined, ReloadOutlined, SearchOutlined } from "@ant-design/icons";
import { ProTable, type ProColumns } from "@ant-design/pro-components";
import { Alert, App, Button, Card, Col, Flex, Input, Modal, Row, Select, Space, Statistic, Tag, Tooltip, Typography } from "antd";
import { useLocation, useNavigate, useSearchParams } from "react-router";
import { useEffect, useState } from "react";

import { formatStorageBytes } from "@/components/admin-settings/settings-normalize";
import { useAuthedMediaUrl } from "@/hooks/use-authed-media-url";
import { requestBlob } from "@/services/api/request";
import {
    deleteAdminStorageObjects,
    fetchAdminStorageObjects,
    fetchAdminStorageStats,
    type AdminStorageObject,
    type AdminStorageStats,
} from "@/services/api/admin";
import { useUserStore } from "@/stores/use-user-store";

const kindOptions = [
    { value: "all", label: "全部类型" },
    { value: "image", label: "图片" },
    { value: "video", label: "视频" },
    { value: "audio", label: "音频" },
    { value: "file", label: "文件" },
];

const statusOptions = [
    { value: "all", label: "全部状态" },
    { value: "pending", label: "待处理" },
    { value: "ready", label: "已就绪" },
    { value: "failed", label: "失败" },
    { value: "deleted", label: "已删除" },
];

const providerOptions = [
    { value: "all", label: "全部存储" },
    { value: "local", label: "本地" },
    { value: "aliyun", label: "阿里云 OSS" },
    { value: "tencent", label: "腾讯云 COS" },
    { value: "qiniu", label: "七牛云 Kodo" },
    { value: "volcengine", label: "火山引擎 TOS" },
    { value: "s3", label: "S3" },
];

const optionValues = {
    kind: kindOptions.map((item) => item.value),
    status: statusOptions.map((item) => item.value),
    provider: providerOptions.map((item) => item.value),
};

export default function AdminStorageResourcesPage() {
    const token = useUserStore((state) => state.token);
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
    const [items, setItems] = useState<AdminStorageObject[]>([]);
    const [total, setTotal] = useState(0);
    const [loading, setLoading] = useState(false);
    const [selected, setSelected] = useState<string[]>([]);
    const [stats, setStats] = useState<AdminStorageStats | null>(null);
    const [previewing, setPreviewing] = useState<AdminStorageObject | null>(null);
    const [downloadingId, setDownloadingId] = useState("");
    const [deleting, setDeleting] = useState(false);
    const [refreshKey, setRefreshKey] = useState(0);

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

    useEffect(() => {
        if (!token) return;
        let cancelled = false;
        void fetchAdminStorageStats(token)
            .then((next) => {
                if (!cancelled) setStats(next);
            })
            .catch((error) => {
                if (!cancelled) message.error(error instanceof Error ? error.message : "读取存储统计失败");
            });
        return () => {
            cancelled = true;
        };
    }, [token, refreshKey, message]);

    useEffect(() => {
        if (!token) return;
        let cancelled = false;
        setLoading(true);
        void fetchAdminStorageObjects(token, {
            keyword: keyword || undefined,
            userId: userQuery || undefined,
            user: userQuery || undefined,
            kind: kind === "all" ? undefined : kind,
            status: status === "all" ? undefined : status,
            provider: provider === "all" ? undefined : provider,
            page,
            pageSize,
        })
            .then((result) => {
                if (cancelled) return;
                setItems(result.items || []);
                setTotal(result.total || 0);
            })
            .catch((error) => {
                if (!cancelled) message.error(error instanceof Error ? error.message : "读取存储资源失败");
            })
            .finally(() => {
                if (!cancelled) setLoading(false);
            });
        return () => {
            cancelled = true;
        };
    }, [token, keyword, userQuery, kind, status, provider, page, pageSize, refreshKey, message]);

    const download = async (item: AdminStorageObject) => {
        const url = resourceFileUrl(item, true);
        if (!url) return;
        setDownloadingId(item.id);
        try {
            if (url.startsWith("/api/")) {
                const blob = await requestBlob(url, { auth: true });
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
            onOk: async () => {
                setDeleting(true);
                try {
                    const result = await deleteAdminStorageObjects(token!, uniqueIds);
                    const deleted = result.deleted || [];
                    const blocked = result.blocked || [];
                    setSelected([]);
                    setRefreshKey((value) => value + 1);
                    if (deleted.length > 0) message.success(`已删除 ${deleted.length} 个资源`);
                    if (blocked.length > 0) {
                        modal.warning({
                            title: deleted.length > 0 ? "部分资源未删除" : "资源未删除",
                            content: <DeleteBlockedSummary blocked={blocked} />,
                            okText: "知道了",
                        });
                    }
                } finally {
                    setDeleting(false);
                }
            },
        });
    };

    const columns: ProColumns<AdminStorageObject>[] = [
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
        { title: "创建时间", dataIndex: "createdAt", width: 170, render: (_, item) => formatTime(item.createdAt) },
        {
            title: "操作",
            width: 220,
            fixed: "right",
            render: (_, item) => {
                const ready = isReady(item);
                return (
                    <Space size={4}>
                        <Button size="small" icon={<EyeOutlined />} disabled={!ready} onClick={() => setPreviewing(item)}>
                            预览
                        </Button>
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
                                <Button icon={<ReloadOutlined />} onClick={() => setRefreshKey((value) => value + 1)} aria-label="刷新" />
                            </Tooltip>
                        </Space>
                        <Button danger icon={<DeleteOutlined />} disabled={selected.length === 0 || deleting} onClick={() => confirmDelete(selected)}>
                            批量删除{selected.length ? ` (${selected.length})` : ""}
                        </Button>
                    </Flex>
                    <ProTable<AdminStorageObject>
                        rowKey="id"
                        search={false}
                        options={false}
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
    const media = useAuthedMediaUrl(previewable ? rawUrl : null);
    if (!rawUrl) return <div className="py-10 text-center text-sm text-zinc-500">没有可预览的地址。</div>;
    if (previewable) {
        if (media.error) return <div className="py-10 text-center text-sm text-zinc-500">媒体读取失败，请稍后重试。</div>;
        if (!media.url) return <div className="py-10 text-center text-sm text-zinc-500">正在加载媒体…</div>;
        if (kind === "image" || mime.startsWith("image/")) return <img className="mx-auto max-h-[65vh] max-w-full object-contain" src={media.url} alt={fileName(resource.objectKey) || "资源预览"} />;
        if (kind === "video" || mime.startsWith("video/")) return <video className="mx-auto max-h-[65vh] max-w-full bg-black" src={media.url} controls playsInline />;
        return (
            <div className="py-12">
                <audio className="w-full" src={media.url} controls />
            </div>
        );
    }
    return <div className="rounded-md border border-zinc-200 px-5 py-10 text-center text-sm text-zinc-500 dark:border-zinc-700">该文件类型不支持内嵌预览，请下载后查看。</div>;
}

function OffloadAlert({ offload, pending, failed }: { offload?: AdminStorageStats["offload"]; pending: number; failed: number }) {
    const parts = [`${pending.toLocaleString()} 个作品（${formatStorageBytes(offload?.pendingBytes || 0)}）等待同步到对象存储`];
    if (offload?.oldestPending) parts.push(`最早一条保存于 ${formatTime(offload.oldestPending)}`);
    if (offload?.lastErrorCode) parts.push(`最近错误 ${offload.lastErrorCode}`);
    const failedText = failed > 0 ? `另有 ${failed.toLocaleString()} 个作品同步失败，请按任务排查。` : "";
    return <Alert type={failed > 0 ? "error" : "warning"} showIcon message="对象存储写入失败，部分作品暂存在服务器" description={`${parts.join("；")}。用户访问不受影响，存储恢复后会自动同步。${failedText}`} />;
}

function normalizeOption(value: string | null, values: string[]) {
    return value && values.includes(value) ? value : "all";
}

function positiveInt(value: string | null, fallback: number) {
    const parsed = Number(value);
    return Number.isInteger(parsed) && parsed > 0 ? parsed : fallback;
}

function normalizePageSize(value: string | null) {
    const parsed = positiveInt(value, 20);
    return [20, 50, 100].includes(parsed) ? parsed : 20;
}

function fileName(objectKey?: string) {
    return (objectKey || "").split("/").filter(Boolean).at(-1) || "";
}

function kindLabel(kind?: string) {
    return ({ image: "图片", video: "视频", audio: "音频", file: "文件" } as Record<string, string>)[kind || ""] || kind || "未知";
}

function statusLabel(status?: string) {
    const value = status || "ready";
    return ({ pending: "待处理", ready: "已就绪", failed: "失败", deleted: "已删除" } as Record<string, string>)[value] || value;
}

function statusColor(status?: string) {
    const value = status || "ready";
    if (value === "ready") return "green";
    if (value === "pending") return "gold";
    if (value === "failed") return "red";
    return "default";
}

function providerLabel(provider?: string) {
    return ({ local: "本地", aliyun: "阿里云 OSS", tencent: "腾讯云 COS", qiniu: "七牛云 Kodo", volcengine: "火山引擎 TOS", s3: "S3" } as Record<string, string>)[provider || ""] || provider || "本地";
}

function isReady(item: AdminStorageObject) {
    return (item.status || "ready") === "ready";
}

function resourceFileUrl(item: AdminStorageObject, download = false) {
    const base = item.id ? `/api/resources/${encodeURIComponent(item.id)}/file` : item.fileUrl || "";
    if (!base || !download) return base;
    return base.includes("?") ? `${base}&download=1` : `${base}?download=1`;
}

function resourceSpec(item: AdminStorageObject) {
    const width = item.width || 0;
    const height = item.height || 0;
    if (width > 0 && height > 0) return `${width} × ${height}`;
    const duration = item.durationMs || 0;
    if (duration > 0) {
        const seconds = Math.round(duration / 1000);
        const minutes = Math.floor(seconds / 60);
        return minutes > 0 ? `${minutes}:${String(seconds % 60).padStart(2, "0")}` : `${seconds} 秒`;
    }
    return "--";
}

function formatTime(value?: string) {
    if (!value) return "--";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return value;
    return date.toLocaleString("zh-CN", { hour12: false });
}

function providerBytes(stats: AdminStorageStats | null) {
    if (stats?.localBytes != null || stats?.remoteBytes != null) {
        return { local: stats.localBytes || 0, remote: stats.remoteBytes || 0 };
    }
    let local = 0;
    let remote = 0;
    for (const row of stats?.byProvider || []) {
        const key = (row.key || "").toLowerCase();
        if (!key || key === "local") local += row.bytes || 0;
        else remote += row.bytes || 0;
    }
    return { local, remote };
}
