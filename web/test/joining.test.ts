// The line that says one is being added (joining.tsx; kumo, 2026-12-06): there till its 已加入 line
// is in the conversation, which takes its place; never both at once.
import { describe, expect, test } from "vitest";
import { waiting, type Joining } from "../src/chat/channel/joining";
import type { Msg } from "../src/chat/channel/lib";

const msg = (n: number, member?: string): Msg => ({ n, text: "", files: [], author: { id: "", name: "" } as Msg["author"], ...(member ? { event: { type: "join", member, nick: member } } : {}) });
const row = (key: number, after: number, member?: string): Joining => ({ key, channel: "c", name: "Claude", after, member });

describe("joining", () => {
  test("stays till a join after it comes", () => {
    const r = row(1, 5);
    expect(waiting([r], [msg(5, "agent/old"), msg(6)])).toEqual([r]);
    expect(waiting([r], [msg(5), msg(6, "agent/a")])).toEqual([]);
  });
  test("answered: only its own member's join takes its place", () => {
    const r = row(1, 5, "agent/a");
    expect(waiting([r], [msg(6, "agent/b")])).toEqual([r]);
    expect(waiting([r], [msg(6, "agent/b"), msg(7, "agent/a")])).toEqual([]);
  });
  test("two at once: each its own join", () => {
    const a = row(1, 5, "agent/a");
    const b = row(2, 5);
    // a's join came: b, not answered yet, does not take it.
    expect(waiting([a, b], [msg(6, "agent/a")])).toEqual([b]);
    expect(waiting([a, b], [msg(6, "agent/a"), msg(7, "agent/b")])).toEqual([]);
  });
});
