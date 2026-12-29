import { useCallback, useEffect, useRef, type KeyboardEvent as ReactKeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";

export type LightingSphereViewMode = "perspective" | "front";

type CanvasLightingSphereProps = {
    azimuth: number;
    elevation: number;
    brightness: number;
    lightColor: string;
    rimLight: boolean;
    previewImageUrl?: string | null;
    viewMode: LightingSphereViewMode;
    onAngleChange: (azimuth: number, elevation: number) => void;
};

const SPHERE_SIZE = 224;

function parseHexRgb(hex: string): [number, number, number] {
    const clean = hex.trim().replace(/^#/, "");
    if (/^[0-9a-fA-F]{6}$/.test(clean)) {
        return [
            Number.parseInt(clean.slice(0, 2), 16),
            Number.parseInt(clean.slice(2, 4), 16),
            Number.parseInt(clean.slice(4, 6), 16),
        ];
    }
    if (/^[0-9a-fA-F]{3}$/.test(clean)) {
        return [
            Number.parseInt(clean[0]! + clean[0]!, 16),
            Number.parseInt(clean[1]! + clean[1]!, 16),
            Number.parseInt(clean[2]! + clean[2]!, 16),
        ];
    }
    return [255, 240, 200];
}

function effectiveLightRgb(lightColor: string): [number, number, number] {
    if (!lightColor || lightColor.toLowerCase() === "#ffffff") {
        return [255, 240, 200];
    }
    return parseHexRgb(lightColor);
}

function rgba(rgb: [number, number, number], alpha: number): string {
    return `rgba(${rgb[0]},${rgb[1]},${rgb[2]},${Math.max(0, Math.min(1, alpha)).toFixed(3)})`;
}

function drawLightSphere(
    ctx: CanvasRenderingContext2D,
    width: number,
    height: number,
    params: {
        azimuth: number;
        elevation: number;
        brightness: number;
        lightColor: string;
        rimLight: boolean;
        previewImage: HTMLImageElement | null;
        viewMode: LightingSphereViewMode;
    },
) {
    const { azimuth, elevation, brightness, lightColor, rimLight, previewImage, viewMode } = params;
    ctx.clearRect(0, 0, width, height);

    const centerX = width / 2;
    const centerY = height / 2;
    const radius = Math.min(width, height) / 2 - 6;
    const rgb = effectiveLightRgb(lightColor);
    const intensity = 0.35 + (Math.max(0, Math.min(100, brightness)) / 100) * 0.9;

    // 暗房球体底盘
    ctx.beginPath();
    ctx.arc(centerX, centerY, radius, 0, Math.PI * 2);
    ctx.fillStyle = "#101116";
    ctx.fill();

    ctx.beginPath();
    ctx.arc(centerX, centerY, radius, 0, Math.PI * 2);
    ctx.strokeStyle = "rgba(255,255,255,0.22)";
    ctx.lineWidth = 1;
    ctx.stroke();

    ctx.save();
    ctx.beginPath();
    ctx.arc(centerX, centerY, radius, 0, Math.PI * 2);
    ctx.clip();

    const azimuthRadians = (azimuth * Math.PI) / 180;
    const elevationRadians = (elevation * Math.PI) / 180;
    const lightX = viewMode === "front"
        ? centerX + radius * Math.sin(azimuthRadians) * 0.84
        : centerX + radius * Math.sin(azimuthRadians) * Math.cos(elevationRadians);
    const lightY = viewMode === "front"
        ? centerY - radius * Math.sin(elevationRadians) * 0.84
        : centerY - radius * Math.sin(elevationRadians);
    const isBacklight = Math.cos(azimuthRadians) < -0.15;

    // 主光源实时色温与亮度环境光晕
    const gradientRadius = radius * 1.45;
    const glow = ctx.createRadialGradient(lightX, lightY, 0, lightX, lightY, gradientRadius);
    glow.addColorStop(0, rgba(rgb, Math.min(0.75, 0.56 * intensity)));
    glow.addColorStop(0.38, rgba(rgb, Math.min(0.35, 0.2 * intensity)));
    glow.addColorStop(0.74, rgba(rgb, Math.min(0.14, 0.06 * intensity)));
    glow.addColorStop(1, "rgba(0,0,0,0)");
    ctx.fillStyle = glow;
    ctx.fillRect(0, 0, width, height);

    // 球面经纬线 / 正面布光网格
    ctx.strokeStyle = "rgba(255,255,255,0.08)";
    ctx.lineWidth = 0.75;
    if (viewMode === "front") {
        for (let index = -2; index <= 2; index += 1) {
            const x = centerX + index * (radius / 3);
            ctx.beginPath();
            ctx.moveTo(x, centerY - radius);
            ctx.lineTo(x, centerY + radius);
            ctx.stroke();
            const y = centerY + index * (radius / 3);
            ctx.beginPath();
            ctx.moveTo(centerX - radius, y);
            ctx.lineTo(centerX + radius, y);
            ctx.stroke();
        }
    } else {
        for (let latitude = -75; latitude <= 75; latitude += 15) {
            const latitudeRadians = (latitude * Math.PI) / 180;
            const ellipseRadius = radius * Math.cos(latitudeRadians);
            const baseY = centerY - radius * Math.sin(latitudeRadians);
            ctx.beginPath();
            ctx.ellipse(centerX, baseY, ellipseRadius, ellipseRadius * 0.22, 0, 0, Math.PI * 2);
            ctx.stroke();
        }
        for (let index = 0; index < 8; index += 1) {
            const angle = (index * Math.PI) / 4;
            ctx.beginPath();
            ctx.ellipse(centerX, centerY, radius * Math.abs(Math.cos(angle)), radius, 0, 0, Math.PI * 2);
            ctx.stroke();
        }
    }

    // 光源指向中心的轻量光轴引导线
    ctx.save();
    ctx.setLineDash([3, 3]);
    ctx.beginPath();
    ctx.moveTo(lightX, lightY);
    ctx.lineTo(centerX, centerY);
    ctx.strokeStyle = rgba(rgb, isBacklight ? 0.28 : 0.48);
    ctx.lineWidth = 1;
    ctx.stroke();
    ctx.restore();

    // 中心主体画面缩略框 + 实时方向光影叠层 + 轮廓光高光边
    let boxWidth = radius * 0.46;
    let boxHeight = radius * 0.66;
    if (previewImage && previewImage.naturalWidth > 0 && previewImage.naturalHeight > 0) {
        const aspect = previewImage.naturalWidth / previewImage.naturalHeight;
        const maxW = radius * 0.9;
        const maxH = radius * 0.94;
        boxWidth = Math.min(maxW, maxH * aspect);
        boxHeight = Math.min(maxH, maxW / aspect);
    }
    const boxLeft = centerX - boxWidth / 2;
    const boxTop = centerY - boxHeight / 2;

    ctx.save();
    ctx.shadowColor = rimLight ? rgba(rgb, 0.85) : "rgba(0,0,0,0.85)";
    ctx.shadowBlur = rimLight ? 16 : 12;
    if (previewImage && previewImage.naturalWidth > 0) {
        ctx.drawImage(previewImage, boxLeft, boxTop, boxWidth, boxHeight);
    } else {
        ctx.fillStyle = "rgba(255,255,255,0.06)";
        ctx.fillRect(boxLeft, boxTop, boxWidth, boxHeight);
        ctx.fillStyle = "rgba(255,255,255,0.22)";
        const headRadius = boxWidth * 0.18;
        ctx.beginPath();
        ctx.arc(centerX, boxTop + headRadius + 6, headRadius, 0, Math.PI * 2);
        ctx.fill();
        ctx.fillRect(centerX - boxWidth * 0.16, boxTop + headRadius * 2 + 8, boxWidth * 0.32, boxHeight * 0.36);
    }
    ctx.shadowBlur = 0;

    // 画面上的方向受光/暗部模拟渐变，让布光方向与亮度变化一目了然
    const oppositeX = centerX * 2 - lightX;
    const oppositeY = centerY * 2 - lightY;
    const shading = ctx.createLinearGradient(lightX, lightY, oppositeX, oppositeY);
    const highlightAlpha = Math.min(0.42, (isBacklight ? 0.14 : 0.3) * intensity);
    const shadowAlpha = Math.max(0.06, 0.56 - (brightness / 100) * 0.44);
    shading.addColorStop(0, rgba(rgb, highlightAlpha));
    shading.addColorStop(0.55, "rgba(0,0,0,0)");
    shading.addColorStop(1, `rgba(0,0,0,${shadowAlpha.toFixed(3)})`);
    ctx.fillStyle = shading;
    ctx.fillRect(boxLeft, boxTop, boxWidth, boxHeight);

    ctx.strokeStyle = rimLight ? rgba(rgb, 0.92) : "rgba(255,255,255,0.26)";
    ctx.lineWidth = rimLight ? 1.8 : 1;
    ctx.strokeRect(boxLeft, boxTop, boxWidth, boxHeight);
    ctx.restore();

    ctx.restore();

    // 球面可拖拽主光源光点（背光时半透明空心感，前光时明亮实心光斑）
    const halo = ctx.createRadialGradient(lightX, lightY, 0, lightX, lightY, 15);
    halo.addColorStop(0, rgba(rgb, isBacklight ? 0.72 : 0.96));
    halo.addColorStop(0.45, rgba(rgb, isBacklight ? 0.3 : 0.52));
    halo.addColorStop(1, rgba(rgb, 0));
    ctx.beginPath();
    ctx.fillStyle = halo;
    ctx.arc(lightX, lightY, 15, 0, Math.PI * 2);
    ctx.fill();

    ctx.beginPath();
    ctx.arc(lightX, lightY, 5.2, 0, Math.PI * 2);
    ctx.fillStyle = isBacklight ? rgba(rgb, 0.7) : "rgba(255,255,255,0.96)";
    ctx.fill();
    if (isBacklight) {
        ctx.strokeStyle = "rgba(255,255,255,0.9)";
        ctx.lineWidth = 1.2;
        ctx.stroke();
    }
}

/**
 * 交互式 3D 光源球组件：
 * - 缓存原图 `HTMLImageElement` 避免拖动闪烁，支持高 DPI 清晰绘制；
 * - 实时联动方位角、俯仰角、亮度、光色与轮廓光；
 * - 支持鼠标/触控拖动及方向键精细微调。
 */
export function CanvasLightingSphere({
    azimuth,
    elevation,
    brightness,
    lightColor,
    rimLight,
    previewImageUrl,
    viewMode,
    onAngleChange,
}: CanvasLightingSphereProps) {
    const canvasRef = useRef<HTMLCanvasElement>(null);
    const loadedImageRef = useRef<HTMLImageElement | null>(null);
    const isDraggingRef = useRef(false);
    const dragStartRef = useRef<{ x: number; y: number; azimuth: number; elevation: number } | null>(null);

    const redraw = useCallback(() => {
        const canvas = canvasRef.current;
        if (!canvas) return;
        const ctx = canvas.getContext("2d");
        if (!ctx) return;
        const dpr = typeof window !== "undefined" ? Math.max(1, Math.min(2, window.devicePixelRatio || 1)) : 1;
        const pixelSize = Math.round(SPHERE_SIZE * dpr);
        if (canvas.width !== pixelSize || canvas.height !== pixelSize) {
            canvas.width = pixelSize;
            canvas.height = pixelSize;
        }
        ctx.save();
        ctx.scale(dpr, dpr);
        drawLightSphere(ctx, SPHERE_SIZE, SPHERE_SIZE, {
            azimuth,
            elevation,
            brightness,
            lightColor,
            rimLight,
            previewImage: loadedImageRef.current,
            viewMode,
        });
        ctx.restore();
    }, [azimuth, brightness, elevation, lightColor, rimLight, viewMode]);

    useEffect(() => {
        loadedImageRef.current = null;
        if (!previewImageUrl) {
            redraw();
            return;
        }
        let cancelled = false;
        const image = new Image();
        image.crossOrigin = "anonymous";
        image.onload = () => {
            if (cancelled) return;
            loadedImageRef.current = image;
            redraw();
        };
        image.onerror = () => {
            if (cancelled) return;
            loadedImageRef.current = null;
            redraw();
        };
        image.src = previewImageUrl;
        return () => {
            cancelled = true;
        };
    }, [previewImageUrl, redraw]);

    useEffect(() => {
        redraw();
    }, [redraw]);

    const handlePointerDown = useCallback((event: ReactPointerEvent<HTMLCanvasElement>) => {
        event.preventDefault();
        event.stopPropagation();
        isDraggingRef.current = true;
        dragStartRef.current = { x: event.clientX, y: event.clientY, azimuth, elevation };
        event.currentTarget.setPointerCapture?.(event.pointerId);
    }, [azimuth, elevation]);

    const handlePointerMove = useCallback((event: ReactPointerEvent<HTMLCanvasElement>) => {
        if (!isDraggingRef.current || !dragStartRef.current) return;
        const deltaX = event.clientX - dragStartRef.current.x;
        const deltaY = event.clientY - dragStartRef.current.y;
        let nextAzimuth = (dragStartRef.current.azimuth + deltaX * 1.5) % 360;
        if (nextAzimuth < 0) nextAzimuth += 360;
        const nextElevation = Math.max(-90, Math.min(90, dragStartRef.current.elevation - deltaY));
        onAngleChange(Math.round(nextAzimuth), Math.round(nextElevation));
    }, [onAngleChange]);

    const handlePointerUp = useCallback((event: ReactPointerEvent<HTMLCanvasElement>) => {
        isDraggingRef.current = false;
        dragStartRef.current = null;
        event.currentTarget.releasePointerCapture?.(event.pointerId);
    }, []);

    const handleKeyDown = useCallback((event: ReactKeyboardEvent<HTMLCanvasElement>) => {
        if (event.key === "ArrowLeft") {
            event.preventDefault();
            onAngleChange((azimuth + 345) % 360, elevation);
        } else if (event.key === "ArrowRight") {
            event.preventDefault();
            onAngleChange((azimuth + 15) % 360, elevation);
        } else if (event.key === "ArrowUp") {
            event.preventDefault();
            onAngleChange(azimuth, Math.min(90, elevation + 10));
        } else if (event.key === "ArrowDown") {
            event.preventDefault();
            onAngleChange(azimuth, Math.max(-90, elevation - 10));
        }
    }, [azimuth, elevation, onAngleChange]);

    return (
        <canvas
            ref={canvasRef}
            width={SPHERE_SIZE}
            height={SPHERE_SIZE}
            tabIndex={0}
            role="slider"
            aria-label="拖动调整主光源方向"
            aria-valuetext={`方位角 ${azimuth}°，俯仰角 ${elevation}°`}
            className="h-[224px] w-[224px] cursor-grab touch-none rounded-xl outline-none focus-visible:ring-2 focus-visible:ring-foreground/40 active:cursor-grabbing"
            onPointerDown={handlePointerDown}
            onPointerMove={handlePointerMove}
            onPointerUp={handlePointerUp}
            onPointerCancel={handlePointerUp}
            onKeyDown={handleKeyDown}
        />
    );
}
