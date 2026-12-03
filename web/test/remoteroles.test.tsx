// A computer that runs an Iridium of its own (kumo, 2026-12-03): in the + panel (invite.tsx), picked,
// its roles are listed in place of this Iridium's, in the same place (the panel as tall); one
// added asks for that role there (remoteRole), at that computer. One with no Iridium of its own
// lists this Iridium's as before.
import { Menu } from "@base-ui/react/menu";
import { QueryClientProvider } from "@tanstack/react-query";
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { api, queryClient } from "../src/api/client";
import type { App, Apps, Me, Role, Session } from "../src/api/types.gen";
import { AddAgents } from "../src/chat/channel/invite";
import { remoteStart } from "../src/roles";
import { setCarried } from "../src/store";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const FULL: Me = { id: "k1", name: "kumo", app: "ir_web", login: "k1", web: true, public: true, usedToday: 0 };
const computer = (id: string, name: string, more: Partial<NonNullable<App["computer"]>> = {}): App =>
  ({ id, name, online: true, host: id === "local", computer: { os: "linux", home: `/home/${name}`, sep: "/", agents: [{ agent: "claude" }], seenAt: 1, ...more } }) as App;
const APPS: Apps = { apps: [computer("local", "Iridium"), computer("m1", "otae-1", { roles: true }), computer("m2", "lab")], logins: [], invites: [] };
const HOST: Role[] = [{ id: "h1", name: "Mika", agent: "claude" }];
const THEIRS: Role[] = [
  { id: "r1", name: "Fable", agent: "claude", model: "haiku", machine: "m1", persona: "A maid.", avatar: "data:image/png;base64,iVBORw0KGgo=" },
  { id: "r2", name: "Neon", agent: "claude", machine: "m1" },
];

let host: HTMLDivElement;
let root: Root;
beforeEach(() => {
  localStorage.clear();
  queryClient.clear();
  vi.stubGlobal("fetch", async () => new Response("{}", { status: 404, headers: { "content-type": "application/json" } }));
  queryClient.setQueryData(["me"], FULL);
  queryClient.setQueryData(["apps"], APPS);
  queryClient.setQueryData(["agents"], [{ agent: "claude" }]);
  queryClient.setQueryData(["roles", 0], HOST);
  queryClient.setQueryData(["computer-roles", "m1"], THEIRS);
  queryClient.setQueryData(["members", "c1"], { channel: "c1", multi: false, members: [], joined: true });
  setCarried("list", [{ id: "c1", title: "c1", agent: "claude", cwd: "/w", status: "idle", hosted: true, live: false, updatedAt: 1 } as Session]);
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

async function draw() {
  await act(async () =>
    root.render(
      <QueryClientProvider client={queryClient}>
        <Menu.Root open>
          <Menu.Portal>
            <Menu.Positioner>
              <Menu.Popup>
                <AddAgents id="c1" wake="at" setWake={() => {}} />
              </Menu.Popup>
            </Menu.Positioner>
          </Menu.Portal>
        </Menu.Root>
      </QueryClientProvider>,
    ),
  );
}
const rowOf = (name: string) => [...document.querySelectorAll<HTMLElement>("[role=menuitem]")].find((e) => e.textContent === name);
/** Shown: in the panel and not in a list laid under the one shown. */
const shown = (name: string) => !!rowOf(name) && !rowOf(name)!.closest("[inert]");
const pick = async (name: string) => {
  const chip = [...document.querySelectorAll<HTMLButtonElement>("button[aria-pressed]")].find((b) => b.textContent === name);
  expect(chip).toBeTruthy();
  await act(async () => chip!.click());
};

describe("the + panel at a computer that runs an Iridium of its own", () => {
  test("picked, its roles in place of this Iridium's; another computer, this Iridium's", async () => {
    await draw();
    // The channel's own computer (Iridium): this Iridium's roles.
    expect(shown("Mika")).toBe(true);
    expect(shown("Fable")).toBe(false);
    await pick("otae-1");
    expect(shown("Fable")).toBe(true);
    expect(shown("Neon")).toBe(true);
    expect(shown("Mika")).toBe(false);
    // Its face, as it came.
    expect(rowOf("Fable")!.querySelector("img")?.getAttribute("src")).toBe(THEIRS[0]!.avatar);
    // A computer with no Iridium of its own: this Iridium's again.
    await pick("lab");
    expect(shown("Mika")).toBe(true);
    expect(shown("Fable")).toBe(false);
  });

  test("one added: that role there, at that computer", async () => {
    const added = vi.spyOn(api, "addMember").mockResolvedValue({ channel: "c1", multi: false, members: [], joined: true });
    await draw();
    await pick("otae-1");
    // Its card (held or right-pressed), 添加 there.
    await act(async () => rowOf("Fable")!.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
    const key = [...document.querySelectorAll<HTMLButtonElement>("button")].find((b) => b.textContent === "添加" || b.textContent === "Add");
    expect(key).toBeTruthy();
    await act(async () => key!.click());
    expect(added).toHaveBeenCalledTimes(1);
    // No folder sent: its scratch folder there, the server's (kumo, 2026-12-03).
    expect(added.mock.calls[0]![1]).toMatchObject({ remoteRole: "r1", machine: "m1" });
    expect(added.mock.calls[0]![1]).not.toHaveProperty("role");
    expect(added.mock.calls[0]![1]).not.toHaveProperty("cwd");
  });

  test("what a start as one sends", () => {
    expect(remoteStart(THEIRS[0]!, { effort: "high" })).toEqual({ remoteRole: "r1", effort: "high" });
    expect(remoteStart(THEIRS[0]!, { model: "haiku" })).toEqual({ remoteRole: "r1" });
  });
});
