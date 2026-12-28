import { useCallback, useEffect, useState } from "react";
import { useNavigate } from "react-router";
import { App, Button } from "antd";
import { Download, FilePlus2 } from "lucide-react";

import { getActiveUserScope } from "@/shared/lib/user-scope";
import { scopedIndexedDbStorage } from "@/shared/lib/indexed-db-storage";
import { CANVAS_RECOVERY_BACKUP_EVENT } from "@/shared/lib/storage-events";
import { listCanvasRecoveryBackups } from "@/features/canvas/services/sync/recovery";
import type { CanvasRecoveryBackup, CanvasRecoveryReason } from "@/features/canvas/services/sync/hydrate";
import { useCanvasStore } from "@/features/canvas";
import { exportCanvasProjects } from "../utils/canvas-export";

function recoveryReasonLabel(reason?: CanvasRecoveryReason) {
    if (reason === "conflict_reset") return "冲突重置前自动备份";
    if (reason === "remote_deleted") return "云端已删除，已保留最新本地内容";
    if (reason === "deleted_node_draft") return "远端删除节点前的本地修改";
    if (reason === "unverified_merge") return "待核对的本地合并副本";
    return "云端冲突，本地副本已保留";
}

/** 画布恢复副本入口：列出当前账号 scope 的恢复副本，支持导出压缩包或另存为新画布（不改写原 ID）。 */
export function CanvasRecoveryPanel() {
    const navigate = useNavigate();
    const { message } = App.useApp();
    const importProject = useCanvasStore((state) => state.importProject);
    const scope = getActiveUserScope();
    const [backups, setBackups] = useState<CanvasRecoveryBackup[]>([]);

    const load = useCallback(async () => {
        try {
            setBackups(await listCanvasRecoveryBackups(scopedIndexedDbStorage(getActiveUserScope())));
        } catch {
            setBackups([]);
        }
    }, []);

    useEffect(() => {
        void load();
        const onBackup = () => void load();
        window.addEventListener(CANVAS_RECOVERY_BACKUP_EVENT, onBackup);
        window.addEventListener("focus", onBackup);
        return () => {
            window.removeEventListener(CANVAS_RECOVERY_BACKUP_EVENT, onBackup);
            window.removeEventListener("focus", onBackup);
        };
    }, [load, scope]);

    if (!backups.length) return null;

    const exportBackup = async (backup: CanvasRecoveryBackup) => {
        try {
            await exportCanvasProjects([backup.project], backup.title);
        } catch (error) {
            message.error(error instanceof Error ? `导出恢复副本失败：${error.message}` : "导出恢复副本失败");
        }
    };

    const restoreAsNewCanvas = (backup: CanvasRecoveryBackup) => {
        const nextId = importProject(backup.project);
        message.success("已将恢复副本另存为新画布");
        navigate(`/canvas/${nextId}`);
    };

    return (
        <section
            role="region"
            aria-label="画布恢复副本"
            data-canvas-recovery-panel
            className="rounded-lg border border-border bg-muted/60 px-3 py-2 text-xs text-foreground"
        >
            <div className="mb-1.5 font-medium">画布恢复副本（{backups.length}）</div>
            <div className="space-y-1.5">
                {backups.map((backup) => (
                    <div
                        key={backup.projectId}
                        data-canvas-recovery-entry={backup.projectId}
                        className="flex flex-wrap items-center justify-between gap-2 rounded border border-border bg-background/80 px-2 py-1.5"
                    >
                        <div className="min-w-0 flex-1">
                            <div className="truncate font-medium">{backup.title}</div>
                            <div className="text-[11px] opacity-80">
                                {recoveryReasonLabel(backup.reason)} · {backup.nodeCount} 个节点 · {new Date(backup.savedAt).toLocaleString()}
                            </div>
                        </div>
                        <div className="flex shrink-0 items-center gap-1">
                            <Button size="small" icon={<Download className="size-3.5" />} onClick={() => void exportBackup(backup)}>
                                导出
                            </Button>
                            <Button size="small" type="primary" icon={<FilePlus2 className="size-3.5" />} onClick={() => restoreAsNewCanvas(backup)}>
                                另存为画布
                            </Button>
                        </div>
                    </div>
                ))}
            </div>
        </section>
    );
}
