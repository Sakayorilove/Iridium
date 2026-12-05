// The scratch folders' groups (~/Iridium, where an agent started with no folder chosen works;
// kumo, 2026-12-03): named 临时 (· the computer at another), after every other group, this
// machine's first, 未归类 still last; folded until opened.
import { describe, expect, test } from "vitest";
import type { Session, Workspace } from "../src/api/types.gen";
import { buildTree, scratchKeys, scratchNamed } from "../src/tree";

const ses = (id: string, cwd: string, more: Partial<Session>) => ({ id, cwd, updatedAt: 1, agent: "claude", status: "idle", hosted: true, live: false, channel: true, ...more }) as Session;

describe("scratch groups", () => {
  const ws: Workspace[] = [
    { id: 3, name: "Iridium", path: "m:C:/Users/k/Iridium", scratch: true },
    { id: 1, name: "Iridium", path: "/home/u/Iridium", scratch: true },
    { id: 2, name: "proj", path: "/w" },
    { id: 4, name: "far", path: "m:C:/w" },
  ];

  test("named 临时, at another computer with its name", () => {
    const named = scratchNamed(ws, "临时", [{ id: "m", name: "box" }]);
    expect(named.map((w) => w.name)).toEqual(["临时 · box", "临时", "proj", "far"]);
    // The computer not known: 临时 alone. None scratch: the same list.
    expect(scratchNamed(ws, "临时", [])[0]!.name).toBe("临时");
    const plain = ws.slice(2);
    expect(scratchNamed(plain, "临时", [])).toBe(plain);
  });

  test("after the other groups, this machine's first, 未归类 last", () => {
    const list = [
      ses("a", "/home/u/Iridium", { workspace: 1 }),
      ses("b", "C:\\Users\\k\\Iridium", { workspace: 3, machine: "m", own: true }),
      ses("c", "/w", { workspace: 2 }),
      ses("d", "C:\\w", { workspace: 4, machine: "m", own: true }),
      ses("e", "/x", {}),
    ];
    const tree = buildTree(list, scratchNamed(ws, "临时", [{ id: "m", name: "box" }]), "未归类", 0);
    expect(tree.workspaces.map((w) => w.name)).toEqual(["proj", "far", "临时", "临时 · box", "未归类"]);
    expect(tree.workspaces.filter((w) => w.scratch).map((w) => w.key)).toEqual(["w1", "w3"]);
    // Dragged above the others: still after them.
    const dragged = buildTree(list, ws, "-", 0, undefined, { groups: ["w3", "w1", "w4", "w2"], order: {}, pinned: [] });
    expect(dragged.workspaces.map((w) => w.key)).toEqual(["w4", "w2", "w1", "w3", "w0"]);
  });

  test("folded at first", () => {
    expect([...scratchKeys(ws)]).toEqual(["w3", "w1"]);
    expect(scratchKeys(undefined).size).toBe(0);
  });
});
