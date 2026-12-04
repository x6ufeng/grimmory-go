# Grimmory Go

这是 [Grimmory](https://github.com/grimmory-tools/grimmory)（Booklore 的社区后继版）的 Go 重写：自托管书库，同一个进程提供 API 和网页前端。许可为 **GNU Affero General Public License v3.0**，与上游相同，并非 Grimmory 或 Booklore 官方项目。详见 `LICENSE` 与 `NOTICE`。

默认数据库是 **SQLite**（WAL + FTS5），不需要 MariaDB。数据目录里一个文件即可运行。

前端是移植自上游的 Angular 应用，并按书库阅读场景做了视觉调整（默认主题为墨水色与亚麻纸色，可选浅色 / 深色）。界面默认简体中文，设置里可切换繁體中文和其他语言。功能包括书库浏览、内置阅读器、元数据检索、Kobo / KOReader / Kindle 发书和 OPDS。

Docker 镜像会在构建阶段编译该前端，并放到容器内的 `/app/web/dist`（`WEB_DIR`）。用 Dockge 或 `docker compose up --build` 重建即可，不必在服务器上单独编译前端。若 `WEB_DIR` 里没有 `index.html`，仍会回退到内置的简易界面。

---

## 构建与运行

需要 Go 1.23+。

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
| `OIDC_ISSUER` / `OIDC_CLIENT_ID` / `OIDC_CLIENT_SECRET` / `OIDC_REDIRECT_URL` | 空 | OIDC 授权码 + PKCE |
| `KOBO_FETCHER_URL` | 空 | kobo-fetcher 边车，例如 `http://kobo-fetcher:8191`。不设则直连 kobo.com（通常会被 Cloudflare 以 403 拒绝） |
| `KOBO_STORE` | `us/en` | 默认 Kobo 商店路径（`tw/zh`、`jp/ja` 等）。设置页可覆盖 |
| `KEPUBIFY_PATH` | 空 | 可选的 kepubify 可执行文件。不设时使用内置 Go 转换器 |

### Docker / Dockge

```bash
docker compose up --build
```

镜像是多阶段构建：先编译 Angular 前端，再编译 Go 服务，最后把前端产物复制到 `/app/web/dist`。在 Dockge 里打开对应栈，点「重新部署」或「更新」并允许重新 build 即可，不必先在宿主机跑 `pnpm build`。

若要和仍占 6060 的原版 Grimmory 并存，把端口写成 `"6061:6060"`（容器内仍听 6060）。然后打开 `http://服务器地址:6061`。

卷：`./data`（含 SQLite、封面、KEPUB 缓存）、`./books`、`./bookdrop`。镜像内路径为 `/app/data`、`/books`、`/bookdrop`。把主机上的书挂到 `./books`，再在网页设置里把资料库路径写成 `/books`。容器以 `1000:1000` 运行，这三个目录需要对该 UID 可写。

#### Kobo Store 元数据

kobo.com 按 TLS 指纹拦截普通客户端，页面抓取需走 **kobo-fetcher** 边车（Python + curl_cffi，模拟 Safari）。解析在 Go 里完成。封面由本服务从 `cdn.kobo.com` 下载。

```bash
KOBO_FETCHER_URL=http://kobo-fetcher:8191 docker compose --profile kobo up --build
```

在设置里打开 Kobo 商店并选择分区（如 `tw/zh`）。若出口仍被拦，给边车设 `KOBO_PROXY`（`http://` 或 `socks5h://`）。若已有独立网络里的 Cloudflare WARP 或其它代理容器，把 `kobo-fetcher` 接到同一网络，不要让书库进程直连 kobo.com。

---

## 功能

**书库与网页**

- 内置中文前端（默认简体，可切换繁體）：初始化、登录、浏览、搜索、封面、详情、下载
- 内置阅读器：EPUB（分章）、PDF、漫画 CBZ/CBR/CB7、有声书播放；阅读进度会写入后端
- 扫描资料库路径并导入 EPUB、MOBI、AZW、AZW3、FB2、PDF、CBZ、CBR、CB7、M4B、M4A、MP3、OPUS
- SQLite FTS5 搜索

**元数据**

- Google 图书、开放图书馆（Open Library）、Kobo 商店、Goodreads
- 可在书页上检索并写回书目；Goodreads 的评分只在来源返回时显示，不会编造

**Kobo / KOReader / Kindle / OPDS**

- Kobo 设备同步（`BOOKLORE.` 同步令牌）。来源为 EPUB 时，下载会先转成 **KEPUB** 再交给设备；转换结果缓存在数据目录
- 网页也可单独转换 / 下载 KEPUB。默认使用内置 Go 转换器（给正文加上 `koboSpan`）；若设置了 `KEPUBIFY_PATH` 或 PATH 里有 `kepubify`，会优先调用它
- KOReader 进度同步（FileFingerprint 部分 MD5，`x-auth-user` / `x-auth-key`）
- SMTP / Kindle 发书（发信账号与收件人、`POST /api/v1/email/book`）
- OPDS v1/v2 目录（基本认证或 JWT），设置页会显示目录地址

其它仍保留的能力：书架与动态书架规则、BookDrop、OIDC、批注 API、远程头认证。这些不是当前产品的重点，但没有删掉。

**Goodreads 限制**

官方开发者接口基本已关闭。这里采用与上游 Grimmory 相同的做法：公开的 `auto_complete` 检索、ISBN 重定向，以及 Goodreads 网站使用的非官方 AppSync GraphQL。该接口和密钥可能随时失效或被限流，结果会做短时缓存。没有评分或评论时不会填假数据。

**尚未完成（非当前目标）**

- OIDC 组映射与强制仅 SSO
- Hardcover、ComicVine、豆瓣、Audible 等其它元数据源
- 有声书转码、部分非 `chpl` 章节格式
- Komga API、WebSocket、笔记统计面板、MariaDB 导入

### API 说明（有意与上游不同之处）

- 持久化是 SQLite，不使用 `DATABASE_URL` / JDBC。请设 `DATABASE_PATH` 或 `DATA_DIR`。
- 初始化与健康检查使用 `{status, message, data, timestamp}` 信封；多数资源接口仍直接返回 JSON。
- 动态书架的 `filterJson` 是 JSON **字符串**。
- 新导入的文件使用 KOReader FileFingerprint 部分 MD5。按路径再次扫描时会更新哈希。
- 发书路由同时接受 `/api/v1/email/book` 与 `/api/v1/email/send`。
- Kobo 设备下载 EPUB 来源时提供 KEPUB（`/api/kobo/{token}/v1/library/{id}/download`），网页也可使用 `/api/v1/books/{id}/kepub`。

---

## English

A Go reimplementation of the [Grimmory](https://github.com/grimmory-tools/grimmory) self-hosted library (a community continuation of Booklore), licensed under **AGPL-3.0**. Default storage is **SQLite** (WAL + FTS5). The same process serves the API and the ported Angular web UI (Simplified Chinese by default, with a Traditional Chinese option).

### Build and run

Go 1.23+.

```bash
cd grimmory-go
go test ./...
go build -o grimmory ./cmd/grimmory
./grimmory
```

Open `http://127.0.0.1:6060`. The UI is Simplified Chinese by default, with a Traditional Chinese toggle in settings. First launch asks you to create an admin, then add a library path and scan.

Docker / Dockge: `docker compose up --build` (or a Dockge stack rebuild) compiles the Angular app into `/app/web/dist`. No separate frontend build is required on the server. To run beside an existing Grimmory on port 6060, map `6061:6060`.

For Kobo Store metadata (Cloudflare usually blocks a direct Go client):

```bash
KOBO_FETCHER_URL=http://kobo-fetcher:8191 docker compose --profile kobo up --build
```

If you already isolate egress through a WARP or other proxy container, attach `kobo-fetcher` to that network and set `KOBO_PROXY`. See the Chinese section above for environment variables.

### Features

- Library scan, search, covers, details, download
- Built-in reader (EPUB chapters, PDF, CBZ/CBR/CB7, audiobook) with progress
- Metadata from Google Books, Open Library, Kobo Store, and Goodreads
- Kobo device sync; EPUB sources are converted to **KEPUB** (cached under the data dir). Built-in Go converter by default; optional `kepubify` via `KEPUBIFY_PATH`
- KOReader progress sync and SMTP/Kindle sending
- OPDS catalog; the settings page shows the catalog URL

**Goodreads limitation:** there is no supported official API. This port uses the same unofficial public autocomplete + GraphQL path as upstream Grimmory. It may break or be rate-limited. Ratings are shown only when the source returns them; nothing is invented.

KEPUB conversion, Kobo download, frontend serving, and Goodreads parsing are covered by unit/HTTP tests (`go test ./...`).
