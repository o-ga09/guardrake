"use client";

import { useState } from "react";
import { LoginView } from "@/components/layout/LoginView";
import { startSignIn } from "@/lib/auth";

export function Login() {
  const [pending, setPending] = useState(false);
  const [error, setError] = useState<string>();

  const signIn = () => {
    setPending(true);
    setError(undefined);
    startSignIn().catch((e: Error) => {
      setError(e.message);
      setPending(false);
    });
  };

  return <LoginView onSignIn={signIn} pending={pending} error={error} />;
}
