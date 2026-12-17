import { useEffect, useRef, useState, type FormEvent } from "react";
import { IBack, ICloudDownload, IInfo, ILink, IRefresh } from "../icons";
import { useStore } from "../store";
import { isActive, queueCloudDownload, type CloudList, type CloudTask } from "../cloudDownloadsApi";
import { useCloudTasks } from "../useCloudTasks";
import AlternateSources from "../components/AlternateSources";
import CloudPlayer from "../components/CloudPlayer";
import { action, PlayButton, TaskStatus } from "../components/CloudTaskView";

const filters = [
  ["all", "全部", "还没有下载任务"],
  ["active", "进行中", "当前没有进行中的任务"],
  ["ready", "可播放", "还没有可播放的视频"],
  ["issue", "异常", "没有异常任务"],
] as const;
type Filter = typeof filters[number][0];

function PrivateDownloads({ active }: { active: boolean }) {
  const [alternative, setAlternative] = useState<CloudTask>();
  const [filter, setFilter] = useState<Filter>("all");
  const [cursors, setCursors] = useState<number[]>([0]);
  const cursor = cursors[cursors.length - 1];
  const [submitted, setSelected] = useState<CloudTask>();
  const focus = submitted ? "&focus=" + submitted.id : "";
  const { data, error, loading, refresh } = useCloudTasks<CloudList>(active && !alternative, `?before=${cursor}&filter=${filter}${focus}`);
  const [magnet, setMagnet] = useState("");
  const [busy, setBusy] = useState(false);
  const [notice, setNotice] = useState("");
  const [player, setPlayer] = useState<CloudTask>();
  const submitting = useRef<AbortController | null>(null);
  useEffect(() => () => submitting.current?.abort(), []);
  useEffect(() => { if (!active) setPlayer(undefined); }, [active]);

  function chooseFilter(key: Filter) {
    setFilter(key);
    setCursors([0]);
    setSelected(undefined);
    setNotice("");
  }

  async function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!data?.enabled || submitting.current || !magnet.trim()) return;
    const job = new AbortController();
    submitting.current = job;
    setBusy(true);
    setNotice("");
    try {
      const { task, created } = await queueCloudDownload(magnet.trim(), undefined, job.signal);
      if (job.signal.aborted) return;
      chooseFilter("all");
      setSelected(task);
      setMagnet("");
      setNotice(created ? "已加入下载队列" : "已找到相同链接的任务，无需再次下载");
      refresh();
    } catch (e) {
      if (!job.signal.aborted) setNotice(e instanceof Error ? e.message : "提交失败");
    } finally {
      submitting.current = null;
      if (!job.signal.aborted) setBusy(false);
    }
  }

  if (alternative) return <AlternateSources task={alternative} active={active} close={() => setAlternative(undefined)} />;

  function taskAction(task: CloudTask) {
    if (task.idle_minutes || task.state === "failed" || task.state === "no_mp4") {
      return <button type="button" className={action + " bg-s3 text-primary"} onClick={() => setAlternative(task)}>找备用源</button>;
    }
    return <PlayButton task={task} onPlay={setPlayer} />;
  }

  const tasks = data?.tasks ?? [];
  // A resubmitted link can belong to a much older page.
  const selected = data?.focused ?? submitted;
  const outside = selected && !tasks.some(t => t.id === selected.id);
  return <>
    <form onSubmit={submit} className="rounded-(--r-lg) bg-s1 p-4 sm:p-5">
      <label htmlFor="cloud-magnet" className="mb-3 flex items-center gap-2 text-[15px] font-semibold">
        <ILink size={17} className="text-primary" />新建磁力下载
      </label>
      <div className="flex gap-2">
        <input id="cloud-magnet" type="text" inputMode="url" autoComplete="off" spellCheck={false}
          placeholder="粘贴 magnet:? 开头的链接" maxLength={8192} required value={magnet} disabled={busy}
          onChange={event => setMagnet(event.target.value)}
          className="h-11 min-w-0 flex-1 rounded-(--r-ctl) bg-s3 px-3 text-sm text-on placeholder:text-dim focus:outline-2 focus:outline-primary" />
        <button type="submit" disabled={!data?.enabled || busy || !magnet.trim()}
          className={action + " bg-primary text-on-primary"}>{busy ? "提交中…" : "添加任务"}</button>
      </div>
      {data && !data.enabled ? <div role="alert" className="mt-3 flex items-start gap-2 text-[13px] text-amber">
        <IInfo size={16} className="mt-0.5 shrink-0" />{data.unavailable_reason || "此站点尚未启用私人云下载。"}
      </div> : <p className="mt-3 text-xs leading-5 text-mut">支持 100 MiB 及以上的 MP4，自动跳过重复链接。</p>}
      {notice && <p role="status" className="mt-3 text-sm">{notice}</p>}
      {selected && outside && <div className="mt-3 flex items-center justify-between gap-3 border-t border-on/10 pt-3">
        <div className="min-w-0"><h3 className="break-all text-sm font-semibold">{selected.title}</h3><TaskStatus task={selected} /></div>
        {taskAction(selected)}
      </div>}
    </form>

    <div className="mb-3 mt-6 flex items-center justify-between gap-2">
      <h2 className="text-base font-bold">我的任务</h2>
      <div className="flex items-center gap-2">
        {data?.enabled && !error && (tasks.some(isActive) || (data.focused && isActive(data.focused))) && <span className="text-xs text-mut">自动更新中</span>}
        <button type="button" className={action + " bg-s3 text-on"} disabled={loading} onClick={refresh}>
          <IRefresh className={loading ? "animate-spin" : ""} size={15} />刷新
        </button>
      </div>
    </div>
    <div role="group" aria-label="筛选任务" className="mb-3 flex gap-1 border-b border-on/10">
      {filters.map(([key, label]) => <button key={key} type="button" aria-pressed={key === filter}
        className="min-h-11 flex-1 border-b-2 border-transparent text-sm font-medium text-mut hover:text-on aria-pressed:border-primary aria-pressed:font-semibold aria-pressed:text-primary sm:flex-none sm:px-5"
        onClick={() => chooseFilter(key)}>{label}</button>)}
    </div>
    {error && <p className="my-3 text-sm text-danger" role="alert">{error}</p>}
    {!data && !error && <p className="py-6 text-center text-sm text-mut" role="status">正在读取任务…</p>}
    {data && !error && !tasks.length && !outside && <div className="flex flex-col items-center gap-2 rounded-(--r-lg) bg-s1 py-12 text-sm text-mut">
      <ICloudDownload size={32} strokeWidth={1.4} className="text-dim" />
      {filters.find(([key]) => key === filter)?.[2]}
      {filter === "all" && <p className="text-xs">也可以在搜索页搜索磁力，直接选择资源。</p>}
    </div>}
    <ul className="divide-y divide-on/10 rounded-(--r-lg) bg-s1" aria-label="下载任务">
      {tasks.map(task => <li key={task.id} className="flex items-center justify-between gap-3 p-4 sm:gap-5 sm:px-5">
        <div className="min-w-0 flex-1">
          <h3 className="break-all text-[15px] font-semibold leading-6">{task.title}</h3>
          <TaskStatus task={task} />
        </div>
        {taskAction(task)}
      </li>)}
    </ul>
    <div className="mt-3 flex justify-between gap-2">
      {cursor > 0 && <button className={action + " bg-s3"} onClick={() => setCursors(c => c.slice(0, -1))}>上一页</button>}
      {data?.has_more && <button className={action + " ml-auto bg-s3"} onClick={() => {
        setCursors(c => [...c, tasks[tasks.length - 1].id]); setSelected(undefined); setNotice("");
      }}>更早的任务</button>}
    </div>
    {active && player && <CloudPlayer task={player} onClose={() => setPlayer(undefined)}
      onAlternative={() => { setAlternative(player); setPlayer(undefined); }} />}
  </>;
}

export default function CloudDownloads({ onBack, active }: { onBack: () => void; active: boolean }) {
  const { user, setLoginOpen } = useStore();
  return <section className="absolute inset-0 scroll-y bg-bg text-on">
    <div className="mx-auto max-w-3xl px-4 pb-20 pt-[calc(var(--sat,0px)+18px)] sm:px-6">
      <header className="mb-5 flex items-center gap-3">
        <button className={action + " bg-s3"} aria-label="返回" onClick={onBack}><IBack size={17} /></button>
        <h1 className="text-xl font-bold">云下载</h1>
      </header>
      {user ? <PrivateDownloads key={user.id} active={active} /> :
        <div className="rounded-(--r-lg) bg-s1 p-5">
          <p className="mb-3 text-sm text-mut">登录后即可提交磁力链接并查看私人下载。</p>
          <button className={action + " bg-primary text-on-primary"} onClick={() => setLoginOpen(true)}>登录</button>
        </div>}
    </div>
  </section>;
}
