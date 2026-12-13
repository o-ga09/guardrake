"use client";

import type { UseQueryResult } from "@tanstack/react-query";
import type { ReactNode } from "react";
import { ErrorMessage, Loading } from "@/components/ui/Feedback";

/** 読み込み中と失敗を共通で扱う。取り直しに失敗しても、前の内容は残す。 */
export function QueryState<T>({ query, children }: { query: UseQueryResult<T>; children: (data: T) => ReactNode }) {
  return (
    <>
      {query.isError && (
        <ErrorMessage message={`読み込めませんでした。${query.error.message}`} onRetry={() => void query.refetch()} />
      )}
      {query.data !== undefined ? children(query.data) : query.isPending && <Loading />}
    </>
  );
}
