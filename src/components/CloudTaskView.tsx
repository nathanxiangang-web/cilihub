import { ICheck, IClock, IInfo, IPlayF } from "../icons";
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
  const progress = moving && task.progress != null ? Math.max(0, Math.min(100, Math.round(task.progress))) : null;
  const Icon = playing ? ICheck : moving ? IClock : IInfo;
  const note = task.message === "私人目录待恢复" ? "等待私人目录恢复，系统会自动重试。" : task.message;
  const label = task.state === "ready" && !playing ? "无可用视频" : labels[task.state] || "处理中";
  return <div className="mt-1.5 text-[13px]">
    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
      <span className={`inline-flex items-center gap-1 font-semibold ` + (playing ? "text-mint" : moving ? "text-primary" : "text-danger")}>
        <Icon size={15} /> {label}{progress !== null && ` · ` + progress + "%"}
      </span>
      {playing ? <span className="text-mut">{task.files.length === 1 ? sizeText(task.files[0].size) : task.files.length + " 个视频"}</span>
        : note && note !== label && note !== "115 " + label && <span className="break-words text-mut">{note}</span>}
    </div>
    {progress !== null && <progress className="cloud-progress mt-2 block h-1.5 w-full overflow-hidden rounded-full" max={100} value={progress} aria-label={task.title + " 下载进度"} />}
  </div>;
}

export function PlayButton({ task, onPlay }: { task: CloudTask; onPlay: (task: CloudTask) => void }) {
  if (task.state !== "ready" || !task.files.length) return null;
  return <button type="button" className={action + " bg-primary text-on-primary"} onClick={() => onPlay(task)}>
    <IPlayF size={15} />{task.library ? "片库播放" : task.files.length === 1 ? "播放" : "选集播放"}
  </button>;
}
