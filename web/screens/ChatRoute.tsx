"use client";

import { useSearchParams } from "next/navigation";
import { AppShell } from "@/components/layout/AppShell";
import { Empty } from "@/components/ui/Feedback";
import { TextLink } from "@/components/ui/Text";
import { Chat } from "./Chat";

/** URL の ?id= のチャットを開く。 */
export function ChatRoute() {
  const id = useSearchParams().get("id");
  if (id) return <Chat key={id} taskId={id} />;
  return (
    <AppShell chat="new" title="チャットセッション">
      <Empty>
        チャットが指定されていません。<TextLink href="/chat">新しいチャットを開く</TextLink>
      </Empty>
    </AppShell>
  );
}
