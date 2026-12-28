// @vitest-environment jsdom
import { cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, test } from "vitest";

import {
    CanvasAlignmentQueryProvider,
    useCanvasAlignmentQueryPort,
    type CanvasAlignmentQueryPort,
    type CanvasAlignmentQuerySnapshot,
} from "./canvas-alignment-query-context";

describe("CanvasAlignmentQueryProvider", () => {
    afterEach(cleanup);

    test("保持 port 引用永久恒等，并通过 useLayoutEffect 同步最新 snapshot", () => {
        const seenPorts: Array<CanvasAlignmentQueryPort | null> = [];
        function Reader() {
            const port = useCanvasAlignmentQueryPort();
            seenPorts.push(port);
            return null;
        }

        const snap1: CanvasAlignmentQuerySnapshot = {
            nodes: [],
            viewport: { x: 0, y: 0, k: 1 },
            size: { width: 1200, height: 800 },
            container: null,
        };
        const snap2: CanvasAlignmentQuerySnapshot = {
            nodes: [],
            viewport: { x: 120, y: 40, k: 1.5 },
            size: { width: 1440, height: 900 },
            container: null,
        };

        const { rerender } = render(
            <CanvasAlignmentQueryProvider snapshot={snap1}>
                <Reader />
            </CanvasAlignmentQueryProvider>,
        );
        expect(seenPorts[0]?.readSnapshot()).toBe(snap1);

        rerender(
            <CanvasAlignmentQueryProvider snapshot={snap2}>
                <Reader />
            </CanvasAlignmentQueryProvider>,
        );
        expect(seenPorts[0]).toBe(seenPorts[1]);
        expect(seenPorts[0]?.readSnapshot()).toBe(snap2);
    });
});
