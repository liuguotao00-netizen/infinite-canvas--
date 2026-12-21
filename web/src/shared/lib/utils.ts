/** 合并 Tailwind 类名的基础工具（shared 层实现，避免依赖旧 lib 目录）。 */
import { clsx, type ClassValue } from "clsx";
import { twMerge } from "tailwind-merge";

export function cn(...inputs: ClassValue[]) {
    return twMerge(clsx(inputs));
}
