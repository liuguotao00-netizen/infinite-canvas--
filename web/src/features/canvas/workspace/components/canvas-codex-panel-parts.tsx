import type { ReactNode } from "react";

import { canvasThemes } from "@/shared/lib/canvas-theme";
import { cn } from "@/shared/lib/utils";
import { useThemeStore } from "@/shared/stores/use-theme-store";

import type { PanelCardAction } from "./canvas-assistant-types";

export function AssistantPanelCard({ title, children, actions }: { title: string; children: ReactNode; actions: PanelCardAction[] }) {
    const theme = canvasThemes[useThemeStore((state) => state.theme)];
    return (
        <section className="mx-2 overflow-hidden rounded-xl border" style={{ background: theme.node.fill, borderColor: theme.node.stroke }} aria-label={title}>
            <div className="min-w-0 px-3 py-2.5">
                <div className="break-words text-sm font-medium">{title}</div>
                <div className="mt-1">{children}</div>
            </div>
            <div className="flex border-t" style={{ borderColor: theme.node.stroke }}>
                {actions.map((action, index) => (
                    <button
                        key={action.label}
                        type="button"
                        className={cn("h-9 min-w-0 flex-1 cursor-pointer bg-transparent text-sm", index > 0 && "border-l", action.danger && "font-medium")}
                        style={{ borderColor: theme.node.stroke, color: action.danger ? "var(--destructive)" : theme.node.text }}
                        onClick={action.onClick}
                    >
                        {action.label}
                    </button>
                ))}
            </div>
        </section>
    );
}
