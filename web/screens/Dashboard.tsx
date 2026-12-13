"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { Card, StatCard } from "@/components/ui/Card";
import { DiffView } from "@/components/ui/DiffView";
import { Empty } from "@/components/ui/Feedback";
import { LogConsole } from "@/components/ui/LogConsole";
import { Grid, Row, Split, Stack } from "@/components/ui/layout";
import { IntegrationRow, KeyValue } from "@/components/ui/rows";
import { StatusBadge } from "@/components/ui/StatusBadge";
import { Tabs } from "@/components/ui/Tabs";
import { Code, Heading, Text, TextLink } from "@/components/ui/Text";
import { useDashboard, useIntegrations, useSession, useTask, useTasks } from "@/lib/api/hooks";
import type { Dashboard as DashboardData, Session, Task } from "@/lib/api/schemas";
import { duration, gigabytes, percent, sandboxLabels, statusLabels, taskHref, taskNumber } from "@/lib/format";
import { QueryState } from "./shared/QueryState";
import { TaskActions } from "./shared/TaskActions";

type Tab = "log" | "diff" | "env" | "tests";
const tabs: { id: Tab; label: string }[] = [
  { id: "log", label: "ログ" },
  { id: "diff", label: "差分レビュー" },
  { id: "env", label: "実行環境" },
  { id: "tests", label: "テスト結果" },
];

export function Dashboard() {
  const dashboard = useDashboard();
  const session = useSession();
  const task = useTask(dashboard.data?.activeTaskId);

  return (
    <AppShell title="エージェントサンドボックス コントロールセンター" description="go-linux と AWS で動くコーディングエージェントのダッシュボード">
      <QueryState query={dashboard}>
        {(data) => (
          <>
            <Stats data={data} task={task.data} model={session.data?.model} />
            <Split
              main={
                data.activeTaskId ? (
                  <QueryState query={task}>{(t) => <TaskDetail key={t.id} task={t} />}</QueryState>
                ) : (
                  <Card title="アクティブなタスク">
                    <Empty>
                      アクティブなタスクはありません。<TextLink href="/tasks/new">新規タスクを作成する</TextLink>
                    </Empty>
                  </Card>
                )
              }
              side={
                <>
                  {session.data && <Routing session={session.data} task={task.data} />}
                  <RecentTasks activeId={data.activeTaskId} />
                </>
              }
            />
          </>
        )}
      </QueryState>
    </AppShell>
  );
}

function Stats({ data, task, model }: { data: DashboardData; task?: Task; model?: string }) {
  const [first] = data.awaiting;
  return (
    <Grid kind="stats">
      <StatCard
        icon="box"
        tone="success"
        label="アクティブなサンドボックス"
        value={task ? sandboxLabels[task.status] : "なし"}
        caption={
          task
            ? `${task.sandbox.id} ・ メモリ ${gigabytes(task.sandbox.memoryMiB)} / ${gigabytes(task.sandbox.memoryLimitMiB)} GB`
            : undefined
        }
      />
      <StatCard
        icon="clock"
        tone="warning"
        label="保留中のアクション"
        value={`${data.awaiting.length} 件 承認待ち`}
        caption={first && `タスク ${taskNumber(first.id)}: ${first.repo}`}
      />
      <StatCard
        icon="check"
        label="成功率"
        value={percent(data.successRate)}
        caption={`${data.runs} 回実行 ・ ${data.failures} 回失敗 ・ 平均実行時間 ${duration(data.averageSeconds)}`}
      />
      <StatCard
        icon="dollar"
        label="LLM コスト(本日)"
        value={data.llmCostUsd === null ? "—" : `$${data.llmCostUsd.toFixed(2)}`}
        caption={data.llmCostUsd === null ? "まだ記録していません" : model}
      />
    </Grid>
  );
}

function TaskDetail({ task }: { task: Task }) {
  const [tab, setTab] = useState<Tab>("log");
  const router = useRouter();
  const diffs = task.diffs.map((d) => <DiffView key={d.file} {...d} />);

  return (
    <Card>
      <Row between>
        <Heading size="lg">
          タスク {taskNumber(task.id)}: {task.title}
        </Heading>
        <StatusBadge status={task.status} />
      </Row>
      <Stack gap={1}>
        <Text variant="sm" tone="muted">
          <Code>
            {task.repo}:{task.branch}
          </Code>
          {task.origin && ` ・ 起点: ${task.origin}`} ・ エージェント: {task.agent}
        </Text>
        <Text variant="sm" tone="muted">
          サンドボックス: <Code>goccy/go-linux</Code>(隔離、テスト中はネットワーク遮断)
        </Text>
        <Text variant="sm">
          <TextLink href={taskHref(task.id)}>チャットで開く</TextLink>
        </Text>
      </Stack>
      <Tabs label="タスクの詳細" items={tabs} value={tab} onChange={setTab}>
        {tab === "log" && (
          <>
            <LogConsole title="サンドボックス実行ログ" meta={task.sandbox.id} lines={task.logs} />
            {diffs}
            <TaskActions
              task={task}
              onRevise={() => router.push(taskHref(task.id))}
              reviseLabel="エージェントに再試行を依頼"
              discardLabel="サンドボックスを破棄して閉じる"
            />
          </>
        )}
        {tab === "diff" && (diffs.length > 0 ? diffs : <Empty>差分はまだありません。</Empty>)}
        {tab === "env" && (
          <KeyValue
            items={[
              { label: "サンドボックス", value: task.sandbox.id },
              { label: "状態", value: sandboxLabels[task.status] },
              { label: "メモリ上限", value: `${task.sandbox.memoryLimitMiB} MiB` },
              { label: "実行時間", value: duration(task.durationSeconds) },
              { label: "外部ネットワーク", value: "許可先のみ" },
            ]}
          />
        )}
        {tab === "tests" &&
          (task.tests.length > 0 ? (
            <KeyValue
              items={task.tests.map((t) => ({
                label: t.name,
                value: { passed: "成功", failed: "失敗", running: "実行中" }[t.result],
              }))}
            />
          ) : (
            <Empty>テスト結果はまだありません。</Empty>
          ))}
      </Tabs>
    </Card>
  );
}

function Routing({ session, task }: { session: Session; task?: Task }) {
  const github = useIntegrations().data?.find((i) => i.id === "github");
  const connected = github?.state === "connected" ? "接続中" : "未接続";
  return (
    <Card title="連携とルーティング">
      <IntegrationRow
        icon="branch"
        name="GitHub App"
        detail={task ? `${connected} ・ ${task.repo}${task.workBranch ? ` ・ ${task.workBranch}` : ""}` : connected}
      />
      <IntegrationRow icon="bell" name="Slack 連携" detail={session.slackChannel ? `接続中 ・ ${session.slackChannel}` : "未接続"} />
      <IntegrationRow icon="bot" name="LLM エンジン" detail={session.model} />
      <IntegrationRow icon="box" name="ホスト基盤" detail="AWS Lambda(ARM64)" />
      <IntegrationRow icon="shield" name="隔離" detail={`${session.sandboxImage}(CPU をエミュレーションして隔離)`} />
    </Card>
  );
}

function RecentTasks({ activeId }: { activeId: string | null }) {
  const tasks = useTasks({});
  return (
    <Card title="最近のタスク">
      <QueryState query={tasks}>
        {(list) =>
          list.items
            .filter((t) => t.id !== activeId)
            .slice(0, 4)
            .map((t) => (
              <Stack key={t.id} gap={1}>
                <Text variant="strong">
                  <TextLink href={taskHref(t.id)}>
                    {taskNumber(t.id)} {t.title}
                  </TextLink>
                </Text>
                <Text variant="sm" tone="muted">
                  {statusLabels[t.status].label}
                  {t.note && ` ・ ${t.note}`}
                </Text>
              </Stack>
            ))
        }
      </QueryState>
    </Card>
  );
}
