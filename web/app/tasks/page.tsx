import { Suspense } from "react";
import { History } from "@/screens/History";

export default function Page() {
  return (
    <Suspense>
      <History />
    </Suspense>
  );
}
