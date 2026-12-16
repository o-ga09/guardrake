import { Suspense } from "react";
import { ChatRoute } from "@/screens/ChatRoute";

export default function Page() {
  return (
    <Suspense>
      <ChatRoute />
    </Suspense>
  );
}
