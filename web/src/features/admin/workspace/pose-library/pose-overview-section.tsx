import { CloudDownload, RotateCcw, Square } from "lucide-react";
import { Button, Card, Col, Flex, Progress, Row, Space, Statistic, Typography, theme } from "antd";

import type { PoseLibraryItemStatus, PoseLibraryStats } from "@/shared/types/pose-library";

export type PoseSyncProgressState = {
    running: boolean;
    succeeded: number;
    failed: number;
    lastError?: string;
    aborted?: boolean;
};

type PoseOverviewSectionProps = {
    loading: boolean;
    stats?: PoseLibraryStats;
    readyPercent: number;
    syncBatchSize: number;
    syncProgress: PoseSyncProgressState | null;
    onSelectStatus: (status: PoseLibraryItemStatus) => void;
    onStartSync: (retryFailed: boolean) => void;
    onStopSync: () => void;
};

/**
 * 姿势参考库顶部 4 项统计卡片与常驻「图片同步」独立操作面板（1:1 对齐影策治理流）：
 * - 统计卡片展示姿势图总数（含已停用计数）、已同步（含百分比）、待同步、同步失败；
 * - 图片同步卡片常驻可见，承载「同步图片」「重试失败」「停止」与总进度条，顶栏保持极简三按钮。
 */
export function PoseOverviewSection({
    loading,
    stats,
    readyPercent,
    syncBatchSize,
    syncProgress,
    onSelectStatus,
    onStartSync,
    onStopSync,
}: PoseOverviewSectionProps) {
    const { token: antToken } = theme.useToken();
    const disabledCount = Math.max(0, (stats?.total ?? 0) - (stats?.enabled ?? 0));
    const pendingCount = stats?.pending ?? 0;
    const failedCount = stats?.failed ?? 0;
    const totalCount = stats?.total ?? 0;

    return (
        <>
            <Row gutter={[12, 12]}>
                <Col xs={24} sm={12} xl={6}>
                    <Card variant="borderless" loading={loading}>
                        <Statistic title="姿势图总数" value={stats ? stats.total : "—"} />
                        <Typography.Text type="secondary" className="!text-xs">
                            {disabledCount > 0 ? `${disabledCount} 张已停用` : `已启用 ${stats?.enabled ?? 0} 张`}
                        </Typography.Text>
                    </Card>
                </Col>
                <Col xs={24} sm={12} xl={6}>
                    <Card variant="borderless" hoverable loading={loading} onClick={() => onSelectStatus("ready")}>
                        <Statistic
                            title="已同步"
                            value={stats ? stats.ready : "—"}
                            styles={{ content: { color: antToken.colorSuccess } }}
                        />
                        <Typography.Text type="secondary" className="!text-xs">
                            {totalCount > 0 ? `${readyPercent}%` : "点击筛选"}
                        </Typography.Text>
                    </Card>
                </Col>
                <Col xs={24} sm={12} xl={6}>
                    <Card variant="borderless" hoverable loading={loading} onClick={() => onSelectStatus("pending")}>
                        <Statistic
                            title="待同步"
                            value={stats ? pendingCount : "—"}
                            styles={{ content: { color: pendingCount > 0 ? antToken.colorWarning : undefined } }}
                        />
                        <Typography.Text type="secondary" className="!text-xs">
                            等待拉取图片
                        </Typography.Text>
                    </Card>
                </Col>
                <Col xs={24} sm={12} xl={6}>
                    <Card variant="borderless" hoverable loading={loading} onClick={() => onSelectStatus("failed")}>
                        <Statistic
                            title="同步失败"
                            value={stats ? failedCount : "—"}
                            styles={{ content: { color: failedCount > 0 ? antToken.colorError : undefined } }}
                        />
                        <Typography.Text type="secondary" className="!text-xs">
                            点击查看错误原因
                        </Typography.Text>
                    </Card>
                </Col>
            </Row>

            <Card variant="borderless" data-testid="pose-sync-panel">
                <Flex vertical gap={10}>
                    <Flex justify="space-between" align="center" wrap="wrap" gap={12}>
                        <div className="min-w-0 flex-1">
                            <Typography.Text strong className="!text-sm">
                                图片同步
                            </Typography.Text>
                            <Typography.Paragraph type="secondary" className="!mb-0 !mt-1 !text-xs">
                                服务器按导入时填写的来源地址下载缩略图和原图，保存到本站对象存储（pose-library/）。每批{" "}
                                {syncBatchSize} 条，可随时停止，下次继续。
                            </Typography.Paragraph>
                        </div>
                        <Space wrap>
                            {syncProgress?.running ? (
                                <Button danger icon={<Square size={13} />} onClick={onStopSync}>
                                    停止
                                </Button>
                            ) : (
                                <>
                                    {failedCount > 0 ? (
                                        <Button icon={<RotateCcw size={14} />} onClick={() => onStartSync(true)}>
                                            重试失败（{failedCount}）
                                        </Button>
                                    ) : null}
                                    <Button
                                        type="primary"
                                        icon={<CloudDownload size={14} />}
                                        disabled={pendingCount <= 0}
                                        onClick={() => onStartSync(false)}
                                    >
                                        同步图片{pendingCount > 0 ? `（${pendingCount}）` : ""}
                                    </Button>
                                </>
                            )}
                        </Space>
                    </Flex>

                    {totalCount > 0 ? (
                        <Progress
                            percent={readyPercent}
                            status={syncProgress?.running ? "active" : failedCount > 0 && pendingCount === 0 ? "exception" : undefined}
                            format={() => `${stats?.ready ?? 0}/${totalCount}`}
                        />
                    ) : null}

                    {syncProgress ? (
                        <Typography.Text type="secondary" className="!text-xs">
                            {syncProgress.running ? "同步中" : syncProgress.aborted ? "已停止" : "上次同步"}：成功{" "}
                            {syncProgress.succeeded}，失败 {syncProgress.failed}
                            {syncProgress.lastError ? ` · 最近错误：${syncProgress.lastError}` : ""}
                        </Typography.Text>
                    ) : null}
                </Flex>
            </Card>
        </>
    );
}
