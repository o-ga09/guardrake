"use client";

import { useSyncExternalStore } from "react";

// ヘッダーの検索語。チャット履歴の絞り込みに使うので、画面を移っても残す。
let query = "";
const listeners = new Set<() => void>();

export const setSearch = (value: string) => {
  query = value;
  listeners.forEach((l) => l());
};

export const useSearch = () =>
  useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => void listeners.delete(listener);
    },
    () => query,
    () => "",
  );

export const matches = (q: string, ...fields: string[]) => {
  const needle = q.trim().toLowerCase();
  return needle === "" || fields.some((f) => f.toLowerCase().includes(needle));
};
