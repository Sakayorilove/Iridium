import { useSyncExternalStore } from "react";
import { keep, kept } from "../ui";

export const chatSizeLimits = {
  sender: { initial: 11.5, min: 8, max: 48 },
  body: { initial: 15, min: 10, max: 64 },
};

export type ChatSizeKind = keyof typeof chatSizeLimits;
const key = (kind: ChatSizeKind) => `chat-size-px:${kind}`;
const legacySizes = {
  sender: [11.5, 13, 14, 15, 16],
  body: [15, 16, 17, 18, 20],
};

function valid(kind: ChatSizeKind, value: number) {
  const { min, max } = chatSizeLimits[kind];
  return Number.isFinite(value) && value >= min && value <= max;
}

function read(kind: ChatSizeKind) {
  const value = Number(kept(key(kind)));
  if (valid(kind, value)) return value;
  const legacy = Number(kept(`chat-size:${kind}`));
  return legacySizes[kind][legacy] ?? chatSizeLimits[kind].initial;
}

let sizes = { sender: read("sender"), body: read("body") };
const listeners = new Set<() => void>();
const subscribe = (fn: () => void) => (listeners.add(fn), () => void listeners.delete(fn));
export const chatBodyLine = (size: number) => Math.round(size * 1.5);

export function applyChatSizes() {
  const root = document.documentElement;
  const { sender, body } = sizes;
  root.toggleAttribute("data-chat-sender-large", sender > chatSizeLimits.sender.initial);
  root.style.setProperty("--chat-name-size", `${sender}px`);
  root.style.setProperty("--chat-name-line", `${Math.round(sender * 1.4)}px`);
  root.style.setProperty("--chat-body-size", `${body}px`);
  root.style.setProperty("--chat-body-line", `${chatBodyLine(body)}px`);
}

export function setChatSize(kind: ChatSizeKind, value: number) {
  if (!valid(kind, value) || sizes[kind] === value) return;
  sizes = { ...sizes, [kind]: value };
  keep(key(kind), String(value));
  applyChatSizes();
  for (const fn of listeners) fn();
}

export const useChatSizes = () => useSyncExternalStore(subscribe, () => sizes);
export const useChatFace = () => useSyncExternalStore(subscribe, () => {
  const face = Math.round(sizes.sender * 28 / chatSizeLimits.sender.initial);
  return Math.max(20, Math.min(64, face));
});
export const chatLogoSize = (face: number) => Math.round(face * 0.57);
