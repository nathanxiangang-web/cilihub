import { useLayoutEffect, useRef, useState, type RefObject } from "react";

type Phase = "normal" | "slow" | "refreshing" | "failed";

// A video element reports a media error, not the HTTP status of a redirected
// request. Retry only once per selection, resolving a new signed address when available.
export function useDirectRecovery(
  ref: RefObject<HTMLVideoElement | null>, src: string, active: boolean,
  onFailure?: (message: string) => void,
  resolveAddress?: () => Promise<string>,
) {
  const [phase, setPhase] = useState<Phase>("normal");
  const retry = useRef<() => void>(() => {});
  const current = useRef({ active, onFailure, resolveAddress });
  current.current = { active, onFailure, resolveAddress };

  useLayoutEffect(() => {
    const video = ref.current;
    setPhase("normal");
    if (!video || !src) return;
    let used = false;
    let wanted = true;
    let pending = false;
    let position = 0;
    let restore = 0;
    let lastChange = performance.now();
    let stopped = false;
    let disposed = false;
    let generation = 0;
    const visible = () => current.current.active && !document.hidden && video.isConnected;
    let deferred = false;
    const fail = () => {
      generation++;
      pending = false;
      stopped = true;
      setPhase("failed");
      current.current.onFailure?.("暂时无法读取视频，请重试或打开原文件。");
    };
    const refresh = (manual: boolean) => {
      if (!visible() || (!manual && (!wanted || pending))) return;
      if (!manual && used) { fail(); return; }
      used = true;
      deferred = false;
      wanted = true;
      stopped = false;
      pending = true;
      lastChange = performance.now();
      restore = video.currentTime || position;
      const speed = video.playbackRate;
      setPhase("refreshing");
      const latest = ++generation;
      const apply = (address: string) => {
        if (disposed || latest !== generation || !visible() || !wanted) return;
        video.src = address;
        video.playbackRate = speed;
        void video.play().catch(error => {
          // AbortError is normal when the visitor switches away during a load.
          if (error.name === "NotAllowedError" && visible() && wanted && pending) fail();
        });
      };
      const resolve = current.current.resolveAddress;
      if (resolve) {
        void resolve().then(apply).catch(() => {
          if (!disposed && latest === generation && visible() && wanted) fail();
        });
      } else {
        apply(src + "?fresh=1");
      }
    };
    retry.current = () => refresh(true);
    const metadata = () => {
      if (restore > 0 && Number.isFinite(video.duration) && restore < video.duration - .25) {
        video.currentTime = restore;
      }
      restore = 0;
      lastChange = performance.now();
    };
    const playing = () => {
      pending = false;
      wanted = true;
      stopped = false;
      lastChange = performance.now();
      setPhase("normal");
    };
    const play = () => { wanted = true; lastChange = performance.now(); };
    const pause = () => {
      if (!video.paused || video.error || !current.current.active) return;
      wanted = false;
      generation++;
      pending = false;
      setPhase(previous => previous === "failed" ? previous : "normal");
    };
    const progress = () => {
      if (video.readyState >= 1 && video.currentTime !== position) {
        position = video.currentTime;
        lastChange = performance.now();
      }
    };
    const onError = () => {
      if (!video.error || video.error.code === 1) return;
      if (!visible()) { deferred = true; return; }
      if (!wanted || video.error.code === 3) { fail(); return; }
      pending = false;
      refresh(false);
    };
    const check = window.setInterval(() => {
      const now = performance.now();
      if (deferred && visible()) {
        deferred = false;
        if (video.error) onError();
        return;
      }
      // Native autoplay stays paused until the first bytes arrive. An explicit
      // pause is tracked by wanted, including while the network is stalled.
      const starting = video.autoplay && video.readyState < 2;
      if (stopped || !wanted || !visible() || (video.paused && !starting) || video.ended || video.readyState >= 3) {
        lastChange = now;
        return;
      }
      const idle = now - lastChange;
      if (idle >= 12000) {
        pending = false;
        refresh(false);
      }
      else if (idle >= 5000 && !pending) setPhase("slow");
    }, 1000);
    const listeners = { loadedmetadata: metadata, playing, play, pause, timeupdate: progress, seeking: progress, error: onError };
    for (const [name, handler] of Object.entries(listeners)) video.addEventListener(name, handler);
    return () => {
      disposed = true;
      wanted = false;
      window.clearInterval(check);
      retry.current = () => {};
      for (const [name, handler] of Object.entries(listeners)) video.removeEventListener(name, handler);
    };
  }, [ref, src]);

  return { phase, retry: () => retry.current() };
}
