# NetPulse (`net.ignvex.cc`)

轻量级、无状态、单文件静态二进制的「网络与协议诊断台」Web 服务，专为 `1 vCPU / 2GB RAM / 20GB SSD` 级 Linux VPS 设计。

## 核心特性

- **单文件零磁盘写入**：Go 1.22+ 纯标准库 + `//go:embed` 内嵌前端静态资源（`CGO_ENABLED=0`），零数据库依赖，日志仅向 `stderr` 输出 `WARN/ERROR` 交由 `journald` 托管。
- **常驻内存 12MB ~ 20MB**：
  - 16 分片零指针（`noscan`）双层令牌桶限流器，全局硬上限 `4096` IP，满载约 `425 KB`，每 5 分钟 TTL 扫描并主动缩容紧凑化底层 Map。
  - 全局 32 槽外发并发闸门 + `4KB` 请求体硬上限 + TLS 握手即断（禁用会话票据缓存、不保留 X.509 ASN.1 树）。
  - 配合 `GOGC=50`、`GOMEMLIMIT=40MiB` 与 Systemd `MemoryHigh=48M` / `MemoryMax=64M`。
- **4 个确定性无状态协议工具（严禁大流量带宽测速）**：
  1. `GET /api/v1/echo`：访客 IPv4/IPv6、1.5s 限时 PTR 反查、客户端端口、HTTP 协议、Caddy 边缘 TLS 版本/套件、规范化请求头。
  2. `POST /api/v1/dns`：`A / AAAA / CNAME / MX / TXT / NS` 多记录查询，支持系统默认 / `1.1.1.1:53` / `8.8.8.8:53` 三视角切换（3s 超时）。
  3. `POST /api/v1/tls-check`：白名单端口（`443, 8443, 465, 993, 853`）4s 纯 TLS 握手即断，提取证书链、SAN、ALPN、SHA-256 指纹与剩余有效天数。
  4. `GET /api/v1/ping`：`< 64 Bytes` 微秒级无缓存空探针，前端串行采样实时绘制 RTT / Jitter SVG 曲线。
- **底层 Socket 级防 SSRF**：`net.Dialer.Control` 在内核 `connect()` 前校验解析后的真实目标 IP，彻底拦截 `0.0.0.0/8`、`127.0.0.0/8`、`::1`、RFC1918 私网、`169.254.0.0/16` 云元数据、`100.64.0.0/10` CGNAT、NAT64 与 6to4 等保留段，消除 DNS Rebinding (TOCTOU) 窗口。

## 本地交叉编译打包（不在 VPS 编译）

```bash
# 首次安装前端极简构建依赖（仅 TypeScript + Vite，零运行时依赖）
pnpm --dir web install --ignore-scripts

# 一键执行前端构建 + Go -race 测试 + linux/amd64 静态二进制编译打包
bash scripts/package.sh
```

构建完成后产物位于 `release/`：
- `release/netpulse-linux-amd64.tar.gz`
- `release/install.sh`
- `release/SHA256SUMS`

## VPS 一键部署与升级

```bash
scp release/netpulse-linux-amd64.tar.gz release/install.sh root@<your-vps>:/root/
ssh root@<your-vps> 'bash /root/install.sh'
```

安装脚本会自动脱离 `/root` 工作目录，将二进制原子安装至 `/usr/local/bin/netpulse` (`0755`)，写入沙盒加固版 `/etc/systemd/system/netpulse.service`，启动服务并通过 `curl -fsS http://127.0.0.1:9001/api/v1/echo` 完成健康自检。

Caddy 反向代理接入请参考 `deployments/Caddyfile.snippet`。
