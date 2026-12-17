import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { api } from "../api";
import { isLegacyLibraryPath, isSignedOpenList } from "../prepareLibrary";
import { IClose, IRefresh, IPlayF } from "../icons";
import { useDirectRecovery } from "../useDirectRecovery";
import { useStore } from "../store";
import type { CloudTask } from "../cloudDownloadsApi";
import { action, sizeText } from "./CloudTaskView";

// Keep a small set of numeric positions per account, never a signed URL, magnet or filename.
function savePosition(key: string, id: string, video: HTMLVideoElement) {
  if (!Number.isFinite(video.duration) || video.duration <= 0 || video.readyState < 1) return;
  try {
    const entries = JSON.parse(localStorage.getItem(key) || "{}");
    delete entries[id];
    if (video.currentTime >= 5 && video.currentTime < video.duration - 5) entries[id] = Math.floor(video.currentTime);
    localStorage.setItem(key, JSON.stringify(Object.fromEntries(Object.entries(entries).slice(-80))));
  } catch { /* Playback is also available with storage disabled. */ }
}

export default function CloudPlayer({ task, onClose, onAlternative }: { task: CloudTask; onClose: () => void; onAlternative?: () => void }) {
  const { user } = useStore();
  const dialog = useRef<HTMLDialogElement>(null);
  const video = useRef<HTMLVideoElement>(null);
  const started = useRef<HTMLVideoElement | null>(null);
  const [index, setIndex] = useState(0);
  const [rate, setRate] = useState(1);
  const [buffering, setBuffering] = useState(true);
  const [resume, setResume] = useState(0);
  const file = task.files[index];
  const resolvePublic = !!(task.library && file.work_id && file.episode);
  const [resolved, setResolved] = useState<{ file: string; url: string }>();
  const [resolveFailed, setResolveFailed] = useState(false);
  const [resolveTry, setResolveTry] = useState(0);
  const resolveAddress = useCallback(async () => {
    const { video_url: address } = await api.play(file.work_id!, file.episode!);
    if (!isSignedOpenList(address) && !isLegacyLibraryPath(address)) throw new Error("暂无播放地址");
    return address;
  }, [file.work_id, file.episode]);
  const media = resolvePublic ? (resolved?.file === file.url ? resolved.url : "") : file.url;
  useEffect(() => {
    setResolveFailed(false);
    if (!resolvePublic) return;
    let current = true;
    void resolveAddress().then(url => {
      if (current) setResolved({ file: file.url, url });
    }).catch(() => { if (current) setResolveFailed(true); });
    return () => { current = false; };
  }, [resolvePublic, resolveAddress, file.url, resolveTry]);
  const direct = useDirectRecovery(video, media, true, undefined,
    isSignedOpenList(media) ? resolveAddress : undefined);
  const failed = resolveFailed || direct.phase === "failed";
  const key = "cilihub.cloud.position." + user?.id;
  const id = task.library ? "library/" + file.url.match(/^\/media\/library\/(\d+)$/)?.[1] : task.id + "/" + index;
  useEffect(() => {
    const el = dialog.current!;
    el.showModal();
    return () => el.close();
  }, []);
  useLayoutEffect(() => {
    const el = video.current!;
    const remember = () => savePosition(key, id, el);
    const checkpoint = window.setInterval(() => { if (!el.paused && !el.seeking) remember(); }, 10000);
    window.addEventListener("pagehide", remember);
    return () => {
      window.clearInterval(checkpoint);
      window.removeEventListener("pagehide", remember);
      remember();
      el.pause();
    };
  }, [key, id]);

  function start(el: HTMLVideoElement) {
    el.playbackRate = rate;
    if (started.current === el) return;
    started.current = el;
    try {
      const position = Number(JSON.parse(localStorage.getItem(key) || "{}")[id]);
      if (position >= 5 && position < el.duration - 5) {
        el.currentTime = position;
        setResume(position);
      }
    } catch { /* Invalid or unavailable local storage. */ }
  }

  function ready() {
    setBuffering(false);
  }

  function change(next: number) {
    setBuffering(true);
    setResume(0);
    setResolved(undefined);
    setIndex(next);
  }

  return <dialog ref={dialog} onCancel={onClose} onKeyDown={e => e.stopPropagation()} aria-label="视频预览"
    className="m-auto max-h-[90dvh] w-[min(92vw,880px)] overflow-y-auto rounded-(--r-lg) bg-s1 text-on backdrop:bg-black/75">
    <div className="flex items-center gap-3 py-2 pl-4 pr-2">
      <h2 className="min-w-0 flex-1 break-all text-sm font-semibold">{file.name}</h2>
      <button className={action + " hover:bg-s3"} aria-label="关闭视频" onClick={onClose}><IClose size={17} /></button>
    </div>
    <div className="relative bg-black">
    <video ref={video} key={file.url} className="block aspect-video max-h-[60dvh] w-full" src={media || undefined}
      autoPlay playsInline controls preload="metadata" onLoadedMetadata={e => start(e.currentTarget)}
      onPause={e => savePosition(key, id, e.currentTarget)} onEnded={e => { savePosition(key, id, e.currentTarget); setResume(0); }}
      onWaiting={() => setBuffering(true)} onPlaying={ready} onCanPlay={ready}
      />
    {(buffering || direct.phase === "refreshing") && !failed && <div className="pointer-events-none absolute inset-0 flex items-center justify-center" role="status">
      <span className="flex items-center gap-2 rounded-full bg-black/75 px-4 py-2 text-sm text-white">
        <IRefresh className="motion-safe:animate-spin" size={15} />{direct.phase === "refreshing" ? "正在重新连接…" : direct.phase === "slow" ? "网络较慢，正在缓冲…" : "正在缓冲…"}
      </span>
    </div>}
    </div>
    {failed ? <div className="flex flex-wrap items-center justify-between gap-2 p-3 text-sm" role="alert">
      暂时无法播放，请重试或更换资源。
      {onAlternative && <button className={action + " text-primary"} onClick={onAlternative}>找备用源</button>}
      <button className={action + " bg-s3"} onClick={() => { setBuffering(true); if (resolveFailed) setResolveTry(n => n + 1); else direct.retry(); }}><IRefresh size={15} />重新播放</button>
    </div> : <div className="flex flex-wrap items-center gap-2 px-3 py-2 text-[13px]">
      {resume > 0 ? <button className={action + " text-primary"} onClick={() => {
        if (video.current) video.current.currentTime = 0;
        setResume(0);
      }}>从头播放</button> : <span className="text-mut">{sizeText(file.size)}</span>}
      <label className="ml-auto flex items-center gap-2">倍速
        <select className="min-h-10 rounded-(--r-ctl) bg-s3 px-2" value={rate}
          onChange={e => { const n = Number(e.target.value); setRate(n); if (video.current) video.current.playbackRate = n; }}>
          {[0.75, 1, 1.25, 1.5, 2].map(n => <option key={n} value={n}>{n}×</option>)}
        </select>
      </label>
      {index + 1 < task.files.length && <button className={action + " bg-s3"} onClick={() => change(index + 1)}><IPlayF size={13} />下一个</button>}
    </div>}
    {task.files.length > 1 && <div className="grid max-h-44 gap-1 overflow-y-auto border-t border-on/10 p-2">
      {task.files.map((f, i) => <button key={f.url} aria-pressed={i === index}
        className="flex min-h-10 items-center justify-between gap-3 rounded-(--r-sm) px-3 text-left text-sm hover:bg-s3 aria-pressed:bg-pc aria-pressed:text-on-pc"
        onClick={() => { if (i !== index) change(i); }}>
        <span className="break-all">{f.name}</span><span className="shrink-0 text-xs">{sizeText(f.size)}</span>
      </button>)}
    </div>}
  </dialog>;
}
