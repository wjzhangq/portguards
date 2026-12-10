# AGENTS.md — AI 助手工作指南

> 本文档是为 AI 助手（Claude Code）准备的项目协作指南。进入项目时必须首先读取本文件。

## 项目背景

portguard 是一个服务器端口访问管理系统。服务端用 Go 编写，提供 WebSocket 服务、网页管理界面、自助申请接口和只读 REST API。客户端是运行在各台服务器上的守护进程，用内核规则管理本机端口的访问。

## 代码规范

### 通用要求

- 代码注释和日志用英文，禁止中文输出
- 禁止 hard code 敏感信息
- 删除注释掉的代码
- 默认关闭日志
- 单文件不超过 1000 行，单函数不超过 50 行

### Go 代码规范

- 使用 `github.com/coder/websocket` 处理 WebSocket
- 使用 `modernc.org/sqlite` 作为数据库驱动
- 错误处理：使用 `fmt.Errorf` 包装，带上下文信息
- 日志：使用标准库 `log/slog`
- 测试：每个包至少 80% 覆盖率，重点测试边界条件

### 前端代码规范

- Vue 3 + TypeScript + Composition API
- Element Plus 作为 UI 组件库
- CSS 禁止 `!important`
- 单文件不超过 1000 行

## 开发流程

### 新功能开发

1. **阅读文档**：先读 `prd.md` 和 `protocol.md`，理解需求和协议
2. **先写测试**：TDD 流程，测试通过后再写实现
3. **代码审查**：自检清单见下文
4. **提交信息**：英文 conventional 格式，例如 `feat(policy): ...`

### 提交前自检清单

- [ ] 代码注释和日志用英文
- [ ] 无中文 console 输出
- [ ] 无 hard code 敏感信息
- [ ] 无注释掉的代码
- [ ] `go vet ./...` 无警告
- [ ] `go test ./...` 通过
- [ ] 前端 `pnpm -C web build` 通过（如有 Vue 修改）

### 审查清单

| 检查项 | 要求 |
| ------ | ---- |
| 错误处理 | 所有错误都正确处理，无静默失败 |
| 边界条件 | 枚举值、空值、超出范围等边界情况 |
| 并发安全 | 共享状态加锁，无 data race |
| 测试覆盖 | 新增/修改功能有对应测试 |
| 性能 | 无明显性能问题（N+1 查询、重复计算等） |
| 安全 | SQL 注入、XSS、CSRF 等安全问题 |

## 关键设计点

### 策略模型（`internal/policy`）

- 类型对应 `protocol.md` 5.1：`Policy`、`Port`、`Rule`
- `Validate(p, ctx)`：端口范围、格式校验、名单类型匹配等
- `Apply(p, req, opts)`：实现修改类指令（`set_mode`、`list_add` 等）
- `Covers(list, ip)`：自助申请覆盖检查

### WebSocket 会话（`internal/hub`）

- 状态机：`awaitHello` → `welcome` → `catchUp` → `syncing` → `ready`
- 串行下发指令，30 秒超时转 `sync`
- `revision_mismatch` 转 `sync`
- 心跳：服务端每 20 秒 Ping，60 秒无帧断线

### 自助申请（`internal/selfservice`）

- MAC 反查每 5 分钟轮询
- 覆盖检查：IP 已在白名单则拒绝申请
- 到期任务：每小时扫 `applications`，下发 `list_rm`

## 重要文件

| 文件 | 说明 |
| ---- | ---- |
| `prd.md` | 服务端 PRD（需求文档） |
| `protocol.md` | WebSocket 协议定义 |
| `internal/config/config.go` | 配置加载与默认值 |
| `internal/policy/*.go` | 策略模型与校验 |
| `internal/hub/hub.go` | WebSocket 会话管理 |
| `internal/selfservice/service.go` | 自助申请服务 |
| `internal/store/*.go` | 数据库仓储层 |

## 常用命令

```bash
# Go 后端
go run ./cmd/portguard-server -c config.yaml
go test -race ./...
go build ./cmd/portguard-server

# 前端
pnpm -C web dev          # 开发服务器
pnpm -C web build        # 生产构建
pnpm -C web typecheck    # 类型检查

# 构建与测试
make build               # 构建 Go 服务端
make test                # 运行测试
make web                 # 构建前端
```

## 参考资料

- [PRD](./prd.md)：服务端需求文档
- [Protocol](./protocol.md)：WebSocket 协议定义
- [Go 标准库](https://pkg.go.dev/std)：`net/http`、`websocket`、`sqlite`
- [Vue 3 文档](https://vuejs.org/)：组件、组合式 API
- [Element Plus](https://element-plus.org/)：UI 组件库
