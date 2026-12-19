"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { AppShell } from "@/components/layout/AppShell";
import { Button } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { Dialog } from "@/components/ui/Dialog";
import { Empty, ErrorMessage, WarningMessage } from "@/components/ui/Feedback";
import { Form, RadioGroup, Switch, TextAreaField, type Option } from "@/components/ui/Field";
import { Row, Stack } from "@/components/ui/layout";
import { SettingRow } from "@/components/ui/rows";
import { Badge } from "@/components/ui/StatusBadge";
import { Table } from "@/components/ui/Table";
import { Code, Heading, Text, TextLink } from "@/components/ui/Text";
import { useDecideEgressRequest, useEgressRequests, useSaveSecurity, useSecurity } from "@/lib/api/hooks";
import type { EgressRequest, EgressScope, Security, SecuritySettings } from "@/lib/api/schemas";
import { dateTimeSeconds, taskHref } from "@/lib/format";
import { domainsSchema, pathsSchema } from "@/lib/paths";
import { QueryState } from "./shared/QueryState";
import { useTimezone } from "./shared/useTimezone";

export function SecurityGuard() {
  const security = useSecurity();
  const egress = useEgressRequests();
  return (
    <AppShell
      title="セキュリティガード"
      description="エージェントが外部へ影響を出す前に働く安全装置です。「常時オン」の項目は変更できません。"
      breadcrumb="セキュリティガード"
    >
      <QueryState query={security}>
        {(data) => <Guards data={data} egressRequests={egress.data ?? []} egressError={egress.error} />}
      </QueryState>
    </AppShell>
  );
}

const locked = [
  {
    title: "外部ネットワークの制限",
    description: "テストのサンドボックスは外部に接続できません。Claude Code のサンドボックスは Egress Gateway を通じて許可したドメインだけに接続します。",
  },
  {
    title: "認証情報の隔離",
    description: "GitHub・AWS・Claude の本物の認証情報はサンドボックスに渡しません。Claude のトークンはホスト側の Gateway が差し替えます。",
  },
  { title: "PR 作成前の人間の承認", description: "承認するまで Pull Request を作成しません。" },
  { title: "保護ブランチへの直接 push を禁止", description: "変更は agent/ ブランチに push し、PR 経由でのみ反映します。" },
];

const results = {
  done: { label: "完了", tone: "neutral" },
  blocked: { label: "遮断済み", tone: "neutral" },
  failed: { label: "失敗", tone: "danger" },
} as const;

const requestStatuses = {
  pending: { label: "申請中", tone: "warning" },
  approved: { label: "許可済み", tone: "success" },
  denied: { label: "拒否済み", tone: "danger" },
} as const;

function taskNumber(taskId: string): string {
  return taskId.replace(/^task_/, "");
}

function provenanceText(req?: EgressRequest): string {
  if (!req) return "設定から手動追加";
  const origin = req.firstTaskId ? `タスク #${taskNumber(req.firstTaskId)} の遮断` : "遮断ログ";
  if (req.decidedBy) return `${origin}から ${req.decidedBy} が許可`;
  return `${origin}から申請`;
}

function scopeText(req: EgressRequest): string {
  switch (req.scope) {
    case "task":
      return req.scopeTarget ? `タスク #${taskNumber(req.scopeTarget)}` : "このタスクだけ";
    case "repo":
      return req.scopeTarget ? `リポジトリ: ${req.scopeTarget}` : "このリポジトリ";
    case "global":
      return "すべて";
    default:
      return "";
  }
}

function Guards({
  data,
  egressRequests,
  egressError,
}: {
  data: Security;
  egressRequests: EgressRequest[];
  egressError: Error | null;
}) {
  const save = useSaveSecurity();
  const decide = useDecideEgressRequest();
  const [editing, setEditing] = useState<"paths" | "domains" | null>(null);
  const [approving, setApproving] = useState<EgressRequest | null>(null);
  const timezone = useTimezone();
  const { settings } = data;
  const toggle = (name: "maskLogs" | "restrictPaths" | "webSearch") => (value: boolean) =>
    save.mutate({ ...settings, [name]: value });

  const requestByHost = new Map(egressRequests.map((r) => [r.host, r]));
  const repoDomainEntries = Object.entries(settings.repoFetchDomains ?? {}).flatMap(([repo, domains]) =>
    domains.map((host) => ({ repo, host })),
  );

  const removeRepoDomain = (repo: string, host: string) => {
    const nextMap = { ...(settings.repoFetchDomains ?? {}) };
    const nextList = (nextMap[repo] ?? []).filter((d) => d !== host);
    if (nextList.length === 0) {
      delete nextMap[repo];
    } else {
      nextMap[repo] = nextList;
    }
    save.mutate({ ...settings, repoFetchDomains: nextMap });
  };

  return (
    <>
      {save.error && <ErrorMessage message={`保存できませんでした。${save.error.message}`} />}
      {decide.error && <ErrorMessage message={`通信先の判定を保存できませんでした。${decide.error.message}`} />}
      {egressError && <ErrorMessage message={`通信先の申請を読み込めませんでした。${egressError.message}`} />}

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
            description={`許可: ${settings.allowedPaths.join("、") || "すべて"} / 禁止: ${settings.deniedPaths.join("、") || "なし"}`}
          >
            <Button small onClick={() => setEditing("paths")}>
              パスを編集
            </Button>
            <Switch label="変更できるパスの制限" checked={settings.restrictPaths} onChange={toggle("restrictPaths")} />
          </SettingRow>
          <SettingRow title="Web 検索" description="Claude Code に WebSearch の使用を許可します。">
            <Switch label="Web 検索" checked={settings.webSearch} onChange={toggle("webSearch")} />
          </SettingRow>
          <SettingRow
            title="Web の取得先"
            description={`許可したドメイン(全体): ${settings.fetchDomains.join("、") || "なし(WebFetch は使えません)"}`}
          >
            <Button small onClick={() => setEditing("domains")}>
              ドメインを編集
            </Button>
          </SettingRow>
        </div>
      </Card>

      {(settings.fetchDomains.length > 0 || repoDomainEntries.length > 0) && (
        <Stack gap={2}>
          <Heading size="lg">許可済みの通信先</Heading>
          <Table
            label="許可済みの通信先"
            columns={["ホスト", "範囲", "経緯", "操作"]}
            rows={[
              ...settings.fetchDomains.map((host) => ({
                id: `global:${host}`,
                cells: [
                  <Code key="host">{host}</Code>,
                  "すべて",
                  <Text key="prov" variant="sm" tone="muted">
                    {provenanceText(requestByHost.get(host))}
                  </Text>,
                  <Button key="edit" small onClick={() => setEditing("domains")}>
                    編集
                  </Button>,
                ],
              })),
              ...repoDomainEntries.map(({ repo, host }) => ({
                id: `repo:${repo}:${host}`,
                cells: [
                  <Code key="host">{host}</Code>,
                  <Code key="scope">{repo}</Code>,
                  <Text key="prov" variant="sm" tone="muted">
                    {provenanceText(requestByHost.get(host))}
                  </Text>,
                  <Button key="rm" small disabled={save.isPending} onClick={() => removeRepoDomain(repo, host)}>
                    取り消す
                  </Button>,
                ],
              })),
            ]}
          />
        </Stack>
      )}

      <Stack gap={2}>
        <Heading size="lg">通信先の申請</Heading>
        <Text variant="sm" tone="muted" block>
          タスク実行中に遮断された通信先の一覧です。許可は次のタスク(または修正依頼の再実行)から反映されます。
        </Text>
        {egressRequests.length === 0 ? (
          <Empty>遮断された通信先の申請はありません。</Empty>
        ) : (
          <Table
            label="通信先の申請"
            columns={["ホスト", "状態", "遮断回数", "起点", "最終時刻", "操作"]}
            rows={egressRequests.map((req) => ({
              id: req.host,
              cells: [
                <Stack key="host" gap={1}>
                  <Row gap={2}>
                    <Code>{req.host}</Code>
                    {req.riskWarning && <Badge tone="warning">要注意</Badge>}
                  </Row>
                  {req.status === "approved" && req.scope && (
                    <Text variant="caption" tone="muted">
                      許可範囲: {scopeText(req)}
                    </Text>
                  )}
                </Stack>,
                <Badge key="status" tone={requestStatuses[req.status].tone}>
                  {requestStatuses[req.status].label}
                </Badge>,
                `${req.count} 回`,
                <Stack key="origin" gap={1}>
                  {req.lastTaskId ? (
                    <TextLink href={taskHref(req.lastTaskId)}>#{taskNumber(req.lastTaskId)}</TextLink>
                  ) : (
                    "-"
                  )}
                  {req.lastRepo && (
                    <Text variant="caption" tone="muted">
                      {req.lastRepo}
                    </Text>
                  )}
                </Stack>,
                <Code key="at">{dateTimeSeconds(req.lastSeenAt, new Date(), timezone)}</Code>,
                <Row key="actions" gap={2}>
                  <Button small variant="primary" disabled={decide.isPending} onClick={() => setApproving(req)}>
                    許可…
                  </Button>
                  {req.status !== "denied" && (
                    <Button
                      small
                      variant="danger"
                      disabled={decide.isPending}
                      onClick={() => decide.mutate({ host: req.host, decision: "deny" })}
                    >
                      拒否
                    </Button>
                  )}
                </Row>,
              ],
            }))}
          />
        )}
      </Stack>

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

      <Dialog open={editing === "paths"} title="変更できるパス" onClose={() => setEditing(null)}>
        <PathForm settings={settings} onClose={() => setEditing(null)} />
      </Dialog>
      <Dialog open={editing === "domains"} title="Web の取得先" onClose={() => setEditing(null)}>
        <DomainForm settings={settings} onClose={() => setEditing(null)} />
      </Dialog>
      <Dialog open={approving !== null} title="通信先を許可" onClose={() => setApproving(null)}>
        {approving && <AllowEgressForm request={approving} onClose={() => setApproving(null)} />}
      </Dialog>
    </>
  );
}

function AllowEgressForm({ request, onClose }: { request: EgressRequest; onClose: () => void }) {
  const decide = useDecideEgressRequest();
  const options: Option[] = [];
  if (request.lastTaskId) {
    options.push({ value: "task", label: `このタスクだけ (#${taskNumber(request.lastTaskId)} の再実行)` });
  }
  if (request.lastRepo) {
    options.push({ value: "repo", label: `このリポジトリ (${request.lastRepo})` });
  }
  options.push({ value: "global", label: "すべて (全リポジトリ共通)" });

  const { register, handleSubmit } = useForm<{ scope: EgressScope }>({
    defaultValues: { scope: options[0].value as EgressScope },
  });

  return (
    <Form
      onSubmit={handleSubmit(({ scope }) =>
        decide.mutate(
          {
            host: request.host,
            decision: "allow",
            scope,
            taskId: scope === "task" ? request.lastTaskId : undefined,
            repo: scope === "repo" ? request.lastRepo : undefined,
          },
          { onSuccess: onClose },
        ),
      )}
    >
      <Stack gap={2}>
        <Text variant="strong">対象ホスト</Text>
        <Code>{request.host}</Code>
      </Stack>
      {request.riskWarning && <WarningMessage message={request.riskWarning} />}
      <RadioGroup legend="許可する範囲" options={options} {...register("scope")} />
      <Text variant="sm" tone="muted" block>
        許可は次のタスクまたは修正依頼の再実行から反映されます。
      </Text>
      {decide.error && <ErrorMessage message={`許可できませんでした。${decide.error.message}`} />}
      <Row>
        <Button type="submit" variant="primary" disabled={decide.isPending}>
          許可する
        </Button>
        <Button onClick={onClose}>キャンセルする</Button>
      </Row>
    </Form>
  );
}

const domainForm = z.object({ fetchDomains: domainsSchema });

function DomainForm({ settings, onClose }: { settings: SecuritySettings; onClose: () => void }) {
  const save = useSaveSecurity();
  const { register, handleSubmit, formState } = useForm<z.input<typeof domainForm>, unknown, z.output<typeof domainForm>>({
    resolver: zodResolver(domainForm),
    defaultValues: { fetchDomains: settings.fetchDomains.join("\n") },
  });

  return (
    <Form onSubmit={handleSubmit((domains) => save.mutate({ ...settings, ...domains }, { onSuccess: onClose }))}>
      <TextAreaField
        label="許可するドメイン"
        hint="1 行に 1 つ書きます。サンドボックス内のコマンドも接続できるようになります。"
        rows={4}
        error={formState.errors.fetchDomains?.message}
        {...register("fetchDomains")}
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
