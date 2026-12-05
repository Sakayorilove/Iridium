// The other Iridium's name where a Link is made or allowed (offers.tsx useLinkName, docs/link.md
// "名字"): none typed, the hint stands for what it is called; a name the gate refuses says why
// under the box, and typing again takes that away.
import { act } from "react";
import { createRoot, type Root } from "react-dom/client";
import { afterEach, beforeEach, expect, test } from "vitest";
import { ApiError } from "../src/api/client";
import { t } from "../src/i18n";
import { useLinkName } from "../src/offers";
import { badName, nameError } from "../src/toast";

(globalThis as { IS_REACT_ACT_ENVIRONMENT?: boolean }).IS_REACT_ACT_ENVIRONMENT = true;

let host: HTMLDivElement;
let root: Root;
beforeEach(() => {
  host = document.createElement("div");
  document.body.append(host);
  root = createRoot(host);
});
afterEach(async () => {
  await act(async () => root.unmount());
  host.remove();
});

const taken = new ApiError(422, "gate: name taken", { code: "bad_name", nameError: "taken" });

test("a name refused by the gate: why, under the box; typed again, gone", async () => {
  let got: ReturnType<typeof useLinkName> | undefined;
  function Form() {
    got = useLinkName("east", "box");
    return (
      <>
        {got.input}
        {got.said}
      </>
    );
  }
  await act(async () => root.render(<Form />));
  const box = host.querySelector("input")!;
  expect(box.placeholder).toBe("east");
  expect(got!.name).toBe("");
  expect(got!.refused(new ApiError(500, "boom"))).toBe(false);
  await act(async () => void got!.refused(taken));
  expect(box.getAttribute("aria-invalid")).toBe("true");
  expect(host.querySelector('[role="alert"]')?.textContent).toBe(t("me.nameTaken"));
  await act(async () => {
    const set = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!;
    set.call(box, " Westside ");
    box.dispatchEvent(new Event("input", { bubbles: true }));
  });
  expect(got!.name).toBe("Westside");
  expect(box.getAttribute("aria-invalid")).toBeNull();
});

test("bad_name in this page's words; another error none", () => {
  expect(badName(taken)).toBe(t("me.nameTaken"));
  expect(badName(new ApiError(422, "x", { code: "bad_name", nameError: "invalid" }))).toBe(t("me.nameBad"));
  expect(badName(new ApiError(500, "boom"))).toBe("");
  expect(nameError(new ApiError(500, "boom"))).toBe("boom");
});
