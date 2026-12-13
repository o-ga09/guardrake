"use client";

import { useEffect, useState, type ReactNode } from "react";
import { signIn } from "@/lib/auth";
import { authEnabled } from "@/lib/config";
import { ErrorMessage, Loading } from "../ui/Feedback";

// 開発ではモックの API を起動する。本番はサインインする。
async function prepare() {
  if (process.env.NODE_ENV !== "development") return signIn();
  // この読み込みは、本番のビルドから取り除かれる。msw/browser はサーバー側の描画用の
  // ビルドでは解決できないので、ブラウザ用だけに含める。
  if (typeof window !== "undefined") {
    const { startMocks } = await import("@/lib/mock/browser");
    await startMocks();
  }
  return true;
}

/** 準備ができるまで、画面を描かず API も呼ばない。 */
export function AuthGate({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(false);
  const [error, setError] = useState<string>();

  useEffect(() => {
    prepare().then(setReady, (e: Error) => setError(e.message));
  }, []);

  if (error) {
    return <ErrorMessage message={`${authEnabled ? "サインインできませんでした" : "モックを起動できませんでした"}。${error}`} onRetry={() => location.assign("/")} />;
  }
  return ready ? children : <Loading />;
}
