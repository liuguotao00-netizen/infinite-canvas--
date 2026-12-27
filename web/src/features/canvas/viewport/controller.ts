import type { ViewportTransform as View } from "@/shared/types/canvas";
import type { GestureLease, InteractionCoordinator } from "../interaction/coordinator";
import { interpolateViewport } from "./geometry";

export type ViewportPorts = {
    read(): View;
    commit(view: View): void;
    preview?(view: View, active: boolean): void;
    frame?(callback: (time: number) => void): () => void;
    reducedMotion?(): boolean;
};
type Transition = {
    agent?: boolean;
    duration?: number;
    interpolate?: typeof interpolateViewport;
    onComplete?(): void;
    onCancel?(): void;
};

/** 唯一镜头调度入口；宿主提供当前坐标、帧时钟和提交边界。无时钟时命令同步执行。 */
export class ViewportController {
    constructor(readonly interaction: InteractionCoordinator, private readonly ports: ViewportPorts) {}

    get current() { return this.ports.read(); }
    get transitioning() {
        const kind = this.interaction.current?.kind;
        return kind === "agent" || kind === "camera";
    }
    interrupt = () => { if (this.transitioning) this.interaction.cancel(); };

    set = (target: View) => this.transition(target, { duration: 0 });

    transition = (target: View, options: Transition = {}) => {
        const { frame, reducedMotion, preview, commit } = this.ports;
        const from = this.current;
        let stop: (() => void) | undefined;
        let superseded = false;
        if (this.transitioning && (!options.agent || this.interaction.current?.kind === "agent")) this.replace?.();
        const lease = this.interaction.begin(options.agent ? "agent" : "camera", null, {
            cancel: () => {
                stop?.();
                this.replace = undefined;
                preview?.(this.current, false);
                if (!superseded) commit(this.current);
                options.onCancel?.();
            },
        });
        if (!lease) return false;
        this.replace = () => { superseded = true; lease.cancel(); };
        const finish = () => {
            if (!lease.end()) return;
            this.replace = undefined;
            preview?.(target, false);
            commit(target);
            options.onComplete?.();
        };
        const duration = options.duration ?? 220;
        if (!frame || duration <= 0 || reducedMotion?.() || (target.x === from.x && target.y === from.y && target.k === from.k)) {
            finish();
            return true;
        }
        let start: number | undefined;
        const tick = (time: number) => {
            if (!lease.active()) return;
            start ??= time;
            const progress = (time - start) / duration;
            if (progress >= 1) return finish();
            preview?.((options.interpolate ?? interpolateViewport)(from, target, progress), true);
            if (lease.active()) stop = frame(tick);
        };
        preview?.(from, true);
        stop = frame(tick);
        return true;
    };
    private replace?: () => void;

    /** 手动平移/滚轮只在收尾提交；取消平移恢复按下时的镜头。 */
    manual(kind: "pan" | "wheel", pointerId: number | null, cleanup: () => void) {
        const initial = this.current;
        let next = initial;
        let stop: (() => void) | undefined;
        const close = (view: View) => {
            stop?.();
            cleanup();
            this.ports.preview?.(view, false);
            this.ports.commit(view);
        };
        const lease: GestureLease | undefined = this.interaction.begin(kind, pointerId, { cancel: () => close(kind === "wheel" ? next : initial) });
        if (!lease) return;
        return {
            lease,
            get view() { return next; },
            update: (view: View) => {
                if (!lease.active()) return;
                next = view;
                if (stop) return;
                const paint = () => {
                    stop = undefined;
                    if (lease.active()) this.ports.preview?.(next, true);
                };
                if (this.ports.frame) stop = this.ports.frame(paint);
                else paint();
            },
            finish: () => { if (lease.end()) close(next); },
        };
    }
}
