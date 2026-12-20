"use client";

import { useRef } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { ButtonLink } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { ChatMessage, Prose } from "@/components/ui/ChatMessage";
import { Composer, type ComposerHandle } from "@/components/ui/Composer";
import { DiffView } from "@/components/ui/DiffView";
import { Empty, ErrorMessage, WarningMessage } from "@/components/ui/Feedback";
import { ProgressList } from "@/components/ui/ProgressList";
import { Thinking } from "@/components/ui/Thinking";
import { Row, Stack } from "@/components/ui/layout";
import { List, Text } from "@/components/ui/Text";
import { useSendMessage, useSession, useTask } from "@/lib/api/hooks";
import type { Session, Task } from "@/lib/api/schemas";
import { clock } from "@/lib/format";
import { QueryState } from "./shared/QueryState";
import { TaskActions } from "./shared/TaskActions";
import { useTimezone } from "./shared/useTimezone";

export function Chat({ taskId }: { taskId: string }) {
  const task = useTask(taskId);
  const session = useSession();
  const send = useSendMessage(taskId);
  const input = useRef<ComposerHandle>(null);
  const data = task.data;
  // 実行中にメッセージを送れるかは未定義なので、承認待ち・失敗・期限切れのときだけ受け付ける。
  const accepting = data?.status === "awaiting_approval" || data?.status === "failed" || data?.status === "expired";

  return (
    <AppShell
      chat={taskId}
      title="チャット"
      footer={
        <Stack gap={2}>
          {send.error && <ErrorMessage message={`送信できませんでした。${send.error.message}`} />}
          <Composer
            ref={input}
            disabled={!accepting || send.isPending}
            onSend={(message) => send.mutateAsync(message)}
            chips={data ? [{ icon: "branch", label: data.branch }, { label: data.agent }] : []}
          />
        </Stack>
      }
    >
      <QueryState query={task}>
        {(t) => <Conversation task={t} session={session.data} onRevise={() => input.current?.focus()} />}
      </QueryState>
    </AppShell>
  );
}

function Conversation({ task, session, onRevise }: { task: Task; session?: Session; onRevise: () => void }) {
  const timezone = useTimezone();
  const time = (iso: string) => clock(iso, timezone);
  const active = task.status === "queued" || task.status === "running" || task.status === "testing";
  const reviewable =
    task.status === "awaiting_approval" || task.status === "approved" || (task.status === "completed" && task.diffs.length > 0);

  return (
    <Stack gap={4}>
      <ChatMessage role="user" time={time(task.requestedAt)}>
        <Prose>{task.prompt}</Prose>
      </ChatMessage>
      {task.messages.map((m) => (
        <ChatMessage key={m.at} role="user" time={time(m.at)}>
          <Prose>{m.text}</Prose>
        </ChatMessage>
      ))}

      {active && (
        <ChatMessage role="agent">
          <Thinking />
        </ChatMessage>
      )}

      {(task.steps.length > 0 || task.blockedHosts.length > 0) && (
      <ChatMessage role="agent">
        {task.steps.length > 0 && <ProgressList steps={task.steps} />}
        {task.blockedHosts.length > 0 && (
          <WarningMessage
            message={`外部ネットワークへの接続を遮断しました: ${task.blockedHosts.join("、")}。必要な場合はセキュリティガード画面で許可し、修正を依頼してください。`}
            action={
              <ButtonLink href="/security" small>
                セキュリティガードを開く
              </ButtonLink>
            }
          />
        )}
      </ChatMessage>
      )}

      {reviewable && (
        <ChatMessage role="agent" time={time(task.approval?.at ?? task.updatedAt)}>
          <Text block>作業が完了しました。</Text>
          {task.changes.length > 0 && (
            <Stack gap={1}>
              <Text variant="strong">変更点:</Text>
              <Prose>{task.changes.join("\n")}</Prose>
            </Stack>
          )}
          {task.notice && <ErrorMessage message={task.notice} />}
          <Text block>修正の git diff は以下の通りです。内容を確認して GitHub に Pull Request を作成しますか?</Text>
          {task.diffs.map((d) => (
            <DiffView key={d.file} {...d} />
          ))}
          <TaskActions task={task} onRevise={onRevise} />
        </ChatMessage>
      )}

      {task.status === "failed" && (
        <ChatMessage role="agent" time={time(task.updatedAt)}>
          <Text block>タスクが失敗したため、Pull Request は作成していません。</Text>
          {task.failure && (
            <Stack gap={2}>
              {task.failure.tests.length > 0 && (
                <>
                  <Text variant="strong">失敗したテスト:</Text>
                  <List items={task.failure.tests} />
                </>
              )}
              <Text block>原因: {task.failure.cause}</Text>
            </Stack>
          )}
          <Text block>再試行しますか?</Text>
          <TaskActions task={task} onRevise={onRevise} />
        </ChatMessage>
      )}

      {task.status === "completed" && !task.pullRequest && task.diffs.length === 0 && (
        <ChatMessage role="agent" time={time(task.updatedAt)}>
          <Prose>{task.changes.length > 0 ? task.changes.join("\n") : "完了しました。"}</Prose>
        </ChatMessage>
      )}

      {task.status === "completed" && task.pullRequest && (
        <ChatMessage role="agent" time={time(task.updatedAt)}>
          <Card title={`PR #${task.pullRequest.number}`}>
            <Text>{task.pullRequest.title}</Text>
          </Card>
          <Text block>
            Pull Request を作成し、サンドボックスを破棄しました。
            {task.slackNotify && session?.slackChannel && `Slack の ${session.slackChannel} のスレッドに通知しました。`}
          </Text>
          <Row>
            <ButtonLink href={task.pullRequest.url} external icon="link">
              GitHub で PR を開く
            </ButtonLink>
            <ButtonLink href="/chat" icon="plus">
              新しいチャットを始める
            </ButtonLink>
          </Row>
        </ChatMessage>
      )}

      {task.status === "expired" && (
        <ChatMessage role="agent" time={time(task.updatedAt)}>
          <Text block>保持期限を過ぎたため、承認の受付を終了しました。再試行しますか?</Text>
          <TaskActions task={task} onRevise={onRevise} />
        </ChatMessage>
      )}

      {task.status === "discarded" && <Empty>このタスクは破棄しました。</Empty>}
    </Stack>
  );
}
