<div align="center">

# sgcc-power

[![License](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)
[![Go Version](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)](go.mod)
[![Docker](https://img.shields.io/badge/docker-alpine%203.20-2496ED?logo=docker&logoColor=white)](Dockerfile)
[![CGO](https://img.shields.io/badge/CGO-disabled-2CB67D)](Dockerfile)
[![SQLite](https://img.shields.io/badge/SQLite-pure%20Go-003B57?logo=sqlite&logoColor=white)](https://pkg.go.dev/modernc.org/sqlite)
[![GitHub Stars](https://img.shields.io/github/stars/XuXuebin/sgcc-power?style=social)](https://github.com/XuXuebin/sgcc-power/stargazers)

**自托管的国家电网（网上国网）电费与用电量仪表盘**

一个 Go 单二进制 + 纯 Go SQLite，跑在 NAS / 家用服务器上，
把网上国网 App 里的余额、峰谷分时用电、月度账单和交费记录变成你自己的长期数据。

[快速部署](#快速部署) · [API 接口](#api-接口) · [Homepage 集成](#homepage-customapi-配置示例) · [免责声明](#免责声明)

</div>

## 为什么是 sgcc-power

- **数据留在本地**：网上国网只给你看最近 7 天日用电、当年账单、近一年 20 条交费记录；sgcc-power 首次接入自动补拉最多 **730 天日用电**与**往年月度账单**，之后每 30 分钟自动入库，永久累计。
- **临时故障不空白**：某个子接口偶尔失败、或服务重启未登录时，自动用 SQLite 里的历史数据兜底展示。
- **零依赖单二进制**：模板与静态资源 `go:embed` 打包，`CGO_ENABLED=0` 交叉编译，alpine 镜像直接跑，无 Node、无外部数据库。
- **隐私友好**：对外只暴露户号尾号；历史接口用 16 位摘要 id，完整户号不出库、不进浏览器。
- **Homepage / Home Assistant 友好**：扁平 JSON 接口直接对接 `customapi`，所有数据可 CSV / JSON 导出。

## 界面预览

| 近 7 日（默认） | 近 30 日（横向滚动） |
|---|---|
| ![近 7 日用电](docs/preview-7d.png) | ![近 30 日用电](docs/preview-30d.png) |

| 历史趋势与导出 | 移动端 |
|---|---|
| ![历史趋势弹窗](docs/preview-history.png) | ![移动端](docs/preview-mobile.png) |

<details>
<summary>完整长图</summary>

![sgcc-power 完整界面](docs/preview.png)

</details>

> 截图为示例数据。

## 功能特性

- **多账号 / 多户号**：短信验证码登录、多账号并存、单独登出；自动识别峰谷 / 采暖用电类型。
- **电费与用电可视化**：余额 / 欠费 / 已结清三态、本月已产生与均价估算、最新日用电、上月电费、近 7 / 30 / 90 日峰谷平尖分时柱图、跨年可滚动月度账单、交费记录、户号级停电通知。
- **本地历史持久化**：纯 Go SQLite（`data/history.db`），永久累计逐日用电、跨年月度账单、交费记录与余额变化轨迹；提供历史查询、余额走势折线图、年度用电 / 电费同比表与 CSV / JSON 导出。
- **单二进制部署**：模板与静态资源编译期通过 `go:embed` 打包，无需 Node 或外部运行时。
- **Homepage 集成**：提供 `/api/households`、`/api/household`、`/api/summary`、`/api/state` 等 JSON 接口。
- **安全细节**：`config.enc` 可选 AES-256-GCM 加密、数据文件 `0600`、`X-Frame-Options` / `nosniff` 等安全响应头、日志自动脱敏。

## 目录结构

```text
.
├── cmd/
│   ├── sgcc-power/      # 服务入口（信号处理与 HTTP 启动）
│   └── mkconfig/        # 旧版 sgcc-go 配置迁移工具
├── internal/
│   ├── history/         # SQLite 历史存储：建表迁移、幂等写入、查询与 CSV/JSON 导出
│   ├── config/          # 账号配置持久化（明文或 AES-256-GCM 加密）
│   ├── sgcc/            # 国网 App 信封协议、登录、数据查询与内嵌 CA 证书
│   ├── service/         # 定时刷新、均价计算、登录态编排与快照写入
│   └── server/          # HTTP 路由、安全响应头、模板渲染与静态资源服务
├── web/
│   ├── embed.go         # //go:embed templates static
│   ├── templates/       # index.html, topbar.html, modal.html
│   └── static/          # 模块化 CSS 与原生 JS
├── deploy/run.sh        # 精简容器启动脚本示例（如 fnOS 挂载场景）
├── Dockerfile
└── docker-compose.yml
```

## 环境变量

| 变量 | 必填 | 默认值 | 说明 |
|---|---|---|---|
| `SGCC_SM2_PUBLIC` | 否 | 内置默认值 | 覆盖网关请求信封使用的 SM2 公钥（130 hex）；为国网 App 通用通信参数，非个人凭据 |
| `SGCC_SM2_PRIVATE` | 否 | 内置默认值 | 覆盖网关响应密钥解密使用的 SM2 私钥（64 hex）；参考 [elvin-li/unihome](https://github.com/elvin-li/unihome/blob/main/unihome/platforms/sgcc/app_client.py)，若官方轮换密钥可直接通过环境变量覆盖 |
| `SGCC_BASE_URL` | 否 | `https://csc-service.sgcc.com.cn:28630` | 网关基础地址 |
| `SGCC_ADDR` | 否 | `:8099` | HTTP 监听地址 |
| `SGCC_DATA_DIR` | 否 | `./data` | 持久化配置 `config.enc`、快照 `latest.json` 与历史库 `history.db` 目录 |
| `SGCC_HISTORY` | 否 | `on` | 设为 `off` 时禁用 SQLite 历史存储，`/api/history/*` 返回 503，其余功能不受影响 |
| `SGCC_PASSPHRASE` | 否 | — | 设置后使用 PBKDF2 + AES-256-GCM 加密 `config.enc` |
| `SGCC_PASSPHRASE_FILE` | 否 | — | 从文件读取加密口令（优先级低于 `SGCC_PASSPHRASE`） |
| `SGCC_WEB_DIR` | 否 | — | 开发调试用：指向本地 `web/` 目录以实时热加载模板和静态文件 |

> [!WARNING]
> **关于配置文件加密与内网安全**
> - 本项目默认未开启用户登录鉴权，**请勿直接暴露到公网**，仅建议在内网或受信任反代（带认证）后运行。
> - 当 `SGCC_PASSPHRASE` 和 `SGCC_PASSPHRASE_FILE` 均未设置时，`SGCC_DATA_DIR/config.enc` **仍使用 `.enc` 后缀，但实际以明文 JSON 保存**（含登录态 token 与手机号），请确保数据目录权限（`0700` / `0600`）仅本机受信任用户可读。

## 快速部署

### Docker Compose（推荐）

开箱即用，直接启动：

```bash
# 可选：启用配置加密
# export SGCC_PASSPHRASE="<your-strong-passphrase>"
# 可选：覆盖内置 SM2 通信密钥
# export SGCC_SM2_PUBLIC="<hex>"
# export SGCC_SM2_PRIVATE="<hex>"

docker compose up -d --build
```

启动后访问 `http://<NAS_IP>:8099`，点击「去登录」通过短信验证码添加账号即可。

### 源码构建

需要 Go 1.24+：

```bash
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o sgcc-power ./cmd/sgcc-power
./sgcc-power
```

## API 接口

- `GET /`：Web 仪表盘
- `GET /api/state`：完整状态快照（与 `data/latest.json` 一致）
- `GET /api/households` / `GET /api/household`（支持 `?only=<户号尾号或账号名>`）：扁平化户号视图，适合 Homepage `customapi` widget
- `GET /api/summary`：首个户号摘要
- `GET /api/accounts`：已配置账号列表（仅返回名称、脱敏手机号与登录状态）
- `GET /api/history/daily?id=<id>&days=30`（或 `&from=YYYY-MM-DD&to=YYYY-MM-DD`）：日用电明细与区间汇总（`days` 1~730）
- `GET /api/history/monthly?id=<id>`：跨年月度账单与按年汇总（含同比）
- `GET /api/history/balance?id=<id>&days=90`：余额 / 待缴轨迹（`days=0` 表示全量）
- `GET /api/history/payments?id=<id>&limit=200`：累计交费记录与总笔数 / 金额汇总（`limit` 上限 1000）
- `GET /api/history/export?id=<id>&type=daily|monthly|payments|balance&format=csv|json`：下载导出（CSV 含 UTF-8 BOM）
- `POST /api/refresh`：立即触发后台全量刷新
- `POST /api/login/sms` / `POST /api/login/verify`：发送短信验证码与校验登录（JSON Body）
- `POST /api/logout?name=<账号名>`：清除指定账号登录态

> 新户号首次入库时会自动补拉最多 730 天的日用电历史；之后每次刷新只拉近 7 天，历史数据继续保存在本地 SQLite。查询接口的 `days` 参数也支持最近 1~730 天；任意区间可用 `from/to`。
> 历史接口中的 `id` 为 `/api/state` 里每个户号的 `id` 字段（由省份 + 户号计算的 16 位摘要，不暴露完整户号），也兼容直接传户号尾号或户名。
- `GET /healthz`：健康检查（全部账号就绪返回 `200`，否则 `503`）

### Homepage `customapi` 配置示例

```yaml
- 电费:
    widget:
      type: customapi
      url: http://sgcc-power:8099/api/household?only=123456
      mappings:
        - field: balance
          label: 可用余额
          format: number
          prefix: "¥"
        - field: usage
          label: 最新日用电
          format: number
          suffix: " kWh"
        - field: month_fee
          label: 上月电费
          format: number
          prefix: "¥"
```

## 赞赏支持

如果这个项目对你有帮助，欢迎请作者喝杯咖啡：

<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/sponsor-dark.jpg" />
    <source media="(prefers-color-scheme: light)" srcset="docs/sponsor-light.jpg" />
    <img src="docs/sponsor-light.jpg" width="620" alt="请作者喝杯咖啡" />
  </picture>
</p>

## 免责声明

本项目仅供个人自托管与技术学习交流使用。内置默认信封通信密钥为国网官方客户端通用协议参数（参考开源项目 [elvin-li/unihome](https://github.com/elvin-li/unihome/blob/main/unihome/platforms/sgcc/app_client.py)），不包含任何个人账号凭据，亦与国家电网有限公司无任何关联。请合理控制刷新频率（默认 30 分钟），勿用于商业用途或高频自动化请求。
