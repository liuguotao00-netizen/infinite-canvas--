import { Modal } from "antd";
import { ArrowUpRight } from "lucide-react";
import { lazy, Suspense } from "react";
import { Link } from "react-router";

import { useConfigStore } from "@/shared/stores/use-config-store";
import { useUserStore } from "@/shared/stores/use-user-store";

const LazyPreferencesPanel = lazy(() =>
    import("@/features/account").then((mod) => ({ default: mod.AppPreferencesPanel })),
);

/**
 * 缺默认模型时的轻量应急配置弹窗：
 * 仅响应 `useConfigStore.openConfigDialog`，避免在画布/工作台生成中断时整页跳走打断创作；
 * 未打开时不加载任何偏好表单 chunk，零首屏开销。
 */
export function QuickPreferencesModal() {
    const open = useConfigStore((state) => state.configDialogOpen);
    const setConfigDialogOpen = useConfigStore((state) => state.setConfigDialogOpen);
    const user = useUserStore((state) => state.user);

    if (!open || !user) return null;

    const close = () => setConfigDialogOpen(false);

    return (
        <Modal
            open={open}
            onCancel={close}
            width={820}
            centered
            footer={null}
            destroyOnHidden
            title={
                <div className="flex flex-wrap items-center justify-between gap-2 pr-6">
                    <div>
                        <div className="text-base font-semibold text-zinc-950 dark:text-zinc-100">AI 与偏好</div>
                        <div className="mt-0.5 text-xs font-normal text-zinc-500">
                            快速配置默认生成模型与画布参数，保存后即可继续当前操作
                        </div>
                    </div>
                    <Link
                        to="/account/preferences"
                        onClick={close}
                        className="inline-flex items-center gap-1 text-xs font-normal text-zinc-500 transition hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                    >
                        <span>在账户中心打开</span>
                        <ArrowUpRight className="size-3.5" />
                    </Link>
                </div>
            }
            styles={{
                body: { height: "min(70vh, 560px)", paddingTop: 12 },
            }}
        >
            <Suspense fallback={<div className="py-10 text-center text-xs text-zinc-500">正在加载模型配置…</div>}>
                <LazyPreferencesPanel active={open} mode="modal" />
            </Suspense>
        </Modal>
    );
}
