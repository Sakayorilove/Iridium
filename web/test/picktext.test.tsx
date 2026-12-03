// 选择文字 (chat/picktext.tsx, chat/joystick.tsx; kumo, 2026-12-03): lines made of a text's measured
// pieces, the joystick's speed and steps, a held key's steps, the keys, what is copied across
// messages, and the menu item only where a finger pressed.
import { act } from "react";
import { createRoot } from "react-dom/client";
import { describe, expect, test, vi } from "vitest";
import { Copyable } from "../src/chat/copyable";
import { copyText } from "../src/chat/picktext";
import { intoPane, joinParts, keyOf, lineAt, mergeLines, offerPickText, pushRate, REACH, repeat, repeatWait, stepLine, stepsDue } from "../src/chat/picktext-lib";
import { t } from "../src/i18n";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const piece = (top: number, left: number, right: number, at: string, h = 20) => ({ top, bottom: top + h, left, right, at });

describe("lines", () => {
  test("pieces side by side are one line, its first and last the first and last pieces", () => {
    const lines = mergeLines([piece(0, 0, 100, "a"), piece(2, 100, 140, "b", 16), piece(20, 0, 80, "c"), piece(40, 0, 0, "empty"), piece(40, 0, 50, "d")]);
    expect(lines.map((l) => [l.first, l.last])).toEqual([["a", "b"], ["c", "c"], ["d", "d"]]);
    expect(lines[0]).toMatchObject({ top: 0, bottom: 20, left: 0, right: 140 });
  });
  test("a piece touching the line above by less than half its height starts a line", () => {
    // Line heights 20, the next 4px into the one above (a tall letter): its own line.
    expect(mergeLines([piece(0, 0, 10, "a"), piece(16, 0, 10, "b")])).toHaveLength(2);
  });
  test("the line at a height: the one it is in, else the nearest", () => {
    const lines = mergeLines([piece(0, 0, 10, "a"), piece(30, 0, 10, "b"), piece(60, 0, 10, "c")]);
    expect(lineAt(lines, 35)?.first).toBe("b");
    expect(lineAt(lines, 24)?.first).toBe("a");
    expect(lineAt(lines, 27)?.first).toBe("b");
    expect(lineAt(lines, -100)?.first).toBe("a");
    expect(lineAt(lines, 999)?.first).toBe("c");
    expect(lineAt([], 5)).toBeUndefined();
  });
});

describe("the joystick pushed", () => {
  test("still within a fifth of its reach; past it, slowly (a line now and then), up to fast at its full reach; up less than 0", () => {
    expect(pushRate(0)).toBe(0);
    expect(pushRate(REACH * 0.19)).toBe(0);
    expect(pushRate(-REACH * 0.19)).toBe(0);
    // Slow at first however far it is pushed, faster the longer it is held, up to its push's cap.
    expect(pushRate(REACH, 0)).toBe(1.5);
    expect(pushRate(-REACH, 0)).toBe(-1.5);
    expect(pushRate(REACH, 700)).toBe(3);
    expect(pushRate(REACH, 1400)).toBe(6);
    expect(pushRate(REACH * 0.2, 5000)).toBe(6);
    expect(pushRate(REACH, 5000)).toBe(30);
    expect(pushRate(-REACH * 3, 5000)).toBe(-30);
    expect(pushRate(REACH * 0.6, 5000)).toBeLessThan(pushRate(REACH, 5000));
  });
  test("steps due: one at once from rest, then as many as the rate gives, the rest carried", () => {
    // Pushed from rest (carry 1): a step in the first frame.
    expect(stepsDue(1, 2, 16)).toEqual({ n: 1, carry: expect.closeTo(0.032, 5) });
    // 2 a second, 11 frames of 100 ms: two.
    let carry = 0;
    let n = 0;
    for (let i = 0; i < 11; i++) {
      const due = stepsDue(carry, 2, 100);
      n += due.n;
      carry = due.carry;
    }
    expect(n).toBe(2);
    // Up counts the same; a long frame (the page stalled) counts as 100 ms, at most 8 a frame.
    expect(stepsDue(0, -40, 50).n).toBe(2);
    expect(stepsDue(0, 40, 5000).n).toBe(4);
    expect(stepsDue(7.5, 40, 100)).toEqual({ n: 8, carry: 0 });
  });
});

describe("steps", () => {
  test("a key held (↑/↓): a step at once, again after 300 ms, then each wait shorter, down to 60 ms", () => {
    expect([0, 1, 2, 3].map(repeatWait)).toEqual([300, 240, 192, 154]);
    expect(repeatWait(20)).toBe(60);
    vi.useFakeTimers();
    let n = 0;
    const stop = repeat(() => n++);
    expect(n).toBe(1);
    vi.advanceTimersByTime(299);
    expect(n).toBe(1);
    vi.advanceTimersByTime(1);
    expect(n).toBe(2);
    vi.advanceTimersByTime(240 + 192);
    expect(n).toBe(4);
    // Held long: 60 ms apart.
    vi.advanceTimersByTime(5000);
    const k = n;
    vi.advanceTimersByTime(600);
    expect(n - k).toBe(10);
    // Let go: no more.
    stop();
    vi.advanceTimersByTime(5000);
    expect(n).toBe(k + 10);
    vi.useRealTimers();
  });
  test("pressed and let go at once: one step", () => {
    vi.useFakeTimers();
    let n = 0;
    repeat(() => n++)();
    vi.advanceTimersByTime(5000);
    expect(n).toBe(1);
    vi.useRealTimers();
  });
  test("one line up or down, none past the first or last, none the end would not keep after the start", () => {
    const lines = ["a", "b", "c"];
    expect(stepLine(lines, 1, -1, () => true)).toBe("a");
    expect(stepLine(lines, 1, 1, () => true)).toBe("c");
    expect(stepLine(lines, 0, -1, () => true)).toBeUndefined();
    expect(stepLine(lines, 2, 1, () => true)).toBeUndefined();
    expect(stepLine(lines, -1, 1, () => true)).toBeUndefined();
    expect(stepLine(lines, 1, -1, (l) => l !== "a")).toBeUndefined();
  });
  test("the end it moved scrolled into the pane, a margin inside its edges", () => {
    expect(intoPane(300, 100, 700, 48)).toBe(0);
    expect(intoPane(120, 100, 700, 48)).toBe(-28);
    expect(intoPane(-400, 100, 700, 48)).toBe(-548);
    expect(intoPane(690, 100, 700, 48)).toBe(38);
  });
});

describe("keys while picking", () => {
  const k = (key: string, m: Partial<{ ctrlKey: boolean; metaKey: boolean; altKey: boolean; shiftKey: boolean }> = {}) => ({ key, ctrlKey: false, metaKey: false, altKey: false, shiftKey: false, ...m });
  test("↑/↓ alone a step of the end chosen, Tab the other end; with a modifier or in a field, nothing", () => {
    expect(keyOf(k("ArrowUp"), false)).toBe(-1);
    expect(keyOf(k("ArrowDown"), false)).toBe(1);
    expect(keyOf(k("Tab"), false)).toBe("swap");
    expect(keyOf(k("Tab", { shiftKey: true }), false)).toBe("swap");
    expect(keyOf(k("ArrowUp", { shiftKey: true }), false)).toBe(0);
    expect(keyOf(k("ArrowDown", { altKey: true, shiftKey: true }), false)).toBe(0);
    expect(keyOf(k("ArrowDown", { metaKey: true }), false)).toBe(0);
    expect(keyOf(k("ArrowDown"), true)).toBe(0);
    expect(keyOf(k("Tab"), true)).toBe(0);
    expect(keyOf(k("a"), false)).toBe(0);
  });
});

describe("what is copied", () => {
  const said = (who: string, text: string) => `${who}: ${text}`;
  test("one message: its words alone", () => {
    expect(joinParts([{ who: "Ann", text: "hello\n" }], said)).toBe("hello");
  });
  test("several: each under its speaker's name, a blank line between; none with no words", () => {
    expect(joinParts([{ who: "Ann", text: "a\nb" }, { who: "Bob", text: "  \n" }, { who: "", text: "c" }, { who: "Cy", text: "d" }], said)).toBe("Ann: a\nb\n\nc\n\nCy: d");
  });
  test("a range across messages in a conversation, each message's part", () => {
    const log = document.createElement("div");
    log.setAttribute("role", "log");
    log.innerHTML = `<div data-said="Ann"><span data-nopick>Ann</span><p>hello there</p></div><div data-said="Bob"><p>good morning</p></div><div data-said="Cy"><p>never</p></div>`;
    document.body.append(log);
    const [a, b] = [...log.querySelectorAll("p")].map((p) => p.firstChild as Text);
    const r = document.createRange();
    r.setStart(a!, 6);
    r.setEnd(b!, 4);
    expect(copyText(r, log, (part) => part.toString())).toBe(`${t("pick.by", { who: "Ann" })}there\n\n${t("pick.by", { who: "Bob" })}good`);
    // Within one: its words, no name.
    r.setStart(b!, 5);
    r.setEnd(b!, 12);
    expect(copyText(r, log, (part) => part.toString())).toBe("morning");
    log.remove();
  });
});

describe("选择文字 in a message's menu", () => {
  test("only where a finger pressed last or in the phone's layout", () => {
    expect(offerPickText(true, false)).toBe(true);
    expect(offerPickText(false, true)).toBe(true);
    expect(offerPickText(false, false)).toBe(false);
  });
  const open = (pointerType: string, who?: string) => {
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    act(() => root.render(<Copyable copy="hello" who={who}><p>hello</p></Copyable>));
    const p = host.querySelector("p")!;
    vi.useFakeTimers();
    // A finger held still (useLongPress), or a right click.
    act(() => void p.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, pointerType, button: pointerType === "touch" ? 0 : 2, clientX: 4, clientY: 4 })));
    if (pointerType === "touch") act(() => void vi.advanceTimersByTime(500));
    else act(() => void p.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 4, clientY: 4 })));
    act(() => void vi.advanceTimersByTime(100));
    vi.useRealTimers();
    const text = document.body.textContent ?? "";
    act(() => root.unmount());
    host.remove();
    return text;
  };
  test("drawn: a finger's long press has it, a mouse's right click not; a message with no speaker not", () => {
    const touch = open("touch", "Ann");
    expect(touch).toContain(t("msg.copy"));
    expect(touch).toContain(t("msg.pickText"));
    const mouse = open("mouse", "Ann");
    expect(mouse).toContain(t("msg.copy"));
    expect(mouse).not.toContain(t("msg.pickText"));
    expect(open("touch")).not.toContain(t("msg.pickText"));
  });
});
