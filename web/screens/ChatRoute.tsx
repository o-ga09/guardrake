"use client";

import { useSearchParams } from "next/navigation";
import { AppShell } from "@/components/layout/AppShell";
import { Empty } from "@/components/ui/Feedback";
import { TextLink } from "@/components/ui/Text";
import { Chat } from "./Chat";

/** URL の ?id= のタスクを開く。 */
export function ChatRoute() {
  const id = useSearchParams().get("id");
  if (id) return <Chat key={id} taskId={id} />;
  return (
    <AppShell chat title="チャットセッション">
      <Empty>
        タスクが指定されていません。<TextLink href="/tasks">タスクと履歴を開く</TextLink>
      </Empty>
    </AppShell>
  );
}
