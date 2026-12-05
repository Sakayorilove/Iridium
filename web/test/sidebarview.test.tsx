// The sidebar's groups (kumo, 2026-12-01): one level, every group a row at the top, one whose
// folder is in another's too; the folders in a group by their paths, a/b under a. No 显示方式,
// no 按子文件夹拆开, no path after a group's name.
import { Tooltip } from "@base-ui/react/tooltip";
import { QueryClientProvider } from "@tanstack/react-query";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { api, queryClient } from "../src/api/client";
import type { Session, Workspace } from "../src/api/types.gen";
import { t } from "../src/i18n";
import { Sidebar } from "../src/sidebar";
import { buildTree, flat, type Folder, type WsNode } from "../src/tree";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const S = (id: string, cwd: string, workspace: number, more: Partial<Session> = {}): Session => ({ id, agent: "claude", cwd, status: "idle", hosted: true, live: true, updatedAt: 0, title: id, workspace, channel: !more.subagent, ...more });

/** A group as the tree draws it: its rows, a folder's folders in it. */
const shape = (w: WsNode): string => {
  const f = (x: Folder): string => `${x.name}${x.children.length ? `(${x.children.map(f).join(",")})` : ""}`;
  return `${w.name}{${w.rows.map((r) => (r.kind === "session" ? r.s.id : `[${f(r.f)}]`)).join(",")}}`;
};

describe("the groups", () => {
  const ws: Workspace[] = [
    { id: 1, name: "A", path: "/p/A" },
    { id: 2, name: "B", path: "/p/A/B" },
    { id: 3, name: "Y", path: "/p/A/x/y" },
    { id: 4, name: "R", path: "m:/p/A/r" },
    { id: 5, name: "u", path: "/home/u", only: true },
    { id: 6, name: "proj", path: "/home/u/proj" },
  ];
  const list = [
    S("a", "/p/A", 1),
    S("ax", "/p/A/x", 1),
    S("b", "/p/A/B", 2),
    S("bs", "/p/A/B/s", 2),
    S("bd", "/p/A/B/s/t", 2),
    S("bq", "/p/A/B/q/r", 2),
    S("y", "/p/A/x/y", 3),
    S("r", "/p/A/r", 4, { machine: "m", own: true }),
    S("u", "/home/u", 5),
    S("proj", "/home/u/proj", 6),
  ];
  test("every group at the top, those in another's folder too (kept as they are); the folders in one by their paths", () => {
    const tr = buildTree(list, ws, "未归类", 0, new Map());
    expect(tr.top.map(shape)).toEqual(["A{a,[x]}", "B{b,[s(t)],[q/r]}", "Y{y}", "R{r}", "u{u}", "proj{proj}"]);
    expect(tr.top).toEqual(tr.workspaces);
    // Alt+↑↓ goes as drawn.
    expect(flat(tr).map((s) => s.id)).toEqual(["a", "ax", "b", "bs", "bd", "bq", "y", "r", "u", "proj"]);
  });
  test("the order dragged to", () => {
    const places = { groups: ["w4", "w2", "w1"], order: {}, pinned: [] };
    expect(buildTree(list, ws, "未归类", 0, new Map(), places).top.map((w) => w.name)).toEqual(["R", "B", "A", "Y", "u", "proj"]);
  });
});

describe("a group's menu and a folder's", () => {
  beforeEach(() => {
    vi.spyOn(api, "favorites").mockResolvedValue({ channels: [] });
    vi.spyOn(api, "apps").mockResolvedValue({ apps: [], logins: [], invites: [] });
    vi.spyOn(api, "me").mockResolvedValue({ id: "me", host: true } as never);
    // The host's page, known before it is drawn (a guest's list has no group rows).
    queryClient.setQueryData(["me"], { id: "me", host: true });
    vi.spyOn(api, "workspaces").mockResolvedValue([]);
    vi.spyOn(api, "settings").mockResolvedValue({} as never);
  });
  afterEach(() => {
    vi.restoreAllMocks();
    document.body.innerHTML = "";
  });

  // The items with words (not the colour dots), a picked one marked.
  const items = () => [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"], [role="menuitemradio"]')].filter((el) => el.textContent).map((el) => `${el.textContent}${el.getAttribute("aria-checked") === "true" ? " ✓" : ""}`);

  async function menuOf(label: string): Promise<{ items: string[]; names: string[] }> {
    const list = [S("r", "/w", 1), S("s", "/w/sub", 1), S("v", "/v/proj", 2)];
    const tree = buildTree(list, [{ id: 1, name: "proj", path: "/w" }, { id: 2, name: "proj", path: "/v/proj" }], "未归类", 0, new Map());
    const host = document.createElement("div");
    document.body.append(host);
    const root = createRoot(host);
    await act(async () =>
      root.render(
        <QueryClientProvider client={queryClient}>
          <Tooltip.Provider>
            <Sidebar tree={tree} expanded={() => true} toggle={() => {}} more={() => 0} showMore={() => {}} foldBack={() => {}} selected="" onSelect={() => {}} phone={false} searching={false} search={null} onSearch={() => {}} confirms={[]} onConfirm={() => {}} wsPlus={(_w, el) => el} me={null} chatCode={() => {}} panelsCode={() => {}} />
          </Tooltip.Provider>
        </QueryClientProvider>,
      ),
    );
    const row = [...host.querySelectorAll<HTMLElement>('[role="treeitem"]')].find((el) => el.textContent?.startsWith(label))!;
    expect(row).toBeTruthy();
    await act(async () => void row.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true, clientX: 10, clientY: 10 })));
    const got = { items: items(), names: [...host.querySelectorAll<HTMLElement>('[data-flip^="w:"]')].map((el) => el.textContent ?? "") };
    await act(async () => root.unmount());
    return got;
  }

  test("新建子文件夹 in both; no 按子文件夹拆开, no 显示方式; no path after a group's name, though two have one name", async () => {
    const group = await menuOf("proj");
    expect(group.items).toContain(t("new.subFolder"));
    expect(group.items.filter((x) => /拆开|Split|显示方式|Display|平铺|Flat|层级|Nested/.test(x))).toEqual([]);
    expect(group.names.filter((n) => n.startsWith("proj")).length).toBe(2);
    expect(group.names.some((n) => n.includes("/") || n.includes("~"))).toBe(false);
    expect((await menuOf("sub")).items).toContain(t("new.subFolder"));
  });
});
