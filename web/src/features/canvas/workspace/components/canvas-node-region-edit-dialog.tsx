"use client";

import { useState } from "react";
import { InputNumber, Modal } from "antd";

export function CanvasNodeRegionEditDialog({
    open,
    onClose,
    onConfirm,
}: {
    open: boolean;
    onClose: () => void;
    onConfirm: (bbox: [number, number, number, number]) => void;
}) {
    const [bbox, setBBox] = useState<[number, number, number, number]>([0, 0, 1000, 1000]);
    const field = (index: number, label: string) => (
        <InputNumber
            className="w-full"
            min={0}
            max={1000}
            value={bbox[index]}
            addonBefore={label}
            onChange={(value) => {
                const next = [...bbox] as [number, number, number, number];
                next[index] = Number(value || 0);
                setBBox(next);
            }}
        />
    );
    return (
        <Modal open={open} title="区域编辑" onCancel={onClose} okText="写入蒙版区域" onOk={() => onConfirm(bbox)}>
            <p className="mb-3 text-sm opacity-70">坐标为参考图 0–1000 相对范围，提交时作为 mask 写入 GenerationSpec。</p>
            <div className="grid grid-cols-2 gap-2">
                {field(0, "左")}
                {field(1, "上")}
                {field(2, "右")}
                {field(3, "下")}
            </div>
        </Modal>
    );
}
