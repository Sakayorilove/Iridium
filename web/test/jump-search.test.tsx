// The search opens empty (kumo, 2026-12-06): nothing drawn, nothing asked till something is
// typed; then the conversations by name and the messages by their words (POST internal/recall,
// all), the one asked before let go, a hit pressed opening its conversation at it.
import { QueryClientProvider } from "@tanstack/react-query";
import { act } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, describe, expect, test, vi } from "vitest";
import { api, queryClient } from "../src/api/client";
import type { RecallHit, Session } from "../src/api/types.gen";
import { takeSeek } from "../src/chat/channel/seek";
import { LOCAL_ME } from "../src/data";
import { t } from "../src/i18n";
import { Jump, Marked, PAGE, useSaid } from "../src/jump";
import { setCarried } from "../src/store";
import { buildTree } from "../src/tree";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

const ses = (id: string, title: string) => ({ id, title, cwd: "/work", updatedAt: 100, agent: "claude", status: "idle", hosted: false, live: false, workspace: 1, channel: true }) as Session;
const hit = (channel: string, seq: number, head: string, key: number): RecallHit => ({ kind: "message", channel, seq, who: "claude", at: 50, head, key, get: "" });
const wait = (ms: number) => act(async () => void (await new Promise((r) => setTimeout(r, ms))));
/** The typing rested, the server asked, its answer drawn. */
const asked = async () => (await wait(200), await wait(30));

describe("Jump: empty till typed, the words said found", () => {
  let host: HTMLDivElement;
  let root: ReturnType<typeof createRoot>;
  let close: ReturnType<typeof vi.fn<() => void>>;
  const many = Array.from({ length: 300 }, (_, i) => ses(`c${i}`, `channel ${i}`));

  beforeEach(async () => {
    queryClient.clear();
    queryClient.setQueryData(["me"], LOCAL_ME);
    vi.spyOn(api, "apps").mockResolvedValue({ apps: [], logins: [], invites: [] });
    vi.spyOn(api, "searchExternal").mockResolvedValue([]);
    setCarried("list", many);
    close = vi.fn<() => void>();
    host = document.createElement("div");
    document.body.append(host);
    root = createRoot(host);
    const tree = buildTree(many, [{ id: 1, name: "ir", path: "/work" }], "未归类", 0);
    await act(async () =>
      root.render(
        <QueryClientProvider client={queryClient}>
          <Jump close={close} tree={tree} open={null} chatCode={() => {}} />
        </QueryClientProvider>,
      ),
    );
  });
  afterEach(async () => {
    await act(async () => root.unmount());
    host.remove();
    vi.restoreAllMocks();
  });

  const type = (text: string) =>
    act(async () => {
      const input = host.querySelector<HTMLInputElement>("input")!;
      Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(input, text);
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
  const options = () => [...host.querySelectorAll('[role="option"]')].map((o) => o.id);

  test("opened: nothing under the box, nothing asked; typed: the rows; emptied: none again", async () => {
    const recall = vi.spyOn(api, "recall").mockResolvedValue([]);
    expect(options()).toEqual([]);
    expect(host.querySelector("#jump-list")!.textContent).toBe("");
    await wait(300);
    expect(recall).not.toHaveBeenCalled();
    expect(api.searchExternal).not.toHaveBeenCalled();

    await type("channel 29");
    // The names at once, before the server is asked.
    expect(options()[0]).toBe("jump-c29");
    expect(options().length).toBe(11); // c29, c290…c299
    expect(recall).not.toHaveBeenCalled();
    await asked();
    expect(recall).toHaveBeenCalledTimes(1);
    expect(recall.mock.calls[0]!.slice(0, 3)).toEqual(["channel 29", PAGE, 0]);

    await type("");
    await wait(250); // those gone fade where they stood, then go
    expect(options()).toEqual([]);
    expect(host.querySelector("#jump-list")!.textContent).toBe("");
  });

  test("the messages found: their conversations' rows, the words marked; pressed, opened at it", async () => {
    vi.spyOn(api, "recall").mockResolvedValue([hit("c7", 12, "looking at the passkey store first", 900), hit("c8", 3, "deploy the passkey gate", 800)]);
    await type("passkey");
    expect(host.textContent).not.toContain(t("jump.none")); // not while it is still asked
    await asked();
    expect(options()).toEqual(["jump-m-c7-12", "jump-m-c8-3"]);
    const row = host.querySelector<HTMLElement>("#jump-m-c7-12")!;
    expect(row.textContent).toContain("channel 7");
    expect(row.textContent).toContain("claude: looking at the passkey store first");
    expect(row.querySelector("b")!.textContent).toBe("passkey");
    await act(async () => row.click());
    expect(close).toHaveBeenCalledTimes(1);
    expect(takeSeek("c7")).toBe(12);
    expect(location.hash).toBe("#/s/c7");
  });

  test("the one asked before let go as the typing goes on; nothing found said once answered", async () => {
    const signals: AbortSignal[] = [];
    vi.spyOn(api, "recall").mockImplementation((q, _n, _b, signal) => {
      signals.push(signal!);
      return q === "slow" ? new Promise(() => {}) : Promise.resolve([]);
    });
    await type("slow");
    await asked();
    await type("zzz");
    await asked();
    expect(signals.length).toBe(2);
    expect(signals[0]!.aborted).toBe(true);
    expect(options()).toEqual([]);
    expect(host.textContent).toContain(t("jump.none"));
  });

  test("the last hits stand till the next are in; not those of before the box was emptied", async () => {
    vi.spyOn(api, "recall").mockImplementation((q) => (q === "passkey" || q === "passkeys" ? (q === "passkey" ? Promise.resolve([hit("c7", 12, "the passkey", 900)]) : new Promise(() => {})) : new Promise(() => {})));
    await type("passkey");
    await asked();
    expect(options()).toEqual(["jump-m-c7-12"]);
    await type("passkeys");
    await asked();
    expect(options()).toEqual(["jump-m-c7-12"]); // standing, not emptied first
    await type("");
    await wait(250);
    await type("other");
    await asked();
    expect(options()).toEqual([]);
  });

  test("paged: the next asked before the last key, till a page short", async () => {
    const first = Array.from({ length: PAGE }, (_, i) => hit("c1", i + 1, `words ${i}`, 1000 - i));
    const recall = vi.spyOn(api, "recall").mockImplementation(async (_q, _n, before) => (before ? [hit("c2", 1, "older", 5)] : first));
    let got: ReturnType<typeof useSaid> | undefined;
    function Probe() {
      got = useSaid("words");
      return null;
    }
    const h = document.createElement("div");
    const r = createRoot(h);
    await act(async () => r.render(<QueryClientProvider client={queryClient}><Probe /></QueryClientProvider>));
    await wait(30);
    expect([got!.hits.length, got!.end]).toEqual([PAGE, false]);
    await act(async () => got!.next());
    await wait(30);
    expect(recall.mock.calls.at(-1)!.slice(0, 3)).toEqual(["words", PAGE, 1000 - PAGE + 1]);
    expect([got!.hits.length, got!.hits.at(-1)!.head, got!.end]).toEqual([PAGE + 1, "older", true]);
    await act(async () => r.unmount());
  });

  test("marked: each word found, a run of CJK whole", () => {
    const host = document.createElement("div");
    const r = createRoot(host);
    act(() => r.render(<Marked text="改了上下文 and Store.go" q="上下文 store" />));
    expect([...host.querySelectorAll("b")].map((b) => b.textContent)).toEqual(["上下文", "Store"]);
    act(() => r.unmount());
  });
});
