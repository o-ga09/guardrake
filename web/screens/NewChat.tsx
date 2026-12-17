"use client";

import { useRouter } from "next/navigation";
import { AppShell } from "@/components/layout/AppShell";
import { ErrorMessage } from "@/components/ui/Feedback";
import { Center } from "@/components/ui/layout";
import { NewChatComposer, type NewChatValues } from "@/components/ui/NewChatComposer";
import { Text } from "@/components/ui/Text";
import { useCreateTask, useSandbox, useSession } from "@/lib/api/hooks";
import { taskHref } from "@/lib/format";
import { QueryState } from "./shared/QueryState";

export function NewChat() {
  const session = useSession();
  const create = useCreateTask();
  const sandbox = useSandbox();
  const router = useRouter();

  const send = (values: NewChatValues) =>
    create.mutate(
      {
        repo: values.repo,
        branch: values.branch,
        prompt: values.prompt,
        // 最初の発言の頭をタイトルにする。
        title: values.prompt.trim().slice(0, 100),
        origin: "",
        run_tests: true,
        slack_notify: !!session.data?.slackChannel,
        timeout_minutes: sandbox.data?.settings.timeoutMinutes,
        permission: values.permission,
      },
      { onSuccess: (id) => router.push(taskHref(id)) },
    );

  return (
    <AppShell chat="new" title="チャット">
      <QueryState query={session}>
        {(data) => (
          <Center title="何を依頼しますか?" description="開発・修正・調査をエージェントに任せます。Pull Request は承認後に作成されます。">
            <NewChatComposer repositories={data.repositories} model={data.model} pending={create.isPending || create.isSuccess} onSend={send} />
            {create.error && <ErrorMessage message={`チャットを始められませんでした。${create.error.message}`} />}
            <Text variant="caption" tone="muted" block>
              Enter で改行 ・ ⌘ + Enter で送信
            </Text>
          </Center>
        )}
      </QueryState>
    </AppShell>
  );
}
