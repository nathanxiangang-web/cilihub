# 磁力短剧（cilihub）

从 OpenList 递归读取影视目录，将视频文件平铺到上下滑播放流。播放器上方显示画面，完整文件名在画面下方。可用滚轮、方向键或触摸滑动换片，也可以按照文件名搜索。

## 模块与依赖

| 目录 | 职责 |
| --- | --- |
| `src/components/Feed.tsx`、`VideoSurface.tsx` | 播放流、滑动切换、文件名以及浏览器播放器 |
| `src/admin/*` | `/admin` 管理控制台（登录、概览、影视库、分类与首页、同步、诊断、系统与审计） |
| `server/internal/store` | PostgreSQL 数据层（作品、集、分类、同步记录、管理员、审计） |
| `server/internal/adminauth` | 管理员密码哈希、会话 cookie 与身份解析 |
| `server/internal/adminapi` | `/admin/api/*` 后台接口 |
| `server/internal/filmcatalog/openlist.go` | OpenList 登录、会话更新、目录分页和实时取链 |
| `server/internal/filmcatalog/catalog.go` | 递归扫描、与库合并和 5 分钟周期同步 |
| `server/internal/filmcatalog/adapter.go` | 按库中可见性提供列表/详情接口，并为有效文件标识生成 302 |
| `server/web/embed.go` | 将已构建的 Web 资源嵌入 Go 二进制 |

目录按账号的相对路径只读读取。作品、集、分类与上下架状态全部存于 PostgreSQL（连接串 `CILIHUB_DATABASE_URL`，Go 侧驱动 `pgx/v5/stdlib`），是本项目唯一的运营数据来源。播放时按浏览器的 User-Agent 获取或短暂复用经校验的 OpenList 临时 URL，向 OpenList 签名地址或允许的 HTTPS CDN 返回 302 空响应，视频字节不经过服务器。新增视频格式应同时更新目录筛选并验证浏览器播放。更新上游接口时在 OpenList 客户端适配，播放路由始终只接受库内的文件标识。

## 数据库

- 独立容器 `cilihub-db`：`postgres:18-alpine`，库名/用户/密码均为 `cilihub`，数据保存在命名卷 `cilihub-db`。
- `web` 通过 `depends_on: db(service_healthy)` 等数据库就绪后再启动；未设置 `CILIHUB_DATABASE_URL` 时进程会直接报错退出并提示连接串格式。
- 连接池上限 10、空闲 5、单连接最长 30 分钟；所有写入在事务内完成。
- 备份：`docker compose exec -T db pg_dump -U cilihub -d cilihub > cilihub.sql`；恢复：`docker compose exec -T db psql -U cilihub -d cilihub < cilihub.sql`。

## 管理后台

- **入口**：<http://127.0.0.1:18792/admin>（SSH 转发后用本机浏览器打开）。前台 SPA 与后台共用同一份构建产物，`/admin` 前缀挂载独立控制台。
- **首次登录**：库中还没有管理员时，启动会创建 `CILIHUB_ADMIN_USER`（默认 `admin`）。若未设置 `CILIHUB_ADMIN_PASSWORD`，会随机生成 16 位密码并打印到日志（`docker compose logs web`，或数据目录下的 `debug.log`）。首次登录后请在“系统与审计”页修改密码。
- **六项功能**：
  1. 概览：作品总数、已上架数、缺失文件数与最近一次同步结果。
  2. 影视库：关键词/分类/状态筛选，批量上下架，修改标题与分类、置顶，调整集序、把文件移动到其他作品，抽屉内直接预览播放。
  3. 分类与首页：新建/改名/隐藏分类、调整分类顺序，编排首页置顶与首页顺序。
  4. OpenList 同步：查看最近同步状态、历史记录与新增/恢复/缺失事件，可手动触发一次同步。
  5. 播放诊断：针对单个文件分别检查库内快照、OpenList 实时取链与浏览器播放地址，区分链接失败、站点 302 与浏览器解码失败。
  6. 系统与审计：修改密码（其他会话会被注销），查看全部写操作审计记录。
- **数据与同步规则**：同步每 5 分钟扫描一次 OpenList（失败后 30 秒重试）。扫描只登记文件的新增、恢复与缺失，不覆盖运营维护的标题、分类、可见性、置顶和排序；前台列表、详情与播放全部按库中的可见性工作。`/data` 卷仅保存 `line.json` 与 `debug.log`，运营数据在 PostgreSQL 的 `cilihub-db` 卷中，备份用 `pg_dump`（见上节）。

## Docker 部署

1. 复制 `.env.example` 为 `.env`，填写 OpenList HTTPS 地址、相对目录和允许的 CDN 主机，并按需设置管理员账号与密码。`CILIHUB_DATABASE_URL` 保持默认即连到 compose 内置的 `db` 服务。
2. 将 OpenList 账号写入本地 JSON 配置的 `username` 和 `password` 字段，设置 UID/GID `10001` 可读的 `0400` 权限。用 `OPENLIST_CREDENTIALS_PATH` 指定路径。
3. 执行 `bash build.sh`，再执行 `docker compose up -d --wait`。首次启动会自动创建 `db` 容器、初始化表结构与默认分类，并按需创建管理员。

默认监听服务器上的 `127.0.0.1:18792`。通过 SSH 转发到本机后访问该端口。用 `docker compose down` 停止服务（加 `-v` 会同时删除数据库卷，谨慎使用）。

### 直接使用已发布的 Linux amd64 镜像

完成上面的配置后，在 `.env` 设置 `CILIHUB_IMAGE=ghcr.io/nathanxiangang-web/cilihub:0.5.2` 和 `CILIHUB_PULL_POLICY=missing`，再执行 `docker compose up -d --wait`。升级前备份数据库、配置和数据卷中的 `secret.key`。正式环境建议锁定已验证的镜像摘要。

要同时启用互动搜索，按下文配好云下载目录和密钥。将随机生成的搜索密钥保存为 `private/cloud/magcraw-key`，仅允许容器用户 10001 读取。执行以下命令可启动配套的 [搜索服务](https://github.com/nathanxiangang-web/magcraw/tree/release/cilihub-search)，无需给它提供 115 凭据，也不会启动定时采集。

```sh
docker compose -f compose.yaml -f compose.cloud.yaml -f compose.search.yaml up -d --wait
```

## 从源码构建

使用 Node.js 22、pnpm 10 和 Go 1.25 或更高版本。运行 `pnpm install --frozen-lockfile` 和 `pnpm run build` 将 Web 产物写入 Go 嵌入目录。进入 `server` 后运行 `go mod tidy`（首次拉取 `pgx/v5`）、`go test ./...` 和 `go build -o cilihub .`。直接运行二进制时，设置 `OPENLIST_ORIGIN`、`OPENLIST_FOLDER`、`OPENLIST_CDN_HOST`、`OPENLIST_CREDENTIALS_FILE`、`CILIHUB_DATABASE_URL`、`CILIHUB_LISTEN` 以及可选的 `CILIHUB_ADMIN_USER`、`CILIHUB_ADMIN_PASSWORD`。

## 来源与许可

Web 播放界面来自 [MovieHub](https://github.com/nathanxiangang-web/moviehub/tree/830aa941714eeabc57be3ac24b98922bbca1a328)，OpenList 适配基于 [302test](https://github.com/nathanxiangang-web/302test/tree/aa96a1f5ece73d80d1e7e54d3d3c9f9913e3a929)。原项目 [HGhub](https://github.com/Minireel/HGhub) 的版权与发行要求见 [LICENSE](LICENSE)。项目仅限非商业使用。
## 私人云下载与运营采集

登录用户可以从「我的」下方打开「云下载」，提交 BTIH 磁力链接并查看 115 排队、下载和索引状态。新任务直接下载到该用户的固定私人目录，按 115 返回的结果 ID 归属文件。下载完成后列出至少 100 MiB 的 MP4，并按文件及子目录名称排除广告。播放时按会话检查当前账号与任务的归属，再向 115 返回的 HTTPS 视频节点发出 302 跳转。默认接受 `cdn*.115cdn.net` 的单级节点。只有需要锁定单个主机时才设置 `CILIHUB_115_CDN_HOST`，固定节点可能导致其他节点上的视频无法播放。相同链接在同一账号下复用已有任务。若 115 账号已经存在相同哈希的任务，且目标目录属于其他空间，当前任务会显示冲突。

服务端的 `cloudapi` 负责会话校验、队列推进和 115driver 适配，`store` 保存任务与文件索引，`filmcatalog` 通过保留目录前缀排除私人下载。运营采集程序独立部署，通过受令牌保护的任务接口提交并查询，完工后由 OpenList 定期同步运营目录的视频。

配置 `CILIHUB_MAGCRAW_ORIGIN` 和 `CILIHUB_MAGCRAW_KEY_FILE` 后，用户可在「搜索」页用同一搜索框输入关键词并点击「搜索磁力」，结果直接在搜索页出现。CiliHub 服务端通过 magcraw 的任务接口查询结果，浏览器按当前登录账号回查自己的搜索。已完成的私人任务可直接播放。若磁力哈希对应已完工的运营任务，且能按文件名和字节数唯一匹配当前可见片库中的合格视频，结果显示「片库播放」，无需再次下载。其他资源可直接加入该账号的私人下载任务。两边使用同一个只读令牌文件，magcraw 通过 `CI_API_KEY_FILE` 加载。

磁力搜索会并行查询本站片库和爬虫。片库按标题或文件名查找，忽略大小写以及空格、点、连字符和下划线，最多先展示 4 个可播文件。同一账号的相同关键词复用进行中的搜索。已完成结果保留至搜索开始后 15 分钟，空结果仅缓存 45 秒。每个服务进程最多保留 128 个搜索任务，重启后清空。点击「重新搜索」可跳过已完成的缓存。

磁力结果按可用性排序。已有可播视频或正在传输的任务靠前，新的资源优先显示详情清单中有合格 MP4 且文件名包含关键词的条目。匹配会忽略大小写、空格、点、连字符和下划线。零速等待和失败项排在后面。单片大小来自文件清单，种子总大小不能证明其中有符合门槛的视频。排序依据不代表实时做种数或成功率。

网页会带着已收到的条数请求下一批结果。配合支持 `after` 的 magcraw 实例，新增条目或任务结束时立即返回，最多等待 4 秒。旧实例仍可返回快照。生产环境的手动搜索使用独立实例，开启 `MAGCRAW_INTERACTIVE=1`，只挂载搜索密钥，不设置自动采集参数，不挂载采集数据卷。自动采集继续使用原服务。

私人下载显示 115 报告的速度和来源数。连续 5 分钟速度为零且进度不变时，页面显示等待时间和「找备用源」。进度变化、恢复传输、状态读取失败或采样间隔超过 2 分钟均会重新计时。失败、无合格 MP4 和播放出错时也可查找其他资源。系统从标题提取可编辑的关键词，排除当前任务，保留原记录。新增下载需由用户选择。查找其他来源不会自动取消或重复下发任务。

公开片库可在 `.env` 设置 `CILIHUB_OPENLIST_LINKS=1`。每次成功扫描时，服务在内存中用 OpenList 返回的文件签名和账号根路径准备 `/d/` 链接。播放请求仍先检查文件是否在库、可见且属于公开目录。新版播放接口仅在实际选中公开文件时返回签名地址，播放器直接请求 OpenList 的 /d/ 路径，不再经过 CiliHub 媒体跳转。下一条只预连接 OpenList 站点，不拉取视频；目录索引未就绪时不主动探测上游。旧媒体路由和私有下载不变，由 OpenList 决定如何交付视频。文件签名有效期由 OpenList 决定，若设置为长期有效，已经交付的地址可能在下架后继续可用。

目录未就绪、缺少签名或签名临近过期时，只在真正播放时使用 OpenList 的 `/api/fs/get`。未开启签名链接模式时也使用此接口。该接口返回的 HTTPS 视频地址按数据源、文件 ID、路径、允许的节点和浏览器 User-Agent 隔离，最多复用 30 秒。私人视频仍按会话校验，不使用公开片库链接。

首页开始播放约 1.5 秒后尝试准备下一条。搜索只匹配到一个本地视频时也会提前准备地址。在签名链接模式下，手机和桌面均只预取本站播放入口并预连接 OpenList，不请求下一条视频数据。省流量模式及浏览器报告的 2G、3G 连接会跳过首页预加载。播放地址报错或缓冲停滞约 12 秒时，前台播放器会尝试重新取址一次。若浏览器不支持视频编码，可从片库错误提示中打开原文件，使用本地播放器播放。服务端不转码。

在「云下载 → 我的任务」选择「清除记录」并确认，会从所有分页移除本账号已结束的任务，包括可播放、失败、无可用视频和已取消。排队、下载和核对中的任务不受影响。网盘文件、播放引用及去重信息保留。重新提交同一链接可恢复该记录，无需重复下载。此操作不影响定时采集。

「我的下载」支持按状态筛选。在页面可见且有进行中任务时，每 15 秒更新进度。播放器支持选集、倍速和断点续播，进度按账号存储在当前浏览器，最多 80 条。115 可能在私人目录失效时返回成功并回落到根目录。服务端会对照返回的目录 ID，异常时暂停新提交，恢复后可刷新重试。

构建完成后，运行 `BROWSER_EXECUTABLE=/path/to/chromium pnpm run test:cloud`。测试需要带 H.264 解码能力的 Chromium 和可执行的 FFmpeg（可用 `FFMPEG_PATH` 指定）。测试使用模拟接口和本地生成的 MP4，检查两种宽度下的搜索、直接播放、提交、筛选、选集、续播及错误恢复。数据库集成测试只应将 `CILIHUB_TEST_DATABASE_URL` 指向临时 PostgreSQL 数据库。

用 `docker compose -f compose.yaml -f compose.cloud.yaml up -d` 加载云下载配置。设置需要启用的 115 目录 ID，`CILIHUB_115_PRIVATE_ROOT` 对应私人下载，`CILIHUB_115_COLLECTOR_ROOT` 对应运营下载。两个空间使用不同目录。私人目录放在 OpenList 公开扫描根目录之外，运营目录映射到公开扫描根或其子目录。新采集任务共用一个固定暂存目录，合格 MP4 在任务完成后移到运营目录，遇同名文件跳过。115 的链接提交接口没有文件勾选参数，过滤在下载完成后运行，落盘的小文件与广告由网盘管理。把 115 凭据放在只读挂载目录的 `cookie` 文件中。启用运营时还需把至少 32 字符的共享令牌放在该目录的 `collector-token` 文件中。两个文件需允许容器用户 10001 读取。省略云下载覆盖文件可按原配置启动。
