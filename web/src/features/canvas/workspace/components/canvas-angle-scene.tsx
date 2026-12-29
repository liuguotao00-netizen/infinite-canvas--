import { useEffect, useMemo, useRef, useState, type CSSProperties, type PointerEvent as ReactPointerEvent } from "react";
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp } from "lucide-react";

import "./canvas-angle-scene.css";

/** 3D 视角球与天空盒角度范围：水平 ±180°（支持绕至主体背面），俯仰 ±60°。 */
export const ANGLE_ROTATE_MIN = -180;
export const ANGLE_ROTATE_MAX = 180;
export const ANGLE_TILT_MIN = -60;
export const ANGLE_TILT_MAX = 60;

const ROTATE_STEP = 5;
const TILT_STEP = 5;
const ORBIT_RING_Y = [0, 15, 30, 45, 60, 75, 90, 105, 120, 135, 150, 165] as const;
const ORBIT_RING_X = [0, 15, 30, 45, 60, 75, 90, 105, 120, 135, 150, 165] as const;
const CAMERA_ORBIT_RADIUS = 84;
const CAMERA_SIGHT_LINE = 74;
const SUBJECT_MAX_BOX = 68;
const CUBE_SIZE = 112;

export type CanvasAngleSceneMode = "camera" | "skybox";

function clamp(value: number, min: number, max: number) {
    return Math.min(max, Math.max(min, value));
}

function snapInt(value: number, min: number, max: number) {
    return Math.round(clamp(value, min, max));
}

function visualScale(distance: number) {
    if (distance <= 3) return 0.78;
    if (distance >= 7) return 1;
    return 0.88;
}

function subjectBoxSize(naturalW: number, naturalH: number) {
    const scale = Math.min(SUBJECT_MAX_BOX / Math.max(1, naturalW), SUBJECT_MAX_BOX / Math.max(1, naturalH));
    return { width: Math.max(20, Math.round(naturalW * scale)), height: Math.max(20, Math.round(naturalH * scale)) };
}

type CanvasAngleSceneProps = {
    mode: CanvasAngleSceneMode;
    rotate: number;
    tilt: number;
    distance: number;
    imageSrc: string;
    faceLabels?: { back: string; right: string; left: string; top: string; bottom: string };
    dirLabels?: { up: string; down: string; left: string; right: string };
    onRotateChange: (value: number) => void;
    onTiltChange: (value: number) => void;
};

const DEFAULT_FACE_LABELS = { back: "背面", right: "右侧", left: "左侧", top: "顶面", bottom: "底面" };
const DEFAULT_DIR_LABELS = { up: "向上俯仰", down: "向下俯仰", left: "向左环绕", right: "向右环绕" };

/** 交互式 CSS 3D 轨道球（摄像头环绕模式）与 3D 天空盒立方体视角预览组件。 */
export function CanvasAngleScene({
    mode,
    rotate,
    tilt,
    distance,
    imageSrc,
    faceLabels = DEFAULT_FACE_LABELS,
    dirLabels = DEFAULT_DIR_LABELS,
    onRotateChange,
    onTiltChange,
}: CanvasAngleSceneProps) {
    const scale = visualScale(distance);
    const [naturalSize, setNaturalSize] = useState<{ w: number; h: number } | null>(null);
    const [dragging, setDragging] = useState(false);
    const sceneRef = useRef<HTMLDivElement>(null);
    const dragPointer = useRef<number | null>(null);
    const dragStart = useRef<{ x: number; y: number; rotate: number; tilt: number } | null>(null);
    const rotateRef = useRef(onRotateChange);
    const tiltRef = useRef(onTiltChange);
    const modeRef = useRef(mode);
    rotateRef.current = onRotateChange;
    tiltRef.current = onTiltChange;
    modeRef.current = mode;

    useEffect(() => {
        setNaturalSize(null);
        let cancelled = false;
        const image = new Image();
        image.onload = () => {
            if (cancelled) return;
            const w = image.naturalWidth || image.width;
            const h = image.naturalHeight || image.height;
            if (w > 0 && h > 0) setNaturalSize({ w, h });
        };
        image.src = imageSrc;
        return () => {
            cancelled = true;
        };
    }, [imageSrc]);

    const subjectSize = useMemo(() => {
        if (!naturalSize) return { width: SUBJECT_MAX_BOX, height: SUBJECT_MAX_BOX };
        return subjectBoxSize(naturalSize.w, naturalSize.h);
    }, [naturalSize]);

    const screenBg = useMemo<CSSProperties>(
        () => ({
            backgroundImage: `url("${imageSrc}")`,
            backgroundSize: "contain",
            backgroundPosition: "center",
            backgroundRepeat: "no-repeat",
        }),
        [imageSrc],
    );

    useEffect(() => {
        if (!dragging) return;
        const commitDelta = (clientX: number, clientY: number) => {
            const start = dragStart.current;
            if (!start) return;
            const dx = clientX - start.x;
            const dy = clientY - start.y;
            rotateRef.current(snapInt(start.rotate + dx / 1.8, ANGLE_ROTATE_MIN, ANGLE_ROTATE_MAX));
            const tiltDelta = modeRef.current === "skybox" ? dy / 2.2 : -dy / 2.2;
            tiltRef.current(snapInt(start.tilt + tiltDelta, ANGLE_TILT_MIN, ANGLE_TILT_MAX));
        };
        const onMove = (event: PointerEvent) => {
            if (dragPointer.current == null || event.pointerId !== dragPointer.current) return;
            commitDelta(event.clientX, event.clientY);
        };
        const onUp = (event: PointerEvent) => {
            if (dragPointer.current == null || event.pointerId !== dragPointer.current) return;
            commitDelta(event.clientX, event.clientY);
            dragPointer.current = null;
            dragStart.current = null;
            setDragging(false);
            const el = sceneRef.current;
            if (el?.hasPointerCapture?.(event.pointerId)) {
                try {
                    el.releasePointerCapture(event.pointerId);
                } catch {
                    // 忽略已释放的 pointer capture
                }
            }
        };
        window.addEventListener("pointermove", onMove);
        window.addEventListener("pointerup", onUp);
        window.addEventListener("pointercancel", onUp);
        return () => {
            window.removeEventListener("pointermove", onMove);
            window.removeEventListener("pointerup", onUp);
            window.removeEventListener("pointercancel", onUp);
        };
    }, [dragging]);

    const onPointerDown = (event: ReactPointerEvent<HTMLDivElement>) => {
        if ((event.target as HTMLElement).closest(".canvas-angle-dir")) return;
        event.preventDefault();
        event.stopPropagation();
        dragPointer.current = event.pointerId;
        dragStart.current = { x: event.clientX, y: event.clientY, rotate, tilt };
        setDragging(true);
        try {
            event.currentTarget.setPointerCapture(event.pointerId);
        } catch {
            // 忽略不支持 pointer capture 的测试环境
        }
    };

    const bumpRotate = (delta: number) => onRotateChange(snapInt(rotate + delta, ANGLE_ROTATE_MIN, ANGLE_ROTATE_MAX));
    const bumpTilt = (delta: number) => onTiltChange(snapInt(tilt + delta, ANGLE_TILT_MIN, ANGLE_TILT_MAX));
    const cubeStyle = { width: CUBE_SIZE, height: CUBE_SIZE, ["--angle-cube-half" as string]: `${CUBE_SIZE / 2}px` } as CSSProperties;

    if (mode === "skybox") {
        const skyboxClass = ["canvas-angle-unified", "is-skybox", dragging ? "is-dragging" : ""].filter(Boolean).join(" ");
        return (
            <div className="canvas-angle-scene" data-angle-mode="skybox">
                <div ref={sceneRef} className={skyboxClass} style={{ perspective: 900 }} onPointerDown={onPointerDown}>
                    <div className="canvas-angle-skybox-stage">
                        <div className="canvas-angle-skybox-space" style={{ perspective: 900 }}>
                            <div
                                className="canvas-angle-cube-wrap"
                                style={{
                                    transition: dragging ? "none" : undefined,
                                    transform: `scale(${scale}) rotateX(${-tilt}deg) rotateY(${rotate}deg)`,
                                }}
                            >
                                <div className="canvas-angle-cube" style={cubeStyle}>
                                    <div className="canvas-angle-cube-face is-front has-image">
                                        <img src={imageSrc} alt="" draggable={false} />
                                    </div>
                                    <div className="canvas-angle-cube-face is-back">
                                        <span>{faceLabels.back}</span>
                                    </div>
                                    <div className="canvas-angle-cube-face is-right">
                                        <span>{faceLabels.right}</span>
                                    </div>
                                    <div className="canvas-angle-cube-face is-left">
                                        <span>{faceLabels.left}</span>
                                    </div>
                                    <div className="canvas-angle-cube-face is-top">
                                        <span>{faceLabels.top}</span>
                                    </div>
                                    <div className="canvas-angle-cube-face is-bottom">
                                        <span>{faceLabels.bottom}</span>
                                    </div>
                                </div>
                            </div>
                        </div>
                    </div>
                </div>
            </div>
        );
    }

    const cameraClass = ["canvas-angle-unified", "is-camera", dragging ? "is-dragging" : ""].filter(Boolean).join(" ");
    return (
        <div className="canvas-angle-scene" data-angle-mode="camera">
            <div ref={sceneRef} className={cameraClass} style={{ perspective: 1200 }} onPointerDown={onPointerDown}>
                <div className="canvas-angle-subject-wrap">
                    <div
                        className="canvas-angle-subject"
                        style={{
                            width: subjectSize.width,
                            height: subjectSize.height,
                            transition: dragging ? "none" : "transform 120ms ease-out",
                            transform: `scale(${scale})`,
                        }}
                    >
                        <img src={imageSrc} alt="" draggable={false} />
                    </div>
                </div>
                <div className="canvas-angle-orbit" aria-hidden>
                    <div
                        className="canvas-angle-orbit-core"
                        style={{
                            transform: `rotateY(${rotate}deg) rotateX(${tilt}deg)`,
                            transition: dragging ? "none" : "transform 120ms ease-out",
                        }}
                    >
                        {ORBIT_RING_Y.map((deg) => (
                            <div key={`y-${deg}`} className="canvas-angle-orbit-ring" style={{ transform: `rotateY(${deg}deg)` }} />
                        ))}
                        {ORBIT_RING_X.map((deg) => (
                            <div key={`x-${deg}`} className="canvas-angle-orbit-ring" style={{ transform: `rotateX(${deg}deg)` }} />
                        ))}
                    </div>
                    <div className="canvas-angle-orbit-axis" />
                </div>
                <div className="canvas-angle-camera-layer">
                    <div className="canvas-angle-cam-pivot" style={{ transform: `rotateX(${tilt}deg) rotateY(${rotate}deg)` }}>
                        <div className="canvas-angle-cam-pos" style={{ transform: `translateZ(${CAMERA_ORBIT_RADIUS}px) scale(1) rotateZ(0deg)` }}>
                            <div className="canvas-angle-cam-body is-front" style={{ transform: "translate(-50%, -50%) translateZ(-8px)" }}>
                                <div className="canvas-angle-cam-lens">
                                    <span />
                                </div>
                            </div>
                            <div className="canvas-angle-cam-body is-back" style={{ transform: "translate(-50%, -50%) translateZ(8px)" }}>
                                <div className="canvas-angle-cam-screen" style={screenBg} />
                            </div>
                            <div className="canvas-angle-cam-body is-top" style={{ transform: "translate(-50%, -50%) rotateX(90deg) translateZ(8.2px)" }}>
                                <span className="canvas-angle-cam-shutter" />
                            </div>
                            <div className="canvas-angle-cam-body is-bottom" style={{ transform: "translate(-50%, -50%) rotateX(-90deg) translateZ(8.2px)" }} />
                            <div className="canvas-angle-cam-body is-side" style={{ transform: "translate(-50%, -50%) rotateY(-90deg) translateZ(11px)" }} />
                            <div className="canvas-angle-cam-body is-side" style={{ transform: "translate(-50%, -50%) rotateY(90deg) translateZ(11px)" }} />
                            <div className="canvas-angle-cam-hotshoe" style={{ transform: "translate(-50%, -50%) translateY(-12px)" }}>
                                <div className="canvas-angle-cam-hotshoe-body" style={{ transform: "translateZ(2px)" }}>
                                    <span />
                                </div>
                            </div>
                            <div
                                className="canvas-angle-cam-line"
                                style={{ height: CAMERA_SIGHT_LINE, transform: "translate(-50%, 0) translateZ(-8px) rotateX(-90deg)" }}
                            />
                        </div>
                    </div>
                    <div className="canvas-angle-orbit-nav">
                        <button type="button" className="canvas-angle-dir is-up" aria-label={dirLabels.up} onClick={() => bumpTilt(TILT_STEP)}>
                            <ChevronUp className="size-3.5" strokeWidth={2} />
                        </button>
                        <button type="button" className="canvas-angle-dir is-down" aria-label={dirLabels.down} onClick={() => bumpTilt(-TILT_STEP)}>
                            <ChevronDown className="size-3.5" strokeWidth={2} />
                        </button>
                        <button type="button" className="canvas-angle-dir is-left" aria-label={dirLabels.left} onClick={() => bumpRotate(-ROTATE_STEP)}>
                            <ChevronLeft className="size-3.5" strokeWidth={2} />
                        </button>
                        <button type="button" className="canvas-angle-dir is-right" aria-label={dirLabels.right} onClick={() => bumpRotate(ROTATE_STEP)}>
                            <ChevronRight className="size-3.5" strokeWidth={2} />
                        </button>
                    </div>
                </div>
            </div>
        </div>
    );
}
