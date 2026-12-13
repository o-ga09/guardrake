"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useForm, useWatch } from "react-hook-form";
import { AppShell } from "@/components/layout/AppShell";
import { Button } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { ErrorMessage } from "@/components/ui/Feedback";
import { Form, RadioGroup, Select, SelectField, Switch } from "@/components/ui/Field";
import { Grid, Row } from "@/components/ui/layout";
import { KeyValue, SettingRow } from "@/components/ui/rows";
import { Table } from "@/components/ui/Table";
import { Code, Text } from "@/components/ui/Text";
import { useSaveSettings, useSettings } from "@/lib/api/hooks";
import { preferencesSchema, type Preferences, type Settings as Data } from "@/lib/api/schemas";
import { dateTime } from "@/lib/format";
import { applyTheme } from "@/lib/theme";
import { QueryState } from "./shared/QueryState";

export function Settings() {
  const settings = useSettings();
  return (
    <AppShell title="設定" description="表示、通知、メンバーの権限、データの保持を設定します。" breadcrumb="設定">
      <QueryState query={settings}>{(data) => <SettingsForm data={data} />}</QueryState>
    </AppShell>
  );
}

const roles = { admin: "管理者", approver: "承認者", viewer: "閲覧者" };

const notifications = [
  { name: "notifyAwaiting", title: "承認待ちになったとき", description: "差分とテスト結果が揃ったら知らせます。" },
  { name: "notifyFailed", title: "失敗したとき", description: "テストやサンドボックスの失敗を知らせます。" },
  { name: "notifyCompleted", title: "完了したとき", description: "PR の作成後に知らせます。" },
] as const;

function SettingsForm({ data }: { data: Data }) {
  const save = useSaveSettings();
  const { register, handleSubmit, reset, setValue, control, formState } = useForm<Preferences>({
    resolver: zodResolver(preferencesSchema),
    values: data.preferences,
    resetOptions: { keepDirtyValues: true },
  });
  const values = useWatch({ control });

  const submit = handleSubmit((next) =>
    save.mutate(next, {
      onSuccess: () => {
        applyTheme(next.theme);
        reset(next);
      },
    }),
  );

  return (
    <Form onSubmit={submit}>
      <Row>
        <Button disabled={!formState.isDirty} onClick={() => reset(data.preferences)}>
          元に戻す
        </Button>
        <Button type="submit" variant="primary" disabled={!formState.isDirty || save.isPending}>
          変更を保存
        </Button>
        <span role="status">{save.isSuccess && !formState.isDirty && <Text variant="sm">保存しました。</Text>}</span>
      </Row>
      {save.error && <ErrorMessage message={`保存できませんでした。${save.error.message}`} />}

      <Grid kind="columns">
        <Card title="一般">
          <SelectField
            label="表示言語"
            hint="English の表示は、まだ使えません。"
            options={[{ value: "ja", label: "日本語" }]}
            {...register("language")}
          />
          <SelectField
            label="タイムゾーン"
            options={[
              { value: "Asia/Tokyo", label: "Asia/Tokyo(UTC+9)" },
              { value: "UTC", label: "UTC" },
            ]}
            {...register("timezone")}
          />
          <RadioGroup
            legend="テーマ"
            options={[
              { value: "dark", label: "ダーク" },
              { value: "light", label: "ライト" },
            ]}
            {...register("theme")}
          />
          <KeyValue items={[{ label: "ホストのリージョン", value: <Code>{data.region}</Code> }]} />
        </Card>
        <Card title="通知" description="保存するだけで、通知はまだ送りません。">
          {notifications.map((n) => (
            <SettingRow key={n.name} title={n.title} description={n.description}>
              <Switch
                label={n.title}
                checked={!!values[n.name]}
                onChange={(checked) => setValue(n.name, checked, { shouldDirty: true })}
              />
            </SettingRow>
          ))}
        </Card>
      </Grid>

      <Card title="メンバーと権限" action={<Button small disabled>メンバーを招待(未対応)</Button>}>
        <Table
          label="メンバーの一覧"
          columns={["名前", "ロール", "最終操作"]}
          rows={data.members.map((m) => ({
            id: m.name,
            cells: [m.name, roles[m.role], dateTime(m.lastActiveAt, new Date(), values.timezone)],
          }))}
        />
      </Card>

      <Card title="データの保持" description="実行ログは 3 日で削除します。ここの設定はまだ反映されません。">
        <SettingRow title="実行ログの保持期間">
          <Select
            label="実行ログの保持期間"
            options={[7, 30, 90].map((d) => ({ value: String(d), label: `${d} 日` }))}
            {...register("logRetentionDays", { setValueAs: Number })}
          />
        </SettingRow>
        <Row>
          <Button disabled>ログをエクスポート(未対応)</Button>
        </Row>
      </Card>
    </Form>
  );
}
