import { fireEvent, render } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { createAudioPlaybackService } from "../../media/application/audio-playback";
import { createAudioWaveformService } from "../../media/application/audio-waveform";
import { ReferenceVideoPreview } from "./canvas-node-reference-bar";
import { CanvasMediaRuntimeProvider, type CanvasMediaRuntime } from "./canvas-media-runtime";

function setup() {
    const playback = createAudioPlaybackService({
        subscribe: () => () => undefined,
        load: vi.fn(),
        play: async () => undefined,
        pause: vi.fn(),
        stop: vi.fn(),
        seek: vi.fn(),
        currentTimeMs: () => 0,
    });
    const runtime: CanvasMediaRuntime = {
        playback,
        waveform: createAudioWaveformService({ decode: async () => ({ peaks: [], durationMs: 0 }) }),
        persistNodeMetadata: vi.fn(() => true),
    };
    const claim = vi.spyOn(playback, "claimExternal");
    const register = vi.spyOn(playback, "registerExternal");
    const rendered = render(
        <CanvasMediaRuntimeProvider value={runtime}>
            <ReferenceVideoPreview
                reference={{ id: "ref-video", nodeId: "video-1", kind: "video", title: "参考视频" } as never}
                previewUrl="https://cdn.example/video.mp4"
            />
        </CanvasMediaRuntimeProvider>,
    );
    return { ...rendered, claim, register };
}

test("参考栏视频预览开始播放时抢占统一播放仲裁，卸载后解除登记", () => {
    const { container, claim, register, unmount } = setup();
    const video = container.querySelector("video");
    expect(video).toBeTruthy();
    expect(register).toHaveBeenCalledWith("reference-video:video-1", expect.any(Function));
    fireEvent.play(video!);
    expect(claim).toHaveBeenCalledWith("reference-video:video-1");
    unmount();
    expect(register).toHaveBeenCalledOnce();
});

test("外部开始播放时通过登记回调暂停参考视频", () => {
    const { container, register } = setup();
    const video = container.querySelector("video") as HTMLVideoElement;
    const pause = vi.spyOn(video, "pause").mockImplementation(() => undefined);
    (register.mock.calls[0][1] as () => void)();
    expect(pause).toHaveBeenCalledOnce();
});
