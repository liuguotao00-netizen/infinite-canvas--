import { Button, Modal, Slider } from "antd";
import { Pause, Play } from "lucide-react";

/**
 * 音频截取弹窗：只负责选区与试听交互，试听复用全画布唯一音频播放通道，
 * 音频元素与最终 FFmpeg 截取由画布页管理。
 */
export function CanvasAudioTrimModal(input: {
    open: boolean;
    start: number;
    end: number;
    duration: number;
    playing: boolean;
    tooShort: boolean;
    trimming: boolean;
    onStartChange: (value: number) => void;
    onEndChange: (value: number) => void;
    onPreviewSeek: (value: number) => void;
    onPreviewToggle: () => void;
    onCancel: () => void;
    onConfirm: () => void | Promise<void>;
}) {
    const { open, start, end, duration, playing, tooShort, trimming, onStartChange, onEndChange, onPreviewSeek, onPreviewToggle, onCancel, onConfirm } = input;

    return (
        <Modal
            title="截取音频"
            open={open}
            centered
            width={360}
            confirmLoading={trimming}
            closable={!trimming}
            okText="确认截取"
            cancelText="取消"
            okButtonProps={{ disabled: tooShort }}
            cancelButtonProps={{ disabled: trimming }}
            onCancel={() => {
                if (!trimming) onCancel();
            }}
            onOk={() => void onConfirm()}
            modalRender={(content) => <div className="select-none" data-canvas-no-zoom>{content}</div>}
        >
            <div className="space-y-4 py-2">
                <Slider
                    {...{ allowCross: false, pushable: 0.5 }}
                    range={{ draggableTrack: true }}
                    min={0}
                    max={duration || 1}
                    step={0.01}
                    value={[start, end]}
                    disabled={trimming || duration < 0.5}
                    ariaLabelForHandle={["截取开始时间", "截取结束时间"]}
                    tooltip={{ formatter: (value) => `${(value ?? 0).toFixed(2)} 秒` }}
                    onChange={(value: number | number[]) => {
                        if (!Array.isArray(value)) return;
                        const [nextStart, nextEnd] = value;
                        if (Math.round((nextEnd - nextStart) * 100) < 50) return;
                        onPreviewSeek(nextStart);
                        onStartChange(nextStart);
                        onEndChange(nextEnd);
                    }}
                />

                <div className="flex justify-between text-xs tabular-nums opacity-60">
                    <span>{start.toFixed(2)} 秒</span>
                    <span>选中 {(end - start).toFixed(2)} 秒</span>
                    <span>{end.toFixed(2)} 秒</span>
                </div>

                <div className="flex justify-center">
                    <Button
                        type="text"
                        shape="circle"
                        aria-label={playing ? "暂停" : "播放"}
                        disabled={trimming || tooShort}
                        icon={playing ? <Pause className="size-4" /> : <Play className="size-4" />}
                        onClick={onPreviewToggle}
                    />
                </div>
            </div>
        </Modal>
    );
}
