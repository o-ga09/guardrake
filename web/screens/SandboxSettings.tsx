"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useForm, useWatch } from "react-hook-form";
import { AppShell } from "@/components/layout/AppShell";
import { Button } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { Empty, ErrorMessage } from "@/components/ui/Feedback";
import { Form, Select, Switch } from "@/components/ui/Field";
import { Row } from "@/components/ui/layout";
import { KeyValue, SettingRow } from "@/components/ui/rows";
import { StatusBadge } from "@/components/ui/StatusBadge";
import { Table } from "@/components/ui/Table";
import { Code, Text } from "@/components/ui/Text";
import { useSandbox, useSaveSandbox } from "@/lib/api/hooks";
import { sandboxSettingsSchema, type Sandbox, type SandboxSettings as Settings } from "@/lib/api/schemas";
import { duration, gigabytes, taskNumber } from "@/lib/format";
import { QueryState } from "./shared/QueryState";

export function SandboxSettings() {
  const sandbox = useSandbox();
  return (
    <AppShell title="サンドボックス設定" description="変更は、次に起動するサンドボックスから適用されます。" breadcrumb="サンドボックス設定">
      <QueryState query={sandbox}>{(data) => <SettingsForm data={data} />}</QueryState>
    </AppShell>
  );
}

const options = (values: number[], unit: string) => values.map((v) => ({ value: String(v), label: `${v} ${unit}` }));

function SettingsForm({ data }: { data: Sandbox }) {
  const save = useSaveSandbox();
  const { register, handleSubmit, reset, setValue, control, formState } = useForm<Settings>({
    resolver: zodResolver(sandboxSettingsSchema),
    values: data.settings,
    resetOptions: { keepDirtyValues: true },
  });
  const [readOnlyRootfs, unprivileged] = useWatch({ control, name: ["readOnlyRootfs", "unprivileged"] });
  const toggle = (name: "readOnlyRootfs" | "unprivileged") => (value: boolean) =>
    setValue(name, value, { shouldDirty: true });
  const number = { setValueAs: Number };

  return (
    <Form onSubmit={handleSubmit((values) => save.mutate(values, { onSuccess: () => reset(values) }))}>
      <Row>
        <Button disabled={!formState.isDirty} onClick={() => reset(data.settings)}>
          元に戻す
        </Button>
        <Button type="submit" variant="primary" disabled={!formState.isDirty || save.isPending}>
          変更を保存
        </Button>
        <span role="status">{save.isSuccess && !formState.isDirty && <Text variant="sm">保存しました。</Text>}</span>
      </Row>
      {save.error && <ErrorMessage message={`保存できませんでした。${save.error.message}`} />}

      <Card title="稼働中のサンドボックス">
        {data.running.length > 0 ? (
          <Table
            label="稼働中のサンドボックス"
            columns={["VM ID", "タスク", "メモリ", "実行時間", "状態"]}
            rows={data.running.map((vm) => ({
              id: vm.id,
              cells: [
                <Code key="id">{vm.id}</Code>,
                taskNumber(vm.taskId),
                `${gigabytes(vm.memoryMiB)} GB`,
                duration(vm.durationSeconds),
                <StatusBadge key="status" status={vm.status} />,
              ],
            }))}
          />
        ) : (
          <Empty>稼働中のサンドボックスはありません。</Empty>
        )}
      </Card>

      <Card title="ランタイム">
        <KeyValue
          items={[
            { label: "イメージ", value: <Code>{data.settings.image}</Code> },
            { label: "ホスト基盤", value: data.platform },
            { label: "リージョン", value: data.region },
          ]}
        />
      </Card>

      <Card title="リソース上限" description="上限を超えたら実行を止めます。">
        <KeyValue items={[{ label: "メモリ(固定)", value: <Code>{`${data.memoryLimitMiB} MiB`}</Code> }]} />
        <SettingRow title="実行時間">
          <Select label="実行時間" options={options([5, 10, 30], "分")} {...register("timeoutMinutes", number)} />
        </SettingRow>
        <SettingRow title="同時実行の VM 数" description="保存するだけで、まだ実行に反映されません。">
          <Select label="同時実行の VM 数" options={options([1, 3], "台")} {...register("concurrency", number)} />
        </SettingRow>
      </Card>

      <Card title="ネットワークと隔離">
        <SettingRow title="テスト中は外部ネットワークを遮断">
          <Switch label="テスト中は外部ネットワークを遮断" checked locked />
        </SettingRow>
        <SettingRow title="AWS 認証情報を渡さない">
          <Switch label="AWS 認証情報を渡さない" checked locked />
        </SettingRow>
        <SettingRow title="ルートファイルシステムを読み取り専用にする" description="保存するだけで、まだ実行に反映されません。">
          <Switch label="ルートファイルシステムを読み取り専用にする" checked={readOnlyRootfs} onChange={toggle("readOnlyRootfs")} />
        </SettingRow>
        <SettingRow title="非特権ユーザーで実行" description="保存するだけで、まだ実行に反映されません。">
          <Switch label="非特権ユーザーで実行" checked={unprivileged} onChange={toggle("unprivileged")} />
        </SettingRow>
      </Card>

      <Card title="承認待ちの保持">
        <SettingRow title="成果物の保持時間" description="過ぎた差分は承認できなくなります。ファイルは 3 日後に削除します。">
          <Select label="成果物の保持時間" options={options([1, 24, 72], "時間")} {...register("retentionHours", number)} />
        </SettingRow>
      </Card>
    </Form>
  );
}
