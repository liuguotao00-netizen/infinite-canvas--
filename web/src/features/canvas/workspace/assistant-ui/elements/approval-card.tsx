import type { ComponentProps, ReactNode, Ref } from "react";
import { cn } from "@/shared/lib/utils";
import { paper } from "./surfaces";

interface ApprovalCardProps extends Omit<ComponentProps<"div">, "title"> {
  icon?: ReactNode;
  title: ReactNode;
  titleRef?: Ref<HTMLHeadingElement>;
  description?: ReactNode;
  badge?: ReactNode;
  children?: ReactNode;
  actions?: ReactNode;
  footer?: ReactNode;
}

/**
 * Human-in-the-loop 审批确认卡容器（对齐 assistant-ui elements 视觉规范）：
 * 顶部标题与费用/状态徽章、中间精简摘要与按需展开区、底部紧凑操作条。
 */
export function ApprovalCard({
  icon,
  title,
  titleRef,
  description,
  badge,
  children,
  actions,
  footer,
  className,
  ...props
}: ApprovalCardProps) {
  return (
    <div
      data-slot="approval-card"
      className={cn(
        paper,
        "@container flex min-w-0 flex-col gap-2.5 rounded-2xl p-3 text-xs shadow-xs",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 items-start gap-2">
        {icon ? <span className="mt-0.5 shrink-0">{icon}</span> : null}
        <div className="min-w-0 flex-1 space-y-0.5">
          <div className="flex flex-wrap items-center justify-between gap-x-2 gap-y-1">
            <h3
              ref={titleRef}
              tabIndex={-1}
              className="min-w-0 break-words text-[13.5px] font-medium leading-5 outline-none"
            >
              {title}
            </h3>
            {badge ? <span className="shrink-0">{badge}</span> : null}
          </div>
          {description ? (
            <p className="text-muted-foreground text-xs leading-4">
              {description}
            </p>
          ) : null}
        </div>
      </div>

      {children ? <div className="min-w-0 space-y-2">{children}</div> : null}
      {actions ? (
        <div className="flex flex-wrap items-center justify-between gap-2 pt-0.5">
          {actions}
        </div>
      ) : null}
      {footer}
    </div>
  );
}
