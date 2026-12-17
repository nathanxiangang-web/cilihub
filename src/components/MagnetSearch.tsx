import { useEffect, useRef, useState } from "react";
import { cloudEndpoint, cloudRequest, queueCloudDownload, type CloudTask, type Matches } from "../cloudDownloadsApi";
import { useCloudTasks } from "../useCloudTasks";
import { useStore } from "../store";
import { ICloudDownload, IDownload, IRefresh } from "../icons";
import CloudPlayer from "./CloudPlayer";
import { action, PlayButton, preparePlayback, sizeText, TaskStatus } from "./CloudTaskView";

type Hit = { id: string; title: string; filename: string; magnet: string; size: string; mp4_bytes?: number; name_match?: boolean };
type SearchStatus = { state: string; items: Hit[]; cached?: boolean; cursor?: number };

// Evidence tiers, not probabilities. Preserve the crawler order for tied results.
function priority(item: Hit, task?: CloudTask) {
  if (!task) return item.name_match ? 60 : item.mp4_bytes ? 50 : 40;
  if (task.state === "ready" && task.files.length) return 100;
  if (task.idle_minutes) return 10;
  if (["ready", "failed", "no_mp4", "cancelled"].includes(task.state)) return 0;
  if ((task.bytes_per_second ?? 0) > 0 || ["indexing", "publishing"].includes(task.state)) return 80;
  if (task.state === "downloading" && (task.peers ?? 0) > 0) return 70;
  return 30;
}

export default function MagnetSearch({ query, active, onRunningChange, excludeTask, repeat = 0 }: {
  excludeTask?: number;
  repeat?: number;
  active: boolean;
  query: string;
  onRunningChange: (running: boolean) => void;
}) {
  const [running, setRunning] = useState(true);
  const [searched, setSearched] = useState(false);
  const [library, setLibrary] = useState<CloudTask[]>([]);
  const [cached, setCached] = useState(false);
  const [retry, setRetry] = useState(0);
  const [items, setItems] = useState<Hit[]>([]);
  const [notice, setNotice] = useState("");
  const { push } = useStore();
  const [player, setPlayer] = useState<CloudTask>();
  const [queued, setQueued] = useState<Record<string, CloudTask>>({});
  const hashes = items.map(hit => hit.id).join(",");
  const { data, error, refresh } = useCloudTasks<Matches>(active, hashes ? "matches:" + hashes : "");
  // Keep checked rows usable while the next batch of hashes is being matched.
  const [checked, setChecked] = useState<{ hashes: string; data: Matches }>();
  useEffect(() => { if (data) setChecked({ hashes, data }); }, [hashes, data]);
  const prior = checked && hashes.startsWith(checked.hashes + ",") ? checked : undefined;
  const matches = data ?? prior?.data;
  const known = (id: string) => !!data || !!prior?.hashes.split(",").includes(id);
  useEffect(() => { if (!active) setPlayer(undefined); }, [active]);
  const [queueNotice, setQueueNotice] = useState("");
  const [queueing, setQueueing] = useState<string>();
  const submission = useRef<AbortController | null>(null);

  useEffect(() => {
    const job = new AbortController();
    setRunning(true);
    setNotice("");
    setCached(false);
    setSearched(false);
    setItems([]);
    setChecked(undefined);
    onRunningChange(true);
    const endpoint = cloudEndpoint + "/search";
    async function search() {
      try {
        void cloudRequest<{ videos: CloudTask[] }>(cloudEndpoint + "/library", {
          method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ query }), signal: job.signal,
        }).then(({ videos }) => {
          if (!job.signal.aborted) setLibrary(videos);
        }).catch(() => { /* The crawler can still return results independently. */ });
        const initial = await cloudRequest<SearchStatus & { key: string }>(endpoint, {
          method: "POST", headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ query, refresh: retry + repeat > 0 }), signal: job.signal,
        });
        if (job.signal.aborted) return;
        if (initial.state === "done") {
          setItems(initial.items);
          setSearched(true);
          setCached(!!initial.cached);
          return;
        }
        const { key } = initial;
        const deadline = Date.now() + 180000;
        let cursor = 0;
        while (!job.signal.aborted) {
          const sent = Date.now();
          const result = await cloudRequest<SearchStatus>(`${endpoint}/${encodeURIComponent(key)}?after=${cursor}`, { signal: job.signal });
          if (job.signal.aborted) return;
          setItems(result.items);
          if (result.state !== "running") {
            if (result.state === "done") setSearched(true);
            else setNotice("磁力搜索中断，可以稍后重试。");
            return;
          }
          if (Date.now() >= deadline) {
            setNotice("搜索时间较长，可以先使用已返回的结果，或稍后再试。");
            return;
          }
          // A worker without long polling must not cause a tight request loop.
          const next = result.cursor ?? result.items.length;
          const delay = (next > cursor ? 150 : 1800) - (Date.now() - sent);
          cursor = next;
          if (delay > 0) await new Promise(resolve => window.setTimeout(resolve, delay));
        }
      } catch (error) {
        if (!job.signal.aborted) setNotice(error instanceof Error ? error.message : "磁力搜索失败");
      } finally {
        if (!job.signal.aborted) {
          setRunning(false);
          onRunningChange(false);
        }
      }
    }
    const start = window.setTimeout(() => void search(), 0);
    return () => {
      window.clearTimeout(start);
      job.abort();
      submission.current?.abort();
      onRunningChange(false);
    };
  }, [query, onRunningChange, retry, repeat]);

  useEffect(() => {
    if (active && library.length === 1) preparePlayback(library[0]);
  }, [active, library]);

  async function choose(item: Hit) {
    if (submission.current || !known(item.id) || !matches?.enabled || error || matches.matches[item.id] || queued[item.id]) return;
    const job = new AbortController();
    submission.current = job;
    setQueueing(item.id);
    setQueueNotice("");
    try {
      const result = await queueCloudDownload(item.magnet, item.title, job.signal);
      if (job.signal.aborted) return;
      setQueued(prev => ({ ...prev, [item.id]: result.task }));
      refresh();
      setQueueNotice(result.created ? "已加入云下载，进度会自动更新。" : "已找到现有任务，无需重复提交。");
    } catch (error) {
      if (!job.signal.aborted) setQueueNotice(error instanceof Error ? error.message : "加入云下载失败");
    } finally {
      submission.current = null;
      if (!job.signal.aborted) setQueueing(undefined);
    }
  }

  const taskFor = (item: Hit) => matches?.matches[item.id] || queued[item.id];
  const seen = new Set(library.map(video => video.files[0].url));
  const hits = items.filter(item => {
    const match = taskFor(item);
    if (excludeTask && (!known(item.id) || match?.id === excludeTask)) return false;
    if (prior && !known(item.id) && !error) return false;
    const url = match?.library && match.files[0]?.url;
    if (url && seen.has(url)) return false;
    if (url) seen.add(url);
    return true;
  }).sort((a, b) => priority(b, taskFor(b)) - priority(a, taskFor(a)));

  return <section className="mx-auto mb-4 max-w-3xl" aria-label="磁力搜索结果">
    <header className="mb-3 flex items-center justify-between gap-3 pt-2">
      <div className="min-w-0">
        {!excludeTask && <h2 className="truncate text-lg font-bold">{query}</h2>}
        <p className="mt-1 text-[13px] text-mut" role="status">
          {running ? (items.length ? "继续查找中" : "正在搜索磁力") : excludeTask ? "备用资源" : "搜索结果"} · {hits.length + library.length} 条{cached && " · 最近结果"}
          {running && <span className="ml-2 inline-block h-2 w-2 animate-pulse rounded-full bg-primary" />}
        </p>
      </div>
      {!excludeTask && <button className={action + " bg-s3 text-on"} onClick={() => push({ kind: "cloud" })}><ICloudDownload size={18} />我的下载</button>}
    </header>
    {library.length > 0 && <section aria-label="片库直达" className="mb-5">
      <h3 className="mb-2 text-sm font-semibold text-mint">片库可直接播放 · {library.length}</h3>
      <ul className="divide-y divide-on/10 rounded-(--r-lg) bg-s1">
        {library.map(task => <li className="flex items-center gap-3 p-4 sm:p-5" key={task.files[0].url}>
          <div className="min-w-0 flex-1">
            <p className="break-all text-[15px] font-semibold leading-6">{task.title}</p>
            <TaskStatus task={task} />
          </div>
          <PlayButton task={task} onPlay={setPlayer} />
        </li>)}
      </ul>
    </section>}
    {!excludeTask && (cached || notice) && !running && <button type="button" className={action + " mb-2 bg-s3"} onClick={() => setRetry(n => n + 1)}><IRefresh size={15} />重新搜索</button>}
    {notice && <p className="mb-3 text-sm text-mut" role="status">{notice}</p>}
    {excludeTask && !matches && !error && items.length > 0 && <p className="mb-2 text-sm text-mut">正在排除已有任务…</p>}
    {searched && (!excludeTask || !items.length || data) && !hits.length && !library.length && <p className="rounded-(--r-lg) bg-s1 px-4 py-8 text-center text-sm text-mut">{excludeTask ? "暂无其他资源，试试更短的关键词。" : "未找到可用视频，试试更短的片名或资源编号。"}</p>}
    {running && items.length === 0 && <p className="rounded-(--r-lg) bg-s1 p-4 text-sm text-mut">{library.length ? "正在查找其他磁力资源…" : "正在核对文件名和大小，找到的结果会逐条显示。"}</p>}
    {queueNotice && <p className="mb-3 text-sm" role="status">{queueNotice}</p>}
    {(error || (data?.unavailable_reason && items.some(item => !data.matches[item.id]))) && <div className="mb-3 flex flex-wrap items-center justify-between gap-2 rounded-(--r-md) bg-s1 px-3 py-2 text-sm text-amber" role="alert">
      {error || data?.unavailable_reason}
      <button type="button" className={action + " text-on"} onClick={refresh}><IRefresh size={15} />刷新</button>
    </div>}
    {!!hits.length && <div className="mb-2 flex items-center justify-between gap-2">
      <h3 className="text-sm font-semibold text-on">{library.length ? "其他磁力资源" : "磁力资源"} · {hits.length}</h3>
      {hits.length > 1 && <span className="text-[13px] text-mut">可播、活跃资源优先</span>}
    </div>}
    <ul aria-label="磁力资源" className="divide-y divide-on/10 rounded-(--r-lg) bg-s1">
      {hits.map(item => {
        const task = taskFor(item);
        return <li key={item.id} className="flex items-center gap-3 p-4 sm:gap-5 sm:p-5">
          <div className="min-w-0 flex-1">
            <h3 className="break-all text-[15px] font-semibold leading-6">{item.title}</h3>
            {item.filename && item.filename.replace(/\.mp4$/i, "") !== item.title && <p className="mt-1 break-all text-[13px] text-mut">{item.filename}</p>}
            {task ? <TaskStatus task={task} /> : <p className="mt-1 text-[13px] text-mut">{item.mp4_bytes
              ? <><span className="font-medium text-on">{item.name_match ? "MP4 文件名匹配" : "清单含 MP4"}</span> · {sizeText(item.mp4_bytes)}</>
              : <>{item.size ? "共 " + item.size + " · " : ""}单片大小未知</>}</p>}
          </div>
          {task ? <PlayButton task={task} onPlay={setPlayer} /> :
            <button type="button" disabled={!!queueing || !known(item.id) || !matches?.enabled || !!error}
              className={action + " bg-primary text-on-primary"} onClick={() => void choose(item)}>
              <IDownload size={16} />{queueing === item.id ? "提交中" : "下载"}
            </button>}
        </li>;
      })}
    </ul>
    {active && player && <CloudPlayer task={player} onClose={() => setPlayer(undefined)} />}
  </section>;
}
