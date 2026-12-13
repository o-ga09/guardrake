"use client";

import { useEffect, useState, type ReactNode } from "react";
import { signIn } from "@/lib/auth";
import { authEnabled } from "@/lib/config";
import { ErrorMessage, Loading } from "../ui/Feedback";

/** サインインするまで、画面を描かず API も呼ばない。 */
export function AuthGate({ children }: { children: ReactNode }) {
  const [ready, setReady] = useState(!authEnabled);
  const [error, setError] = useState<string>();

  useEffect(() => {
    if (!authEnabled) return;
    signIn().then(setReady, (e: Error) => setError(e.message));
  }, []);

  if (error) {
    return <ErrorMessage message={`サインインできませんでした。${error}`} onRetry={() => location.assign("/")} />;
  }
  return ready ? children : <Loading />;
}
