const CANVAS_WHEEL_HOVER_MS = 160;
const CANVAS_WHEEL_GESTURE_IDLE_MS = 180;
const CANVAS_WHEEL_POINTER_SLOP = 6;

type WheelPoint = { clientX: number; clientY: number };

/** A settled hover can claim the next gesture, never the tail of a canvas pan. */
export function createCanvasWheelIntent<T>() {
    let hovered: T | null = null;
    let settledAt = 0;
    let anchorX = 0;
    let anchorY = 0;
    let lastWheelAt = -Infinity;
    let scrollOwner: T | null = null;
    let gestureActive = false;

    const move = (target: T | null, point: WheelPoint, now: number) => {
        if (target !== hovered || Math.hypot(point.clientX - anchorX, point.clientY - anchorY) > CANVAS_WHEEL_POINTER_SLOP) {
            hovered = target;
            settledAt = now;
            anchorX = point.clientX;
            anchorY = point.clientY;
        }
    };

    return {
        move,
        resolve(target: T | null, point: WheelPoint, now: number, forceCanvas = false): "canvas" | "scroll" {
            move(target, point, now);
            if (forceCanvas) {
                scrollOwner = null;
                gestureActive = true;
            } else if (!gestureActive || now - lastWheelAt >= CANVAS_WHEEL_GESTURE_IDLE_MS) {
                scrollOwner = target && now - settledAt >= CANVAS_WHEEL_HOVER_MS ? target : null;
                gestureActive = true;
            } else if (scrollOwner !== target) {
                scrollOwner = null;
            }
            lastWheelAt = now;
            return scrollOwner ? "scroll" : "canvas";
        },
        reset() {
            hovered = null;
            scrollOwner = null;
            lastWheelAt = -Infinity;
            gestureActive = false;
        },
    };
}
