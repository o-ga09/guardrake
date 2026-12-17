import type { TaskStatus } from "./api/schemas";

export type Tone = "success" | "danger" | "warning" | "info" | "neutral";

/** 状態は必ず語で示す(00-overview.md)。 */
export const statusLabels: Record<TaskStatus, { label: string; tone: Tone }> = {
  queued: { label: "待機中", tone: "neutral" },
  running: { label: "稼働中", tone: "success" },
  testing: { label: "稼働中(テスト中)", tone: "success" },
  awaiting_approval: { label: "承認待ち", tone: "warning" },
  approved: { label: "承認済み", tone: "info" },
  completed: { label: "完了", tone: "neutral" },
  failed: { label: "失敗", tone: "danger" },
  discarded: { label: "破棄", tone: "neutral" },
  expired: { label: "期限切れ", tone: "neutral" },
};

export const sandboxLabels: Record<TaskStatus, string> = {
  queued: "起動待ち",
  running: "稼働中",
  testing: "稼働中",
  awaiting_approval: "凍結中(承認待ち)",
  approved: "完了(破棄済み)",
  completed: "完了(破棄済み)",
  failed: "失敗",
  discarded: "破棄済み",
  expired: "期限切れ(破棄済み)",
};

export const taskNumber = (id: string) => `#${id.replace(/^task_/, "")}`;

export function duration(seconds: number | null): string {
  if (seconds === null) return "—";
  return `${Math.floor(seconds / 60)}m ${String(seconds % 60).padStart(2, "0")}s`;
}

export const percent = (rate: number | null) => (rate === null ? "—" : `${(rate * 100).toFixed(1)}%`);

// 静的な書き出しでは ID ごとのページを作れないので、クエリで渡す。
export const taskHref = (id: string) => `/chat/detail?id=${encodeURIComponent(id)}`;

export const gigabytes = (mib: number | null) => (mib === null ? "—" : (mib / 1024).toFixed(1));

function parts(iso: string, timeZone: string) {
  const format = new Intl.DateTimeFormat("en-CA", {
    timeZone,
    year: "numeric",
    month: "2-digit",
    day: "2-digit",
    hour: "2-digit",
    minute: "2-digit",
    second: "2-digit",
    hourCycle: "h23",
  });
  return Object.fromEntries(format.formatToParts(new Date(iso)).map((p) => [p.type, p.value]));
}

export function clock(iso: string, timeZone = "Asia/Tokyo"): string {
  const p = parts(iso, timeZone);
  return `${p.hour}:${p.minute}`;
}

/** 今日・昨日は語と時刻、それより前は「12/10 16:40」。 */
export function dateTime(iso: string, now = new Date(), timeZone = "Asia/Tokyo"): string {
  const then = parts(iso, timeZone);
  const day = (p: Record<string, string>) => `${p.year}-${p.month}-${p.day}`;
  const time = `${then.hour}:${then.minute}`;
  if (day(then) === day(parts(now.toISOString(), timeZone))) return `今日 ${time}`;
  const yesterday = new Date(now.getTime() - 24 * 60 * 60 * 1000);
  if (day(then) === day(parts(yesterday.toISOString(), timeZone))) return `昨日 ${time}`;
  return `${then.month}/${then.day} ${time}`;
}

/** 監査ログ用。秒まで示す。 */
export function dateTimeSeconds(iso: string, now = new Date(), timeZone = "Asia/Tokyo"): string {
  return `${dateTime(iso, now, timeZone)}:${parts(iso, timeZone).second}`;
}
