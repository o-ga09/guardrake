"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import { useForm } from "react-hook-form";
import { z } from "zod";
import { Button, ButtonLink } from "@/components/ui/Button";
import { Card } from "@/components/ui/Card";
import { ErrorMessage } from "@/components/ui/Feedback";
import { Form, TextField } from "@/components/ui/Field";
import { Row } from "@/components/ui/layout";
import { Badge } from "@/components/ui/StatusBadge";
import { Text } from "@/components/ui/Text";
import { useClaude, useLogoutClaude, useSendClaudeCode, useStartClaudeLogin } from "@/lib/api/hooks";
import type { ClaudeAccount } from "@/lib/api/schemas";
import { QueryState } from "./QueryState";

/** Claude Code のログイン。公式 CLI の setup-token を画面から進める。 */
export function ClaudeLogin() {
  const account = useClaude();
  return <QueryState query={account}>{(data) => <Account data={data} />}</QueryState>;
}

const progress: Partial<Record<ClaudeAccount["status"], string>> = {
  starting: "ログインの画面を準備しています。数分かかることがあります。",
  verifying: "認可コードを確認しています。",
};

function Account({ data }: { data: ClaudeAccount }) {
  const start = useStartClaudeLogin();
  const logout = useLogoutClaude();
  const error = start.error ?? logout.error;
  const busy = data.status === "starting" || data.status === "waiting_code" || data.status === "verifying";
  return (
    <Card
      title="Claude"
      action={
        <Badge tone={data.loggedIn ? "success" : "neutral"} dot>
          {data.loggedIn ? "ログイン済み" : "未ログイン"}
        </Badge>
      }
    >
      <Text variant="sm" tone="muted" block>
        サンドボックスの Claude Code は、ここでログインしたアカウントで動きます。
      </Text>
      {progress[data.status] && (
        <Text variant="sm" block>
          {progress[data.status]}
        </Text>
      )}
      {data.status === "waiting_code" && <CodeForm url={data.url} />}
      {data.status === "failed" && <ErrorMessage message={data.error} />}
      {error && <ErrorMessage message={error.message} />}
      <Row>
        <Button variant="primary" onClick={() => start.mutate()} disabled={start.isPending}>
          {busy ? "最初からやり直す" : data.loggedIn ? "ログインし直す" : "ログインする"}
        </Button>
        {data.loggedIn && (
          <Button onClick={() => logout.mutate()} disabled={logout.isPending}>
            ログアウトする
          </Button>
        )}
      </Row>
    </Card>
  );
}

const codeForm = z.object({ code: z.string().trim().min(8, "認可コードを貼り付けてください").max(2048) });

function CodeForm({ url }: { url: string }) {
  const send = useSendClaudeCode();
  const { register, handleSubmit, formState } = useForm<z.infer<typeof codeForm>>({ resolver: zodResolver(codeForm) });
  return (
    <Form onSubmit={handleSubmit(({ code }) => send.mutate(code))}>
      <Row>
        <ButtonLink href={url} external>
          Claude の認可ページを開く
        </ButtonLink>
      </Row>
      <TextField
        label="認可コード"
        hint="認可ページに表示されたコードを貼り付けます。"
        autoComplete="off"
        error={formState.errors.code?.message}
        {...register("code")}
      />
      {send.error && <ErrorMessage message={send.error.message} />}
      <Row>
        <Button type="submit" disabled={send.isPending || send.isSuccess}>
          コードを送る
        </Button>
      </Row>
    </Form>
  );
}
