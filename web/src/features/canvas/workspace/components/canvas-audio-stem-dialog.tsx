import { useEffect, useRef, useState } from "react";
import { Alert, Button, Modal } from "antd";
import { ArrowRight, AudioLines, Check, FileAudio2, Layers2, Mic2, Music2, ShieldCheck, X } from "lucide-react";
import type { AudioStemSelection } from "../../media/domain/audio-stem";

const OPTIONS = [
    { value: "both", label: "人声和伴奏", detail: "一次获得两条音轨", icon: Layers2 },
    { value: "vocals", label: "仅人声", detail: "提取对白与演唱", icon: Mic2 },
    { value: "instrumental", label: "仅伴奏", detail: "保留背景音乐", icon: Music2 },
] as const;

export function CanvasAudioStemDialog({
    open,
    title,
    error,
    onClose,
    onRun,
}: {
    open: boolean;
    title: string;
    error: string;
    onClose: () => void;
    onRun: (selection: AudioStemSelection) => void;
}) {
    const [selection, setSelection] = useState<AudioStemSelection>("both");
    const selectedChoiceRef = useRef<HTMLInputElement>(null);

    useEffect(() => {
        if (!open) return;
        setSelection("both");
    }, [open]);

    return (
        <Modal
            open={open}
            title={null}
            footer={null}
            centered
            width={520}
            closable={false}
            onCancel={onClose}
            afterOpenChange={(visible) => {
                if (visible) selectedChoiceRef.current?.focus();
            }}
            modalRender={(content) => (
                <div data-canvas-no-zoom onPointerDown={(event) => event.stopPropagation()} onWheel={(event) => event.stopPropagation()}>
                    {content}
                </div>
            )}
        >
            <div className="space-y-5 pt-1" role="dialog" aria-labelledby="audio-stem-dialog-title">
                <header className="flex items-center gap-3.5">
                    <span className="grid size-12 shrink-0 place-items-center rounded-xl border bg-accent">
                        <AudioLines className="size-6" aria-hidden="true" />
                    </span>
                    <div className="min-w-0 flex-1">
                        <h2 id="audio-stem-dialog-title" className="text-lg font-semibold leading-snug">
                            人声 / 伴奏分离
                        </h2>
                        <p className="mt-1 text-sm opacity-65">拆出所需音轨，保留原始音频。</p>
                    </div>
                    <button
                        type="button"
                        className="grid size-9 shrink-0 place-items-center rounded-lg opacity-65 transition-colors hover:bg-accent hover:opacity-100 focus-visible:outline focus-visible:outline-2"
                        aria-label="关闭分离设置"
                        onClick={onClose}
                    >
                        <X className="size-4" aria-hidden="true" />
                    </button>
                </header>

                <div className="flex min-w-0 items-center gap-2.5 rounded-xl border bg-card p-3">
                    <FileAudio2 className="size-4 shrink-0 opacity-65" aria-hidden="true" />
                    <span className="min-w-0 flex-1 truncate text-sm font-medium" title={title}>
                        {title}
                    </span>
                    <span className="shrink-0 text-xs opacity-55">原音频</span>
                </div>

                <fieldset className="min-w-0 border-0 p-0">
                    <legend className="mb-3 text-sm font-semibold">选择输出音轨</legend>
                    <div className="grid grid-cols-3 gap-2.5 max-[480px]:grid-cols-1">
                        {OPTIONS.map(({ value, label, detail, icon: Icon }) => {
                            const checked = selection === value;
                            return (
                                <label key={value} className="relative cursor-pointer">
                                    <input
                                        ref={checked ? selectedChoiceRef : undefined}
                                        type="radio"
                                        name="audio-stem-output"
                                        value={value}
                                        checked={checked}
                                        className="peer sr-only"
                                        onChange={() => setSelection(value)}
                                    />
                                    <span
                                        className={`flex h-full flex-col gap-1.5 rounded-xl border p-3 transition-colors peer-focus-visible:outline peer-focus-visible:outline-2 peer-focus-visible:outline-offset-2 ${
                                            checked ? "border-foreground bg-accent" : "border-border hover:bg-accent/50"
                                        }`}
                                    >
                                        <span className="mb-1 flex items-center justify-between">
                                            <Icon className="size-5" aria-hidden="true" />
                                            <span className={`grid size-4 place-items-center rounded-full border ${checked ? "border-foreground bg-foreground text-background" : "border-border"}`}>
                                                {checked ? <Check className="size-2.5" aria-hidden="true" /> : null}
                                            </span>
                                        </span>
                                        <span className="text-sm font-semibold">{label}</span>
                                        <span className="text-xs leading-relaxed opacity-60">{detail}</span>
                                    </span>
                                </label>
                            );
                        })}
                    </div>
                </fieldset>

                <div className="flex items-center gap-2 text-xs opacity-65">
                    <ShieldCheck className="size-4 shrink-0" aria-hidden="true" />
                    <span>本机处理 · 不消耗模型额度 · 结果另存为 WAV</span>
                </div>

                <details className="text-xs leading-relaxed opacity-65">
                    <summary className="w-fit cursor-pointer py-1">首次使用与处理说明</summary>
                    <p className="mt-1.5">
                        首次下载约 172 MiB 模型，之后优先使用本机缓存。支持 3 分钟以内、128 MiB 以下的音频。结果沿用素材上传与同步流程，复杂混音可能有残留。
                    </p>
                </details>

                {error ? <Alert type="error" title={error} showIcon /> : null}

                <footer className="flex items-center justify-between gap-3 border-t pt-4 max-[480px]:flex-wrap">
                    <span className="text-xs opacity-60">开始后可继续编辑画布</span>
                    <Button type="primary" size="large" disabled={Boolean(error)} onClick={() => onRun(selection)}>
                        开始分离
                        <ArrowRight className="size-4" aria-hidden="true" />
                    </Button>
                </footer>
            </div>
        </Modal>
    );
}
