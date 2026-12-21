"use client";

import { lazy, Suspense } from "react";
import { CheckCircleOutlined, FormatPainterOutlined } from "@ant-design/icons";
import { json } from "@codemirror/lang-json";
import { EditorView } from "@uiw/react-codemirror";
import { Button, Space, Tag } from "antd";

import { getJsonError } from "./settings-normalize";

const CodeMirror = lazy(() => import("@uiw/react-codemirror"));

const jsonEditorTheme = EditorView.theme({
    "&": { backgroundColor: "var(--ant-color-bg-container)", color: "var(--ant-color-text)" },
    ".cm-content": { caretColor: "var(--ant-color-text)", padding: "12px 0" },
    ".cm-line": { padding: "0 18px" },
    ".cm-gutters": { backgroundColor: "var(--ant-color-fill-quaternary)", borderRight: "1px solid var(--ant-color-border)", color: "var(--ant-color-text-tertiary)" },
    ".cm-activeLine": { backgroundColor: "var(--ant-color-fill-quaternary)" },
    ".cm-activeLineGutter": { backgroundColor: "var(--ant-color-fill-quaternary)", color: "var(--ant-color-text)" },
    ".cm-cursor": { borderLeftColor: "var(--ant-color-text)" },
    ".cm-selectionBackground, &.cm-focused .cm-selectionBackground": { backgroundColor: "var(--ant-control-item-bg-active)" },
    ".cm-foldPlaceholder": { backgroundColor: "var(--ant-color-fill-quaternary)", border: "1px solid var(--ant-color-border)", color: "var(--ant-color-text-tertiary)" },
    "&.cm-focused": { outline: "none" },
});

export function JsonEditorPanel({ value, onChange, height = 520 }: { value: string; onChange: (value: string) => void; height?: number }) {
    return (
        <div style={{ overflow: "hidden", border: "1px solid var(--ant-color-border)", borderRadius: 6 }}>
            <Suspense fallback={null}>
                <CodeMirror
                    value={value}
                    height={`${height}px`}
                    extensions={[json(), jsonEditorTheme]}
                    basicSetup={{ foldGutter: true, lineNumbers: true, highlightActiveLine: true, highlightActiveLineGutter: true }}
                    theme="none"
                    onChange={onChange}
                    style={{ fontSize: 13 }}
                />
            </Suspense>
        </div>
    );
}

export function JsonEditorStatus({ value, onFormat }: { value: string; onFormat: () => void }) {
    const error = getJsonError(value);
    return (
        <Space>
            {error ? (
                <Tag color="error">{error}</Tag>
            ) : (
                <Tag color="success" icon={<CheckCircleOutlined />}>
                    JSON 格式正确
                </Tag>
            )}
            <Button icon={<FormatPainterOutlined />} onClick={onFormat}>
                格式化
            </Button>
        </Space>
    );
}
