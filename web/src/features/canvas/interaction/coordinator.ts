import type { Position } from "@/shared/types/canvas";

type Gesture = "selection" | "drag" | "resize" | "connection" | "connection-menu" | "pan" | "wheel" | "camera" | "agent";
export type PointerSample = Position & { pointerId: number; altKey?: boolean; shiftKey?: boolean };
export type GestureLease = {
    readonly kind: Gesture;
    readonly pointerId: number | null;
    active(): boolean;
    end(): boolean;
    cancel(): boolean;
};
type Handlers = { cancel(): void; move?(p: PointerSample): void; up?(p: PointerSample): void };

/** 每个编辑器只有一个手势所有者。令牌按对象身份判定，指针编号复用也不能让旧回调释放新操作。 */
export class InteractionCoordinator {
    private owner?: { lease: GestureLease; handlers: Handlers };
    constructor(private readonly enabled: () => boolean = () => true) {}

    get current() { return this.owner?.lease; }

    begin(kind: Gesture, pointerId: number | null, handlers: Handlers): GestureLease | undefined {
        if (!this.enabled()) return;
        const previous = this.current;
        // 人工输入优先于镜头和滚轮惯性；Agent 不得打断用户操作。
        if (previous && (previous.kind === "agent" || (kind !== "agent" && (previous.kind === "camera" || previous.kind === "wheel")))) previous.cancel();
        if (this.owner) return;
        const lease: GestureLease = {
            kind, pointerId,
            active: () => this.current === lease,
            end: () => {
                if (!lease.active()) return false;
                this.owner = undefined;
                return true;
            },
            cancel: () => {
                if (!lease.end()) return false;
                handlers.cancel();
                return true;
            },
        };
        this.owner = { lease, handlers };
        return lease;
    }

    pointer(action: "move" | "up" | "cancel", sample: PointerSample) {
        const owner = this.owner;
        if (!owner || owner.lease.pointerId !== sample.pointerId) return;
        if (action === "cancel") owner.lease.cancel();
        else owner.handlers[action]?.(sample);
    }

    cancel() { return this.current?.cancel() ?? false; }
}
