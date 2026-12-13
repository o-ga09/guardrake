"use client";

import { useRef } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { ButtonLink } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { ChatMessage, Prose } from "@/components/ui/ChatMessage";
import { Composer, type ComposerHandle } from "@/components/ui/Composer";
import { DiffView } from "@/components/ui/DiffView";
import { Empty, ErrorMessage } from "@/components/ui/Feedback";
import { LogConsole } from "@/components/ui/LogConsole";
import { Row, Stack } from "@/components/ui/layout";
import { FileChangeRow, IntegrationRow, KeyValue } from "@/components/ui/rows";
import { Badge, StatusBadge } from "@/components/ui/StatusBadge";
import { Code, List, Text } from "@/components/ui/Text";
import { useIntegrations, useSendMessage, useSession, useTask } from "@/lib/api/hooks";
import type { Session, Task } from "@/lib/api/schemas";
import { clock, duration, gigabytes, sandboxLabels, statusLabels, taskNumber } from "@/lib/format";
import { QueryState } from "./shared/QueryState";
import { TaskActions } from "./shared/TaskActions";
import { useTimezone } from "./shared/useTimezone";

export function Chat({ taskId }: { taskId: string }) {
  const task = useTask(taskId);
  const session = useSession();
  const send = useSendMessage(taskId);
  const input = useRef<ComposerHandle>(null);
  const data = task.data;
  // 実行中にメッセージを送れるかは未定義なので、承認待ちと失敗のときだけ受け付ける。
  const accepting = data?.status === "awaiting_approval" || data?.status === "failed";

  return (
    <AppShell
      chat
      title={`チャットセッション ${taskNumber(taskId)}`}
      description={data && `${data.repo}:${data.branch}`}
      aside={data && <Context task={data} session={session.data} />}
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
      <Row>
        <Code>
          {task.repo}:{task.branch}
        </Code>
        <Text variant="sm" tone="muted">
          <Code>goccy/go-linux</Code>(隔離)
        </Text>
        <Text variant="sm" tone="muted">
          {task.agent}
        </Text>
        <StatusBadge status={task.status} />
      </Row>

      <ChatMessage role="user" time={time(task.requestedAt)}>
        <Prose>{task.prompt}</Prose>
      </ChatMessage>
      {task.messages.map((m) => (
        <ChatMessage key={m.at} role="user" time={time(m.at)}>
          <Prose>{m.text}</Prose>
        </ChatMessage>
      ))}

      <ChatMessage role="agent">
        <Text block>
          了解しました。隔離サンドボックスで <Code>{task.repo}</Code> を検証します。
        </Text>
        {task.plan.length > 0 && (
          <Stack gap={1}>
            <Text variant="strong">計画:</Text>
            <List ordered items={task.plan} />
          </Stack>
        )}
        <LogConsole
          title="サンドボックス実行ログ"
          meta={`${task.sandbox.id} ・ 隔離(外部ネットワークなし、AWS 認証情報なし)`}
          lines={task.logs}
          failed={task.status === "failed"}
          status={
            active
              ? `状態: ${statusLabels[task.status].label}`
              : task.status === "failed"
                ? "状態: 失敗(Pull Request は作成していません)"
                : "状態: 実行完了"
          }
        />
      </ChatMessage>

      {reviewable && (
        <ChatMessage role="agent" time={time(task.approval?.at ?? task.updatedAt)}>
          <Text block>修正とテストが完了し、隔離サンドボックス環境でテストが成功しました。</Text>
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
          <Text block>テストが失敗したため、Pull Request は作成していません。</Text>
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
            <ButtonLink href="/tasks/new" icon="plus">
              新しい依頼を作成
            </ButtonLink>
          </Row>
        </ChatMessage>
      )}

      {task.status === "discarded" && <Empty>このタスクは破棄しました。</Empty>}
    </Stack>
  );
}

const results = { passed: { label: "成功", tone: "success" }, failed: { label: "失敗", tone: "danger" }, running: { label: "実行中", tone: "info" } } as const;

function Context({ task, session }: { task: Task; session?: Session }) {
  const { sandbox } = task;
  const github = useIntegrations().data?.find((i) => i.id === "github");
  const slack = session?.slackChannel;
  return (
    <>
      <Card title="サンドボックスの状態">
        <Row between>
          <Code>{sandbox.id}</Code>
          <Badge tone={statusLabels[task.status].tone} dot>
            {sandboxLabels[task.status]}
          </Badge>
        </Row>
        <KeyValue
          items={[
            { label: "CPU", value: sandbox.cpuPercent === null ? "—" : `${sandbox.cpuPercent}%` },
            {
              label: "メモリ",
              value: sandbox.memoryMiB === null ? "—" : `${gigabytes(sandbox.memoryMiB)} / ${gigabytes(sandbox.memoryLimitMiB)} GB`,
            },
            { label: "実行時間", value: duration(task.durationSeconds) },
          ]}
        />
      </Card>
      <Card title="対象と連携先">
        <IntegrationRow
          icon="branch"
          label={`GitHub ・ ${github?.state === "connected" ? "接続中" : "未接続"}`}
          name={task.repo}
          detail={task.pullRequest ? `PR #${task.pullRequest.number}` : task.workBranch ? `branch: ${task.workBranch}` : undefined}
        />
        <IntegrationRow
          icon="bell"
          label={`Slack 通知 ・ ${slack ? "接続中" : "未接続"}`}
          name={slack || "—"}
          detail={task.slackNotify && slack ? "スレッド: 有効" : "通知しない"}
        />
        <IntegrationRow icon="box" label="AWS ホスト ・ 稼働中" name="Lambda ARM64" detail="厳密な隔離" />
      </Card>
      <Card title="変更ファイル">
        {task.files.length > 0 ? (
          task.files.map((f) => <FileChangeRow key={f.path} {...f} />)
        ) : (
          <Empty>変更ファイルはありません。</Empty>
        )}
      </Card>
      <Card title="テスト結果">
        {task.tests.length > 0 ? (
          task.tests.map((t) => (
            <Row key={t.name} between>
              <Code>{t.name}</Code>
              <Badge tone={results[t.result].tone}>{results[t.result].label}</Badge>
            </Row>
          ))
        ) : (
          <Empty>テスト結果はまだありません。</Empty>
        )}
      </Card>
    </>
  );
}
