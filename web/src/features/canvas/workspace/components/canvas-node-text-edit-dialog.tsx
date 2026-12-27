import { useEffect, useRef, useState } from "react";
import { Alert, Button, Input, Modal, Spin } from "antd";
import { Check, FileText, RefreshCw, ScanText, X } from "lucide-react";

import { catalogModelCostFor, type AiConfig } from "@/shared/lib/model-config-pure";
import {
    imageTextEditCapability,
    imageTextEditLinesValidationError,
    type CanvasImageTextEditPayload,
    type CanvasImageTextLine,
} from "../../media/domain/image-text-edit";

export function CanvasNodeTextEditDialog({
    dataUrl,
    open,
    config,
    onClose,
    onDetect,
    onConfirm,
}: {
    dataUrl: string;
    open: boolean;
    config: AiConfig;
    onClose: () => void;
    onDetect: () => Promise<CanvasImageTextLine[]>;
    onConfirm: (payload: CanvasImageTextEditPayload) => void | Promise<void>;
}) {
    const [lines, setLines] = useState<CanvasImageTextLine[]>([]);
    const [loading, setLoading] = useState(false);
    const [error, setError] = useState("");
    const [requested, setRequested] = useState(false);
    const seqRef = useRef(0);
    const capability = imageTextEditCapability(config);
    const modelCost = capability.model ? catalogModelCostFor(config, capability.model, config.textChannelId) : null;
    const modelName = modelCost?.displayName?.trim() || capability.model;
    const priceLabel = modelCost?.priceLabel?.trim() || "";
    const supportError = capability.available ? "" : capability.reason;
    const validationError = lines.length ? imageTextEditLinesValidationError(lines) : "";

    useEffect(() => {
        if (!open) return;
        seqRef.current += 1;
        setLines([]);
        setError("");
        setLoading(false);
        setRequested(false);
        return () => {
            seqRef.current += 1;
        };
    }, [dataUrl, open]);

    const detect = async () => {
        if (!capability.available) return;
        const seq = ++seqRef.current;
        setRequested(true);
        setLoading(true);
        setError("");
        try {
            const detected = await onDetect();
            if (seq !== seqRef.current) return;
            setLines(detected.map((line) => ({ ...line, text: line.text || line.original })));
        } catch (reason) {
            if (seq !== seqRef.current) return;
            setError(reason instanceof Error && reason.message ? reason.message : "文字识别失败");
        } finally {
            if (seq === seqRef.current) setLoading(false);
        }
    };

    const changed = lines.some((line) => line.text.trim() && line.text !== line.original);
    const billingNote = modelName ? `识别会调用文字模型「${modelName}」，按该模型计费${priceLabel ? `（${priceLabel}）` : ""}。` : "识别需要先在设置中配置文字模型。";
    const body = loading ? (
        <div className="flex flex-1 items-center justify-center gap-2 text-sm opacity-65">
            <Spin size="small" />
            正在识别图片文字…
        </div>
    ) : error ? (
        <div className="space-y-3">
            <Alert type="error" showIcon title={error} />
            <Button onClick={() => void detect()} disabled={!capability.available}>
                重试
            </Button>
        </div>
    ) : !requested ? (
        <div className="flex flex-1 flex-col items-center justify-center gap-3 px-4 text-center">
            <p className="text-sm opacity-65">{billingNote}</p>
            {supportError ? <Alert type="warning" showIcon className="text-left" title={supportError} /> : null}
            <Button type="primary" icon={<ScanText className="size-4" />} disabled={Boolean(supportError) || !dataUrl} onClick={() => void detect()}>
                识别文字
            </Button>
        </div>
    ) : lines.length ? (
        <div className="min-h-0 flex-1 space-y-3 overflow-y-auto pr-1">
            {lines.map((line, index) => (
                <div key={`${line.original}-${index}`} className="rounded-xl border border-border p-3">
                    <div className="mb-2 flex items-center gap-2 text-xs opacity-60">
                        <FileText className="size-3.5" />
                        <span>
                            第 {index + 1} 行 · {line.location}
                        </span>
                    </div>
                    <Input
                        value={line.text}
                        aria-label={`第 ${index + 1} 行文字`}
                        placeholder={line.original}
                        onChange={(event) =>
                            setLines((current) => current.map((item, itemIndex) => (itemIndex === index ? { ...item, text: event.target.value } : item)))
                        }
                    />
                </div>
            ))}
        </div>
    ) : (
        <div className="flex flex-1 items-center justify-center text-sm opacity-55">没有识别到可编辑文字</div>
    );

    return (
        <Modal open={open && Boolean(dataUrl)} onCancel={onClose} footer={null} centered destroyOnHidden width={980} title="图片文字编辑">
            <div className="grid gap-5 md:grid-cols-[minmax(0,1fr)_390px]" data-canvas-no-zoom onPointerDown={(event) => event.stopPropagation()} onWheel={(event) => event.stopPropagation()}>
                <div className="grid min-h-[360px] place-items-center overflow-hidden rounded-xl bg-muted/40 p-3">
                    <img src={dataUrl} alt="待编辑图片" className="max-h-[64vh] max-w-full object-contain" draggable={false} />
                </div>
                <div className="flex min-h-[360px] flex-col gap-3">
                    <div className="flex items-start justify-between gap-3">
                        <div>
                            <h3 className="text-lg font-semibold">识别图片文字</h3>
                            <p className="mt-1 text-sm opacity-60">逐行修改文字，位置描述只用于帮助模型定位。</p>
                        </div>
                        {requested ? (
                            <Button size="small" icon={<RefreshCw className="size-3.5" />} onClick={() => void detect()} disabled={loading || !capability.available}>
                                重新识别
                            </Button>
                        ) : null}
                    </div>
                    {body}
                    <div className="mt-auto flex items-center justify-between gap-2 border-t pt-3">
                        <span className="min-w-0 flex-1 text-xs text-destructive">{requested && changed && validationError ? validationError : ""}</span>
                        <Button icon={<X className="size-4" />} onClick={onClose}>
                            取消
                        </Button>
                        <Button type="primary" icon={<Check className="size-4" />} disabled={!changed || Boolean(validationError) || loading || !capability.available} onClick={() => onConfirm({ lines })}>
                            生成修改结果
                        </Button>
                    </div>
                </div>
            </div>
        </Modal>
    );
}
