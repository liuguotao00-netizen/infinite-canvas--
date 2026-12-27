import { useRef, useState } from "react";
import { useMutation } from "@tanstack/react-query";
import { App, Button, Input } from "antd";

import { fetchCurrentUser } from "@/shared/api/auth";
import { formatMicroCredits } from "@/shared/lib/credit-ledger";
import { redeemCode } from "@/features/account/services/api/recharge";
import { useUserStore } from "@/shared/stores/use-user-store";

type RechargeRedeemBarProps = {
    token: string;
};

/** 充值中心兑换码子面板：使用 useMutation + 同步防重入锁防止连点/回车 Double Submit。 */
export function RechargeRedeemBar({ token }: RechargeRedeemBarProps) {
    const { message } = App.useApp();
    const setSession = useUserStore((state) => state.setSession);
    const [redeemValue, setRedeemValue] = useState("");
    const submitLockRef = useRef(false);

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
        <div className="flex min-w-[240px] gap-2">
            <Input
                placeholder="输入兑换码"
                value={redeemValue}
                disabled={redeemMutation.isPending}
                onChange={(event) => setRedeemValue(event.target.value)}
                onPressEnter={handleRedeem}
            />
            <Button loading={redeemMutation.isPending} disabled={redeemMutation.isPending} onClick={handleRedeem}>
                兑换
            </Button>
        </div>
    );
}
