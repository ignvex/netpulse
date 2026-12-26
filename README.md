# NetPulse

基于 Go 和 TS 实现的网络与协议诊断台。

## 工具清单

- 连接指纹
- DNS 查询
- TLS 证书链
- HTTP 延迟与抖动

## 1. 快速安装/更新

```bash
# 安装
curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- install

# 更新
curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- update
```

补充参数

```bash
# 指定端口或监听地址
curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- install --port 9001
curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- install --addr 0.0.0.0:9001

# 指定版本或回滚
curl -fsSL https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh | bash -s -- update v0.1.0
np update --rollback

# GitHub 加速
GH_PROXY=https://ghfast.top bash -c "$(curl -fsSL https://ghfast.top/https://raw.githubusercontent.com/ignvex/netpulse/main/netpulse.sh)" _ update
```

## 2. 便捷操作

```bash
np doctor                  # 运行自检
np status                  # 服务状态
np logs -f                 # 实时日志
np update                  # 在线更新
np update --from /root     # 本地离线更新
np update --rollback       # 回滚版本
np uninstall               # 卸载服务
np uninstall --purge       # 卸载并删除目录
```
