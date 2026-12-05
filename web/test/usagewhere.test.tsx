// The usage where an agent runs (kumo, 2026-12-06: another Iridium's agent's bars held down
// showed this Iridium's usage): its bars pressed ask for it by the session, as its quota is
// (GET usage?session=, the server's Sessions.Usage asking that Iridium); held or right-clicked,
// the usage window opens there. One at another computer asks by the computer, as before.
import { QueryClientProvider } from "@tanstack/react-query";
import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test, vi } from "vitest";
import { queryClient } from "../src/api/client";
import type { AgentQuota, Quota } from "../src/api/types.gen";
import { usageAt } from "../src/chat/channel/page";
import { QuotaBars } from "../src/chat/meters";
import { LOCAL_ME } from "../src/data";
import { close, setUsageAt, useUsageAt } from "../src/route";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const roots: ReturnType<typeof createRoot>[] = [];
function draw(node: ReactNode): HTMLDivElement {
  const host = document.createElement("div");
  document.body.append(host);
  const root = createRoot(host);
  roots.push(root);
  act(() => root.render(<QueryClientProvider client={queryClient}>{node}</QueryClientProvider>));
  return host;
}
const flush = () => act(async () => void (await new Promise((r) => setTimeout(r, 0))));

const far: AgentQuota = { agent: "claude", account: "east@example.com", windows: [{ group: "session", percent: 30 }], at: Date.now(), live: true };
const here: Quota = { agents: [{ agent: "claude", account: "me@example.com", windows: [{ group: "session", percent: 80 }], at: Date.now(), live: true }] };

function serve() {
  const asked: string[] = [];
  vi.stubGlobal("fetch", async (url: string) => {
    asked.push(String(url));
    const body = String(url).includes("/sessions/far1/quota") ? far : String(url).includes("/quota") ? here : { days: [], rows: [], terminals: {} };
    return new Response(JSON.stringify(body), { headers: { "content-type": "application/json" } });
  });
  return asked;
}

/** What the usage window is asked for, drawn. */
function At() {
  const at = useUsageAt();
  return <i data-at={JSON.stringify(at)} />;
}

beforeEach(() => {
  queryClient.clear();
  queryClient.setQueryData(["me"], LOCAL_ME);
  queryClient.setQueryData(["quota"], here);
  setUsageAt();
});
afterEach(() => {
  for (const r of roots.splice(0)) act(() => r.unmount());
  vi.unstubAllGlobals();
  close({ name: "home" });
  document.body.innerHTML = "";
});

test("a session's place: another Iridium's by the session, another computer's by the computer", () => {
  expect(usageAt({ id: "far1", iridium: "east" })).toEqual({ session: "far1" });
  expect(usageAt({ id: "s2", machine: "pc" })).toEqual({ machine: "pc" });
  expect(usageAt({ id: "s3" })).toEqual({ machine: undefined });
});

test("another Iridium's agent: its bars pressed ask for the usage there; held, the window opens there", async () => {
  const asked = serve();
  const host = draw(
    <>
      <QuotaBars agent="claude" session="far1" live using={[]} compact />
      <At />
    </>,
  );
  // Its quota fetched first: the bars are drawn once it is in.
  const key = await vi.waitFor(() => {
    const k = host.querySelector<HTMLButtonElement>("button[aria-label]");
    expect(k?.getAttribute("aria-label")).toContain("30%");
    return k!;
  });
  act(() => key.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 2 })));
  // Its module comes first (the usage is a panel loaded apart).
  await vi.waitFor(() => expect(asked.filter((u) => u.includes("/v1/internal/usage?"))).toEqual(["/v1/internal/usage?days=7&session=far1"]), { timeout: 5000 });
  act(() => key.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  expect(JSON.parse(host.querySelector("i")!.dataset.at!)).toEqual({ session: "far1" });
});

test("this Iridium's agent: everyone's usage here, as before", async () => {
  const asked = serve();
  const host = draw(
    <>
      <QuotaBars agent="claude" live using={[]} compact />
      <At />
    </>,
  );
  await flush();
  const key = host.querySelector<HTMLButtonElement>("button[aria-label]")!;
  act(() => key.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true, button: 2 })));
  await vi.waitFor(() => expect(asked.filter((u) => u.includes("/v1/internal/usage?"))).toEqual(["/v1/internal/usage?days=7"]), { timeout: 5000 });
  act(() => key.dispatchEvent(new MouseEvent("contextmenu", { bubbles: true, cancelable: true })));
  expect(JSON.parse(host.querySelector("i")!.dataset.at!)).toEqual({});
});
