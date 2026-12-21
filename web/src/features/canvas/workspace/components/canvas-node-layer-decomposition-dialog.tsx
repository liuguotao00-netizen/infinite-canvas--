"use client";

import { useState } from "react";
import { Modal, Input } from "antd";

import { parseExperimentalLayerTargets } from "@/features/canvas/lib/canvas-image-layers";

export function CanvasNodeLayerDecompositionDialog({
    open,
    onClose,
    onConfirm,
}: {
    open: boolean;
    onClose: () => void;
    onConfirm: (targets: string[]) => void;
}) {
    const [text, setText] = useState("背景\n主体");
    const [error, setError] = useState("");
    return (
        <Modal
            open={open}
            title="分解图层"
            onCancel={onClose}
            okText="开始分解"
            onOk={() => {
                try {
                    const targets = parseExperimentalLayerTargets(text);
                    setError("");
                    onConfirm(targets);
                } catch (err) {
                    setError(err instanceof Error ? err.message : "拆层参数无效");
                }
            }}
        >
            <p className="mb-2 text-sm opacity-70">每行一层，第一层为不透明背景。生成仍走统一图片任务与 GenerationSpec。</p>
            <Input.TextArea rows={8} value={text} onChange={(event) => setText(event.target.value)} />
            {error ? <p className="mt-2 text-xs text-red-500">{error}</p> : null}
        </Modal>
    );
}
