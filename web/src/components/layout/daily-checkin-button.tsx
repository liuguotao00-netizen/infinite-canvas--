"use client";

import { App } from "antd";
import { useEffect, useState } from "react";

import { fetchCurrentUser } from "@/services/api/auth";
import { checkinCredits, fetchCreditsSummary } from "@/services/api/recharge";
import { useUserStore } from "@/stores/use-user-store";

export function DailyCheckinButton() {
    const { message } = App.useApp();
    const token = useUserStore((state) => state.token);
    const refreshToken = useUserStore((state) => state.refreshToken);
    const user = useUserStore((state) => state.user);
    const setSession = useUserStore((state) => state.setSession);
    const [loading, setLoading] = useState(false);
    const [checkedIn, setCheckedIn] = useState(false);
    const [enabled, setEnabled] = useState(false);

    useEffect(() => {
        if (!token) return;
        let active = true;
        void fetchCreditsSummary(token)
            .then((summary) => {
                if (!active) return;
                setCheckedIn(Boolean(summary.checkedInToday));
                setEnabled((summary.checkinBonusMicrocredits || 0) > 0);
            })
            .catch(() => {
                if (active) setEnabled(false);
            });
        return () => {
            active = false;
        };
    }, [token, user?.id]);

    if (!user || !token || !enabled) return null;

    const onCheckin = async () => {
        if (loading || checkedIn) return;
        setLoading(true);
        try {
            const result = await checkinCredits(token);
            setCheckedIn(true);
            message.success(result.granted ? "签到成功" : "今日已签到");
            const me = await fetchCurrentUser(token);
            setSession(token, refreshToken, me);
        } catch (error) {
            message.error(error instanceof Error ? error.message : "签到失败");
        } finally {
            setLoading(false);
        }
    };

    return (
        <button
            type="button"
            disabled={loading || checkedIn}
            onClick={() => void onCheckin()}
            className="inline-flex h-8 shrink-0 items-center rounded-full border border-stone-300 bg-stone-50/80 px-2.5 text-xs font-medium text-stone-700 transition hover:bg-stone-100 disabled:cursor-default disabled:opacity-60 dark:border-stone-600 dark:bg-stone-900/40 dark:text-stone-200 dark:hover:bg-stone-800"
        >
            {loading ? "签到中" : checkedIn ? "已签到" : "每日签到"}
        </button>
    );
}
