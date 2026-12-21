import { cn } from "@/shared/lib/utils";

export function AssetFilterGroup({
    title,
    options,
    value,
    counts,
    onChange,
    multi = false,
    selectedValues = [],
    onToggleMulti,
}: {
    title: string;
    options: Array<{ label: string; value: string }>;
    value?: string;
    counts?: Map<string, number>;
    onChange?: (value: string) => void;
    multi?: boolean;
    selectedValues?: string[];
    onToggleMulti?: (value: string) => void;
}) {
    return (
        <div className="collection-filter-group">
            <span className="collection-filter-label">{title}</span>
            <div className="collection-filter-options">
                {options.map((option) => {
                    const active = multi ? (option.value === "" ? selectedValues.length === 0 : selectedValues.includes(option.value)) : value === option.value;
                    return (
                        <button
                            key={option.value || "__all__"}
                            type="button"
                            aria-pressed={active}
                            className={cn("assets-filter-item", active && "is-active")}
                            onClick={() => (multi ? onToggleMulti?.(option.value) : onChange?.(option.value))}
                        >
                            <span className="assets-filter-item-label">{option.label}</span>
                            {counts ? <span className="assets-filter-count">{counts.get(option.value) ?? 0}</span> : null}
                        </button>
                    );
                })}
            </div>
        </div>
    );
}