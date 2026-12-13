"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";
import { useForm, useWatch } from "react-hook-form";
import { AppShell } from "@/components/layout/AppShell";
import { Button } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { ErrorMessage } from "@/components/ui/Feedback";
import { Checkbox, Form, SelectField, TextAreaField, TextField } from "@/components/ui/Field";
import { Grid, Row, Split } from "@/components/ui/layout";
import { KeyValue } from "@/components/ui/rows";
import { Code, Text } from "@/components/ui/Text";
import { useCreateTask, useFetchTask, useSandbox, useSession, useTasks } from "@/lib/api/hooks";
import { createTaskSchema, type CreateTaskRequest } from "@/lib/api/requests";
import type { Session, TaskSummary } from "@/lib/api/schemas";
import { duration, taskNumber } from "@/lib/format";
import { clearDraft, loadDraft, saveDraft } from "@/lib/draft";
import { QueryState } from "./shared/QueryState";

export function NewTask() {
  const session = useSession();
  return (
    <AppShell
      title="新規コーディングタスク"
      description="隔離サンドボックスで作業し、差分とテスト結果を提示して承認を待ちます。"
      breadcrumb="新規コーディングタスク"
    >
      <QueryState query={session}>{(data) => <TaskForm session={data} />}</QueryState>
    </AppShell>
  );
}

function TaskForm({ session }: { session: Session }) {
  const router = useRouter();
  const create = useCreateTask();
  const fetchTask = useFetchTask();
  const sandbox = useSandbox();
  const recent = useTasks({});
  const [saved, setSaved] = useState(false);
  const [copyError, setCopyError] = useState<string>();

  const [first] = session.repositories;
  const { register, handleSubmit, control, setValue, getValues, reset, formState } = useForm<CreateTaskRequest>({
    resolver: zodResolver(createTaskSchema),
    defaultValues: {
      repo: first?.name ?? "",
      branch: first?.branches[0] ?? "",
      title: "",
      prompt: "",
      origin: "",
      run_tests: true,
      slack_notify: true,
    },
  });
  const { errors } = formState;
  const repo = useWatch({ control, name: "repo" });
  const branches = session.repositories.find((r) => r.name === repo)?.branches ?? [];
  const timeout = sandbox.data?.settings.timeoutMinutes;

  // 下書きはブラウザにしかないので、表示のあとで読み込む。
  useEffect(() => {
    const draft = loadDraft();
    if (draft) reset(draft, { keepDefaultValues: true });
  }, [reset]);

  const submit = handleSubmit((values) =>
    create.mutate(
      { ...values, timeout_minutes: timeout },
      {
        onSuccess: (id) => {
          clearDraft();
          router.push(`/tasks/${id}`);
        },
      },
    ),
  );

  const copy = async (summary: TaskSummary) => {
    setCopyError(undefined);
    try {
      const task = await fetchTask(summary.id);
      for (const [name, value] of Object.entries({
        repo: task.repo,
        branch: task.branch,
        title: task.title,
        prompt: task.prompt,
      })) {
        setValue(name as "repo", value, { shouldDirty: true });
      }
    } catch {
      setCopyError("依頼文を取り込めませんでした。");
    }
  };

  return (
    <Split
      main={
        <Card title="依頼内容" large>
          <Form onSubmit={submit}>
            <Grid kind="columns">
              <SelectField
                label="リポジトリ"
                options={session.repositories.map((r) => ({ value: r.name, label: r.name }))}
                error={errors.repo?.message}
                {...register("repo", {
                  onChange: (e) => {
                    const next = session.repositories.find((r) => r.name === e.target.value);
                    setValue("branch", next?.branches[0] ?? "");
                  },
                })}
              />
              <SelectField
                label="ベースブランチ"
                options={branches.map((b) => ({ value: b, label: b }))}
                error={errors.branch?.message}
                {...register("branch")}
              />
              <SelectField label="エージェント(LLM)" options={[{ value: session.model, label: session.model }]} />
              <SelectField
                label="サンドボックス"
                options={[{ value: session.sandboxImage, label: `${session.sandboxImage}(隔離)` }]}
                hint="ネットワークと AWS 認証情報は渡されません"
              />
            </Grid>
            <TextField label="タスクのタイトル" error={errors.title?.message} {...register("title")} />
            <TextAreaField
              label="指示"
              hint="再現条件と期待する動作を書くと精度が上がります。"
              error={errors.prompt?.message}
              {...register("prompt")}
            />
            <TextField label="起点(任意)" placeholder="Issue または PR の URL・番号" error={errors.origin?.message} {...register("origin")} />
            <Checkbox
              label="テストを追加して実行する"
              description="境界値のテストを *_test.go に追加し、go test ./... を実行します。"
              {...register("run_tests")}
            />
            <Checkbox
              label="進捗を Slack のスレッドに通知する"
              description={`${session.slackChannel} に、承認待ちと失敗を通知します。`}
              {...register("slack_notify")}
            />
            <Text variant="sm" tone="muted" block>
              Pull Request は承認するまで作成されません。
            </Text>
            {create.error && <ErrorMessage message={`タスクを開始できませんでした。${create.error.message}`} />}
            <Row>
              <Button type="submit" variant="primary" disabled={create.isPending || create.isSuccess}>
                タスクを開始
              </Button>
              <Button
                onClick={() => {
                  saveDraft(getValues());
                  setSaved(true);
                }}
              >
                下書きを保存
              </Button>
              <Button variant="ghost" onClick={() => router.push("/tasks")}>
                キャンセルする
              </Button>
              <span role="status">{saved && <Text variant="sm">下書きを保存しました。</Text>}</span>
            </Row>
          </Form>
        </Card>
      }
      side={
        <>
          <Card title="実行条件">
            <KeyValue
              items={[
                { label: "サンドボックス", value: <Code>goccy/go-linux</Code> },
                { label: "外部ネットワーク", value: "遮断" },
                { label: "シークレット", value: "AWS ホスト内でロック" },
                { label: "実行時間の上限", value: timeout ? duration(timeout * 60) : "—" },
                { label: "PR の作成", value: "承認後のみ" },
              ]}
            />
          </Card>
          <Card title="最近の依頼から複製" description="過去の依頼文をそのまま下書きにします。">
            {recent.data?.items.slice(0, 3).map((t) => (
              <Button key={t.id} onClick={() => void copy(t)}>
                {taskNumber(t.id)} {t.title}
              </Button>
            ))}
            {copyError && <ErrorMessage message={copyError} />}
          </Card>
        </>
      }
    />
  );
}
