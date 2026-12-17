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
const openlist = "https://openlist.cilihub-fixture.test";
const signed = (id, tryNo) => openlist + "/d/" + id + "-%E9%A2%84%E8%A7%88%20%231%3F.mp4?sign=fixture%2B" + tryNo;
const key = i => String(i).repeat(40);
const items = ["星海漫游 · 第一季", "星海漫游 · 4K 修复版", "星海漫游 · 幕后影像", "星海漫游 · 特别篇", "星海漫游 · 纪录版"].map((title, i) => ({
  title, filename: title + ".mp4", id: key(i), magnet: "magnet:?xt=urn:btih:" + key(i), size: "1.8 GB", mp4_bytes: i === 2 || i === 4 ? 1342177280 : undefined, name_match: i === 2,
}));
const incoming = [items[4], items[2], items[1], items[3], items[0]];
const file = i => ({ name: "星海漫游 第 " + (i + 1) + " 集.mp4", size: 1342177280, url: api + "/18/files/" + i });
const playable = { id: 18, title: items[0].title, state: "ready", message: "下载完成", files: [file(0), file(1)], progress: 100 };
const library = { ...playable, id: 0, library: true, title: items[3].title, files: [{ ...file(0), name: items[3].filename, url: "/media/library/77", work_id: 77, episode: 1 }] };
const activeDownload = { id: 19, title: items[1].title, state: "downloading", message: "115 下载中", progress: 63.4, bytes_per_second: 1048576, peers: 7, files: [] };
const failed = { id: 17, title: "海岸线 · 自然纪录片", state: "failed", message: "115 下载失败", files: [], progress: null };

try {
  for (const width of [390, 1440]) {
    const mobile = width === 390;
    const progress = { ...activeDownload };
    const page = await browser.newPage({
      viewport: { width, height: mobile ? 844 : 940 }, isMobile: mobile, hasTouch: mobile,
      ...(mobile && { userAgent: "Mozilla/5.0 (Linux; Android 13; Mobile) AppleWebKit/537.36 Chrome/130.0.0.0 Mobile Safari/537.36" }),
    });
    page.setDefaultTimeout(8000);
    if (!mobile) await page.addInitScript(() => localStorage.setItem("cilihub_theme", "light"));
    const errors = [], external = [];
    let queued, submissions = 0, searches = 0, unavailable = false, failMedia = false;
    let resumeSearch, finishSearch, restoreSession;
    const pendingBoot = new Promise(resolve => { restoreSession = resolve; });
    const holdResults = new Promise(resolve => { finishSearch = resolve; });
    const blockedSearch = new Promise(resolve => { resumeSearch = resolve; });
    let warmed = 0, attempts = 0, clears = 0, cleared = false, nextPrepared = false;
    const issued = new Map(), traffic = new Map();
    let directCloudHold, delayFirstCloud = false;
    const button = name => page.getByRole("button", { name, exact: true });
    const shot = name => page.screenshot({ path: out + "/" + width + "-" + name + ".png", animations: "disabled" });
    page.on("pageerror", err => errors.push(err.message));
    await page.route("**/*", async route => {
      const req = route.request(), url = new URL(req.url()), path = url.pathname;
      if (url.origin === openlist) {
        const id = Number(path.slice(3).split("-")[0]);
        traffic.set(id, (traffic.get(id) || 0) + 1);
        if (id === 99) attempts++;
        if (id === 101) return route.fulfill({ status: 403 });
        if ((id === 99 && attempts === 1) || (id === 77 && url.searchParams.get("sign") === "fixture+1")) {
          if (id === 77 && delayFirstCloud && directCloudHold) await directCloudHold;
          return route.fulfill({ status: 403 }).catch(() => {});
        }
        const start = Number((req.headers().range || "").match(/^bytes=(\d+)-/)?.[1] || 0);
        return route.fulfill({ status: 206, contentType: "video/mp4", body: clip.subarray(start),
          headers: { "Accept-Ranges": "bytes", "Content-Range": "bytes " + start + "-" + (clip.length - 1) + "/" + clip.length, "Cache-Control": "no-store" } });
      }
      if (url.origin !== new URL(origin).origin) { external.push(url.hostname); return route.abort(); }
      assert(!/\/assets\/hls[.-]/.test(path), "MP4 view loaded the HLS engine");
      const send = json => route.fulfill({ json });
      if (path === "/rpc/app_boot") await pendingBoot;
      if (path === "/rpc/app_boot") return send({ logged_in: true, user: { id: 7, username: "Ocean", nickname: "Ocean" } });
      if (path === "/rpc/api_feed") return send({ items: [99, 100, 101].map(id => ({ id, title: "回归测试 " + id })), pagination: { pages: 1, total: 3 } });
      if (path === "/rpc/api_play") {
        const { id, openlist: mode } = req.postDataJSON();
        if (mode === "prepare") {
          if (id === 100) nextPrepared = true;
          if (id === 77) warmed++;
          return send({ video_url: "/media/library/" + id, openlist_origin: openlist });
        }
        assert.equal(mode, "direct");
        const n = (issued.get(id) || 0) + 1;
        issued.set(id, n);
        return send({ video_url: signed(id, id === 99 ? 1 : n) });
      }
      assert(!/^\/media\/library\/(77|99|100|101)$/.test(path), "new player requested the old CiliHub media route");
      if (path.startsWith("/rpc/")) return send({ items: [], pagination: { pages: 1, total: 0 }, ids: [] });
      if (path === api + "/library") return send({ videos: [library] });
      if (path === api + "/search") {
        searches++;
        if (searches === 1) await blockedSearch;
        if (searches === 2) return send({ key: "fixture", state: "done", cached: true, items: incoming });
        return send({ key: "fixture" });
      }
      if (path === "/media/library/77" && req.method() === "HEAD") {
        assert.equal(url.searchParams.get("prepare"), "1");
        warmed++;
        return route.fulfill({ status: 204 });
      }
      if (path === api + "/search/fixture") {
        if (searches === 1) {
          if (url.searchParams.get("after") === "0") return send({ state: "running", items: incoming.slice(0, 2), cursor: 2 });
          assert.equal(url.searchParams.get("after"), "2");
          await holdResults;
        }
        return send({ state: "done", items: incoming });
      }
      const capability = { enabled: !unavailable, unavailable_reason: unavailable ? "115 私人目录不可用，请联系管理员检查目录设置。" : "" };
      if (path === api + "/matches") {
        const hashes = req.postDataJSON().hashes;
        assert.deepEqual(hashes, incoming.slice(0, hashes.length).map(v => v.id));
        if (hashes.length === 2) return send({ ...capability, matches: {} });
        return send({ ...capability, matches: { [key(0)]: playable, [key(1)]: progress, [key(2)]: queued, [key(3)]: library } });
      }
      if (path === api && req.method() === "POST") {
        submissions++;
        assert.equal(req.postDataJSON().magnet, items[2].magnet);
        Object.assign(progress, { idle_minutes: 12, bytes_per_second: 0, peers: 0 });
        queued = { id: 20, title: items[2].title, state: "queued", message: "", progress: null, files: [] };
        return send({ created: submissions === 1, task: queued });
      }
      if (path === api + "/history") {
        assert.equal(req.method(), "DELETE");
        if (++clears === 1) return route.fulfill({ status: 503, json: { error: "清除失败，请重试" } });
        cleared = true;
        return send({ cleared: 2 });
      }
      if (path === api) {
        const rows = cleared ? { all: [queued, progress], ready: [], active: [queued, progress], issue: [] } : { all: [queued, progress, playable, failed].filter(Boolean), ready: [playable], active: [progress], issue: [failed] };
        return send({ ...capability, history_count: cleared ? 0 : 2, tasks: rows[url.searchParams.get("filter") || "all"], has_more: false });
      }
      if (path.startsWith(api + "/18/files/") || path === "/media/library/77" || path === "/media/library/99" || path === "/media/library/100") {
        if (failMedia) return route.fulfill({ status: 502 });
        const start = Number((req.headers().range || "").match(/^bytes=(\d+)-/)?.[1] || 0);
        return route.fulfill({ status: 206, contentType: "video/mp4", body: clip.subarray(start),
          headers: { "Accept-Ranges": "bytes", "Content-Range": "bytes " + start + "-" + (clip.length - 1) + "/" + clip.length, "Cache-Control": "no-store" } });
      }
      return route.continue();
    });
    try {
      await page.goto(origin, { waitUntil: "domcontentloaded" });
      // A failed first request must recover without a click.
      await page.waitForFunction(() => [...document.querySelectorAll("video")].some(v =>
        v.currentSrc.includes("/d/99-") && v.currentSrc.includes("fixture%2B1") && v.readyState >= 2 && v.currentTime > .2));
      assert.equal(attempts, 2);
      assert.equal(issued.get(99), 2, "refresh rechecks access even if the signature remains unchanged");
      await page.waitForFunction(() => document.querySelector("video")?.currentTime >= 2);
      assert(nextPrepared);
      assert(!issued.has(100), "preload must not issue a signed address");
      assert(!traffic.has(100), "preload must not send a media request");
      assert.equal(await page.locator("video").count(), 1);
      assert.equal(await page.locator('link[rel="preconnect"][data-openlist]').count(), 1);
      const advance = () => page.locator(".snap-y").first().evaluate(el => { el.scrollTop += el.clientHeight; });
      await advance();
      await page.waitForFunction(() => [...document.querySelectorAll("video")].some(v =>
        v.currentSrc.includes("/d/100-") && !v.paused && v.currentTime > .3 && v.getVideoPlaybackQuality().totalVideoFrames > 0));
      await advance();
      await button("重新加载").first().waitFor();
      assert.equal(await page.getByRole("link", { name: "打开原文件" }).getAttribute("href"), signed(101, 1));
      assert.equal(issued.get(101), 2, "a terminal error only issues one auto-retry");
      await button("搜索").first().click();
      await page.getByLabel("搜索关键词").fill("星海漫游");
      await button("搜索磁力").click();
      await page.getByPlaceholder("密码", { exact: true }).waitFor();
      assert.equal(searches, 0);
      restoreSession();
      await page.getByPlaceholder("密码", { exact: true }).waitFor({ state: "hidden" });
      await button("片库播放").waitFor();
      assert.equal(await button("下载").count(), 0);
      await shot("instant");
      resumeSearch();
      const results = page.getByRole("list", { name: "磁力资源" });
      await page.getByText(/继续查找中/).waitFor();
      await results.getByText("清单含 MP4").waitFor();
      await results.getByText("MP4 文件名匹配").waitFor();
      await results.getByRole("button", { name: "下载" }).first().waitFor();
      assert.deepEqual(await results.getByRole("heading").allTextContents(), [items[2].title, items[4].title]);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
      await shot("partial");
      finishSearch();
      await button("选集播放").waitFor();
      assert.deepEqual(await results.getByRole("heading").allTextContents(), [0, 1, 2, 4].map(i => items[i].title));
      assert.equal(await button("片库播放").count(), 1);
      assert(warmed >= 1);
      await page.locator("progress").first().waitFor();
      assert.equal(searches, 1);
      await shot("search");
      assert(!issued.has(77), "search preparation issued a file signature");
      assert(!traffic.has(77), "search preparation requested video");
      let release;
      directCloudHold = new Promise(resolve => { release = resolve; });
      delayFirstCloud = true;
      await button("片库播放").click();
      await page.getByText("正在缓冲…").waitFor();
      if (!mobile) await page.getByText("网络较慢，正在缓冲…").waitFor();
      if (mobile) release();
      await page.waitForFunction(() => {
        const v = document.querySelector("dialog video");
        return v?.currentSrc.includes("/d/77-") && v.currentSrc.includes("fixture%2B2") && v.currentTime > .2 && v.getVideoPlaybackQuality().totalVideoFrames > 0;
      }, null, { timeout: 16000 });
      release();
      await page.getByText("正在缓冲…").waitFor({ state: "hidden" });
      await button("关闭视频").click();
      assert.equal(submissions, 0);
      await results.getByRole("button", { name: "下载", exact: true }).first().click();
      await page.getByText("排队中", { exact: true }).first().waitFor();
      assert.equal(submissions, 1);
      await results.getByText(/已连续 12 分钟/).waitFor();
      assert.deepEqual(await results.getByRole("heading").allTextContents(), [0, 4, 2, 1].map(i => items[i].title));
      await shot("stalled");
      await button("我的下载").click();
      await page.getByRole("list", { name: "下载任务" }).getByRole("listitem").nth(3).waitFor();
      await shot("library");
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
      await page.getByRole("list", { name: "下载任务" }).getByText(/已连续 12 分钟/).waitFor();
      await page.getByRole("listitem").filter({ hasText: progress.title }).getByRole("button", { name: "找备用源" }).click();
      await page.getByText(/最近结果/).waitFor();
      assert.equal(await page.getByLabel("找备用源", { exact: true }).inputValue(), "星海漫游");
      await button("选集播放").waitFor();
      assert.equal(await page.getByRole("heading", { name: progress.title, exact: true, level: 3 }).count(), 0);
      assert.equal(submissions, 1);
      await shot("alternatives");
      await button("重新查找").click();
      await page.getByText(/最近结果/).waitFor({ state: "hidden" });
      await button("选集播放").waitFor();
      assert.equal(searches, 3);
      await button("返回任务").click();
      await button("异常").click();
      await page.getByText(failed.title).waitFor();
      assert.equal(await page.getByRole("list", { name: "下载任务" }).getByRole("listitem").count(), 1);
      await button("可播放").click();
      await button("选集播放").click();
      const video = page.getByRole("dialog").locator("video");
      await page.waitForFunction(() => document.querySelector("dialog video")?.currentTime > .2);
      await video.evaluate(v => { v.pause(); v.currentTime = 12; });
      await page.waitForFunction(() => { const v = document.querySelector("dialog video"); return v.paused && !v.seeking && v.currentTime >= 12; });
      await page.getByRole("dialog").getByLabel("倍速").selectOption("1.5");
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
      await page.getByRole("dialog").getByRole("button", { name: "找备用源" }).waitFor();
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
      await button("全部").click();
      await page.getByText(failed.title).waitFor();
      await button("清除记录").click();
      const modal = page.getByRole("dialog", { name: "清除历史记录？" });
      await modal.getByText("2 条", { exact: true }).waitFor();
      await modal.getByText("保留进行中的任务和网盘文件。").waitFor();
      await shot("clear");
      await modal.getByRole("button", { name: "取消" }).click();
      assert.equal(clears, 0);
      await button("清除记录").click();
      await button("确认清除").click();
      await modal.getByRole("alert").waitFor();
      assert(!cleared);
      await button("确认清除").click();
      await page.getByText("已清除 2 条历史记录").waitFor();
      const tasks = page.getByRole("list", { name: "下载任务" });
      await tasks.getByRole("listitem").nth(1).waitFor();
      assert.equal(await tasks.getByRole("listitem").count(), 2);
      assert(await button("清除记录").isDisabled());
      assert.equal(clears, 2);
      assert.equal(submissions, 1);
      assert.equal(await page.evaluate(() => document.documentElement.scrollWidth), width);
      await shot("cleared");
      assert.deepEqual(errors, []);
      assert.deepEqual(external, []);
      console.log("PASS", width, "late session restore, incremental results, source ranking, MP4 retry, instant library, cache, stalled sources, direct playback, single enqueue, filters, real video, seek, rate, playlist, resume, retry, disabled root, history cancel/error/clear, 403 recovery, next item playback");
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
