"use client";

import { useSyncExternalStore } from "react";

/** ブラウザに残す文字列の配列。タブと検索語のように、画面をまたいで持つ値に使う。 */
export function createListStore(key: string) {
  const listeners = new Set<() => void>();
  const empty: string[] = [];
  let cache: string[] | undefined;

  const read = (): string[] => {
    try {
      const value: unknown = JSON.parse(localStorage.getItem(key) ?? "[]");
      return Array.isArray(value) ? value.filter((v): v is string => typeof v === "string") : [];
    } catch {
      return [];
    }
  };
  const snapshot = () => (cache ??= read());
  const subscribe = (listener: () => void) => {
    listeners.add(listener);
    return () => void listeners.delete(listener);
  };
  const write = (items: string[]) => {
    cache = items;
    try {
      localStorage.setItem(key, JSON.stringify(items));
    } catch {
      // 保存できなくても、このタブの間は動く。
    }
    listeners.forEach((l) => l());
  };

  return {
    use: () => useSyncExternalStore(subscribe, snapshot, () => empty),
    add: (item: string) => {
      const items = snapshot();
      if (!items.includes(item)) write([...items, item]);
    },
    remove: (item: string) => write(snapshot().filter((i) => i !== item)),
  };
}

/** 開いているチャットセッション(タブ)。タスク ID の並び。 */
export const sessions = createListStore("guardrake.sessions");
