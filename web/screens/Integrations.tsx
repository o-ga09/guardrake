"use client";

import { AppShell } from "@/components/layout/AppShell";
import { Button } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { Grid, Row } from "@/components/ui/layout";
import { KeyValue } from "@/components/ui/rows";
import { Badge } from "@/components/ui/StatusBadge";
import { Text } from "@/components/ui/Text";
import { useIntegrations } from "@/lib/api/hooks";
import type { Integrations as Data } from "@/lib/api/schemas";
import { ClaudeLogin } from "./shared/ClaudeLogin";
import { QueryState } from "./shared/QueryState";

const states: Record<Data[number]["state"], { label: string; tone: "success" | "neutral" }> = {
  connected: { label: "接続中", tone: "success" },
  running: { label: "稼働中", tone: "success" },
  enabled: { label: "有効", tone: "success" },
  disconnected: { label: "未接続", tone: "neutral" },
};

export function Integrations() {
  const integrations = useIntegrations();
  return (
    <AppShell title="連携" description="コードの取得、通知、LLM、実行基盤の接続先を管理します。" breadcrumb="連携">
      <ClaudeLogin />
      <Text variant="sm" tone="muted" block>
        ほかの接続先の設定と追加の画面は、まだ使えません。
      </Text>
      <QueryState query={integrations}>
        {(data) => (
          <Grid kind="columns">
            {data.map((i) => (
              <Card key={i.id} title={i.name} action={<Badge tone={states[i.state].tone} dot>{states[i.state].label}</Badge>}>
                <KeyValue items={i.items} />
                <Row>
                  <Button disabled>{i.state === "disconnected" ? "接続する" : "設定を開く"}</Button>
                </Row>
              </Card>
            ))}
          </Grid>
        )}
      </QueryState>
    </AppShell>
  );
}
