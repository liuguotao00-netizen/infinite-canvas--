import { BookOpen, FolderPlus } from "lucide-react";
import { Input } from "antd";

/** 工作台提示词输入：固定自然舒适高度，内嵌克制的提示词库与我的素材轻入口。 */
export function WorkbenchPromptInput({
    value,
    onChange,
    placeholder,
    onOpenPromptLibrary,
    onOpenAssetPicker,
    rows = 6,
}: {
    value: string;
    onChange: (value: string) => void;
    placeholder: string;
    onOpenPromptLibrary: () => void;
    onOpenAssetPicker: () => void;
    rows?: number;
}) {
    return (
        <div className="overflow-hidden rounded-lg border border-zinc-200/90 bg-white transition-colors focus-within:border-zinc-400 dark:border-white/[0.09] dark:bg-white/[0.03] dark:focus-within:border-white/25">
            <Input.TextArea
                variant="borderless"
                value={value}
                onChange={(event) => onChange(event.target.value)}
                rows={rows}
                placeholder={placeholder}
                className="!resize-none !bg-transparent !px-3.5 !pb-2 !pt-3 !text-sm !leading-6 !shadow-none"
            />
            <div className="flex flex-wrap items-center gap-1 border-t border-zinc-100 px-2.5 py-1.5 dark:border-white/[0.06]">
                <button
                    type="button"
                    onClick={onOpenPromptLibrary}
                    className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border-0 !bg-transparent px-2 text-xs font-medium !text-zinc-500 transition-colors hover:!bg-zinc-100 hover:!text-zinc-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400 dark:!text-zinc-400 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-100"
                >
                    <BookOpen className="size-3.5" />
                    <span>提示词库</span>
                </button>
                <button
                    type="button"
                    onClick={onOpenAssetPicker}
                    className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-md border-0 !bg-transparent px-2 text-xs font-medium !text-zinc-500 transition-colors hover:!bg-zinc-100 hover:!text-zinc-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400 dark:!text-zinc-400 dark:hover:!bg-zinc-800 dark:hover:!text-zinc-100"
                >
                    <FolderPlus className="size-3.5" />
                    <span>我的素材</span>
                </button>
            </div>
        </div>
    );
}
