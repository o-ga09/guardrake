"use client";

import { keepPreviousData, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api, type TaskFilter } from "./client";
import type { MessageRequest } from "./requests";
import type { Task, TaskStatus } from "./schemas";

const isActive = (status: TaskStatus) => status === "queued" || status === "running" || status === "testing" || status === "approved";

export const useSession = () => useQuery({ queryKey: ["session"], queryFn: api.session });
export const useDashboard = () => useQuery({ queryKey: ["dashboard"], queryFn: api.dashboard });
export const useClaude = () =>
  useQuery({
    queryKey: ["claude"],
    queryFn: api.claude,
    // ログインは別の関数が進めるので、終わるまで問い合わせる。
    refetchInterval: (q) =>
      ["starting", "waiting_code", "verifying"].includes(q.state.data?.status ?? "") ? 2_000 : false,
  });
export const useIntegrations = () => useQuery({ queryKey: ["integrations"], queryFn: api.integrations });
export const useSandbox = () => useQuery({ queryKey: ["sandbox"], queryFn: api.sandbox });
export const useSecurity = () => useQuery({ queryKey: ["security"], queryFn: api.security });
export const useEgressRequests = () => useQuery({ queryKey: ["egress-requests"], queryFn: api.egressRequests });
export const useTriggers = () => useQuery({ queryKey: ["triggers"], queryFn: api.triggers });
export const useArtifacts = () => useQuery({ queryKey: ["artifacts"], queryFn: api.artifacts });
export const useAutofix = () => useQuery({ queryKey: ["autofix"], queryFn: api.autofix });
export const useSettings = () => useQuery({ queryKey: ["settings"], queryFn: api.settings });

export const useTasks = (filter: TaskFilter) =>
  useQuery({
    queryKey: ["tasks", filter],
    queryFn: () => api.tasks(filter),
    placeholderData: keepPreviousData,
  });

export const useTask = (taskId: string | null | undefined) =>
  useQuery({
    queryKey: ["task", taskId],
    queryFn: () => api.task(taskId!),
    enabled: !!taskId,
    // 画面への配信方式(WebSocket か SSE)は未決定なので、実行中は問い合わせる。
    refetchInterval: (q) => {
      const task: Task | undefined = q.state.data;
      return task && isActive(task.status) ? 3_000 : false;
    },
  });

/** 操作のたびに 1 件だけ取り出す。 */
export function useFetchTask() {
  const client = useQueryClient();
  return (taskId: string) => client.fetchQuery({ queryKey: ["task", taskId], queryFn: () => api.task(taskId) });
}

/** 書き込みのあとは、表示中の問い合わせをすべて取り直す。 */
function useWrite<T, R>(mutationFn: (input: T) => Promise<R>) {
  const client = useQueryClient();
  return useMutation({ mutationFn, onSuccess: () => client.invalidateQueries() });
}

export const useSetTrigger = () => useWrite(api.setTrigger);
export const useCreateTask = () => useWrite(api.createTask);
export const useApproveTask = () => useWrite(api.approveTask);
export const useRetryTask = () => useWrite(api.retryTask);
export const useDiscardTask = () => useWrite(api.discardTask);
export const useSendMessage = (taskId: string) =>
  useWrite((message: MessageRequest) => api.sendMessage(taskId, message));
export const useStartClaudeLogin = () => useWrite(api.startClaudeLogin);
export const useSendClaudeCode = () => useWrite(api.sendClaudeCode);
export const useLogoutClaude = () => useWrite(api.logoutClaude);
export const useSaveSandbox = () => useWrite(api.saveSandbox);
export const useSaveSecurity = () => useWrite(api.saveSecurity);
export const useDecideEgressRequest = () => useWrite(api.decideEgressRequest);
export const useSaveSettings = () => useWrite(api.saveSettings);
