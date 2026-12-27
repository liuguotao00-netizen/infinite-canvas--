import { BookOpen, FolderPlus } from "lucide-react";
import { Input } from "antd";

/** 工作台提示词输入：文本域与提示词库/我的素材入口整合在同一输入框内。 */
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
        <div className="overflow-hidden rounded-md border border-zinc-200/80 bg-transparent transition-colors focus-within:border-zinc-400 dark:border-zinc-800 dark:focus-within:border-zinc-600">
            <Input.TextArea
                variant="borderless"
                value={value}
                onChange={(event) => onChange(event.target.value)}
                rows={rows}
                placeholder={placeholder}
                className="!resize-none !bg-transparent !px-3.5 !pb-1 !pt-3 !text-sm !shadow-none"
            />
            <div className="flex flex-wrap items-center gap-1 px-2 pb-2">
                <button
                    type="button"
                    onClick={onOpenPromptLibrary}
                    className="inline-flex h-7 items-center gap-1.5 rounded-md px-2 text-xs font-medium text-zinc-500 transition-colors hover:bg-zinc-100 hover:text-zinc-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
                >
                    <BookOpen className="size-3.5" />
                    提示词库
                </button>
                <button
                    type="button"
                    onClick={onOpenAssetPicker}
                    className="inline-flex h-7 items-center gap-1.5 rounded-md px-2 text-xs font-medium text-zinc-500 transition-colors hover:bg-zinc-100 hover:text-zinc-900 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400 dark:text-zinc-400 dark:hover:bg-zinc-800 dark:hover:text-zinc-100"
                >
                    <FolderPlus className="size-3.5" />
                    我的素材
                </button>
            </div>
        </div>
    );
}
