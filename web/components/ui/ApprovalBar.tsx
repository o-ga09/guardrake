import { Button } from "./Button";

/** ボタンの順序は「承認 → 修正依頼 → 破棄」で固定(00-overview.md)。 */
export function ApprovalBar({
  onApprove,
  onRevise,
  onDiscard,
  disabled,
  reviseLabel = "修正を依頼",
  discardLabel = "破棄して閉じる",
}: {
  onApprove: () => void;
  onRevise: () => void;
  onDiscard: () => void;
  disabled?: boolean;
  reviseLabel?: string;
  discardLabel?: string;
}) {
  return (
    <div className="flex flex-wrap gap-3">
      <Button variant="success" icon="check" onClick={onApprove} disabled={disabled}>
        承認して PR を作成
      </Button>
      <Button icon="refresh" onClick={onRevise} disabled={disabled}>
        {reviseLabel}
      </Button>
      <Button variant="danger" icon="trash" onClick={onDiscard} disabled={disabled}>
        {discardLabel}
      </Button>
    </div>
  );
}
