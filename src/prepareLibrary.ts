const legacyLibraryPath = /^\/media\/library\/\d+$/;

export const isLegacyLibraryPath = (url: string) => legacyLibraryPath.test(url);

export function isSignedOpenList(url: string) {
  try {
    const u = new URL(url);
    return u.protocol === "https:" && !u.username && !u.password && !u.hash &&
      u.pathname.startsWith("/d/") && !!u.searchParams.get("sign");
  } catch { return false; }
}

// Preconnect opens the OpenList connection without sending a file path,
// signature or video request.
export function preconnectOpenList(origin: string | null | undefined, signal?: AbortSignal) {
  try {
    if (signal?.aborted || document.hidden || !origin?.startsWith("https://") ||
        new URL(origin).origin !== origin) return;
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

// Compatibility with task lists or servers lacking the play-address RPC fields.
export async function prepareLibrary(url: string, signal?: AbortSignal) {
  if (document.hidden || !isLegacyLibraryPath(url)) return;
  try {
    const response = await fetch(url + "?prepare=1", { method: "HEAD", redirect: "manual", cache: "no-store", signal });
    if (response.ok) preconnectOpenList(response.headers.get("X-OpenList-Origin"), signal);
  } catch { /* Normal playback is independent of preparation. */ }
}
