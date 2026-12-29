import ts from "typescript";

const RAW_MEDIA_ELEMENT_ALLOWED = new Set(["shared/components/media/resource-media.tsx"]);

function findRawMediaJsxTags(sourceFile) {
    const found = new Set();
    function visit(node) {
        if ((ts.isJsxOpeningElement(node) || ts.isJsxSelfClosingElement(node)) && ts.isIdentifier(node.tagName)) {
            const tag = node.tagName.text;
            if (tag === "video" || tag === "audio") found.add(tag);
        }
        ts.forEachChild(node, visit);
    }
    visit(sourceFile);
    return [...found];
}

/** 唯一媒体元素与解码器释放守卫：业务 JSX 统一走 ResourceVideo / ResourceAudio。 */
export function checkMediaRules(rel, sourceFile, stripped, addViolation) {
    if (/\.test\./.test(rel) || /\.spec\./.test(rel)) return;
    if (/\breleaseVideoElementDecoder\b/.test(stripped)) {
        addViolation(
            "no-ui-manual-media-decoder-release",
            rel,
            "releaseVideoElementDecoder",
            `${rel}: 已移除转发包装 releaseVideoElementDecoder；UI 统一使用 ResourceVideo，离屏工具直接调用 @/shared/lib/media-decoder 的 releaseMediaElementDecoder`,
        );
    }
    if (/\.[jt]sx$/.test(rel) && !RAW_MEDIA_ELEMENT_ALLOWED.has(rel)) {
        for (const tag of findRawMediaJsxTags(sourceFile)) {
            addViolation(
                "no-raw-media-element",
                rel,
                tag,
                `${rel}: 禁止直接书写原生 <${tag}> JSX，请统一使用 @/shared/components/media/resource-media 的 ResourceVideo / ResourceAudio（对称托管 src 与硬释放解码器）`,
            );
        }
        if (/\breleaseMediaElementDecoder\b/.test(stripped)) {
            addViolation(
                "no-ui-manual-media-decoder-release",
                rel,
                "releaseMediaElementDecoder",
                `${rel}: UI 组件禁止手写 releaseMediaElementDecoder，请统一使用 @/shared/components/media/resource-media 的 ResourceVideo / ResourceAudio`,
            );
        }
    }
}
