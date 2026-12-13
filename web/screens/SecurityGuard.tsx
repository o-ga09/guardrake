"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { AppShell } from "@/components/layout/AppShell";
import { Button } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { Dialog } from "@/components/ui/Dialog";
import { ErrorMessage } from "@/components/ui/Feedback";
import { Form, Switch, TextAreaField } from "@/components/ui/Field";
import { Row } from "@/components/ui/layout";
import { SettingRow } from "@/components/ui/rows";
import { Badge } from "@/components/ui/StatusBadge";
import { Table } from "@/components/ui/Table";
import { Code, Heading } from "@/components/ui/Text";
import { useSaveSecurity, useSecurity } from "@/lib/api/hooks";
import type { Security, SecuritySettings } from "@/lib/api/schemas";
import { dateTimeSeconds } from "@/lib/format";
import { pathsSchema } from "@/lib/paths";
import { QueryState } from "./shared/QueryState";
import { useTimezone } from "./shared/useTimezone";

export function SecurityGuard() {
  const security = useSecurity();
  return (
    <AppShell
      title="セキュリティガード"
      description="エージェントが外部へ影響を出す前に働く安全装置です。「常時オン」の項目は変更できません。"
      breadcrumb="セキュリティガード"
    >
      <QueryState query={security}>{(data) => <Guards data={data} />}</QueryState>
    </AppShell>
  );
}

const locked = [
  { title: "外部ネットワークの遮断", description: "サンドボックスから外部への通信を、すべて拒否します。" },
  { title: "認証情報の隔離", description: "AWS 認証情報とシークレットは、サンドボックスに渡しません。" },
  { title: "PR 作成前の人間の承認", description: "承認するまで Pull Request を作成しません。" },
];

const results = {
  done: { label: "完了", tone: "neutral" },
  blocked: { label: "遮断済み", tone: "neutral" },
  failed: { label: "失敗", tone: "danger" },
} as const;

function Guards({ data }: { data: Security }) {
  const save = useSaveSecurity();
  const [editing, setEditing] = useState(false);
  const timezone = useTimezone();
  const { settings } = data;
  const toggle = (name: "maskLogs" | "restrictPaths" | "protectBranches") => (value: boolean) =>
    save.mutate({ ...settings, [name]: value });

  return (
    <>
      {save.error && <ErrorMessage message={`保存できませんでした。${save.error.message}`} />}
      <Card title="ガードの一覧" large>
        <div>
          {locked.map((guard) => (
            <SettingRow key={guard.title} {...guard}>
              <Switch label={guard.title} checked locked />
            </SettingRow>
          ))}
          <SettingRow title="ログのマスキング" description="トークンなどの秘密情報を、ログに出す前にサーバー側でマスクします。">
            <Switch label="ログのマスキング" checked={settings.maskLogs} onChange={toggle("maskLogs")} />
          </SettingRow>
          <SettingRow
            title="変更できるパスの制限"
            description={`許可: ${settings.allowedPaths.join("、") || "なし"} / 禁止: ${settings.deniedPaths.join("、") || "なし"}`}
          >
            <Button small onClick={() => setEditing(true)}>
              パスを編集
            </Button>
            <Switch label="変更できるパスの制限" checked={settings.restrictPaths} onChange={toggle("restrictPaths")} />
          </SettingRow>
          <SettingRow title="保護ブランチへの直接 push を禁止" description="main と release/* には、PR 経由でのみ反映します。">
            <Switch label="保護ブランチへの直接 push を禁止" checked={settings.protectBranches} onChange={toggle("protectBranches")} />
          </SettingRow>
        </div>
      </Card>

      <Heading size="lg">監査ログ</Heading>
      <Table
        label="監査ログ"
        columns={["時刻", "操作", "対象", "実行者", "結果"]}
        rows={data.audit.map((entry) => ({
          id: entry.id,
          cells: [
            <Code key="at">{dateTimeSeconds(entry.at, new Date(), timezone)}</Code>,
            entry.action,
            <Code key="target">{entry.target}</Code>,
            entry.actor,
            <Badge key="result" tone={results[entry.result].tone}>
              {results[entry.result].label}
            </Badge>,
          ],
        }))}
      />

      <Dialog open={editing} title="変更できるパス" onClose={() => setEditing(false)}>
        <PathForm settings={settings} onClose={() => setEditing(false)} />
      </Dialog>
    </>
  );
}

const pathForm = z.object({ allowedPaths: pathsSchema, deniedPaths: pathsSchema });

function PathForm({ settings, onClose }: { settings: SecuritySettings; onClose: () => void }) {
  const save = useSaveSecurity();
  const { register, handleSubmit, formState } = useForm<z.input<typeof pathForm>, unknown, z.output<typeof pathForm>>({
    resolver: zodResolver(pathForm),
    defaultValues: {
      allowedPaths: settings.allowedPaths.join("\n"),
      deniedPaths: settings.deniedPaths.join("\n"),
    },
  });

  return (
    <Form onSubmit={handleSubmit((paths) => save.mutate({ ...settings, ...paths }, { onSuccess: onClose }))}>
      <TextAreaField
        label="許可するパス"
        hint="1 行に 1 つ書きます。"
        rows={4}
        error={formState.errors.allowedPaths?.message}
        {...register("allowedPaths")}
      />
      <TextAreaField
        label="禁止するパス"
        hint="1 行に 1 つ書きます。"
        rows={4}
        error={formState.errors.deniedPaths?.message}
        {...register("deniedPaths")}
      />
      {save.error && <ErrorMessage message={`保存できませんでした。${save.error.message}`} />}
      <Row>
        <Button type="submit" variant="primary" disabled={save.isPending}>
          変更を保存
        </Button>
        <Button onClick={onClose}>キャンセルする</Button>
      </Row>
    </Form>
  );
}
