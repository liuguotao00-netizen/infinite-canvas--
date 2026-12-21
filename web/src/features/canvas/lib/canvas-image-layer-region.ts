export function regionMaskDataUrl(bbox: [number, number, number, number], width = 1024, height = 1024) {
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const context = canvas.getContext("2d");
    if (!context) throw new Error("无法创建区域蒙版");
    context.fillStyle = "#000";
    context.fillRect(0, 0, width, height);
    const left = Math.round((bbox[0] * width) / 1000);
    const top = Math.round((bbox[1] * height) / 1000);
    const right = Math.round((bbox[2] * width) / 1000);
    const bottom = Math.round((bbox[3] * height) / 1000);
    context.fillStyle = "#fff";
    context.fillRect(left, top, Math.max(1, right - left), Math.max(1, bottom - top));
    return canvas.toDataURL("image/png");
}
