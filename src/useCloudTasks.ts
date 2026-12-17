import { useEffect, useState } from "react";
import { cloudEndpoint, cloudRequest, isActive, type CloudList, type Matches } from "./cloudDownloadsApi";

// The request key changes with the page, filter or search hits. Never show another key's response.
export function useCloudTasks<T extends CloudList | Matches>(active: boolean, key: string) {
  const [last, setLast] = useState<{ key: string; result: T }>();
  const [failure, setFailure] = useState<{ key: string; message: string }>();
  const [refreshId, setRefreshId] = useState(0);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    if (!active || !key) return;
    let timer: number | undefined;
    let job: AbortController | undefined;
    let retries = 0;

    async function load() {
      if (document.hidden) return;
      const request = new AbortController();
      job = request;
      setLoading(true);
      const match = key.startsWith("matches:");
      try {
        const result = await cloudRequest<T>(cloudEndpoint + (match ? "/matches" : key), {
          signal: request.signal,
          ...(match && {
            method: "POST", headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ hashes: key.slice(8).split(",") }),
          }),
        });
        if (request.signal.aborted) return;
        retries = 0;
        setLast({ key, result });
        setFailure(undefined);
        const tasks = "tasks" in result ? result.tasks : Object.values(result.matches);
        if (tasks.some(isActive) || ("focused" in result && result.focused && isActive(result.focused))) timer = window.setTimeout(load, result.enabled ? 15000 : 120000);
      } catch (e) {
        if (request.signal.aborted) return;
        setFailure({ key, message: e instanceof Error ? e.message : "任务读取失败" });
        if (retries < 2) timer = window.setTimeout(load, 30000 * ++retries);
      } finally {
        if (!request.signal.aborted) setLoading(false);
      }
    }
    function stop() { job?.abort(); window.clearTimeout(timer); }
    function visibility() { stop(); if (!document.hidden) void load(); }
    document.addEventListener("visibilitychange", visibility);
    void load();
    return () => { stop(); document.removeEventListener("visibilitychange", visibility); };
  }, [active, key, refreshId]);

  return {
    data: last?.key === key ? last.result : undefined,
    error: failure?.key === key ? failure.message : "",
    loading, refresh: () => setRefreshId(v => v + 1),
  };
}
