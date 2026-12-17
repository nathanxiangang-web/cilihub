// Only resolve the local library entry. Preconnect opens the OpenList
// connection without sending a file path, signature or video request.
export async function prepareLibrary(url: string, signal?: AbortSignal) {
  if (document.hidden || !/^\/media\/library\/\d+$/.test(url)) return;
  try {
    const response = await fetch(url + "?prepare=1", { method: "HEAD", redirect: "manual", cache: "no-store", signal });
    const origin = response.headers.get("X-OpenList-Origin");
    if (!response.ok || !origin || !origin.startsWith("https://") || new URL(origin).origin !== origin ||
        signal?.aborted || document.hidden) return;
    const previous = document.querySelector<HTMLLinkElement>("link[data-openlist]");
    if (previous?.href === origin + "/") return;
    previous?.remove();
    const link = document.createElement("link");
    link.dataset.openlist = "";
    link.rel = "preconnect";
    link.href = origin;
    document.head.appendChild(link);
  } catch { /* Normal playback is independent of preparation. */ }
}
