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
  /** 顶栏与底栏分割线色（由调用方按画布主题注入，避免硬编码浅深色）。 */
  dividerColor?: string;
}

/**
 * Human-in-the-loop 审批确认卡容器（方案 A · 极简精致卡片）：
 * 单层表面去套娃，顶部紧凑单行标题与状态/展开触发器、中间按需展开明细区、底部发丝分割操作条。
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
  dividerColor,
  className,
  ...props
}: ApprovalCardProps) {
  return (
    <div
      data-slot="approval-card"
      className={cn(
        paper,
        "@container flex min-w-0 flex-col gap-2 rounded-2xl text-xs",
        className,
      )}
      {...props}
    >
      <div className="flex min-w-0 items-center gap-2.5">
        {icon ? <span className="shrink-0">{icon}</span> : null}
        <div className="min-w-0 flex-1">
          <h3
            ref={titleRef}
            tabIndex={-1}
            className="m-0 min-w-0 truncate text-[13px] font-semibold leading-5 outline-none"
          >
            {title}
          </h3>
          {description ? (
            <p className="m-0 mt-0.5 text-[11.5px] leading-4 opacity-60">
              {description}
            </p>
          ) : null}
        </div>
        {badge ? <span className="shrink-0">{badge}</span> : null}
      </div>

      {children ? <div className="min-w-0 space-y-2">{children}</div> : null}
      {actions ? (
        <div
          className="flex flex-wrap items-center justify-between gap-2 border-t pt-2.5"
          style={dividerColor ? { borderColor: dividerColor } : undefined}
        >
          {actions}
        </div>
      ) : null}
      {footer}
    </div>
  );
}
