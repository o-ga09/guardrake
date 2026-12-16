"use client";

import { useState } from "react";
import { AppShell } from "@/components/layout/AppShell";
import { Card } from "@/components/ui/Card";
import { Empty } from "@/components/ui/Feedback";
import { Grid, Row } from "@/components/ui/layout";
import { Badge } from "@/components/ui/StatusBadge";
import { Tabs } from "@/components/ui/Tabs";
import { Code, Text } from "@/components/ui/Text";
import { useArtifacts } from "@/lib/api/hooks";
import type { Artifact } from "@/lib/api/schemas";
import { dateTime } from "@/lib/format";
import { QueryState } from "./shared/QueryState";

const kinds = {
  report: { label: "調査レポート", tone: "neutral" },
  evidence: { label: "画面の証跡", tone: "info" },
  diagram: { label: "図表", tone: "success" },
  log: { label: "ログ", tone: "warning" },
} as const;

type Filter = "all" | Artifact["kind"];

export function Artifacts() {
  const artifacts = useArtifacts();
  return (
    <AppShell title="Artifact" description="調査レポート、図表、画面の証跡を版管理して残します。" breadcrumb="Artifact">
      <QueryState query={artifacts}>{(items) => <Content items={items} />}</QueryState>
    </AppShell>
  );
}

function Content({ items }: { items: Artifact[] }) {
  const [filter, setFilter] = useState<Filter>("all");
  const count = (kind: Filter) => (kind === "all" ? items.length : items.filter((a) => a.kind === kind).length);
  const tabs = (["all", "report", "evidence", "diagram", "log"] as const).map((id) => ({
    id,
    label: `${id === "all" ? "すべて" : kinds[id].label} ${count(id)}`,
  }));
  const shown = items.filter((a) => filter === "all" || a.kind === filter);

  return (
    <>
      <Text variant="body" tone="muted" block>
        タスクと Slack のスレッドからたどれます。
      </Text>
      <Tabs label="Artifact の種類" items={tabs} value={filter} onChange={setFilter}>
        {shown.length === 0 ? (
          <Empty>該当する Artifact はありません。</Empty>
        ) : (
          <Grid kind="columns">
            {shown.map((a) => (
              <Card key={a.id}>
                <Row gap={2}>
                  <Badge tone={kinds[a.kind].tone}>{kinds[a.kind].label}</Badge>
                  <Code>v{a.version}</Code>
                </Row>
                <Text variant="strong" block>
                  {a.title}
                </Text>
                <Text variant="caption" tone="muted" block>
                  {a.source} ・ {dateTime(a.updatedAt)} に更新
                </Text>
              </Card>
            ))}
          </Grid>
        )}
      </Tabs>
    </>
  );
}
