import { App, Button, Card, DatePicker, Flex, Input, InputNumber, Modal, Segmented, Select, Tag, Tooltip, Typography } from "antd";
import { CircleHelp, Download, RefreshCw } from "lucide-react";
import dayjs from "dayjs";
import { localDefaultRange, localRangePreset } from "@/features/admin/lib/query-params";
import { useEffect, useMemo, useState } from "react";
import { useSearchParams } from "react-router";

import {
    batchRecoverAdminApiLogs,
    cleanupAdminClientDiagnostics,
    deleteAdminApiLogs,
    exportAdminApiLogs,
    type ApiCallLog,
} from "@/features/admin";
import { useUserStore } from "@/shared/stores/use-user-store";
import { ApiLogDetailDrawer } from "./components/api-log-detail-drawer";
import { ApiLogTable } from "./components/api-log-table";
import { ClientDiagnosticDetailDrawer } from "./components/client-diagnostic-detail-drawer";
import { ClientDiagnosticsTable } from "./components/client-diagnostics-table";
import { MediaPreviewModal } from "./components/media-preview-modal";
import { SmsLogTable } from "./components/sms-log-table";
import { getLogColumns } from "./log-columns";
import {
    DIAGNOSTICS_VIEW_OPTION,
    formatLogDateTime,
    normalizeCapabilityLabel,
    patchLogSearchParams,
    RANGE_PRESETS,
    readLogSearchFilters,
    toApiLogQuery,
    VIEW_OPTIONS,
} from "./log-params";
import { LogToolbar } from "./log-toolbar";
import { getSmsLogColumns, SMS_PROVIDER_LABEL, SMS_SCENE_LABEL, SMS_STATUS_LABEL, SMS_VIEW_OPTION } from "./sms-log-columns";
import { useApiLogData, useClientDiagnosticData, useLogFilterOptions, useSmsLogData } from "./use-admin-logs";

const DEFAULT_RANGE = localDefaultRange();

export default function AdminLogsPage() {
    const token = useUserStore((state) => state.user?.id ?? "");
    const { message, modal } = App.useApp();
    const [searchParams, setSearchParams] = useSearchParams();

    const filters = readLogSearchFilters(searchParams);
    const { view, keyword, status, recordType, capability, from: fromDay, to: toDay, userId, projectId, fingerprint, model: modelFilter, channelId, smsScene, smsStatus, smsProvider, smsDate, page, pageSize } = filters;

    const [selectedIds, setSelectedIds] = useState<string[]>([]);
    const [detailLogId, setDetailLogId] = useState<string | null>(null);
    const [detailDiagnosticId, setDetailDiagnosticId] = useState<string | null>(null);
    const [previewLog, setPreviewLog] = useState<ApiCallLog | null>(null);
    const [batchRecovering, setBatchRecovering] = useState(false);
    const [exporting, setExporting] = useState(false);
    const [cleanupOpen, setCleanupOpen] = useState(false);
    const [cleanupDays, setCleanupDays] = useState(30);
    const [cleaning, setCleaning] = useState(false);
    const [diagnosticCleanupOpen, setDiagnosticCleanupOpen] = useState(false);
    const [diagnosticCleanupDays, setDiagnosticCleanupDays] = useState(7);
    const [diagnosticCleaning, setDiagnosticCleaning] = useState(false);
    const [keywordDraft, setKeywordDraft] = useState(keyword);
    const [projectIdDraft, setProjectIdDraft] = useState(projectId);
    const [fingerprintDraft, setFingerprintDraft] = useState(fingerprint);

    const { userOptions, searchUserOptions, channelOptions, modelOptions, searchModelOptions } = useLogFilterOptions(token);
    const effectiveView = filters.view;
    const isSmsView = effectiveView === "sms";
    const isDiagnosticsView = effectiveView === "diagnostics";
    const isApiLogView = !isSmsView && !isDiagnosticsView;
    const apiLogs = useApiLogData(token, filters, isApiLogView);
    const smsLogs = useSmsLogData(token, filters, isSmsView);
    const diagnosticReports = useClientDiagnosticData(token, filters, isDiagnosticsView);

    useEffect(() => setKeywordDraft(keyword), [keyword]);
    useEffect(() => setProjectIdDraft(projectId), [projectId]);
    useEffect(() => setFingerprintDraft(fingerprint), [fingerprint]);
    useEffect(() => {
        setSelectedIds([]);
    }, [view, keyword, status, recordType, capability, fromDay, toDay, userId, projectId, fingerprint, modelFilter, channelId, smsScene, smsStatus, smsProvider, smsDate, page, pageSize]);

    const patchParams = (patch: Record<string, string | number>) => {
        setSearchParams(patchLogSearchParams(searchParams, patch), { replace: true });
    };

    const activeFilters = isSmsView
        ? [
              { key: "filter", label: keyword ? `关键字：${keyword}` : "" },
              { key: "smsScene", label: smsScene ? `场景：${SMS_SCENE_LABEL[smsScene] || smsScene}` : "" },
              { key: "smsStatus", label: smsStatus ? `状态：${SMS_STATUS_LABEL[smsStatus] || smsStatus}` : "" },
              { key: "smsProvider", label: smsProvider ? `厂商：${SMS_PROVIDER_LABEL[smsProvider] || smsProvider}` : "" },
              { key: "date", label: smsDate ? `日期：${smsDate}` : "" },
          ].flatMap(({ key, label }) => (label ? [{ key, label, onRemove: () => patchParams({ [key]: "", page: 1 }) }] : []))
        : isDiagnosticsView
          ? [
                { key: "from", label: fromDay && toDay ? `日期：${fromDay} 至 ${toDay}` : "" },
                { key: "userId", label: userId ? `用户：${userOptions.find((o) => o.value === userId)?.label || userId}` : "" },
                { key: "projectId", label: projectId ? `画布：${projectId}` : "" },
                { key: "fingerprint", label: fingerprint ? `指纹：${fingerprint}` : "" },
            ].flatMap(({ key, label }) => (label ? [{ key, label, onRemove: () => patchParams(key === "from" ? { from: "", to: "", page: 1 } : { [key]: "", page: 1 }) }] : []))
          : [
                { key: "from", label: fromDay && toDay ? `日期：${fromDay} 至 ${toDay}` : "" },
                { key: "userId", label: userId ? `用户：${userOptions.find((o) => o.value === userId)?.label || userId}` : "" },
                { key: "model", label: modelFilter ? `模型：${modelFilter}` : "" },
                { key: "channelId", label: channelId ? `渠道：${channelOptions.find((o) => o.value === channelId)?.label || channelId}` : "" },
                { key: "recordType", label: recordType !== "request" ? `类型：${recordType === "download" ? "仅下载" : "全部明细"}` : "" },
                { key: "capability", label: capability !== "all" ? `能力：${normalizeCapabilityLabel(capability)}` : "" },
                { key: "status", label: status !== "all" ? `结果：${status === "succeeded" ? "成功" : "失败"}` : "" },
            ].flatMap(({ key, label }) => (label ? [{ key, label, onRemove: () => patchParams(key === "from" ? { from: "", to: "", page: 1 } : { [key]: "", page: 1 }) }] : []));

    const columns = useMemo(
        () => getLogColumns(isApiLogView ? effectiveView : "troubleshoot", (log) => setDetailLogId(log.id), (log) => setPreviewLog(log)),
        [effectiveView, isApiLogView],
    );
    const smsColumns = useMemo(() => getSmsLogColumns(formatLogDateTime), []);

    const runBatchRecovery = async () => {
        if (!token) return;
        setBatchRecovering(true);
        try {
            const result = await batchRecoverAdminApiLogs( selectedIds);
            modal.info({
                title: "批量恢复处理结果",
                width: 560,
                content: (
                    <div className="max-h-[50vh] space-y-2 overflow-auto">
                        <div className="mb-3">成功 {result.success} 条，失败 {result.failed} 条，跳过 {result.skipped} 条</div>
                        {(result.items || []).map((item) => (
                            <div key={item.logId} className="rounded border border-zinc-200 px-3 py-2 text-xs dark:border-zinc-700">
                                <div className="font-mono">{item.logId}</div>
                                <div>{item.recovered ? "成功" : item.error?.startsWith("跳过") ? item.error : item.providerStatus ? `仍在生成中（${item.providerStatus}）` : `失败：${item.error || "未恢复"}`}</div>
                            </div>
                        ))}
                    </div>
                ),
            });
            setSelectedIds([]);
            apiLogs.refresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "批量恢复失败");
        } finally {
            setBatchRecovering(false);
        }
    };

    const runExport = async (ids?: string[]) => {
        if (!token) return;
        setExporting(true);
        try {
            const blob = await exportAdminApiLogs( ids ? { ids, recordType } : toApiLogQuery(filters));
            const url = URL.createObjectURL(blob);
            const link = document.createElement("a");
            link.href = url;
            link.download = `请求明细-${new Date().toISOString().slice(0, 10)}.csv`;
            link.click();
            window.setTimeout(() => URL.revokeObjectURL(url), 1000);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "导出请求明细失败");
        } finally {
            setExporting(false);
        }
    };

    const applyDateRange = (start: dayjs.Dayjs | null, end: dayjs.Dayjs | null) => {
        if (start && end && end.diff(start, "day") + 1 > 366) {
            message.warning("单次最多查询 366 天，请缩小日期范围");
            return;
        }
        patchParams({ from: start && end ? start.format("YYYY-MM-DD") : "", to: start && end ? end.format("YYYY-MM-DD") : "", page: 1 });
    };

    const applyPreset = (days: number) => {
        patchParams({ ...localRangePreset(days), page: 1 });
    };

    const runCleanup = async () => {
        if (!token) return;
        if (cleanupDays <= 0) {
            message.warning("清理天数必须大于 0");
            return;
        }
        setCleaning(true);
        try {
            const result = await deleteAdminApiLogs( cleanupDays);
            message.success(`已清理 ${result.removed} 条请求明细`);
            setCleanupOpen(false);
            apiLogs.refresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "清理请求明细失败");
        } finally {
            setCleaning(false);
        }
    };

    const runDiagnosticCleanup = async () => {
        if (!token) return;
        if (!Number.isInteger(diagnosticCleanupDays) || diagnosticCleanupDays < 0) {
            message.warning("保留天数必须为不小于 0 的整数");
            return;
        }
        setDiagnosticCleaning(true);
        try {
            const result = await cleanupAdminClientDiagnostics(diagnosticCleanupDays);
            message.success(`已清理 ${result.removed} 条客户端诊断报告`);
            setDiagnosticCleanupOpen(false);
            diagnosticReports.refresh();
        } catch (error) {
            message.error(error instanceof Error ? error.message : "清理客户端诊断失败");
        } finally {
            setDiagnosticCleaning(false);
        }
    };

    const refreshCurrent = () => (isSmsView ? smsLogs.refresh() : isDiagnosticsView ? diagnosticReports.refresh() : apiLogs.refresh());
    const currentLoading = isSmsView ? smsLogs.loading : isDiagnosticsView ? diagnosticReports.loading : apiLogs.loading;
    const rangeValue: [dayjs.Dayjs, dayjs.Dayjs] = fromDay && toDay ? [dayjs(fromDay), dayjs(toDay)] : [dayjs(DEFAULT_RANGE.from), dayjs(DEFAULT_RANGE.to)];

    return (
        <main className="p-3 md:p-6">
            <Flex vertical gap={16} className="w-full">
                <Card variant="borderless">
                    <Flex justify="space-between" align="center" wrap="wrap" gap={12} className="mb-4">
                        <Segmented
                            options={[...VIEW_OPTIONS, SMS_VIEW_OPTION, DIAGNOSTICS_VIEW_OPTION]}
                            value={effectiveView}
                            onChange={(value) => patchParams({ view: value === "troubleshoot" ? "" : String(value), page: 1 })}
                        />
                        <Flex gap={8} align="center" wrap="wrap">
                            {isSmsView ? (
                                <DatePicker
                                    allowClear
                                    placeholder="选择日期"
                                    value={smsDate ? dayjs(smsDate) : undefined}
                                    onChange={(date) => patchParams({ date: date ? date.format("YYYY-MM-DD") : "", page: 1 })}
                                />
                            ) : (
                                <>
                                    <Tooltip title="按浏览器本地时区自然日查询，单次最多 366 天">
                                        <CircleHelp size={14} className="cursor-help text-zinc-400" />
                                    </Tooltip>
                                    {RANGE_PRESETS.map((preset) => (
                                        <Button key={preset.value} onClick={() => applyPreset(preset.value)}>{preset.label}</Button>
                                    ))}
                                    <DatePicker.RangePicker value={rangeValue} allowClear onChange={(dates) => applyDateRange(dates?.[0] || null, dates?.[1] || null)} />
                                </>
                            )}
                            <Tooltip title="刷新">
                                <Button
                                    icon={<RefreshCw size={14} />}
                                    loading={currentLoading}
                                    onClick={refreshCurrent}
                                    aria-label="刷新"
                                />
                            </Tooltip>
                            {isDiagnosticsView ? (
                                <Button onClick={() => setDiagnosticCleanupOpen(true)}>清理过期诊断</Button>
                            ) : isApiLogView ? (
                                <>
                                    <Button icon={<Download size={14} />} loading={exporting} onClick={() => void runExport()} aria-label="导出 CSV">导出</Button>
                                    <Button onClick={() => setCleanupOpen(true)}>清理旧日志</Button>
                                </>
                            ) : null}
                        </Flex>
                    </Flex>
                    <LogToolbar
                        keyword={keywordDraft}
                        onKeywordChange={setKeywordDraft}
                        onSearch={() => patchParams({ filter: keywordDraft.trim(), page: 1 })}
                        placeholder={
                            isSmsView
                                ? "搜索手机号、请求号或错误，回车查询"
                                : isDiagnosticsView
                                  ? "搜索报告编号、用户、画布 ID、路由、指纹或摘要，回车查询"
                                  : undefined
                        }
                    >
                        {isSmsView ? (
                            <SmsLogFilters
                                scene={smsScene}
                                status={smsStatus}
                                provider={smsProvider}
                                onChange={(patch) => patchParams({ ...patch, page: 1 })}
                            />
                        ) : isDiagnosticsView ? (
                            <ClientDiagnosticFilters
                                userId={userId}
                                projectIdDraft={projectIdDraft}
                                fingerprintDraft={fingerprintDraft}
                                activeFingerprint={fingerprint}
                                userOptions={userOptions}
                                searchUserOptions={searchUserOptions}
                                onProjectIdDraftChange={setProjectIdDraft}
                                onFingerprintDraftChange={setFingerprintDraft}
                                onChange={(patch) => patchParams({ ...patch, page: 1 })}
                            />
                        ) : (
                            <ApiLogFilters
                                userId={userId}
                                model={modelFilter}
                                channelId={channelId}
                                recordType={recordType}
                                capability={capability}
                                status={status}
                                userOptions={userOptions}
                                searchUserOptions={searchUserOptions}
                                searchModelOptions={searchModelOptions}
                                modelOptions={modelOptions}
                                channelOptions={channelOptions}
                                onChange={(patch) => patchParams({ ...patch, page: 1 })}
                            />
                        )}
                    </LogToolbar>
                    <LoadErrorBanner
                        message={
                            isSmsView
                                ? smsLogs.error
                                    ? `短信记录读取失败：${smsLogs.error}`
                                    : ""
                                : isDiagnosticsView
                                  ? diagnosticReports.error
                                      ? `客户端诊断读取失败：${diagnosticReports.error}`
                                      : ""
                                  : apiLogs.error
                                    ? `请求明细读取失败：${apiLogs.error}`
                                    : ""
                        }
                        onRetry={refreshCurrent}
                    />
                    {isApiLogView && selectedIds.length > 0 ? (
                        <Flex align="center" gap={8} className="mt-3 rounded-md border border-zinc-200 bg-zinc-50 px-3 py-2 dark:border-zinc-700 dark:bg-zinc-900/50">
                            <Typography.Text>已选 {selectedIds.length} 条</Typography.Text>
                            <Button loading={batchRecovering} icon={<RefreshCw size={14} />} onClick={() => void runBatchRecovery()}>批量恢复</Button>
                            <Button icon={<Download size={14} />} onClick={() => void runExport(selectedIds)}>导出已选</Button>
                            <Button type="link" onClick={() => setSelectedIds([])}>清空选择</Button>
                        </Flex>
                    ) : null}
                </Card>

                <Card variant="borderless">
                    {isSmsView ? (
                        <SmsLogTable
                            logs={smsLogs.logs}
                            loading={smsLogs.loading}
                            total={smsLogs.total}
                            page={page}
                            pageSize={pageSize}
                            columns={smsColumns}
                            emptyText={smsLogs.error ? "数据暂不可用，请重试" : activeFilters.length > 0 || keyword ? "没有符合筛选条件的记录" : "暂无短信记录"}
                            onPageChange={(nextPage, nextSize) => patchParams({ page: nextPage, pageSize: nextSize })}
                        />
                    ) : isDiagnosticsView ? (
                        <ClientDiagnosticsTable
                            reports={diagnosticReports.reports}
                            loading={diagnosticReports.loading}
                            total={diagnosticReports.total}
                            page={page}
                            pageSize={pageSize}
                            activeFingerprint={fingerprint}
                            emptyText={
                                diagnosticReports.error
                                    ? "数据暂不可用，请重试"
                                    : activeFilters.length > 0 || keyword
                                      ? "没有符合筛选条件的诊断报告"
                                      : "暂无客户端诊断报告"
                            }
                            onPageChange={(nextPage, nextSize) => patchParams({ page: nextPage, pageSize: nextSize })}
                            onSelectFingerprint={(nextFingerprint) => patchParams({ fingerprint: nextFingerprint, page: 1 })}
                            onViewDetail={(report) => setDetailDiagnosticId(report.id)}
                        />
                    ) : (
                        <ApiLogTable
                            logs={apiLogs.logs}
                            loading={apiLogs.loading}
                            total={apiLogs.total}
                            page={page}
                            pageSize={pageSize}
                            columns={columns}
                            selectedIds={selectedIds}
                            onSelectedChange={setSelectedIds}
                            onPageChange={(nextPage, nextSize) => patchParams({ page: nextPage, pageSize: nextSize })}
                            onRowClick={(log) => setDetailLogId(log.id)}
                            emptyText={apiLogs.error ? "数据暂不可用，请重试" : activeFilters.length > 0 || keyword ? "没有符合筛选条件的记录" : "暂无请求明细"}
                        />
                    )}
                </Card>
            </Flex>

            <ApiLogDetailDrawer
                logId={detailLogId}
                token={token || ""}
                onClose={() => setDetailLogId(null)}
                onLogUpdated={(next) => apiLogs.setLogs((items) => items.map((item) => (item.id === next.id ? next : item)))}
            />

            <ClientDiagnosticDetailDrawer
                reportId={detailDiagnosticId}
                token={token || ""}
                onClose={() => setDetailDiagnosticId(null)}
                onFilterFingerprint={(nextFingerprint) => patchParams({ fingerprint: nextFingerprint, page: 1 })}
            />

            <MediaPreviewModal log={previewLog} onClose={() => setPreviewLog(null)} />
            <Modal
                title="清理旧请求明细"
                open={cleanupOpen}
                onOk={() => void runCleanup()}
                onCancel={() => setCleanupOpen(false)}
                okText="清理"
                cancelText="取消"
                okButtonProps={{ danger: true, loading: cleaning }}
                destroyOnHidden
            >
                <Flex align="center" gap={8}>
                    <span>删除早于</span>
                    <InputNumber min={1} value={cleanupDays} onChange={(value) => setCleanupDays(Number(value) || 1)} />
                    <span>天的请求明细（不可恢复）</span>
                </Flex>
            </Modal>

            <Modal
                title="清理过期客户端诊断"
                open={diagnosticCleanupOpen}
                onOk={() => void runDiagnosticCleanup()}
                onCancel={() => setDiagnosticCleanupOpen(false)}
                okText="确认清理"
                cancelText="取消"
                okButtonProps={{ danger: true, loading: diagnosticCleaning }}
                destroyOnHidden
            >
                <Flex vertical gap={8}>
                    <Flex align="center" gap={8}>
                        <span>保留最近</span>
                        <InputNumber
                            min={0}
                            max={365}
                            precision={0}
                            value={diagnosticCleanupDays}
                            onChange={(value) => setDiagnosticCleanupDays(value == null ? 7 : Math.max(0, Math.floor(Number(value))))}
                        />
                        <span>天的客户端诊断报告（默认 7 天）</span>
                    </Flex>
                    <Typography.Text type="secondary" className="text-xs">
                        保留天数设为 0 时将立即清理全部客户端诊断报告，清理后不可恢复。
                    </Typography.Text>
                </Flex>
            </Modal>
        </main>
    );
}

function LoadErrorBanner({ message, onRetry }: { message: string; onRetry: () => void }) {
    if (!message) return null;
    return (
        <div className="mt-3">
            <Typography.Text type="danger">{message} </Typography.Text>
            <Button onClick={onRetry}>重试</Button>
        </div>
    );
}

function ClientDiagnosticFilters({
    userId,
    projectIdDraft,
    fingerprintDraft,
    activeFingerprint,
    userOptions,
    searchUserOptions,
    onProjectIdDraftChange,
    onFingerprintDraftChange,
    onChange,
}: {
    userId: string;
    projectIdDraft: string;
    fingerprintDraft: string;
    activeFingerprint: string;
    userOptions: { value: string; label: string }[];
    searchUserOptions: (keyword: string) => void;
    onProjectIdDraftChange: (value: string) => void;
    onFingerprintDraftChange: (value: string) => void;
    onChange: (patch: Record<string, string>) => void;
}) {
    return (
        <>
            <Select
                className="!w-[140px]"
                allowClear
                showSearch
                filterOption={false}
                onSearch={searchUserOptions}
                placeholder="全部用户"
                value={userId || undefined}
                options={userOptions}
                onChange={(value) => onChange({ userId: value || "" })}
            />
            <Input
                className="!w-[180px]"
                allowClear
                placeholder="画布 ID，回车筛选"
                value={projectIdDraft}
                onChange={(event) => {
                    const next = event.target.value;
                    onProjectIdDraftChange(next);
                    if (next === "") onChange({ projectId: "" });
                }}
                onPressEnter={() => onChange({ projectId: projectIdDraft.trim() })}
                onBlur={() => onChange({ projectId: projectIdDraft.trim() })}
            />
            <Input
                className="!w-[180px]"
                allowClear
                placeholder="故障指纹，回车筛选"
                value={fingerprintDraft}
                onChange={(event) => {
                    const next = event.target.value;
                    onFingerprintDraftChange(next);
                    if (next === "") onChange({ fingerprint: "" });
                }}
                onPressEnter={() => onChange({ fingerprint: fingerprintDraft.trim() })}
                onBlur={() => onChange({ fingerprint: fingerprintDraft.trim() })}
            />
            {activeFingerprint ? (
                <Tag color="blue" closable onClose={() => onChange({ fingerprint: "" })} className="!m-0 font-mono">
                    指纹：{activeFingerprint}
                </Tag>
            ) : null}
        </>
    );
}

function SmsLogFilters({
    scene,
    status,
    provider,
    onChange,
}: {
    scene: string;
    status: string;
    provider: string;
    onChange: (patch: Record<string, string>) => void;
}) {
    return (
        <>
            <Select
                className="!w-[120px]"
                allowClear
                placeholder="全部场景"
                value={scene || undefined}
                options={Object.entries(SMS_SCENE_LABEL).map(([value, label]) => ({ value, label }))}
                onChange={(value) => onChange({ smsScene: value || "" })}
            />
            <Select
                className="!w-[120px]"
                allowClear
                placeholder="全部状态"
                value={status || undefined}
                options={Object.entries(SMS_STATUS_LABEL).map(([value, label]) => ({ value, label }))}
                onChange={(value) => onChange({ smsStatus: value || "" })}
            />
            <Select
                className="!w-[120px]"
                allowClear
                placeholder="全部厂商"
                value={provider || undefined}
                options={Object.entries(SMS_PROVIDER_LABEL).map(([value, label]) => ({ value, label }))}
                onChange={(value) => onChange({ smsProvider: value || "" })}
            />
        </>
    );
}

function ApiLogFilters({
    userId,
    model,
    channelId,
    recordType,
    capability,
    status,
    userOptions,
    searchUserOptions,
    searchModelOptions,
    modelOptions,
    channelOptions,
    onChange,
}: {
    userId: string;
    model: string;
    channelId: string;
    recordType: string;
    capability: string;
    status: string;
    userOptions: { value: string; label: string }[];
    searchUserOptions: (keyword: string) => void;
    searchModelOptions: (keyword: string) => void;
    modelOptions: string[];
    channelOptions: { value: string; label: string }[];
    onChange: (patch: Record<string, string>) => void;
}) {
    return (
        <>
            <Select className="!w-[140px]" allowClear showSearch filterOption={false} onSearch={searchUserOptions} placeholder="全部用户" value={userId || undefined} options={userOptions} onChange={(value) => onChange({ userId: value || "" })} />
            <Select className="!w-[160px]" allowClear showSearch filterOption={false} onSearch={searchModelOptions} placeholder="全部模型" value={model || undefined} options={modelOptions.map((name) => ({ value: name, label: name }))} onChange={(value) => onChange({ model: value || "" })} />
            <Select className="!w-[140px]" allowClear showSearch optionFilterProp="label" placeholder="全部渠道" value={channelId || undefined} options={channelOptions} onChange={(value) => onChange({ channelId: value || "" })} />
            <Select
                className="!w-[120px]"
                value={recordType}
                onChange={(value) => onChange({ recordType: value })}
                options={[
                    { label: "仅请求", value: "request" },
                    { label: "仅下载", value: "download" },
                    { label: "全部明细", value: "all" },
                ]}
            />
            <Select
                className="!w-[120px]"
                value={capability}
                onChange={(value) => onChange({ capability: value })}
                options={[
                    { label: "全部能力", value: "all" },
                    { label: "文本", value: "text" },
                    { label: "图片", value: "image" },
                    { label: "视频", value: "video" },
                    { label: "音频", value: "audio" },
                ]}
            />
            <Select
                className="!w-[120px]"
                value={status}
                onChange={(value) => onChange({ status: value })}
                options={[
                    { label: "全部结果", value: "all" },
                    { label: "成功", value: "succeeded" },
                    { label: "失败", value: "failed" },
                ]}
            />
        </>
    );
}
