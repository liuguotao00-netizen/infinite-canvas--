import type { ComponentProps } from "react";
import { ActionBarPrimitive, useAuiState } from "@assistant-ui/react";
import { CheckIcon, CopyIcon, RefreshCwIcon } from "lucide-react";
import { cn } from "@/shared/lib/utils";
import { ghostButton, iconSwap, iconSwapIn, iconSwapOut } from "./surfaces";

interface MessageActionsProps extends Omit<ComponentProps<"div">, "children"> {
  /** 画布会话在运行或存在阻塞等待时禁止重新生成；组件本身不依赖业务层。 */
  reloadDisabled?: boolean;
}

/** 通用消息操作：复制正文与重新生成均走 assistant-ui ActionBar 协议，不读取业务状态。 */
export function MessageActions({
  reloadDisabled,
  className,
  ...props
}: MessageActionsProps) {
  const isLast = useAuiState((state) => state.message.isLast);
  const isCopied = useAuiState((state) => state.message.isCopied);
  const buttonClassName = cn(ghostButton, "size-8 [@media(pointer:coarse)]:size-11 disabled:cursor-default disabled:opacity-35");

  return (
    <div
      data-slot="message-actions"
      className={cn(
        "flex items-center gap-0.5 transition-opacity duration-150 group-hover/turn:opacity-100 focus-within:opacity-100 motion-reduce:transition-none [@media(hover:none)]:opacity-100",
        isLast ? "opacity-100" : "opacity-0",
        className,
      )}
      {...props}
    >
      <ActionBarPrimitive.Copy
        copiedDuration={2000}
        aria-label={isCopied ? "已复制正文" : "复制正文"}
        title={isCopied ? "已复制正文" : "复制正文"}
        className={cn(buttonClassName, "relative grid place-items-center", isCopied && "text-emerald-500")}
      >
        <CopyIcon
          aria-hidden="true"
          className={cn(
            iconSwap,
            "size-3.5",
            isCopied ? iconSwapOut : iconSwapIn,
          )}
        />
        <CheckIcon
          aria-hidden="true"
          className={cn(
            iconSwap,
            "size-3.5",
            isCopied ? iconSwapIn : iconSwapOut,
          )}
        />
      </ActionBarPrimitive.Copy>
      <ActionBarPrimitive.Reload
        aria-label="重新生成"
        title="重新生成"
        disabled={reloadDisabled}
        className={cn(buttonClassName, "grid place-items-center")}
      >
        <RefreshCwIcon aria-hidden="true" className="size-3.5" />
      </ActionBarPrimitive.Reload>
    </div>
  );
}
