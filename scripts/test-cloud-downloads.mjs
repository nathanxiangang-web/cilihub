// Run after pnpm build. Production bundle, deterministic API replies, real H.264 playback.
import { chromium } from "playwright-core";
import { preview } from "vite";
import { execFileSync } from "node:child_process";
import { mkdir, readFile } from "node:fs/promises";
import { resolve } from "node:path";
import assert from "node:assert/strict";

const out = resolve("test-results", "cloud", String(Date.now()));
await mkdir(out, { recursive: true });
execFileSync(process.env.FFMPEG_PATH || "ffmpeg", [
  "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=480x270:rate=20", "-t", "42",
  "-c:v", "libx264", "-crf", "29", "-preset", "veryfast", "-g", "40", "-pix_fmt", "yuv420p",
  "-movflags", "faststart", out + "/sample.mp4",
]);
const clip = await readFile(out + "/sample.mp4");
const server = await preview({ preview: { host: "127.0.0.1", port: 0, strictPort: false } });
const origin = server.resolvedUrls.local[0];
const browser = await chromium.launch({ executablePath: process.env.BROWSER_EXECUTABLE, headless: true });
console.log("Artifacts", out);
const api = "/api/cloud-downloads";
const key = i => String(i).repeat(40);
const items = ["星海漫游 · 第一季", "星海漫游 · 4K 修复版", "星海漫游 · 幕后影像", "星海漫游 · 特别篇"].map((title, i) => ({
  title, filename: title + ".mp4", id: key(i), magnet: "magnet:?xt=urn:btih:" + key(i), size: "1.8 GB",
}));
const file = i => ({ name: "星海漫游 第 " + (i + 1) + " 集.mp4", size: 1342177280, url: api + "/18/files/" + i });
const playable = { id: 18, title: items[0].title, state: "ready", message: "下载完成", files: [file(0), file(1)], progress: 100 };
const library = { ...playable, id: 0, library: true, title: items[3].title, files: [{ ...file(0), name: items[3].filename, url: "/media/library/77" }] };
const progress = { id: 19, title: items[1].title, state: "downloading", message: "115 下载中", progress: 63.4, files: [] };
const failed = { id: 17, title: "海岸线 · 自然纪录片", state: "failed", message: "115 下载失败", files: [], progress: null };

try {
  for (const width of [390, 1440]) {
    const mobile = width === 390;
    const page = await browser.newPage({
      viewport: { width, height: mobile ? 844 : 940 }, isMobile: mobile, hasTouch: mobile,
      ...(mobile && { userAgent: "Mozilla/5.0 (Linux; Android 13; Mobile) AppleWebKit/537.36 Chrome/130.0.0.0 Mobile Safari/537.36" }),
    });
    page.setDefaultTimeout(8000);
    if (!mobile) await page.addInitScript(() => localStorage.setItem("cilihub_theme", "light"));
    const errors = [], external = [];
    let queued, submissions = 0, searches = 0, unavailable = false, failMedia = false;
    const button = name => page.getByRole("button", { name, exact: true });
    const shot = name => page.screenshot({ path: out + "/" + width + "-" + name + ".png", animations: "disabled" });
    page.on("pageerror", err => errors.push(err.message));
    await page.route("**/*", async route => {
      const req = route.request(), url = new URL(req.url()), path = url.pathname;
      if (url.origin !== new URL(origin).origin) { external.push(url.hostname); return route.abort(); }
      const send = json => route.fulfill({ json });
      if (path === "/rpc/app_boot") return send({ logged_in: true, user: { id: 7, username: "Ocean", nickname: "Ocean" } });
      if (path.startsWith("/rpc/")) return send({ items: [], pagination: { pages: 1, total: 0 }, ids: [] });
      if (path === api + "/search") { searches++; return send({ key: "fixture" }); }
      if (path === api + "/search/fixture") return send({ state: "done", items });
      const capability = { enabled: !unavailable, unavailable_reason: unavailable ? "115 私人目录不可用，请联系管理员检查目录设置。" : "" };
      if (path === api + "/matches") {
        assert.deepEqual(req.postDataJSON().hashes, items.map(v => v.id));
        return send({ ...capability, matches: { [key(0)]: playable, [key(1)]: progress, [key(2)]: queued, [key(3)]: library } });
      }
      if (path === api && req.method() === "POST") {
        submissions++;
        assert.equal(req.postDataJSON().magnet, items[2].magnet);
        queued = { id: 20, title: items[2].title, state: "queued", message: "", progress: null, files: [] };
        return send({ created: submissions === 1, task: queued });
      }
      if (path === api) {
        const rows = { all: [queued, progress, playable, failed].filter(Boolean), ready: [playable], active: [progress], issue: [failed] };
        return send({ ...capability, tasks: rows[url.searchParams.get("filter") || "all"], has_more: false });
      }
      if (path.startsWith(api + "/18/files/") || path === "/media/library/77") {
        if (failMedia) return route.fulfill({ status: 502 });
        const start = Number((req.headers().range || "").match(/^bytes=(\d+)-/)?.[1] || 0);
        return route.fulfill({ status: 206, contentType: "video/mp4", body: clip.subarray(start),
          headers: { "Accept-Ranges": "bytes", "Content-Range": "bytes " + start + "-" + (clip.length - 1) + "/" + clip.length, "Cache-Control": "no-store" } });
      }
      return route.continue();
    });
    try {
      await page.goto(origin);
      await button("搜索").first().click();
      await page.getByLabel("搜索关键词").fill("星海漫游");
      await button("搜索磁力").click();
      await button("选集播放").waitFor();
      await page.locator("progress").first().waitFor();
      assert.equal(searches, 1);
      await shot("search");
      let release;
      const hold = new Promise(resolve => { release = resolve; });
      await page.route("**/media/library/77", async route => { await hold; await route.fallback(); });
      await button("片库播放").click();
      await page.getByText("正在缓冲…").waitFor();
      release();
      await page.waitForFunction(() => {
        const v = document.querySelector("dialog video");
        return v?.currentSrc.endsWith("/media/library/77") && v.currentTime > .2;
      });
      await page.getByText("正在缓冲…").waitFor({ state: "hidden" });
      await button("关闭视频").click();
      assert.equal(submissions, 0);
      await button("下载").click();
      await page.getByText("排队中", { exact: true }).first().waitFor();
      assert.equal(submissions, 1);
      await button("我的下载").click();
      await page.getByRole("list", { name: "下载任务" }).getByRole("listitem").nth(3).waitFor();
      await shot("library");
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
      await button("异常").click();
      await page.getByText(failed.title).waitFor();
      assert.equal(await page.getByRole("list", { name: "下载任务" }).getByRole("listitem").count(), 1);
      await button("可播放").click();
      await button("选集播放").click();
      const video = page.getByRole("dialog").locator("video");
      await page.waitForFunction(() => document.querySelector("dialog video")?.currentTime > .2);
      await video.evaluate(v => { v.pause(); v.currentTime = 12; });
      await page.waitForFunction(() => { const v = document.querySelector("dialog video"); return v.paused && !v.seeking && v.currentTime >= 12; });
      await page.getByLabel("倍速").selectOption("1.5");
      assert.equal(await video.evaluate(v => v.playbackRate), 1.5);
      await shot("player");
      await button("下一个").click();
      await page.waitForFunction(() => document.querySelector("dialog video")?.currentSrc.endsWith("/1"));
      await page.keyboard.press("Escape");
      await page.getByRole("dialog").waitFor({ state: "hidden" });
      await button("刷新").waitFor();
      await button("选集播放").click();
      await page.waitForFunction(() => {
        const v = document.querySelector("dialog video");
        return v?.currentTime > 12.2 && !v.paused && !v.seeking && v.readyState >= 2;
      });
      await button("从头播放").click();
      assert((await video.evaluate(v => v.currentTime)) < 2);
      await button("关闭视频").click();
      failMedia = true;
      await button("选集播放").click();
      await button("重新播放").waitFor();
      failMedia = false;
      await button("重新播放").click();
      await page.waitForFunction(() => document.querySelector("dialog video")?.currentTime > .2);
      await button("关闭视频").click();
      unavailable = true;
      await button("刷新").click();
      await page.getByText(/115 私人目录不可用/).waitFor();
      await page.getByLabel("新建磁力下载").fill(items[2].magnet);
      assert(await button("添加任务").isDisabled());
      assert.equal(submissions, 1);
      await shot("unavailable");
      assert.deepEqual(errors, []);
      assert.deepEqual(external, []);
      console.log("PASS", width, "search, direct library playback, single enqueue, filters, real video, seek, rate, playlist, resume, retry, disabled root");
    } finally {
      await shot("final");
      if (errors.length) console.log(errors);
      await page.close();
    }
  }
} finally {
  await browser.close();
  await server.close();
}
