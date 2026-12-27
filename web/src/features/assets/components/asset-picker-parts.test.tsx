import { afterEach, expect, test } from "vitest";
import { handlePickerGridKeyDown } from "./asset-picker-parts";

function createGrid() {
    const root = document.createElement("div");
    const buttons = ["a", "b", "c", "d"].map((id, index) => {
        const button = document.createElement("button");
        button.type = "button";
        button.dataset.pickerCard = "true";
        if (index === 2) button.disabled = true;
        button.textContent = id;
        root.appendChild(button);
        return button;
    });
    document.body.appendChild(root);
    return { root, buttons };
}

afterEach(() => {
    document.body.innerHTML = "";
});

test("素材网格键盘方向键、Home 与 End 在可用卡片间移动焦点", () => {
    const { root, buttons } = createGrid();
    const press = (key: string, target: Element | null) => handlePickerGridKeyDown({ key, currentTarget: root, target });
    buttons[0].focus();
    press("ArrowRight", buttons[0]);
    expect(document.activeElement).toBe(buttons[1]);
    press("ArrowRight", buttons[1]);
    expect(document.activeElement).toBe(buttons[3]);
    press("ArrowLeft", buttons[3]);
    expect(document.activeElement).toBe(buttons[1]);
    press("Home", buttons[3]);
    expect(document.activeElement).toBe(buttons[0]);
    press("End", buttons[0]);
    expect(document.activeElement).toBe(buttons[3]);
    press("ArrowDown", null);
    expect(document.activeElement).toBe(buttons[0]);
    buttons[3].focus();
    press("Enter", buttons[3]);
    expect(document.activeElement).toBe(buttons[3]);
});
