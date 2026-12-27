import { App, Button, Input, Modal } from "antd";
import { useState } from "react";

type Props = {
    buttonLabel: string;
    title: string;
    value: string;
    onCommit: (next: string) => void;
    help?: string;
    rows?: number;
    compactPreview?: boolean;
};

export function JsonTextModalButton({ buttonLabel, title, value, onCommit, help, rows = 16, compactPreview }: Props) {
    const { message } = App.useApp();
    const [open, setOpen] = useState(false);
    const [draft, setDraft] = useState(value);
    const preview = (value || "").trim();
    const short = preview.length > 72 ? `${preview.slice(0, 72)}…` : preview || "（空）";

    return (
        <>
            {compactPreview ? (
                <div className="flex flex-wrap items-center gap-2">
                    <code className="max-w-full truncate rounded bg-neutral-100 px-2 py-1 font-mono text-xs dark:bg-white/10">{short}</code>
                    <Button size="small" onClick={() => { setDraft(value); setOpen(true); }}>
                        {buttonLabel}
                    </Button>
                </div>
            ) : (
                <Button onClick={() => { setDraft(value); setOpen(true); }}>{buttonLabel}</Button>
            )}
            <Modal
                title={title}
                open={open}
                width={720}
                destroyOnHidden
                onCancel={() => setOpen(false)}
                onOk={() => {
                    try {
                        const trimmed = draft.trim();
                        if (trimmed) {
                            const parsed = JSON.parse(trimmed);
                            if (parsed === null || typeof parsed !== "object" || Array.isArray(parsed)) {
                                message.error("须为 JSON 对象");
                                return;
                            }
                            onCommit(JSON.stringify(parsed, null, 2));
                        } else {
                            onCommit("");
                        }
                        setOpen(false);
                    } catch {
                        message.error("JSON 无法解析");
                    }
                }}
                okText="确定"
                cancelText="取消"
            >
                {help ? <p className="mb-2 text-xs text-neutral-500 dark:text-neutral-400">{help}</p> : null}
                <Input.TextArea rows={rows} className="font-mono text-xs" value={draft} onChange={(event) => setDraft(event.target.value)} />
            </Modal>
        </>
    );
}