"use client";

import { AppShell } from "@/components/layout/AppShell";
import { StatCard } from "@/components/ui/Card";
import { Grid, Stack } from "@/components/ui/layout";
import { Badge } from "@/components/ui/StatusBadge";
import { Table } from "@/components/ui/Table";
import { Code, Text } from "@/components/ui/Text";
import { useAutofix } from "@/lib/api/hooks";
import type { Autofix as Item } from "@/lib/api/schemas";
import type { Tone } from "@/lib/format";
import { dateTime } from "@/lib/format";
import { QueryState } from "./shared/QueryState";

const statuses: Record<Item["status"], { label: string; tone: Tone }> = {
  awaiting_approval: { label: "承認待ち", tone: "warning" },
  fixing: { label: "修正中", tone: "info" },
  limit_reached: { label: "上限に到達", tone: "danger" },
  applied: { label: "反映済み", tone: "success" },
  discarded: { label: "破棄", tone: "neutral" },
};

export function Autofix() {
  const list = useAutofix();
  return (
    <AppShell title="PR 自動修正" description="CI の失敗やレビューの指摘に、修正案を作って承認を待ちます。" breadcrumb="PR 自動修正">
      <QueryState query={list}>{(items) => <Content items={items} />}</QueryState>
    </AppShell>
  );
}

function Content({ items }: { items: Item[] }) {
  const target = items.filter((i) => i.status === "awaiting_approval" || i.status === "fixing");
  const awaiting = items.filter((i) => i.status === "awaiting_approval");
  const limit = items.filter((i) => i.status === "limit_reached");
  const applied = items.filter((i) => i.status === "applied").length;
  const discarded = items.filter((i) => i.status === "discarded").length;

  return (
    <>
      <Text variant="body" tone="muted" block>
        agent/ の Pull Request で CI が失敗したとき、またはレビューで指摘を受けたときに、修正案を作って承認を待ちます。
      </Text>
      <Grid kind="stats">
        <StatCard label="自動修正の対象" value={`${target.length} 件`} caption="agent/ の Pull Request" />
        <StatCard label="承認待ち" tone="warning" value={`${awaiting.length} 件`} caption={awaiting.map((i) => `#${i.number}`).join("、") || undefined} />
        <StatCard label="修正の結果" tone="success" value={`${applied + discarded} 件`} caption={`承認後に反映 ${applied} ・ 破棄 ${discarded}`} />
        <StatCard
          label="上限に達した PR"
          value={`${limit.length} 件`}
          caption={limit[0] && `#${limit[0].number} は人の対応が必要`}
        />
      </Grid>
      <Table
        label="自動修正の一覧"
        columns={["Pull Request", "きっかけ", "状態", "試行", "更新"]}
        rows={items.map((i) => ({
          id: i.id,
          cells: [
            <Stack key="t" gap={1}>
              <Text variant="strong">
                #{i.number} {i.title}
              </Text>
              <Code>{i.branch}</Code>
            </Stack>,
            i.reason,
            <Badge key="s" tone={statuses[i.status].tone} dot>
              {statuses[i.status].label}
            </Badge>,
            <Code key="a">
              {i.attempt} / {i.maxAttempts}
            </Code>,
            <Text key="u" tone="muted">
              {dateTime(i.updatedAt)}
            </Text>,
          ],
        }))}
      />
    </>
  );
}
