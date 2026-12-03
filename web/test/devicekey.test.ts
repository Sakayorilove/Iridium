// A device's cookie lasts minutes (docs/web.md "设备的钥匙"): a request that finds it over gets the
// next one by the device's key and goes again, unseen; only when that fails is it the login page.
import { afterEach, beforeEach, expect, test, vi } from "vitest";

const renewCookie = vi.fn<() => Promise<boolean>>();
vi.mock("../src/devicekey", () => ({ renewCookie: () => renewCookie() }));
vi.mock("../src/device/forget", () => ({ forget: async () => {} }));

let seen: string[] = [];
let expired = true;

beforeEach(() => {
  seen = [];
  expired = true;
  renewCookie.mockReset();
  vi.stubGlobal("fetch", async (url: string) => {
    seen.push(url);
    return new Response(JSON.stringify({ ok: true }), { status: expired ? 401 : 200, headers: { "content-type": "application/json" } });
  });
});
afterEach(() => vi.unstubAllGlobals());

test("an expired cookie is renewed by the key and the request goes again", async () => {
  const { request } = await import("../src/api/client");
  renewCookie.mockImplementation(async () => ((expired = false), true));
  const assign = vi.spyOn(window.location, "assign").mockImplementation(() => {});
  const r = await request("/v1/internal/me");
  expect(r.status).toBe(200);
  expect(seen).toEqual(["/v1/internal/me", "/v1/internal/me"]);
  expect(renewCookie).toHaveBeenCalledTimes(1);
  expect(assign).not.toHaveBeenCalled();
});

test("no key to renew with: the login page, the request not sent again", async () => {
  const { request } = await import("../src/api/client");
  renewCookie.mockResolvedValue(false);
  const assign = vi.spyOn(window.location, "assign").mockImplementation(() => {});
  const r = await request("/v1/internal/apps");
  expect(r.status).toBe(401);
  expect(seen).toEqual(["/v1/internal/apps"]);
  await vi.waitFor(() => expect(assign).toHaveBeenCalledWith(expect.stringContaining("/_ir/login?next=")));
});
