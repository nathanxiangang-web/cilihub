export const cloudEndpoint = "/api/cloud-downloads";

export type CloudFile = { name: string; size: number; url: string; work_id?: number; episode?: number };
export type CloudTask = {
  id: number; library?: boolean; title: string; state: string; message: string;
  progress: number | null; files: CloudFile[];
  bytes_per_second?: number; peers?: number; idle_minutes?: number;
};
type Capability = { enabled: boolean; unavailable_reason?: string };
export type CloudList = Capability & { tasks: CloudTask[]; focused?: CloudTask; has_more: boolean; history_count: number };
export type Matches = Capability & { matches: Record<string, CloudTask> };
export const isActive = (task: CloudTask) => !["ready", "failed", "no_mp4", "cancelled"].includes(task.state);

export async function cloudRequest<T>(url: string, options: RequestInit): Promise<T> {
  const response = await fetch(url, { credentials: "same-origin", cache: "no-store", ...options });
  if (response.status === 401) throw new Error("登录已过期，请重新登录。");
  const data = await response.json().catch(() => null);
  if (!response.ok || !data) throw new Error(data?.error || "云下载服务暂时不可用，请稍后重试。");
  return data as T;
}

export function queueCloudDownload(magnet: string, title: string | undefined, signal: AbortSignal) {
  return cloudRequest<{ created: boolean; task: CloudTask }>(cloudEndpoint, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ magnet, title }),
    signal,
  });
}
