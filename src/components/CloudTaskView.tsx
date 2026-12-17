import { ICheck, IClock, IInfo, IPlayF } from "../icons";
import { api } from "../api";
import { preconnectOpenList, prepareLibrary } from "../prepareLibrary";
import { isActive, type CloudTask } from "../cloudDownloadsApi";

export const action = "inline-flex min-h-10 shrink-0 items-center justify-center gap-1.5 rounded-(--r-ctl) px-3.5 text-sm font-semibold pressable disabled:opacity-50";
const labels: Record<string, string> = {
  queued: "排队中", submitting: "正在提交", provider_queued: "等待下载", downloading: "下载中",
  indexing: "检查文件", publishing: "整理中", uncertain: "核对中", failed: "下载失败",
  no_mp4: "无可用视频", ready: "可播放", cancelled: "已取消",
};

export function sizeText(size: number) {
  return size >= 2 ** 30 ? (size / 2 ** 30).toFixed(2) + " GiB" : Math.round(size / 2 ** 20) + " MiB";
}

export function TaskStatus({ task }: { task: CloudTask }) {
  const playing = task.state === "ready" && task.files.length > 0;
  const moving = isActive(task);
  const idle = !!task.idle_minutes;
  const speed = task.bytes_per_second;
  const transfer = speed == null ? "" : speed >= 2 ** 20 ? (speed / 2 ** 20).toFixed(1) + " MiB/s"
    : speed >= 1024 ? Math.round(speed / 1024) + " KiB/s" : speed + " B/s";
  const progress = moving && task.progress != null ? Math.max(0, Math.min(100, Math.round(task.progress))) : null;
  const Icon = playing ? ICheck : moving ? IClock : IInfo;
  const note = task.message === "私人目录待恢复" ? "等待私人目录恢复，系统会自动重试。" : task.message;
  const label = idle ? (task.peers === 0 ? "等待来源" : "暂无进度") : task.state === "ready" && !playing ? "无可用视频" : labels[task.state] || "处理中";
  return <div className="mt-1.5 text-[13px]">
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span className={`inline-flex items-center gap-1 font-semibold ` + (playing ? "text-mint" : idle ? "text-amber" : moving ? "text-primary" : "text-danger")}>
        <Icon size={15} /> {label}{progress !== null && ` · ` + progress + "%"}
      </span>
      {playing ? <span className="text-mut">{task.files.length === 1 ? sizeText(task.files[0].size) : task.files.length + " 个视频"}</span>
        : task.state === "downloading" && transfer ? <span className="text-mut">{transfer}{task.peers != null && ` · ${task.peers} 个来源`}</span>
        : note && note !== label && note !== "115 " + label && <span className="break-words text-mut">{note}</span>}
    </div>
    {idle && <p className="mt-1 text-amber">已连续 {task.idle_minutes} 分钟没有进度</p>}
    {progress !== null && <progress className="cloud-progress mt-2 block h-1.5 w-full overflow-hidden rounded-full" max={100} value={progress} aria-label={task.title + " 下载进度"} />}
  </div>;
}

// Ask for the origin only. Neither a signature nor video data is fetched here.
export function preparePlayback(task: CloudTask) {
  const file = task.files[0];
  if (!task.library || !file || document.hidden) return;
  if (file.work_id && file.episode) {
    void api.play(file.work_id, file.episode, "prepare").then(info => {
      if (info.openlist_origin) preconnectOpenList(info.openlist_origin);
    }).catch(() => {});
  } else {
    void prepareLibrary(file.url);
  }
}

export function PlayButton({ task, onPlay }: { task: CloudTask; onPlay: (task: CloudTask) => void }) {
  if (task.state !== "ready" || !task.files.length) return null;
  return <button type="button" className={action + " bg-primary text-on-primary"} onFocus={() => preparePlayback(task)} onPointerEnter={e => { if (e.pointerType === "mouse") preparePlayback(task); }} onClick={() => onPlay(task)}>
    <IPlayF size={15} />{task.library ? "片库播放" : task.files.length === 1 ? "播放" : "选集播放"}
  </button>;
}
