# portguard 管理服务端

portguard 是一个服务器端口访问管理系统。服务端（本项目）提供 WebSocket 接口与客户端守护进程通信，网页管理界面供管理员操作，以及自助申请接口供普通用户申请访问权限。

## 功能

- **WebSocket 服务**：客户端守护进程连接上报端口信息，接收策略指令
- **网页管理界面**：管理员审批客户端接入，管理端口策略、API Token 和用户，按机器查看 SSH 登录日志
- **自助申请**：普通用户自助申请访问某台服务器的某个端口
- **只读 REST API**：API Token 认证的只读接口，供外部系统查询状态

## 部署

### 单二进制部署

下载对应平台的 release 包，解压后包含：

```
portguard-server         # 主程序
config.example.yaml      # 配置示例
```

运行：

```bash
./portguard-server -c config.yaml
```

### 构建并运行

```bash
make build
./bin/portguard-server -c config.yaml
```

## 配置

配置文件为 YAML 格式，示例见 `config.example.yaml`。关键配置项：

```yaml
listen: 127.0.0.1:8080            # HTTP 和 WebSocket 共用此地址
database: ./data/portguard.db
trusted_proxies: [127.0.0.1]      # 只信任这些地址的 X-Forwarded-For
log_level: info

auth:
  admin_itcode: admin              # 初始管理员 itcode
  email_domain: example.com        # 邮箱域名，邮箱 = itcode@email_domain
  send_code_url: https://mail.example.com/api/send
  code_length: 6
  code_ttl: 5m
  code_resend_interval: 60s
  code_max_attempts: 5
  session_ttl: 168h

self_service:
  renew_period: 8760h              # 续期周期，默认 1 年
  expire_check_interval: 1h
  mac_lookup_interval: 5m
  mac_lookup_max_age: 168h

stats:
  report_interval_secs: 60         # 客户端发送 stats 的间隔
  retention: 720h                  # 保留 30 天的统计历史

ssh_audit:
  retention: 2160h                 # 保留 90 天的 SSH 登录事件

access_events:
  retention: 168h                  # 保留 7 天的端口访问采样事件
```

## 客户端配置

客户端守护进程在 `/etc/portguard/config.yaml` 中配置：

```yaml
server:
  url: wss://pg.example.com/ws
```

客户端不需要 token。服务端用客户端连接所用网卡的 MAC 地址识别机器；新机器首次连接后处于“待审批”状态，管理员在网页管理界面批准后才会同步策略和数据。详见 `protocol.md` 第 3 节。

## Nginx 配置示例

```nginx
# WebSocket 代理
location /ws {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_read_timeout 86400s;
}

# HTTP 服务
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_set_header Host $host;
    proxy_set_header X-Real-IP $remote_addr;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
}
```

## 开发

### 前置要求

- Go 1.27.3+
- Node.js 20+
- pnpm 8+

### 本地开发

```bash
# 构建前端
make web

# 启动开发服务器
pnpm -C web dev

# Go 后端开发
go run ./cmd/portguard-server -c config.example.yaml
```

### 构建

```bash
# 构建 Go 后端
make build

# 构建前端
pnpm -C web build
# 或
make web
```

### 测试

```bash
make test
```

## 项目结构

```
cmd/portguard-server/     # 主程序入口
internal/
  audit/                  # 审计日志
  auth/                   # 认证（验证码、会话）
  config/                 # 配置加载与校验
  httpapi/
    web/                  # /api/web/*（会话 + CSRF）
  hub/                    # WebSocket 会话管理
  policy/                 # 策略模型与指令应用
  realip/                 # 可信代理 IP 处理
  reports/                # 统计报告
  selfservice/            # 自助申请服务
  store/                  # 数据库存储层
  token/                  # API Token 生成与哈希
  version/                # 版本信息
  webui/                  # 嵌入前端资源
web/                      # Vue 3 前端代码
```

## 协议

详见 `protocol.md`（WebSocket 协议 v1）

## PRD

详见 `prd.md`（服务端 PRD v0.1）
