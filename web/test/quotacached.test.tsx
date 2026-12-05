// A quota window kept from an earlier read (QuotaWindow.cached: Claude's last read lacked it): under
// its bar, after its reset time, when that read was ("12:40 读取"); its reset time passed, 已重置.
// The same in Iridium's quota (AccountsQuota) and in the bars' label. A window the last read had
// says its reset time alone.
import { QueryClientProvider } from "@tanstack/react-query";
import { act, type ReactNode } from "react";
import { createRoot } from "react-dom/client";
import { afterEach, beforeEach, expect, test } from "vitest";
import { queryClient } from "../src/api/client";
import type { Quota, QuotaWindow } from "../src/api/types.gen";
import { AccountsQuota, QuotaBars, windowNote } from "../src/chat/meters";
import { LOCAL_ME } from "../src/data";
import { setLang, t } from "../src/i18n";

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

const HOUR = 3_600_000;
const now = Date.now();
const readAt = new Date(now - HOUR);
readAt.setSeconds(0, 0);
const clock = (d: Date) => `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
const fresh: QuotaWindow = { group: "weekly", percent: 61, resetsAt: now + 48 * HOUR, at: now };
const kept: QuotaWindow = { group: "weekly", model: "Fable", percent: 40, resetsAt: now + 48 * HOUR, at: readAt.getTime(), cached: true };
const reset: QuotaWindow = { group: "session", percent: 0, resetsAt: now - HOUR / 2, at: now - 2 * HOUR, cached: true };
const quota: Quota = { agents: [{ agent: "claude", account: "a@example.com", plan: "Claude Max", planType: "max", windows: [reset, fresh, kept], at: now, live: true }] };

beforeEach(() => {
  setLang("zh");
  queryClient.clear();
  queryClient.setQueryData(["me"], LOCAL_ME);
  queryClient.setQueryData(["quota"], quota);
});
afterEach(() => {
  for (const r of roots.splice(0)) act(() => r.unmount());
  document.body.innerHTML = "";
});

test("under the bar: a kept window's read time, a passed one's 已重置, a fresh one's reset time alone", () => {
  expect(windowNote(kept, "zh", now)).toContain(` · ${clock(readAt)} 读取`);
  expect(windowNote(reset, "zh", now)).toBe(t("quota.wasReset"));
  expect(windowNote(fresh, "zh", now)).not.toContain("读取");
  expect(windowNote(fresh, "zh", now)).toMatch(/重置$/);
});

test("Iridium's quota and the bars say it", () => {
  const host = draw(<AccountsQuota />);
  const items = [...host.querySelectorAll("li")].map((li) => li.textContent ?? "");
  expect(items).toHaveLength(3);
  expect(items[0]).toContain("已重置");
  expect(items[0]).toContain("0%");
  expect(items[1]).not.toContain("读取");
  expect(items[2]).toContain(`${clock(readAt)} 读取`);

  const bars = draw(<QuotaBars agent="claude" live using={[]} />);
  const label = bars.querySelector("button[aria-label]")!.getAttribute("aria-label")!;
  expect(label).toContain(`40% (`);
  expect(label).toContain(`${clock(readAt)} 读取`);
});
