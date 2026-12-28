import { useEffect, useRef, useState } from "react";
import { X } from "lucide-react";
import { useMutation } from "@tanstack/react-query";
import { App, Modal } from "antd";

import { fetchCurrentUser } from "@/shared/api/auth";
import { formatMicroCredits } from "@/shared/lib/credit-ledger";
import { redeemCode } from "@/features/account/services/api/recharge";
import { useUserStore } from "@/shared/stores/use-user-store";

type RechargeRedeemModalProps = {
    token: string;
    open: boolean;
    onClose: () => void;
};

/** 充值中心兑换码双主题微点阵弹窗：使用 useMutation + 同步防重入锁防止连点/回车 Double Submit。 */
export function RechargeRedeemModal({ token, open, onClose }: RechargeRedeemModalProps) {
    const { message } = App.useApp();
    const setSession = useUserStore((state) => state.setSession);
    const [redeemValue, setRedeemValue] = useState("");
    const submitLockRef = useRef(false);
    const inputRef = useRef<HTMLInputElement | null>(null);

    useEffect(() => {
        if (!open) return;
        const timer = window.setTimeout(() => inputRef.current?.focus(), 80);
        return () => window.clearTimeout(timer);
    }, [open]);

    const redeemMutation = useMutation({
        mutationFn: async (code: string) => {
            const result = await redeemCode(code);
            const me = await fetchCurrentUser();
            return { result, me };
        },
        onSuccess: ({ result, me }) => {
            message.success(`兑换成功，到账 ${formatMicroCredits(result.amountMicrocredits)} 算力`);
            setRedeemValue("");
            setSession(me);
            onClose();
        },
        onError: (error) => {
            message.error(error instanceof Error ? error.message : "兑换失败");
        },
    });

    const handleRedeem = () => {
        const trimmed = redeemValue.trim();
        if (!token || !trimmed || submitLockRef.current || redeemMutation.isPending) return;
        submitLockRef.current = true;
        void redeemMutation.mutateAsync(trimmed).finally(() => {
            submitLockRef.current = false;
        });
    };

    return (
        <Modal
            open={open}
            onCancel={onClose}
            footer={null}
            closable={false}
            centered
            width={420}
            destroyOnHidden
            rootClassName="recharge-obsidian-modal"
            styles={{
                mask: { backgroundColor: "rgba(0, 0, 0, 0.55)", backdropFilter: "blur(6px)" },
            }}
        >
            <div className="recharge-modal-shell recharge-panel-surface relative overflow-hidden rounded-[22px] p-6 text-zinc-900 dark:text-white">
                <div className="pointer-events-none absolute inset-x-10 top-0 h-px bg-gradient-to-r from-transparent via-zinc-900/15 to-transparent dark:via-white/30" />

                <div className="flex items-center justify-between gap-3">
                    <h3 className="m-0 text-sm font-medium text-zinc-950 dark:text-white">使用兑换码</h3>
                    <button
                        type="button"
                        aria-label="关闭兑换码弹窗"
                        onClick={onClose}
                        className="recharge-btn-tactile grid size-7 cursor-pointer place-items-center rounded-full border border-zinc-200 !bg-zinc-50 !text-zinc-500 hover:border-zinc-300 hover:!bg-zinc-100 hover:!text-zinc-900 dark:border-white/10 dark:!bg-white/[0.04] dark:!text-zinc-400 dark:hover:border-white/25 dark:hover:!bg-white/10 dark:hover:!text-white"
                    >
                        <X className="size-3.5" />
                    </button>
                </div>

                <p className="mt-2 mb-0 text-xs text-zinc-500 dark:text-zinc-400">输入兑换码后立即充入当前账号算力余额</p>

                <input
                    ref={inputRef}
                    type="text"
                    placeholder="输入兑换码"
                    value={redeemValue}
                    disabled={redeemMutation.isPending}
                    onChange={(event) => setRedeemValue(event.target.value)}
                    onKeyDown={(event) => {
                        if (event.key === "Enter") handleRedeem();
                    }}
                    className="mt-5 h-11 w-full rounded-xl border border-zinc-200 bg-zinc-50/70 px-3.5 text-sm text-zinc-950 placeholder:text-zinc-400 outline-none transition-colors focus:border-zinc-900 focus:bg-white disabled:opacity-50 dark:border-white/15 dark:bg-black/55 dark:text-white dark:placeholder:text-zinc-500 dark:focus:border-white/40 dark:focus:bg-black/70"
                />

                <div className="mt-5 flex items-center justify-end gap-2.5">
                    <button
                        type="button"
                        onClick={onClose}
                        className="recharge-btn-tactile h-10 cursor-pointer rounded-xl border border-zinc-200 !bg-white px-4 text-xs font-medium !text-zinc-600 hover:border-zinc-300 hover:!text-zinc-950 dark:border-white/12 dark:!bg-white/[0.03] dark:!text-zinc-300 dark:hover:border-white/25 dark:hover:!text-white"
                    >
                        取消
                    </button>
                    <button
                        type="button"
                        disabled={redeemMutation.isPending}
                        onClick={handleRedeem}
                        className="recharge-btn-tactile h-10 cursor-pointer rounded-xl border-0 !bg-zinc-950 px-5 text-xs font-semibold !text-white hover:!bg-zinc-800 disabled:cursor-not-allowed disabled:opacity-50 dark:!bg-white dark:!text-zinc-950 dark:hover:!bg-zinc-200"
                    >
                        {redeemMutation.isPending ? "兑换中…" : "确认兑换"}
                    </button>
                </div>
            </div>
        </Modal>
    );
}
