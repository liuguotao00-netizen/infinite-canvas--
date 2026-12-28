import type { CSSProperties } from "react";
import { Tooltip } from "antd";
import { Keyboard, Moon, Sun } from "lucide-react";
import { Link } from "react-router";

import { AnimatedThemeToggler } from "@/shared/components/ui/animated-theme-toggler";
import { CreditSymbol } from "@/shared/constant/credits";
import { canvasThemes } from "@/shared/lib/canvas-theme";
import { cn } from "@/shared/lib/utils";
import { useThemeStore } from "@/shared/stores/use-theme-store";
import { useUserStore } from "@/shared/stores/use-user-store";
import { UserAccountPopover } from "./user-account-popover";

type UserStatusActionsProps = {
    variant?: "default" | "canvas";
    onOpenShortcuts?: () => void;
};

export function UserStatusActions({ variant = "default", onOpenShortcuts }: UserStatusActionsProps) {
    const theme = useThemeStore((state) => state.theme);
    const setTheme = useThemeStore((state) => state.setTheme);
    const user = useUserStore((state) => state.user);
    const canvasTheme = canvasThemes[theme];
    const credits = user?.credits ?? 0;
    const naturalIconClass =
        "inline-flex size-7 shrink-0 items-center justify-center text-zinc-600 transition hover:text-zinc-950 dark:text-zinc-300 dark:hover:text-white [&_svg]:size-4";
    const iconStyle: CSSProperties | undefined = variant === "canvas" ? { color: canvasTheme.node.text } : undefined;

    return (
        <div className="inline-flex shrink-0 items-center gap-1">
            {onOpenShortcuts ? (
                <button
                    type="button"
                    className={
                        variant === "canvas"
                            ? "grid size-8 shrink-0 place-items-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10"
                            : naturalIconClass
                    }
                    style={iconStyle}
                    onClick={onOpenShortcuts}
                    aria-label="快捷键"
                    title="快捷键"
                >
                    <Keyboard className="size-4" />
                </button>
            ) : null}
            {user ? (
                <div
                    className={cn(
                        "inline-flex h-8 shrink-0 overflow-hidden rounded-full border text-xs font-medium",
                        variant === "default" && "border-zinc-300 bg-zinc-50/80 dark:border-zinc-600 dark:bg-zinc-900/40",
                        variant === "canvas" && "opacity-90",
                    )}
                    style={variant === "canvas" ? { borderColor: canvasTheme.toolbar.border } : undefined}
                >
                    <Tooltip title="查看账单" placement="bottom">
                        <Link
                            to="/account/billing"
                            className={cn(
                                "flex h-full items-center gap-1 px-2.5 tabular-nums transition",
                                variant === "default" &&
                                    "text-zinc-600 hover:bg-zinc-100 hover:text-zinc-950 dark:text-zinc-300 dark:hover:bg-zinc-800 dark:hover:text-white",
                            )}
                            style={variant === "canvas" ? { color: canvasTheme.node.text } : undefined}
                            aria-label="查看账单"
                        >
                            <CreditSymbol className="text-sm leading-none" />
                            <span>{credits.toLocaleString()}</span>
                        </Link>
                    </Tooltip>
                    <Link
                        to="/recharge"
                        className={cn(
                            "flex h-full items-center border-l px-2.5 transition",
                            variant === "default" &&
                                "border-zinc-300 text-zinc-700 hover:bg-zinc-100 hover:text-zinc-950 dark:border-zinc-600 dark:text-zinc-200 dark:hover:bg-zinc-800 dark:hover:text-white",
                            variant === "canvas" && "hover:opacity-100",
                        )}
                        style={
                            variant === "canvas"
                                ? { color: canvasTheme.node.text, borderColor: canvasTheme.toolbar.border }
                                : undefined
                        }
                    >
                        充值
                    </Link>
                </div>
            ) : (
                <Link
                    to="/login"
                    className="px-1.5 text-sm font-medium text-zinc-600 underline-offset-4 transition hover:text-zinc-950 hover:underline dark:text-zinc-300 dark:hover:text-zinc-100"
                    style={iconStyle}
                >
                    登录
                </Link>
            )}
            {user ? (
                <AnimatedThemeToggler
                    theme={theme}
                    onThemeChange={setTheme}
                    className={
                        variant === "canvas"
                            ? "inline-flex size-7 shrink-0 items-center justify-center rounded-full transition hover:bg-black/5 dark:hover:bg-white/10 [&_svg]:size-4"
                            : naturalIconClass
                    }
                    style={iconStyle}
                    aria-label={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
                    title={theme === "dark" ? "切换到浅色主题" : "切换到深色主题"}
                >
                    {theme === "dark" ? <Sun className="size-4" /> : <Moon className="size-4" />}
                </AnimatedThemeToggler>
            ) : null}
            {user ? <UserAccountPopover variant={variant} /> : null}
        </div>
    );
}
