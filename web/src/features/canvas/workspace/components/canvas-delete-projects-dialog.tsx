"use client";

import { useState } from "react";
import { Button, Modal, Typography } from "antd";

import { useAssetStore } from "@/features/asset-state";
import { cancelPendingCanvasDeletes, deleteCanvasProjectsWithRemoteSync, retryPendingCanvasDeletes } from "@/shared/runtime-bridge";
import { useCanvasUiStore } from "../stores/use-canvas-ui-store";

export function CanvasDeleteProjectsDialog() {
    const ids = useCanvasUiStore((state) => state.deleteProjectIds);
    const setDeleteIds = useCanvasUiStore((state) => state.setDeleteProjectIds);
    const removeSelectedIds = useCanvasUiStore((state) => state.removeSelectedProjectIds);
    const cleanupImages = useAssetStore((state) => state.cleanupImages);
    const [submitting, setSubmitting] = useState(false);
    const [error, setError] = useState("");
    const close = () => {
        if (submitting) return;
        setError("");
        setDeleteIds([]);
    };
    const confirm = async () => {
        if (!ids.length || submitting) return;
        setSubmitting(true);
        setError("");
        try {
            await deleteCanvasProjectsWithRemoteSync(ids);
            cleanupImages();
            removeSelectedIds(ids);
            setDeleteIds([]);
        } catch (cause) {
            // 保留 outbox 与错误，支持重试或撤销；不吞掉远端错误。
            setError(cause instanceof Error ? cause.message : "删除失败，请重试");
        } finally {
            setSubmitting(false);
        }
    };
    const undo = async () => {
        try {
            await cancelPendingCanvasDeletes(ids);
            setError("");
            setDeleteIds([]);
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "撤销失败，请重试");
        }
    };
    const retry = async () => {
        setSubmitting(true);
        setError("");
        try {
            await retryPendingCanvasDeletes();
            cleanupImages();
            removeSelectedIds(ids);
            setDeleteIds([]);
        } catch (cause) {
            setError(cause instanceof Error ? cause.message : "删除失败，请重试");
        } finally {
            setSubmitting(false);
        }
    };

    return (
        <Modal
            title="删除画布？"
            open={ids.length > 0}
            centered
            onCancel={close}
            footer={
                error ? (
                    <>
                        <Button onClick={() => void undo()} disabled={submitting}>
                            撤销删除
                        </Button>
                        <Button onClick={close} disabled={submitting}>
                            关闭
                        </Button>
                        <Button danger type="primary" loading={submitting} onClick={() => void retry()}>
                            重试删除
                        </Button>
                    </>
                ) : (
                    <>
                        <Button onClick={close} disabled={submitting}>
                            取消
                        </Button>
                        <Button danger type="primary" loading={submitting} onClick={() => void confirm()}>
                            删除
                        </Button>
                    </>
                )
            }
        >
            <p className="text-sm text-zinc-500">将删除当前明确选中的 {ids.length} 个画布，里面的节点和连线也会一起移除。删除先记录待同步墓碑，云端确认后再清理本地。</p>
            {error ? (
                <Typography.Text type="danger" role="alert">
                    删除失败，云端尚未确认：{error}
                </Typography.Text>
            ) : null}
        </Modal>
    );
}
