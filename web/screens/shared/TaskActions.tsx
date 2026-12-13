"use client";

import { useState } from "react";
import { ApprovalBar } from "@/components/ui/ApprovalBar";
import { Button } from "@/components/ui/Button";
import { Dialog } from "@/components/ui/Dialog";
import { ErrorMessage } from "@/components/ui/Feedback";
import { Row, Stack } from "@/components/ui/layout";
import { Text } from "@/components/ui/Text";
import { useApproveTask, useDiscardTask, useRetryTask } from "@/lib/api/hooks";
import type { Task } from "@/lib/api/schemas";
import { clock, taskNumber } from "@/lib/format";
import { useTimezone } from "./useTimezone";

/** 状態に応じた承認、修正依頼、再試行、破棄の操作。 */
export function TaskActions({
  task,
  onRevise,
  reviseLabel,
  discardLabel,
}: {
  task: Task;
  onRevise: () => void;
  reviseLabel?: string;
  discardLabel?: string;
}) {
  const approve = useApproveTask();
  const retry = useRetryTask();
  const discard = useDiscardTask();
  const [confirming, setConfirming] = useState(false);
  const timezone = useTimezone();

  // 送信中と成功後は押せないようにして、二重送信を防ぐ。
  const busy = approve.isPending || retry.isPending || discard.isPending;
  const error = approve.error ?? retry.error ?? discard.error;

  const open = () => setConfirming(true);
  const { patchSha256 } = task;
  const submitApproval = () => patchSha256 && approve.mutate({ taskId: task.id, patchSha256 });
  // PR の作成が止まったままのときは、API がもう一度の承認を受け付ける。
  const [shownAt] = useState(() => Date.now());
  const stuck = task.status === "approved" && shownAt - Date.parse(task.updatedAt) > 15 * 60_000;

  return (
    <Stack gap={2}>
      {task.status === "awaiting_approval" && (
        <ApprovalBar
          onApprove={submitApproval}
          onRevise={onRevise}
          onDiscard={open}
          disabled={busy || approve.isSuccess || !patchSha256}
          reviseLabel={reviseLabel}
          discardLabel={discardLabel}
        />
      )}
      {task.approval && (
        <>
          <ApprovalBar onApprove={() => {}} onRevise={() => {}} onDiscard={() => {}} disabled reviseLabel={reviseLabel} discardLabel={discardLabel} />
          <Text variant="sm" tone="success">
            承認済み({task.approval.by} ・ {clock(task.approval.at, timezone)})
          </Text>
        </>
      )}
      {stuck && (
        <Row>
          <Button icon="refresh" onClick={submitApproval} disabled={busy || approve.isSuccess || !patchSha256}>
            PR の作成をやり直す
          </Button>
        </Row>
      )}
      {task.status === "failed" && (
        <Row>
          <Button icon="refresh" onClick={() => retry.mutate(task.id)} disabled={busy}>
            再試行を依頼
          </Button>
          <Button variant="danger" icon="trash" onClick={open} disabled={busy}>
            {discardLabel ?? "破棄して閉じる"}
          </Button>
        </Row>
      )}
      {error && <ErrorMessage message={`操作できませんでした。${error.message}`} />}
      <Dialog open={confirming} title={`タスク ${taskNumber(task.id)} を破棄しますか?`} onClose={() => setConfirming(false)}>
        <Text>差分は表示できなくなり、元に戻せません。</Text>
        <Row>
          <Button
            variant="danger"
            icon="trash"
            disabled={busy}
            onClick={() => discard.mutate(task.id, { onSettled: () => setConfirming(false) })}
          >
            破棄する
          </Button>
          <Button onClick={() => setConfirming(false)}>キャンセルする</Button>
        </Row>
      </Dialog>
    </Stack>
  );
}
