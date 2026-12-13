"use client";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { useState, type ReactNode } from "react";
import { AuthGate } from "@/components/layout/AuthGate";

export function Providers({ children }: { children: ReactNode }) {
  const [client] = useState(
    () => new QueryClient({ defaultOptions: { queries: { staleTime: 5_000, retry: 1 } } }),
  );
  return (
    <AuthGate>
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    </AuthGate>
  );
}
