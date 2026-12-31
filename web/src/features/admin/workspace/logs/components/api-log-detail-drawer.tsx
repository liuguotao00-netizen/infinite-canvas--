import { formatLatency } from "@/features/admin/lib/format";
import { computeSingleLogTokensPerSec, formatPerfMs, formatTokensPerSec } from "@/features/admin/workspace/model-performance/perf-format";
import { queryErrorMessage } from "@/shared/api/client";
import { ResourceAudio, ResourceVideo } from "@/shared/components/media/resource-media";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type ReactNode } from "react";
import { Alert, App, Button, Checkbox, Descriptions, Drawer, Input, Skeleton, Tabs, Tag, Typography } from "antd";
import { Copy, Link2, RefreshCw, Save } from "lucide-react";

import {
    adminApiLogMediaURL,
    getAdminApiLog,
    queryAdminApiLogTask,
    recoverAdminApiLogTaskMedia,
    recoverAdminApiLogVideoByURL,
    type ApiCallLog,
} from "@/features/admin";
import { capabilityText, logBillingLabel, logStatus, requestKindText, videoRecoveryAvailable } from "../log-view";
import { formatLogDateTime } from "../log-params";
import { ApiLogGenerationContent } from "./api-log-generation-content";

import "./api-log-detail-drawer.css";

const TAB_PANEL_BOTTOM_GAP = 20;

export function ApiLogDetailDrawer({ logId, token, onClose, onLogUpdated }: { logId: string | null; token: string; onClose: () => void; onLogUpdated?: (log: ApiCallLog) => void }) {
    const { message } = App.useApp();
    const queryClient = useQueryClient();
    const [activeTab, setActiveTab] = useState("basic");
    const [querying, setQuerying] = useState(false);
    const [providerRequestIdDraft, setProviderRequestIdDraft] = useState<string | null>(null);
    const [videoURL, setVideoURL] = useState("");
    const [resultText, setResultText] = useState("");
    const [chargeRefunded, setChargeRefunded] = useState(false);

    const detailQuery = useQuery({
        queryKey: ["admin", "api-log-detail", token, logId],
        queryFn: ({ signal }) => getAdminApiLog(logId!, signal),
        enabled: Boolean(token && logId),
    });
    const log: ApiCallLog | null = detailQuery.data?.log ?? null;
    const loading = detailQuery.isFetching;
    const providerRequestId = providerRequestIdDraft ?? log?.providerRequestId ?? "";

    useEffect(() => {
        const text = queryErrorMessage(detailQuery.error, "读取请求详情失败");
        if (text) message.error(text);
    }, [detailQuery.error, detailQuery.isError, message]);

    useEffect(() => {
        setActiveTab("basic");
        setProviderRequestIdDraft(null);
        setResultText("");
        setVideoURL("");
    }, [logId]);

    const refresh = async (id: string) => {
        const refreshed = await queryClient.fetchQuery({
            queryKey: ["admin", "api-log-detail", token, id],
            queryFn: ({ signal }) => getAdminApiLog(id, signal),
            staleTime: 0,
        });
        setProviderRequestIdDraft(null);
        onLogUpdated?.(refreshed.log);
        return refreshed.log;
    };

    const runQuery = async () => {
        if (!log) return;
        setQuerying(true);
        setResultText("");
        try {
            const result = await queryAdminApiLogTask( log.id, providerRequestId.trim() || undefined, chargeRefunded);
            await refresh(log.id);
            if (result.recovered) {
                setResultText(result.billingSettled ? "查询成功，视频已转存并完成结算。" : "视频已转存，计费状态待核对。");
                message.success("视频任务恢复成功");
            } else {
                setResultText(`上游仍在生成中${result.providerStatus ? `（${result.providerStatus}）` : ""}。`);
            }
        } catch (error) {
            setResultText(error instanceof Error ? error.message : "查询上游任务失败");
        } finally {
            setQuerying(false);
        }
    };

    const runURLRecovery = async () => {
        if (!log || !videoURL.trim()) return;
        setQuerying(true);
        setResultText("");
        try {
            const result = await recoverAdminApiLogVideoByURL( log.id, videoURL.trim(), providerRequestId.trim() || undefined, chargeRefunded);
            await refresh(log.id);
            setResultText(result.billingSettled ? "视频已转存并完成结算。" : "视频已转存，计费状态待核对。");
            message.success("视频转存成功");
        } catch (error) {
            setResultText(error instanceof Error ? error.message : "视频转存失败");
        } finally {
            setQuerying(false);
        }
    };

    const runMediaRecovery = async (refundedBilling?: "charge" | "waive") => {
        if (!log) return;
        setQuerying(true);
        setResultText("");
        try {
            await recoverAdminApiLogTaskMedia( log.id, refundedBilling);
            await refresh(log.id);
            setResultText("已重新排队保存作品。");
            message.success("已重新排队保存作品");
        } catch (error) {
            setResultText(error instanceof Error ? error.message : "恢复作品保存失败");
        } finally {
            setQuerying(false);
        }
    };

    const outcome = log && logStatus(log);
    const mediaRecoverable = Boolean(log && log.taskStatus === "failed" && log.mediaStage && log.mediaStage !== "completed");
    const recoveryAvailable = mediaRecoverable || Boolean(log && videoRecoveryAvailable(log));
    const hasGeneration = Boolean(log?.generationContent);
    const hasMedia = Boolean(log?.mediaPreviewUrl && log?.mediaPreviewKind);
    const hasPayload = Boolean(log?.requestBody || log?.responseBody);

    const tabPanel = (tabKey: string, content: ReactNode) => (
        <TabScrollPanel tabKey={tabKey} activeTab={activeTab} layoutKey={logId || ""}>
            {content}
        </TabScrollPanel>
    );

    const tabItems = log
        ? [
              {
                  key: "basic",
                  label: "基础信息",
                  children: tabPanel("basic", <BasicInfo log={log} />),
              },
              ...(hasGeneration
                  ? [
                        {
                            key: "generation",
                            label: "提示词",
                            children: tabPanel("generation", log.generationContent ? <ApiLogGenerationContent logId={log.id} content={log.generationContent} /> : null),
                        },
                    ]
                  : []),
              ...(hasPayload
                  ? [
                        {
                            key: "payload",
                            label: "原始报文",
                            children: tabPanel("payload", <PayloadTabs request={log.requestBody} response={log.responseBody} />),
                        },
                    ]
                  : []),
              ...(hasMedia
                  ? [
                        {
                            key: "media",
                            label: "生成结果",
                            children: tabPanel("media", <LogMediaPreview log={log} />),
                        },
                    ]
                  : []),
              ...(recoveryAvailable
                  ? [
                        {
                            key: "recovery",
                            label: "恢复操作",
                            children: tabPanel(
                                "recovery",
                                <div className="flex flex-col gap-4">
                                    {mediaRecoverable ? (
                                        <Descriptions size="small" column={1} bordered title="作品保存恢复">
                                            <Descriptions.Item label="操作">
                                                <div className="flex flex-wrap items-center gap-2">
                                                    {log.billingStatus === "refunded" ? (
                                                        <>
                                                            <Button loading={querying} icon={<Save className="size-3.5" />} onClick={() => void runMediaRecovery("waive")}>
                                                                恢复，不扣费
                                                            </Button>
                                                            <Button type="primary" loading={querying} icon={<Save className="size-3.5" />} onClick={() => void runMediaRecovery("charge")}>
                                                                恢复并补扣
                                                            </Button>
                                                        </>
                                                    ) : (
                                                        <Button type="primary" loading={querying} icon={<Save className="size-3.5" />} onClick={() => void runMediaRecovery()}>
                                                            重新保存
                                                        </Button>
                                                    )}
                                                </div>
                                            </Descriptions.Item>
                                        </Descriptions>
                                    ) : null}
                                    {videoRecoveryAvailable(log) ? (
                                        <Descriptions size="small" column={1} bordered title="视频任务恢复">
                                            <Descriptions.Item label="已退款订单处理">
                                                <Checkbox checked={chargeRefunded} onChange={(event) => setChargeRefunded(event.target.checked)}>
                                                    若原账单已退款，恢复成功后显式补扣（默认不补扣）
                                                </Checkbox>
                                            </Descriptions.Item>
                                            <Descriptions.Item label="查询上游任务">
                                                <div className="flex flex-wrap gap-2">
                                                    <Input className="min-w-[220px] flex-1" value={providerRequestId} onChange={(event) => setProviderRequestIdDraft(event.target.value)} placeholder="供应商任务 ID" />
                                                    <Button type="primary" loading={querying} icon={<RefreshCw className="size-3.5" />} onClick={() => void runQuery()}>
                                                        查询上游任务
                                                    </Button>
                                                </div>
                                            </Descriptions.Item>
                                            <Descriptions.Item label="转存视频地址">
                                                <div className="flex flex-wrap gap-2">
                                                    <Input
                                                        className="min-w-[220px] flex-1"
                                                        prefix={<Link2 className="size-3.5 text-zinc-400 dark:text-zinc-500" />}
                                                        value={videoURL}
                                                        onChange={(event) => setVideoURL(event.target.value)}
                                                        placeholder="https://example.com/video.mp4"
                                                    />
                                                    <Button loading={querying} disabled={!videoURL.trim()} icon={<Save className="size-3.5" />} onClick={() => void runURLRecovery()}>
                                                        转存并回写
                                                    </Button>
                                                </div>
                                            </Descriptions.Item>
                                        </Descriptions>
                                    ) : null}
                                    {resultText ? (
                                        <Alert
                                            type={resultText.includes("失败") || resultText.includes("错误") ? "error" : resultText.includes("生成中") ? "warning" : "success"}
                                            showIcon
                                            title={resultText}
                                        />
                                    ) : null}
                                </div>,
                            ),
                        },
                    ]
                  : []),
          ]
        : [];

    return (
        <Drawer
            rootClassName="admin-api-log-detail-drawer"
            title={
                <div className="flex items-center gap-2">
                    <span>请求详情</span>
                    {outcome ? <Tag color={outcome.tone === "success" ? "success" : outcome.tone === "warning" ? "warning" : "error"}>{`请求${outcome.label}`}</Tag> : null}
                </div>
            }
            open={Boolean(logId)}
            onClose={onClose}
            size="62%"
            destroyOnHidden
        >
            {loading ? (
                <Skeleton active paragraph={{ rows: 10 }} />
            ) : log ? (
                <Tabs activeKey={activeTab} onChange={setActiveTab} items={tabItems} animated={false} />
            ) : (
                <Alert type="info" title="没有请求详情" />
            )}
        </Drawer>
    );
}

function BasicInfo({ log }: { log: ApiCallLog }) {
    const outcome = logStatus(log);
    return (
        <Descriptions size="small" column={2} bordered>
            <Descriptions.Item label="模型">{log.model || "未识别模型"}</Descriptions.Item>
            <Descriptions.Item label="协议插件">{log.protocolPluginName || log.protocolPluginId || "未记录"}</Descriptions.Item>
            <Descriptions.Item label="状态结果">
                <Tag color={outcome.tone === "success" ? "success" : outcome.tone === "warning" ? "warning" : "error"}>{outcome.label}</Tag>
            </Descriptions.Item>
            <Descriptions.Item label="请求类型">{requestKindText(log.requestKind)}</Descriptions.Item>
            <Descriptions.Item label="能力类型">{capabilityText(log.capability)}</Descriptions.Item>
            <Descriptions.Item label="耗时">{formatLatency(log.durationMs)}</Descriptions.Item>
            {(log.firstTokenMs ?? 0) > 0 || (log.outputTokens > 0 && log.durationMs > 0) ? (
                <Descriptions.Item label="首字延迟 / 输出速度" span={2}>
                    <span className="font-mono text-xs tabular-nums">
                        {(log.firstTokenMs ?? 0) > 0 ? `TTFT ${formatPerfMs(log.firstTokenMs ?? 0)}` : "TTFT —"}
                        {" · "}
                        {formatTokensPerSec(computeSingleLogTokensPerSec(log.outputTokens, log.durationMs, log.firstTokenMs))}
                        {(log.routeRun ?? 0) > 1 ? ` · 第 ${log.routeRun} 次切线尝试` : ""}
                    </span>
                </Descriptions.Item>
            ) : null}
            <Descriptions.Item label="请求路径" span={2}>
                <Typography.Text copyable className="break-all font-mono text-xs">
                    {[log.method, log.path].filter(Boolean).join(" ") || "未记录请求路径"}
                </Typography.Text>
            </Descriptions.Item>
            {log.protocolPluginVersion ? <Descriptions.Item label="插件版本">v{log.protocolPluginVersion}</Descriptions.Item> : null}
            {log.protocolProviderId ? (
                <Descriptions.Item label="提供方" span={log.protocolPluginVersion ? 1 : 2}>
                    <Typography.Text className="font-mono text-xs">{log.protocolProviderId}</Typography.Text>
                </Descriptions.Item>
            ) : null}
            {log.statusCode > 0 ? <Descriptions.Item label="响应码">HTTP {log.statusCode}</Descriptions.Item> : null}
            <Descriptions.Item label="开始时间">{formatLogDateTime(log.startedAt || log.createdAt)}</Descriptions.Item>
            <Descriptions.Item label="渠道">
                <span>{log.channelName || "未记录渠道"}</span>
                {log.channelKeyMasked ? (
                    <Tag className="ml-2 font-mono text-[11px]">{log.channelKeyMasked}</Tag>
                ) : null}
            </Descriptions.Item>
            <Descriptions.Item label="用户">{log.userDisplayName || log.userAccount || "未知用户"}</Descriptions.Item>
            <Descriptions.Item label="任务状态">{log.taskStatus || "-"}</Descriptions.Item>
            <Descriptions.Item label="计费">{logBillingLabel(log)}</Descriptions.Item>
            <Descriptions.Item label="轮询次数">{log.pollCount}</Descriptions.Item>
            {log.errorCode || log.error ? (
                <Descriptions.Item label="错误原因" span={2}>
                    <Typography.Text type="danger">
                        {log.error || "上游未返回错误详情"}
                        {log.errorCode ? ` (${log.errorCode})` : ""}
                    </Typography.Text>
                </Descriptions.Item>
            ) : null}
            <Descriptions.Item label="请求 ID" span={2}>
                <Typography.Text copyable className="break-all font-mono text-xs">
                    {log.id}
                </Typography.Text>
            </Descriptions.Item>
            {log.taskId ? (
                <Descriptions.Item label="任务 ID">
                    <Typography.Text copyable className="break-all font-mono text-xs">
                        {log.taskId}
                    </Typography.Text>
                </Descriptions.Item>
            ) : null}
            {log.providerRequestId ? (
                <Descriptions.Item label="供应商任务 ID">
                    <Typography.Text copyable className="break-all font-mono text-xs">
                        {log.providerRequestId}
                    </Typography.Text>
                </Descriptions.Item>
            ) : null}
            {log.upstreamUrl ? (
                <Descriptions.Item label="上游 URL" span={2}>
                    <Typography.Text copyable className="break-all font-mono text-xs">
                        {log.upstreamUrl}
                    </Typography.Text>
                </Descriptions.Item>
            ) : null}
        </Descriptions>
    );
}

function LogMediaPreview({ log }: { log: ApiCallLog }) {
    const source = log.mediaPreviewUrl ? (log.mediaPreviewUrl.startsWith("/api/admin/") ? adminApiLogMediaURL(log.id) : log.mediaPreviewUrl) : "";
    const [failed, setFailed] = useState(false);
    useEffect(() => setFailed(false), [source]);
    if (!source) return <Typography.Text type="secondary">无可预览媒体</Typography.Text>;
    if (failed) return <Typography.Text type="secondary">媒体读取失败，请稍后重试</Typography.Text>;
    return log.mediaPreviewKind === "video" ? (
        <ResourceVideo controls src={source} className="max-h-[70vh] w-full rounded bg-black object-contain" onError={() => setFailed(true)} />
    ) : log.mediaPreviewKind === "audio" ? (
        <ResourceAudio controls src={source} className="w-full" onError={() => setFailed(true)} />
    ) : (
        <img src={source} alt="生成结果" className="max-h-[70vh] w-full rounded object-contain" onError={() => setFailed(true)} />
    );
}

function PayloadTabs({ request, response }: { request?: string; response?: string }) {
    const items = [
        ...(request ? [{ key: "request", label: "请求", children: <PayloadBody body={request} /> }] : []),
        ...(response ? [{ key: "response", label: "响应", children: <PayloadBody body={response} /> }] : []),
    ];
    if (!items.length) return <Typography.Text type="secondary">未记录请求和响应报文</Typography.Text>;
    return <Tabs size="small" items={items} animated={false} />;
}

function PayloadBody({ body }: { body: string }) {
    return (
        <div className="relative">
            <Typography.Text
                copyable={{ text: body, tooltips: ["复制报文", "已复制"], icon: [<Copy key="c" fontSize={12} />, <Copy key="d" fontSize={12} />] }}
                className="absolute right-2 top-2 z-10 !text-zinc-500 dark:!text-zinc-400"
            />
            <pre className="max-h-[60vh] overflow-auto whitespace-pre-wrap break-words rounded-md border border-zinc-200 bg-zinc-50 p-3 text-xs leading-5 text-zinc-700 dark:border-zinc-700 dark:bg-zinc-900/60 dark:text-zinc-200">{body}</pre>
        </div>
    );
}

function TabScrollPanel({ tabKey, activeTab, layoutKey, children }: { tabKey: string; activeTab: string; layoutKey: string; children: ReactNode }) {
    const ref = useRef<HTMLDivElement>(null);
    const [maxHeight, setMaxHeight] = useState<number>();

    const measure = useCallback(() => {
        const el = ref.current;
        if (!el || tabKey !== activeTab) return;
        const top = el.getBoundingClientRect().top;
        setMaxHeight(Math.max(160, window.innerHeight - top - TAB_PANEL_BOTTOM_GAP));
    }, [activeTab, tabKey]);

    useLayoutEffect(() => {
        if (tabKey !== activeTab) return;
        measure();
        window.addEventListener("resize", measure);
        let innerRaf = 0;
        const outerRaf = requestAnimationFrame(() => {
            measure();
            innerRaf = requestAnimationFrame(measure);
        });
        return () => {
            window.removeEventListener("resize", measure);
            cancelAnimationFrame(outerRaf);
            cancelAnimationFrame(innerRaf);
        };
    }, [activeTab, layoutKey, measure, tabKey]);

    return (
        <div ref={ref} className="admin-api-log-detail-tab-panel" style={maxHeight ? { maxHeight, overflowY: "auto" } : undefined}>
            {children}
        </div>
    );
}


