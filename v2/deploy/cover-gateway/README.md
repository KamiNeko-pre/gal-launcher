# Gal Launcher v2 自建横版搜图聚合缓存网关 (`cover-gateway`)

极轻量单文件 Go 服务（1核1G Linux 服务器常驻内存 < 40 MB），用于将 **SteamGridDB / IGDB / 官方全网图搜** 等需要官方 Key 的高画质横版图源托管在你的服务器上，并通过 **14 天持久化缓存 + 并发合并（Singleflight）+ 单 IP 令牌桶限流 + 图片资产中转缓存** 实现：
- 客户端零配置、零泄漏 API Key、1–2 秒开箱一键搜出高分辨率纯净横版主视觉；
- 同一作品 1000 人搜索只消耗 1 次上游 API 额度，避免共享 Key 撞限流；
- 前置挂你的域名 + Cloudflare CDN 后，国内客户端拉图免超时。

---

## 方式一：Docker Compose 一键部署（推荐）

```bash
cd v2/deploy/cover-gateway
cp .env.example .env
# 编辑 .env 填入 PUBLIC_BASE_URL、STEAMGRIDDB_API_KEY（以及可选 IGDB / Brave / Google CSE Key）
docker compose up -d --build
```

验证服务：
```bash
curl -s http://127.0.0.1:8787/healthz
```

---

## 方式二：Linux 单二进制 + systemd 部署

在任意装有 Go 1.25 的机器（含 Windows 本机）交叉编译 Linux 二进制：

```powershell
Set-Location d:\script\v2
$env:CGO_ENABLED='0'; $env:GOOS='linux'; $env:GOARCH='amd64'; $env:GOTOOLCHAIN='local'
go build -trimpath -ldflags="-s -w" -o deploy/cover-gateway/cover-gateway-linux-amd64 ./cmd/cover-gateway
```

将二进制与 `.env` 上传至服务器 `/opt/gal-cover-gateway/` 后启用 systemd：

```bash
chmod +x /opt/gal-cover-gateway/cover-gateway
cp cover-gateway.service /etc/systemd/system/
systemctl daemon-reload
systemctl enable --now cover-gateway
```

---

## 绑定域名与 HTTPS

- 使用 **Caddy**（自动申请 TLS 证书）：参考 `Caddyfile.example`；
- 使用 **Nginx**：参考 `nginx.conf.example`；
- 若在域名 DNS 前套 **Cloudflare 代理（橙云）**，`/v1/covers/asset/*` 已自带 `Cache-Control: public, max-age=2592000, immutable` 与 `ETag`，图片会自动在边缘节点缓存加速。

## 客户端接入

打开 `gal-launcher-v2.exe` -> **设置** -> **资料源** -> **自建横版搜图聚合网关**，填入你的域名（例如 `https://cover.yourdomain.com`）与可选 Token，点「测试连接」看到服务端能力列表后保存即可。若服务器临时维护或不可达，客户端会自动无感回退至本地多源并发搜图。
