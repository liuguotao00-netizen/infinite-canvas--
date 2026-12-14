export function modelProtocolSupportsTokenBilling(capability?: string, protocol?: string) {
    return capability === "text" || capability === "video" || (capability === "audio" && protocol === "evolink-qwen-audio-tts");
}

export function billingModeSegmentOptions(capability: string, protocol: string) {
    const options: Array<{ label: string; value: string; disabled?: boolean }> = [{ label: "按次", value: "fixed_request" }];
    if (capability === "image") {
        options.push({ label: "图片用量", value: "image_usage" });
    }
    if (capability === "video" || capability === "audio") {
        options.push({ label: "按秒", value: "per_second" });
    }
    options.push({
        label: capability === "video" ? "视频 Token" : "Token",
        value: "token",
        disabled: !modelProtocolSupportsTokenBilling(capability, protocol),
    });
    return options;
}