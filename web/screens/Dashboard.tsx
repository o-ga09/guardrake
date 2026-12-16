"use client";

import { AppShell } from "@/components/layout/AppShell";
import { Card, StatCard } from "@/components/ui/Card";
import { Grid, Stack } from "@/components/ui/layout";
import { IntegrationRow } from "@/components/ui/rows";
import { Text, TextLink } from "@/components/ui/Text";
import { useDashboard, useIntegrations, useSession, useTask, useTasks } from "@/lib/api/hooks";
import type { Dashboard as DashboardData, Session, Task } from "@/lib/api/schemas";
import { duration, percent, statusLabels, taskHref, taskNumber } from "@/lib/format";
import { QueryState } from "./shared/QueryState";

export function Dashboard() {
  const dashboard = useDashboard();
  const session = useSession();
  const task = useTask(dashboard.data?.activeTaskId);
  const activeId = dashboard.data?.activeTaskId;

  return (
    <AppShell
      title="エージェントサンドボックス コントロールセンター"
      description="コーディングエージェントの状況を確認します"
      breadcrumb={activeId ? `アクティブなタスク ${taskNumber(activeId)}` : undefined}
    >
      <QueryState query={dashboard}>
        {(data) => (
          <>
            <Stats data={data} model={session.data?.model} />
            {session.data && <Routing session={session.data} task={task.data} />}
            <RecentTasks activeId={data.activeTaskId} />
          </>
        )}
      </QueryState>
    </AppShell>
  );
}

function Stats({ data, model }: { data: DashboardData; model?: string }) {
  const [first] = data.awaiting;
  return (
    <Grid kind="stats">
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
