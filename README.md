# Kindle 黑白仪表盘

![Kindle 黑白仪表盘截图](./Screenshot.png)

首次部署时运行 `cp -n config.example.yaml config.yaml`，在本地配置中填写后台密码及所需服务凭据。

在安装 Go 1.22 或更高版本的电脑上运行：

```sh
go run -buildvcs=false . -config config.yaml
```

Kindle 和电脑连接同一局域网，浏览器打开 `http://电脑的局域网IP:8080/`。页面以 1448 × 1072 横屏排版，无需 JavaScript。左栏显示时钟、公历、农历和天气，右栏显示月历及最近 24 小时内最新的四条通知。农历覆盖 2000 至 2100 年，月份起始日期由 ICU 中文历法生成。

在局域网浏览器打开同一地址的 `/admin`，使用用户名 `admin` 和配置文件中 `admin.password` 的值登录。修改密码后请重启服务。旧配置需要补上该字段才能进入后台。Docker 部署请修改宿主机的 `data/config.yaml`。后台保存时会重写 YAML 并立即载入；手工编辑文件后请重启服务。

页面、天气和通知的刷新间隔均以秒计。页面默认每 60 秒重载，天气默认每 900 秒更新一次。天气由服务端向 Open-Meteo 请求，后台可修改显示城市及用于查询的经纬度。ntfy 默认关闭，在后台为每个同服务器的主题填写显示名称和 URL。YAML 使用 `plugins.ntfy.topics` 列表，每项包含 `name` 和 `url`。未命名时显示原始主题名，旧版 `topic_url` 和 `topic_urls` 仍可使用。各主题共用轮询间隔与访问令牌，通知栏标注来源并合并显示最新四条。私有主题的访问令牌放入配置项 `plugins.ntfy.token_env` 指定的服务端环境变量，默认为 `NTFY_TOKEN`。

左栏天气下方的“每日一言”会在每次自动或手动刷新时通过 Go 服务端重新请求 Hitokoto。后台可开关栏目或切换类别，对应 YAML 中的 `plugins.hitokoto.enabled` 和 `plugins.hitokoto.category`（`d` 文学、`i` 诗词、空字符串为全部）。

后台的“右侧月历”可切换月历显示、每周起始日和当天高亮。YAML 对应 `plugins.calendar.enabled`、`plugins.calendar.week_start`（`monday` 或 `sunday`）和 `plugins.calendar.highlight_today`。关闭月历后，已启用的通知仍会显示。

## 左右栏布局

打开后台的“展示布局”，勾选要显示的栏目，拖到同栏的新位置或另一栏后保存。也可以使用上移、下移和换栏按钮。关闭的栏目会保留位置。YAML 中的 `layout.left` 和 `layout.right` 按展示顺序列出栏目，每个栏目只出现一次。旧配置会沿用原来的左右布局。

## Air 本地开发

已安装 Air 时，在项目目录运行：

```sh
air -c .air.toml
```

Go 代码、嵌入的 HTML 模板、农历数据或 YAML 配置变更后会重新构建并运行。

## Docker 部署

首次启动前，将当前配置复制到持久化目录，再构建和启动：

```sh
mkdir -p data
cp -n config.yaml data/config.yaml
docker compose up -d --build
```

展示页和后台分别位于 8080 端口的 `/` 和 `/admin`。容器读写宿主机的 `data/config.yaml`，整个目录挂载以支持后台原子保存。容器内监听地址使用 `:8080`。私有 ntfy 主题使用宿主环境传入的 `NTFY_TOKEN`。

“年度进度”按仪表盘时区计算，每行代表一个月，每点代表一天。实心点表示已经过去的完整日期，带中心点的圆圈标记今天。倒计时显示今天与下一年元旦相差的日历天数。可在后台拖动或关闭该栏目，YAML 开关为 `plugins.year_progress.enabled`。

## Todoist 待办事项

在 `config.yaml` 的 `plugins.todoist.api_token` 中填入 Todoist 个人 API 令牌，设置 `plugins.todoist.enabled: true` 后重启服务。Docker 部署修改 `data/config.yaml` 并运行 `docker compose restart dashboard`。令牌字段留空时读取环境变量 `TODOIST_API_TOKEN`。在后台的“展示布局”勾选“待办事项”并保存，即可移动和排序。默认展示今天到期或已逾期的未完成任务，最多五条。后台支持修改 Todoist 英文筛选表达式，留空即可从全部未完成任务中取前五条。按页面配置的刷新间隔轮询，任务在 Todoist 中管理。

后台“展示布局 → 主页方向”支持原始方向、横屏顺时针 90°、横屏顺时针 270° 和自动。YAML 字段 `orientation` 分别为 `landscape`（默认）、`landscape_90`、`landscape_270` 和 `auto`。两种横屏角度都会整体旋转双栏页面，旋转后的宽、高互换。旧值 `portrait` 仍按 90° 显示。

在后台“展示布局”填写页面宽高，或在 YAML 设置 `resolution.width` 和 `resolution.height`，单位为 CSS 像素，填写旋转前的尺寸。默认是 1448 × 1072。自动模式将这组尺寸用作上限，并随视口方向切换。

## RSS 订阅

在后台勾选“RSS 订阅”，每行填写一个 RSS 或 Atom 订阅地址后保存。主页合并展示最新五篇文章，点击标题可打开原文。也可通过 YAML 的 `plugins.rss.enabled`、`plugins.rss.urls` 和 `plugins.rss.refresh_seconds` 设置，默认每 900 秒拉取一次。

RSS 缓存保存在数据目录的 `rss-cache.json`，重启或拉取失败时继续使用上次成功的结果。

## 事件倒计时

在后台“展示布局”开启“事件倒计时”，再填写事件名称和日期。主页按日期展示即将到来的事件，当天显示“今天”，过期事件自动隐藏。YAML 的 `plugins.countdown.enabled` 控制栏目开关，事件保存到数据目录的 `countdown-events.json`。

天气栏的逐时降水概率默认开启，可在后台“天气”设置中关闭，或在 YAML 中设置 `plugins.weather.show_precipitation: false`。

## 数据目录

用 YAML 顶层 `data_dir` 设置 RSS 缓存和倒计时事件的存储目录。默认 `data`，相对路径以配置文件所在目录为准。使用默认 Compose 挂载时，宿主机上的数据文件位于 `data/data/`。配置文件只保留 `plugins.countdown.enabled`，请移除旧的 `plugins.countdown.events` 字段。
