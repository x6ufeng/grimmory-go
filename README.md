# Grimmory Go

这是 [Grimmory](https://github.com/grimmory-tools/grimmory)（Booklore 的社区后继版）的 Go 重写与精简定制版：自托管电子书库，同一个进程提供 API 和网页前端。许可为 **GNU Affero General Public License v3.0**，与上游相同，并非 Grimmory 或 Booklore 官方项目。详见 `LICENSE` 与 `NOTICE`。

默认数据库是 **SQLite**（WAL + FTS5），不需要 MariaDB。数据目录里一个文件即可运行。

前端基于上游 Angular 应用构建，并针对中文与阅读场景做了深度定制：默认采用墨水靛蓝（`#2A4A6B`）与亚麻纸色（`#F2F3F0`）视觉主题（支持浅色 / 深色模式），默认语言为**简体中文**，设置里可切换**繁體中文**及其他语言（已完成 4,064 条界面词条的简繁体完整翻译）。功能聚焦于网页电子书阅读、多格式书库管理、5 个主力元数据源检索（含豆瓣与 Kobo 商店）、Kobo / KOReader 同步以及邮件发书，并从界面彻底移除了未使用的重型外围模块。

Docker 镜像会在构建阶段编译该前端，并放到容器内的 `/app/web/dist`（`WEB_DIR`）。推送到 `main` 后会发布到 GHCR，也可在 Dockge 里从源码重建。若 `WEB_DIR` 里没有 `index.html`，仍会回退到内置的简易界面。

---

## 构建与运行

需要 **Go 1.24+**。

```bash
cd grimmory-go
go test ./...
go build -o grimmory ./cmd/grimmory

# 数据默认写在 ./data/grimmory.db，投递目录默认 ./bookdrop
./grimmory
```

浏览器打开 `http://127.0.0.1:6060`。第一次启动会要求创建管理员，随后即可添加资料库路径并扫描藏书。

命令行同样可用：

```bash
curl -s http://127.0.0.1:6060/api/v1/healthcheck

curl -s -X POST http://127.0.0.1:6060/api/v1/setup \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","email":"you@example.com","name":"管理员","password":"changeme1"}'

curl -s -X POST http://127.0.0.1:6060/api/v1/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"changeme1"}'
```

把返回的 `accessToken` 放在 `Authorization: Bearer ...` 里即可调用其余 API。

### 环境变量

| 变量 | 默认 | 说明 |
| --- | --- | --- |
| `SERVER_PORT` / `GRIMMORY_PORT` | `6060` | 监听端口（也接受 `BOOKLORE_PORT`） |
| `DATA_DIR` / `APP_PATH_CONFIG` | `data` | 数据目录（封面、数据库、KEPUB 缓存） |
| `DATABASE_PATH` | `{DATA_DIR}/grimmory.db` | SQLite 文件路径 |
| `BOOKDROP_DIR` / `APP_BOOKDROP_FOLDER` | `bookdrop` | BookDrop 监视目录 |
| `WEB_DIR` | `web/dist` | 若存在 `index.html` 则用该目录覆盖内置前端 |
| `TZ` | `UTC` | 时区 |
| `ALLOWED_ORIGINS` | `*` | CORS |
| `API_DOCS_ENABLED` | `false` | 打开 `/api/docs` |
| `REMOTE_AUTH_*` | 关闭 | 反向代理头认证 |
| `KOBO_FETCHER_URL` | 空 | kobo-fetcher 边车，例如 `http://kobo-fetcher:8191`。不设则直连 kobo.com（通常会被 Cloudflare 以 403 拒绝） |
| `KOBO_STORE` | `us/en` | 默认 Kobo 商店分区（`tw/zh`、`hk/zh`、`jp/ja` 等）。设置页可覆盖 |
| `KEPUBIFY_PATH` | 空 | 可选的 kepubify 可执行文件。不设时使用内置 Go 转换器 |

### Docker / Dockge

预构建镜像在推送到 `main` 后发布到 GHCR：

- `ghcr.io/x6ufeng/grimmory-go:latest`
- `ghcr.io/x6ufeng/grimmory-go/kobo-fetcher:latest`

默认 `compose.yaml`（与 `docker-compose.yml` 内容相同）把主机端口 **6061** 映射到容器 6060（可用环境变量 `GRIMMORY_PORT` 覆盖），容器名是 `grimmory-go` 和 `kobo-fetcher-go`，避免和仍占用 6060、容器名为 `grimmory` 的 Java 版冲突。`kobo-fetcher` 默认启动，时区默认 `Asia/Taipei`。镜像是多阶段构建：先编译 Angular 前端，再编译 Go 服务，最后把前端产物复制到 `/app/web/dist`，不必在宿主机跑 `pnpm build`。

在 Dockge 里更新已有栈：

```bash
cd /opt/stacks/grimmory-go
git pull
```

然后在 Dockge 里拉取 GHCR 镜像并重新部署。`compose.yaml` 里保留了 `build:`，拉取失败时仍允许本地 rebuild。完成后打开 `http://服务器地址:6061`。第一次启动会要求创建管理员。

若仓库或 GHCR 包仍是私有的，先在服务器上执行 `docker login ghcr.io`（GitHub 用户名 + 具有 `read:packages` 的 PAT），或在 GitHub Packages 里把这两个包改为 Public。

卷：`./data`（含 SQLite、封面、KEPUB 缓存）、`./books`、`./bookdrop`。镜像内路径为 `/app/data`、`/books`、`/bookdrop`。把主机上的书挂到 `./books`，再在网页设置里把资料库路径写成 `/books`。容器以 `1000:1000` 运行，这三个目录需要对该 UID 可写。

#### Kobo Store 元数据

kobo.com 按 TLS 指纹拦截普通客户端，页面抓取需走 **kobo-fetcher** 边车（Python + curl_cffi，模拟 Safari）。解析在 Go 里完成，封面由本服务从 `cdn.kobo.com` 下载。compose 已默认设置 `KOBO_FETCHER_URL=http://kobo-fetcher:8191` 并启动边车。

在设置里打开 Kobo 商店并选择分区（如 `tw/zh`、`hk/zh`）。若出口仍被拦，给边车设 `KOBO_PROXY`（`http://` 或 `socks5h://`）。若已有独立网络里的 Cloudflare WARP 或其它代理容器，把 `kobo-fetcher` 接到同一网络，不要让书库进程直连 kobo.com。

---

## 功能

**书库与网页**

- 完整中文化前端（默认简体中文，可切换繁體中文；全量 4,064 条词条完整覆盖，墨水靛蓝 / 亚麻纸色主题，浅色 / 深色模式）
- 内置网页阅读器：
  - **EPUB**：分章与流式阅读、高亮与笔记、阅读进度同步
  - **PDF**：书签、批注、缩放与双滚动布局
  - **漫画 CBX（CBZ / CBR / CB7）**：自然数字页序排序、长条模式（条漫）、放大镜、跨话续读
- 多格式书库扫描与内嵌元数据解析：支持 **EPUB（含 EPUB3）、PDF、MOBI / AZW / AZW3、CBZ / CBR / CB7（`ComicInfo.xml`）、FB2 / FBZ**
- 目录组织与文件监听：支持 `.ignore` 标记跳过、单文件一书 / 单文件夹一书多格式归组与格式优先级、防抖稳定写入检查、重命名保留阅读进度池、软删除恢复
- SQLite WAL + FTS5 全文搜索、书架与智能书架（Magic Shelf）规则、BookDrop 投递箱入库、封面安全校验与多规格缩略图裁剪、Sidecar 元数据与封面导入导出、定时任务与 Cron 调度引擎、操作审计日志

**元数据**

- 支持 **5 个主力元数据源**：**Google 图书**、**Open Library**、**Goodreads**、**豆瓣（Douban）**、**Kobo 商店**
- 支持按字段设置数据源优先级（`p1`–`p4`）、单字段/批量锁定防覆盖、封面搜索、以及将元数据写回原书文件（EPUB / PDF / CBZ）或 Sidecar

**Kobo / KOReader / Kindle 发书与统计**

- **Kobo 设备同步**（`BOOKLORE.` 同步令牌、增量/全量同步、阅读状态同步；EPUB 自动转 **KEPUB** 并缓存，默认内置 Go 转换器，也支持 `KEPUBIFY_PATH`）
- **KOReader 进度同步**（FileFingerprint 部分 MD5 校验、`x-auth-user` / `x-auth-key` 双向进度同步）
- **SMTP / Kindle 发书**（发信账号与收件人配置、`POST /api/v1/email/book`）
- **阅读统计**（`/api/v1/user-stats/reading/*`：热力图、连续阅读天数、阅读时段、评分对比等）

**已精简 / 未包含的功能**

本分支专注自托管网页电子书阅读与 Kobo / KOReader 同步，已从前端界面彻底隐藏（或精简未启用）：

- OPDS 目录与 Komga API
- OIDC 单点登录（使用内置本地账号密码或反向代理头认证）
- 目录型有声书、网页有声书播放器与听书统计
- 相似书籍推荐、公开书评、作者自动匹配与搜图
- Hardcover 同步与移动端专用接口
- 小众元数据源 UI（Amazon、Hardcover、ComicVine、Lubimyczytać、RanobeDB、Audible、Apple Books）
- MariaDB 外部数据库（统一使用单文件 SQLite）

**Goodreads 限制**

官方开发者接口基本已关闭。这里采用与上游 Grimmory 相同的做法：公开的 `auto_complete` 检索、ISBN 重定向，以及 Goodreads 网站使用的非官方 AppSync GraphQL。该接口和密钥可能随时失效或被限流，结果会做短时缓存。没有评分或评论时不会填假数据。

### API 说明（有意与上游不同之处）

- 持久化是 SQLite，不使用 `DATABASE_URL` / JDBC。请设 `DATABASE_PATH` 或 `DATA_DIR`。
- 初始化与健康检查使用 `{status, message, data, timestamp}` 信封；多数资源接口仍直接返回 JSON。
- 动态书架的 `filterJson` 是 JSON **字符串**。
- 新导入的文件使用 KOReader FileFingerprint 部分 MD5。按路径再次扫描时会更新哈希。
- 发书路由同时接受 `/api/v1/email/book` 与 `/api/v1/email/send`。
- Kobo 设备下载 EPUB 来源时提供 KEPUB（`/api/kobo/{token}/v1/library/{id}/download`），网页也可使用 `/api/v1/books/{id}/kepub`。

---

## English

A streamlined Go reimplementation of the [Grimmory](https://github.com/grimmory-tools/grimmory) self-hosted ebook library (a community continuation of Booklore), licensed under **AGPL-3.0**. Default storage is **SQLite** (WAL + FTS5). A single process serves both the API and the customized Angular web UI (ink-indigo `#2A4A6B` / linen-paper `#F2F3F0` theme, Simplified Chinese by default with complete Simplified & Traditional Chinese translations).

### Build and run

Go **1.24+**.

```bash
cd grimmory-go
go test ./...
go build -o grimmory ./cmd/grimmory
./grimmory
```

Open `http://127.0.0.1:6060`. The UI defaults to Simplified Chinese (`zh`) and supports Traditional Chinese (`zh-Hant`) and other languages in settings. First launch asks you to create an admin, then add a library path and scan.

Pre-built images are published to GHCR on push to `main`:

- `ghcr.io/x6ufeng/grimmory-go:latest`
- `ghcr.io/x6ufeng/grimmory-go/kobo-fetcher:latest`

Default `compose.yaml` maps host port **6061** to container 6060 (`GRIMMORY_PORT` overrides the host port), uses container names `grimmory-go` and `kobo-fetcher-go`, starts `kobo-fetcher` by default, and sets `TZ=Asia/Taipei`. To update a Dockge stack:

```bash
cd /opt/stacks/grimmory-go
git pull
```

Then pull the GHCR images in Dockge and redeploy (or allow a local rebuild; `build:` contexts are kept). Open `http://server:6061`. Mount books at `./books` and set the library path to `/books` in settings.

If the GHCR packages are private, `docker login ghcr.io` on the server (GitHub username + a PAT with `read:packages`), or make the packages Public.

For Kobo Store metadata, compose already sets `KOBO_FETCHER_URL=http://kobo-fetcher:8191`. If you isolate egress through a WARP or other proxy container, attach `kobo-fetcher` to that network and set `KOBO_PROXY`. See the Chinese section above for environment variables.

### Features

- Library scanning, FTS5 search, smart shelves, BookDrop intake, Sidecar export/import, scheduled tasks & cron engine
- Embedded metadata parsing & write-back for **EPUB (incl. EPUB3), PDF, MOBI / AZW / AZW3, CBZ / CBR / CB7 (`ComicInfo.xml`), FB2 / FBZ**
- Built-in web readers (**EPUB** chapters/streaming, **PDF** bookmarks & annotations, **CBX** long-strip & magnifier) with backend progress sync
- **5 active metadata providers**: Google Books, Open Library, Goodreads, Douban, and Kobo Store (with field-level priorities `p1`–`p4` and field locks)
- **Kobo device sync** with automatic EPUB-to-KEPUB conversion (built-in Go converter by default, optional `kepubify` via `KEPUBIFY_PATH`)
- **KOReader progress sync** (partial MD5 fingerprint) and **SMTP / Kindle email delivery**
- **Pruned scope** (hidden from UI): OPDS & Komga API, OIDC login, folder audiobooks & audio player, similar-book recommendations / public reviews / author auto-match, Hardcover sync, and niche metadata providers (Amazon, Hardcover, ComicVine, Lubimyczytać, RanobeDB, Audible, Apple Books)

**Goodreads limitation:** there is no supported official API. This port uses the same unofficial public autocomplete + GraphQL path as upstream Grimmory. It may break or be rate-limited. Ratings are shown only when the source returns them; nothing is invented.
