"use client";

import { AppShell } from "@/components/layout/AppShell";
import { Switch } from "@/components/ui/Field";
import { Card, StatCard } from "@/components/ui/Card";
import { Grid, Row, Stack } from "@/components/ui/layout";
import { NameCell, SettingRow } from "@/components/ui/rows";
import { Badge } from "@/components/ui/StatusBadge";
import { Table } from "@/components/ui/Table";
import { Text } from "@/components/ui/Text";
import { useSetTrigger, useTriggers } from "@/lib/api/hooks";
import type { Trigger } from "@/lib/api/schemas";
import { dateTime } from "@/lib/format";
import { QueryState } from "./shared/QueryState";

const kindBadges = {
  coding: <Badge tone="info">コーディング</Badge>,
  research: <Badge tone="neutral">調査</Badge>,
};

const invariants = [
  { title: "Pull Request は承認後にだけ作成", description: "どの入口から始まっても同じです。" },
  { title: "サンドボックスの外部ネットワークは遮断", description: "調査に使うデータはホストが取得して渡します。" },
  { title: "認証情報はサンドボックスへ渡さない", description: "Datadog と GitHub の鍵はホスト内に置きます。" },
  { title: "受信は署名または共有シークレットを検証", description: "一致しない受信は、タスクを作らず記録だけ残します。" },
];

export function Triggers() {
  const triggers = useTriggers();
  return (
    <AppShell title="トリガー" description="タスクを起動する入口を管理します。" breadcrumb="トリガー">
      <QueryState query={triggers}>{(items) => <Content items={items} />}</QueryState>
    </AppShell>
  );
}

function Content({ items }: { items: Trigger[] }) {
  const set = useSetTrigger();
  const enabled = items.filter((t) => t.enabled);
  const disabled = items.filter((t) => !t.enabled);
  const last = items.filter((t) => t.lastRunAt).sort((a, b) => b.lastRunAt!.localeCompare(a.lastRunAt!))[0];

  return (
    <>
      <Text variant="body" tone="muted" block>
        どの入口から始まっても、承認の手順は同じです。
      </Text>
      <Grid kind="stats">
        <StatCard
          icon="check"
          tone="success"
          label="有効なトリガー"
          value={`${enabled.length} / ${items.length} 件`}
          caption={disabled.length > 0 ? `無効: ${disabled.map((t) => t.name).join("、")}` : undefined}
        />
        <StatCard
          icon="clock"
          tone="warning"
          label="最後の起動"
          value={last?.lastRunAt ? dateTime(last.lastRunAt) : "—"}
          caption={last?.name}
        />
      </Grid>
      <Table
        label="トリガーの一覧"
        columns={["入口", "きっかけ", "起動するタスク", "最終起動", "状態", "有効"]}
        rows={items.map((t) => ({
          id: t.id,
          cells: [
            <NameCell key="n" icon={t.icon}>
              {t.name}
            </NameCell>,
            t.condition,
            <Row key="k" gap={2}>
              {t.kinds.map((k) => (
                <span key={k}>{kindBadges[k]}</span>
              ))}
            </Row>,
            <Text key="l" tone="muted">
              {t.lastRunAt ? dateTime(t.lastRunAt) : "未使用"}
            </Text>,
            <Badge key="s" tone={t.enabled ? "success" : "neutral"} dot>
              {t.enabled ? "有効" : "無効"}
            </Badge>,
            <Switch
              key="e"
              label={`${t.name}を有効にする`}
              checked={t.enabled}
              onChange={(enabled) => set.mutate({ triggerId: t.id, enabled })}
            />,
          ],
        }))}
      />
      <Card title="入口が増えても変わらないこと">
        <Stack gap={1}>
          {invariants.map((i) => (
            <SettingRow key={i.title} title={i.title} description={i.description}>
              <Switch label={i.title} checked locked />
            </SettingRow>
          ))}
        </Stack>
      </Card>
    </>
  );
}
