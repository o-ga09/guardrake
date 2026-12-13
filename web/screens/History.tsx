"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { usePathname, useRouter, useSearchParams } from "next/navigation";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { AppShell } from "@/components/layout/AppShell";
import { Button, ButtonLink } from "@/components/ui/Button";
import { StatCard } from "@/components/ui/Card";
import { Empty } from "@/components/ui/Feedback";
import { Form, Select, TextField } from "@/components/ui/Field";
import { Grid, Row, Stack } from "@/components/ui/layout";
import { StatusBadge } from "@/components/ui/StatusBadge";
import { Table } from "@/components/ui/Table";
import { Tabs } from "@/components/ui/Tabs";
import { Code, Text, TextLink } from "@/components/ui/Text";
import { useSession, useTasks } from "@/lib/api/hooks";
import { taskStatusSchema, type TaskList } from "@/lib/api/schemas";
import { dateTime, duration, percent, taskHref, taskNumber } from "@/lib/format";
import { QueryState } from "./shared/QueryState";
import { useTimezone } from "./shared/useTimezone";

const tabs = [
  { id: "all", label: "すべて" },
  { id: "awaiting_approval", label: "承認待ち" },
  { id: "running", label: "稼働中" },
  { id: "completed", label: "完了" },
  { id: "failed", label: "失敗" },
];

const searchSchema = z.object({ q: z.string().max(100, "100 文字以内で入力してください") });

export function History() {
  const router = useRouter();
  const pathname = usePathname();
  const params = useSearchParams();
  const status = taskStatusSchema.safeParse(params.get("status")).data;
  const q = params.get("q") ?? "";
  const repo = params.get("repo") ?? "";
  const page = Number(params.get("page")) || 1;
  const tasks = useTasks({ status, q, repo, page });
  const session = useSession();

  // 絞り込みは URL に持つ。条件を変えたら 1 ページ目に戻す。
  const navigate = (changes: Record<string, string>) => {
    const next = new URLSearchParams(params);
    next.delete("page");
    for (const [key, value] of Object.entries(changes)) {
      if (value) next.set(key, value);
      else next.delete(key);
    }
    router.replace(`${pathname}?${next}`);
  };

  const { register, handleSubmit, formState } = useForm({
    resolver: zodResolver(searchSchema),
    values: { q },
  });

  return (
    <AppShell title="タスクと履歴" description="エージェントが実行したタスクと、その結果を一覧で確認します。" breadcrumb="タスクと履歴">
      <Row>
        <ButtonLink href="/tasks/new" variant="primary" icon="plus">
          新規コーディングタスク
        </ButtonLink>
      </Row>
      {tasks.data && (
        <Grid kind="stats">
          <StatCard icon="clock" tone="warning" label="承認待ち" value={`${tasks.data.stats.awaiting} 件`} />
          <StatCard icon="check" tone="success" label="成功率" value={percent(tasks.data.stats.successRate)} />
          <StatCard icon="refresh" label="平均実行時間" value={duration(tasks.data.stats.averageSeconds)} />
        </Grid>
      )}
      <Tabs
        label="状態で絞り込み"
        items={tabs}
        value={status ?? "all"}
        onChange={(id) => navigate({ status: id === "all" ? "" : id })}
      >
        <Row bottom>
          <Form onSubmit={handleSubmit((values) => navigate({ q: values.q.trim() }))}>
            <Row bottom>
              <TextField label="タスク検索" type="search" error={formState.errors.q?.message} {...register("q")} />
              <Button type="submit" icon="search">
                検索する
              </Button>
            </Row>
          </Form>
          <Select
            label="リポジトリで絞り込み"
            value={repo}
            onChange={(e) => navigate({ repo: e.target.value })}
            options={[
              { value: "", label: "すべてのリポジトリ" },
              ...(session.data?.repositories ?? []).map((r) => ({ value: r.name, label: r.name })),
            ]}
          />
        </Row>
        <QueryState query={tasks}>
          {(list) => <Results list={list} onPage={(next) => navigate({ page: String(next) })} />}
        </QueryState>
      </Tabs>
    </AppShell>
  );
}

function Results({ list, onPage }: { list: TaskList; onPage: (page: number) => void }) {
  const timezone = useTimezone();
  if (list.total === 0) return <Empty>該当するタスクはありません。</Empty>;
  const first = (list.page - 1) * list.perPage + 1;
  const last = first + list.items.length - 1;

  return (
    <Stack gap={3}>
      <Table
        label="タスクの一覧"
        columns={["タスク", "リポジトリ", "状態", "エージェント", "実行時間", "更新"]}
        rows={list.items.map((t) => ({
          id: t.id,
          cells: [
            <Stack key="title" gap={1}>
              <TextLink href={taskHref(t.id)}>
                {taskNumber(t.id)} {t.title}
              </TextLink>
              {t.note && (
                <Text variant="sm" tone="muted">
                  {t.note}
                </Text>
              )}
            </Stack>,
            <Code key="repo">{t.repo.split("/")[1] ?? t.repo}</Code>,
            <StatusBadge key="status" status={t.status} />,
            t.agent,
            <Code key="duration">{duration(t.durationSeconds)}</Code>,
            dateTime(t.updatedAt, new Date(), timezone),
          ],
        }))}
      />
      <Row>
        <Text variant="sm" tone="muted">
          {first}–{last} 件 / 全 {list.total} 件
        </Text>
        <Button small disabled={list.page === 1} onClick={() => onPage(list.page - 1)}>
          前へ
        </Button>
        <Button small disabled={last >= list.total} onClick={() => onPage(list.page + 1)}>
          次へ
        </Button>
      </Row>
    </Stack>
  );
}
