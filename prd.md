# portguard 管理服务端 PRD

> 版本：v0.1（草案）  日期：2026-12-09
> 客户端协议：`protocol.md`（WebSocket v1）。本文第 8 节列出需要客户端配合的协议扩展。

## 1. 背景与目标

portguard 客户端（守护进程）运行在各台服务器上，用内核规则管理本机端口的访问。本项目实现它的服务端，用 Go 编写，单个二进制部署，提供：

1. **WebSocket 服务**：客户端连接上来保持同步、上报端口和统计，服务端下发策略和指令。协议见 `protocol.md`。
2. **网页管理界面**：管理员管理客户端、端口策略、Token 和用户。
3. **普通用户自助页面**：用户自助申请访问某台服务器的某个端口。
4. **只读 REST API**：管理员创建 API Token，供外部系统查询客户端状态。

## 2. 术语

| 术语 | 含义 |
| ---- | ---- |
| 客户端 | 运行 portguard 守护进程的服务器，用客户端上报的「连接服务端所用的本机 IP」（`hello.client_ip`）唯一标识，服务端分配 `client_id` |
| 客户端 IP | 即 `hello.client_ip`，客户端连接服务端的 TCP 连接的本机地址。用户申请页和「已开通的访问」中显示的服务器 IP 就是它 |
| 客户端 Token | 客户端连接 WebSocket 的凭据，前缀 `sk_`，多台客户端可共用一个 |
| API Token | 调用 REST API 的凭据，前缀 `sk_`，绑定创建它的管理员 |
| itcode | 公司员工 ID，用作登录名，`itcode@<email_domain>` 即员工邮箱，`email_domain` 在配置文件 `auth.email_domain` 设置（第 10 节） |
| 端口模式 | `deny`（只允许白名单）、`allow`（全部允许）、`monitor`（全部允许，可配黑名单和采样） |
| 自助申请 | 普通用户把自己的 IP 或 MAC 加入某个 deny 端口白名单的操作 |

## 3. 用户、角色与登录

### 3.1 角色

| 角色 | 能力 |
| ---- | ---- |
| 普通用户 | 查看自己的请求 IP / MAC；查看自己已开通的 `IP:端口` 及每个端口的最近访问时间；发起和撤销自助申请 |
| 管理员 | 普通用户的全部能力，加上第 4 节的管理功能 |
| 初始管理员 | `config.yaml` 中 `auth.admin_itcode` 指定（默认 `admin`）。服务启动时保证该用户存在且是管理员，其他管理员不能取消它的管理员身份 |

管理员在用户管理页（4.6 节）维护用户：可以直接按 itcode 添加用户（该用户不需要登录过），可以设置或取消任意用户的管理员身份（初始管理员除外）。

### 3.2 登录流程（所有用户相同）

1. 用户在登录页输入 itcode。服务端校验格式：`^[A-Za-z0-9._-]{1,64}$`，不合法直接拒绝。
2. 服务端生成验证码，拼出邮箱 `itcode@<email_domain>`，调用发码接口（3.3 节）。
3. 用户输入验证码，校验通过后创建会话（HttpOnly、SameSite=Lax 的 Cookie；经 HTTPS 访问时加 Secure）。会话保存在服务端内存中，服务重启后需要重新登录。
4. itcode 不在用户表中时，首次登录自动创建，为普通用户。
5. 登录成功后记录最近登录时间和登录 IP。

默认参数（均可在配置文件修改）：

| 参数 | 默认值 |
| ---- | ------ |
| 验证码 | 6 位数字 |
| 有效期 | 5 分钟 |
| 重发间隔 | 同一 itcode 60 秒内不能重发 |
| 错误次数 | 输错 5 次该验证码作废 |
| 会话时长 | 7 天 |

验证码保存在内存中，使用一次即失效。同一来源 IP 的发码请求另做限流，防止被用来批量发邮件。

### 3.3 发码接口

```
POST <auth.send_code_url>
Content-Type: application/json

{ "email": "zhangsan@example.com", "html": "<p>您的登录验证码是 <b>123456</b>，5 分钟内有效。</p>" }
```

- 不带认证信息。
- HTTP 2xx 视为发送成功，其他状态码或超时（10 秒）视为失败，登录页提示「验证码发送失败」。
- `html` 由内置模板生成，模板中插入的内容做 HTML 转义。

## 4. 管理员功能

### 4.1 客户端管理

客户端列表显示所有连接过的客户端，包括当前离线的：

| 字段 | 来源 |
| ---- | ---- |
| 客户端 IP（唯一标识） | `hello.client_ip`，见 8.1 节 |
| 主机名、agent 版本、内核、machine_id | `hello` |
| 网卡 IP 列表（多网卡显示多个） | `hello.interfaces`，见 8.1 节 |
| 连接来源 IP | WebSocket 连接的来源地址（经可信代理时取 `X-Forwarded-For`），仅供排查 |
| 使用的客户端 Token | 认证 |
| 在线状态、最后在线时间 | 连接状态 |
| 修订号、同步状态（已同步 / 未同步 / 同步失败及原因） | `sync_result`、`cmd_result` |
| 采样能力、受保护端口 | `hello.capabilities`、`hello.protected_ports` |

管理员可以给客户端填写备注名，可以打开或关闭该客户端的「允许自助申请」（第 5 节），可以删除离线客户端的记录（删除后该客户端再次连接视为新客户端）。

客户端 IP 变化（如 DHCP 重新分配）后会被当作新客户端：新记录按 6.1 节采用客户端上传的本地策略，不会丢规则；旧记录变为离线。新旧记录的 `machine_id` 相同时，列表中提示「疑似同一台机器」，由管理员删除旧记录。旧记录上的自助申请不迁移。

### 4.2 端口策略管理

进入某个客户端后，显示 `ports_report` 中的全部受管端口（已配置的和正在监听的），每行显示：端口、TCP/UDP、是否监听、当前模式、是否显式配置、是否受保护、mac_only、黑白名单条目数、公共黑白名单条目数、采样状态。客户端离线时只显示服务端保存的策略。

管理界面完整支持协议的修改类指令（`protocol.md` 8.3 节）：

| 操作 | 对应指令 | 说明 |
| ---- | -------- | ---- |
| 切换模式 | `set_mode` | deny / allow / monitor。受保护端口不能选 deny |
| 开关 mac_only | `set_mac_only` | 仅 deny 端口 |
| 添加 / 删除名单规则 | `list_add` / `list_rm` | deny 端口管理白名单，monitor 端口管理黑名单。规则为 IP、CIDR 网段或 MAC，可写备注；黑名单可设 TTL |
| 添加 / 删除公共名单 | `list_add` / `list_rm`（`scope: host`） | 对所有端口生效，不随端口模式切换清空。白名单和黑名单可以同时存在。黑名单可设 TTL |
| 采样开关、采样速率 | `sample_enable` / `sample_disable` / `sample_rate` | 仅 monitor 端口 |
| 清空采样数据 | `sample_clear` | 单端口或全部端口 |

客户端级别的策略也可编辑：`default_mode`、`gateway_macs`、`sample`（`max_sources_per_port`、`max_age`、`rate`）。修改后服务端下发 `sync`。

完整名单用 `config_get` 实时查询客户端，页面同时显示服务端保存的名单；两者不一致时提示「待同步」。公共名单不在端口配置里，端口详情单独返回。旧客户端的 `config_get` 不带 `public_whitelist` / `public_blacklist` 时，服务端不把缺字段当成差异。

**need_force 确认**：客户端返回 `need_force` 时，页面弹窗展示 `error.message`，管理员确认后带 `force: true` 重发（`protocol.md` 8.3 节）。

**客户端离线时的修改**：服务端直接修改自己保存的策略并递增修订号，页面标记「待同步」，客户端重连后由 `sync` 下发（`sync` 不需要 force）。

### 4.3 请求情况与采样

**统计**：服务端把每次 `stats_report` 写入 SQLite，按端口展示 allowed / dropped / blacklisted 的速率曲线（相邻两次上报的差值，`boot_id` 变化或计数变小时视为从 0 开始）。可选时间范围；历史数据保留天数在配置文件设置，默认 30 天。

**采样**：采样数据只存在客户端内存中，页面打开时用 `samples` 指令实时查询，不入库。支持按端口筛选、按 `count` 或 `last_seen` 排序、分页。采样只在 monitor 端口且客户端采样可用时有数据；不可用时显示 `sampling_unavailable` 的原因。

### 4.4 客户端 Token 管理

- 创建：填写名称，生成 `sk_` 开头的随机 Token。服务端保存哈希（用于认证）和明文（用于再次查看）。
- 再次查看：所有管理员可在列表中点「查看」取回明文（`GET /api/web/client-tokens/{id}/token`），每次查看记入审计 `client_token_view`。列表接口不返回明文，只返回 `viewable`。本功能上线前创建的 Token 只有哈希，无法查看，需新建。
- 列表：名称、创建人、创建时间、状态、最近使用时间、使用它的客户端数量。
- 禁用 / 启用：禁用后新连接返回 HTTP 403，在线连接以 `4004` 关闭。
- 吊销：永久失效，处理同禁用，不可恢复。

### 4.5 API Token 管理

- 只有管理员能创建 API Token，Token 绑定创建者。用它的每次调用都以该用户身份执行并记入审计。
- API 只读，范围见第 9 节。
- 创建时填写名称和可选的过期时间，Token 只显示一次，服务端只保存哈希。
- 管理员能看到和吊销所有 API Token。
- 绑定的用户不再是管理员时，该 Token 的调用返回 403。

### 4.6 用户管理

列出所有用户：itcode、是否管理员、创建时间、最近登录时间、最近登录 IP（从未登录则为空）、自助申请数量。

- 添加用户：输入 itcode，可勾选「设为管理员」。用户无需登录过。
- 设置或取消管理员（初始管理员除外）。
- 删除用户：同时撤销该用户的全部自助申请（下发 `list_rm`），并让其会话失效。初始管理员不能删除。

### 4.7 审计日志

记录并可在页面按客户端、操作人、时间筛选：

- 管理员和 API 的每次修改（操作人、指令、修订号、结果）；
- 客户端上报的每条 `op`，包括被拒绝的（`protocol.md` 6.5 节要求）；
- 自助申请、撤销、续期、到期删除；
- 地址簿增删改（`address_add` / `address_update` / `address_delete`）；
- 登录、角色变更、Token 创建 / 查看 / 禁用 / 吊销。

### 4.8 主机监控

「监控」页列出已批准的客户端。每行显示 CPU 负载 1/5/15、内存占用、显存占用、磁盘占用、当日入站流量、当日出流量和采样时间。没有 NVIDIA 显卡或还没有快照时，对应格子为空。点一行可看完整快照：CPU 使用率、Swap、物理盘容量、各文件系统、磁盘读写速率、各网卡累计和速率、每块显卡的显存和功耗。

汇报间隔按机器设置，只能是关闭（0）、5 分钟（300）或 1 小时（3600），默认关闭。关闭时客户端不主动上报；页面仍可对在线机器点「立即采集」。在线修改立刻下发 `metrics_interval`，成功后才保存；离线修改只保存，下次连接的 `welcome` 带上。旧客户端没有这两条指令时，间隔和采集都不可用。

服务端每台只留最新一份快照。内存、磁盘、显存百分比按字节重算。采集规则见 `protocol.md` 7.12 节。

## 5. 普通用户功能（自助申请）

### 5.1 首页

用户登录后看到：

1. **我的请求 IP**：本次 HTTP 请求的来源 IP（经可信代理时取 `X-Forwarded-For`）。
2. **我的 MAC**：用请求 IP 反查到的 MAC，查不到时不显示该项。反查方式见 5.4 节。
3. **已开通的访问**：列表每行一个 `服务器 IP:端口`（服务器 IP 即客户端 IP，附备注名 / 主机名），显示加入的是 IP 还是 MAC、申请时间、最近访问时间、到期时间、状态（已生效 / 失败及原因）。每条可撤销。
4. **申请访问** 按钮。
5. **我的地址**：地址簿，见 5.5 节。

### 5.2 申请流程

1. 选择服务器：列出管理员打开了「允许自助申请」且**当前在线**的客户端，显示客户端 IP、备注名 / 主机名。离线客户端不出现在列表中。
2. 选择端口：列出该客户端当前为 deny 模式的端口（受保护端口不会是 deny，自然不在列表中）。
3. 选择放行地址：**我的 IP**、**我的 MAC**，或地址簿中的任一地址（请求带 `address_id`）。查到 MAC 时默认选中 MAC，并提示「IP 可能变化，建议用 MAC」；查不到 MAC 时不能选「我的 MAC」。端口开启了 mac_only 时 IP 类地址不可选。选择我的 IP / MAC 时可勾选「保存为常用地址」。
4. 点击申请，服务端立即下发 `list_add`，不需要审批。

下发的规则：

```json
{ "cmd": "list_add", "args": { "port": 8080, "kind": "whitelist", "target": { "mac": "aa:bb:cc:dd:ee:01" },
  "comment": "self-service:zhangsan", "keep_established": false, "force": false } }
```

- `operator` 为申请人 itcode，`comment` 固定为 `self-service:<itcode>`，便于在客户端识别。
- 申请前服务端先按客户端相同的规则校验：要加的 IP 已被现有白名单规则覆盖（客户端会因 IP 范围重叠拒绝）时，不下发，提示「你已可以访问，被规则 X 覆盖」。
- 提交时客户端已离线，直接提示「服务器已离线，请稍后再试」，不写入策略。
- 客户端返回失败（如 `need_force`、`invalid_argument`）时，向用户展示原因，不自动带 `force` 重试，不生成申请记录。

### 5.3 有效期与自动续期

- 每条自助申请有到期时间，初始为「申请时间 + 续期时长」。续期时长在配置文件设置，默认 1 年。
- 规则有实际访问时自动续期：到期时间更新为「最近访问时间 + 续期时长」。最近访问时间来自客户端上报的规则命中时间（协议扩展，见 8.2 节）。
- 服务端定期（默认每小时）检查到期的申请，下发 `list_rm` 删除对应规则，`operator` 记为 `system`。客户端离线时先改服务端策略，重连后 `sync` 生效。
- 用户撤销自己的申请、管理员在端口管理中删除该规则，都会同时删除申请记录。
- 管理员手工添加的白名单规则不过期，不参与续期。
- 客户端不支持规则命中上报（`hello.capabilities` 中没有 `rule_hits`）时，该客户端上的自助申请不自动到期删除，页面提示「该服务器不支持自动续期」。

### 5.4 MAC 反查

用户和服务器大概率在同一局域网，所以客户端采样数据里的 MAC 就是用户机器的 MAC。

- 服务端定期（默认每 5 分钟）向在线客户端的 monitor 端口查询 `samples`（`sort: last_seen`），在内存中维护 `ip → (mac, 最近出现时间)` 映射，不入库。服务重启后映射为空，下一轮轮询后恢复。
- 用户登录和打开申请页时，按请求 IP 查映射，取最近出现的一条。`mac` 为 `null`（跨网关）的记录忽略。
- 映射超过 7 天未出现即清除，避免 IP 换人后给出旧 MAC。
- 局限：只有存在 monitor 端口且用户访问过该端口时才能查到。

### 5.5 地址簿

- 每个用户维护自己的 IP / MAC 列表，可加备注（不超过 64 个字符）。IP 只允许单个 IPv4，不允许网段；同一用户同一地址只能保存一次。
- 申请时可以选地址簿中的任意地址，不要求是本次请求的 IP / MAC，审计记录申请人和 `address_id`。
- 列表每个地址显示能访问的 `服务器名 :端口`（来自该用户的申请记录）。申请过但没保存的地址显示为「未保存」，可一键保存。
- 删除地址不撤销已有申请；删除用户时一并删除其地址簿。
- 接口：`GET/POST /api/web/self/addresses`、`PUT/DELETE /api/web/self/addresses/{id}`。

## 6. WebSocket 服务端

服务端完整实现 `protocol.md` v1 的服务端一侧，要点：

- 地址 `/ws`。Upgrade 请求必须带 `Authorization: Bearer <token>`；Token 无效返回 401，禁用或吊销返回 403，不升级。
- 10 秒内未收到 `hello` 以 `4001` 关闭；`hello` 缺少 `client_ip` 也以 `4001` 关闭。协议版本不支持时发 `error`（`unsupported_protocol`）后以 `4008` 关闭。
- 客户端用 `client_ip` 标识。同一 `client_ip` 已有在线连接时：新连接的 `machine_id` 相同（通常是网络切换后重连）以 `4003` 关闭旧连接；`machine_id` 不同则拒绝新连接，以 `4010` 关闭并写审计，防止两台机器抢同一个标识。没有在线连接时直接接受；`machine_id` 与记录不同（如重装系统或 IP 换给了另一台机器）时更新记录并写审计，策略仍沿用该 `client_ip` 的服务端策略。
- 会话建立顺序：`welcome`（带 `acked_seq` 和 `stats_interval_secs`）→ 接收补传的 `op` 并回 `op_ack` → 下发 `sync` → 收到 `sync_result` 后才允许下发修改类 `cmd`。
- 修订号：每个客户端单调递增，修改类 `cmd` 携带「当前修订号 + 1」，客户端返回成功才提交；收到 `revision_mismatch` 或 30 秒无应答时改发 `sync`。
- 每个客户端的指令串行下发，一条应答后再发下一条，避免修订号冲突。
- `op` 合并：按 `protocol.md` 6.5 节执行，所有 op 都写审计，按规则判断是否需要追发 `sync`。
- 心跳：60 秒内未收到任何帧以 `4009` 关闭。服务端主动发 Ping 的间隔为 20 秒。
- 只接受文本帧，二进制帧以 `1003` 关闭，单帧超过 1 MiB 以 `1009` 关闭。
- 服务端维护时可以在 `error` 中带 `retry_after_secs`。

### 6.1 新客户端首次接入

服务端没有该 `client_ip` 的记录时，手上没有策略。如果直接下发空策略，`sync` 会清掉客户端现有的全部规则。因此：

1. `welcome` 带 `snapshot_required: true`，`acked_seq` 为客户端的 `hello.last_seq`（之前的本地操作无需补传）。
2. 客户端发送一条 `source: "snapshot"` 的 `op`，内容是当前完整本地策略。
3. 服务端把它保存为该客户端的初始策略，修订号设为 `hello.revision + 1`，回 `op_ack` 后下发 `sync`。

之后与普通会话相同。

## 7. 服务端状态与客户端上报的处理

| 上报 | 处理 |
| ---- | ---- |
| `ports_report` | 保存在内存中，用于页面展示和申请列表；客户端断开后清除 |
| `stats_report` | 写入统计历史表；其中的 `rule_hits` 更新自助申请的最近访问时间和到期时间 |
| `event` | 采样可用性写入客户端状态；`apply_failed` 在客户端详情中告警显示；`shutdown` 标记为正常下线；`interfaces_changed` 更新网卡列表 |
| `op` | 合并进服务端策略，写审计 |
| `metrics_report` | 替换该客户端最新一份主机监控快照；不合法的整份丢弃 |

## 8. 协议扩展（需要客户端配合）

以下改动已同步写入 `protocol.md`。除 `hello.client_ip` 为必填外，其余都是可选字段，按 `protocol.md` 第 2 节「接收方忽略不认识的字段」处理。

### 8.1 上报客户端 IP 和网卡

`hello.data` 新增两个字段：

```json
"client_ip": "10.0.0.5",
"interfaces": [
  { "name": "eth0", "mac": "00:16:3e:01:02:03", "ipv4": ["10.0.0.5/24"] },
  { "name": "eth1", "mac": "00:16:3e:01:02:04", "ipv4": ["192.168.10.5/24", "192.168.10.6/24"] }
]
```

- `client_ip`（必填）：当前这条 WebSocket 连接的 TCP 本机地址（即 `getsockname` 得到的地址），也就是能连到服务端的那块网卡的 IP。服务端用它唯一标识客户端，用户看到的服务器 IP 就是它。
- `interfaces`（可选）：全部网卡，不含回环网卡，仅用于展示。
- 网卡或地址变化时，客户端发送 `event`：`{"event": "interfaces_changed", "interfaces": [...]}`。如果 `client_ip` 所在地址消失，连接自然断开，重连后用新的 `client_ip`。
- `welcome.data` 新增 `snapshot_required`，见 6.1 节。

### 8.2 上报白名单规则命中

`hello.data.capabilities` 新增 `rule_hits: true`，`stats_report.data` 新增 `rule_hits`，只包含上次上报以来被命中过的白名单规则：

```json
"rule_hits": [
  { "port": 8080, "kind": "whitelist", "target": { "mac": "aa:bb:cc:dd:ee:01" }, "last_hit": "2026-12-09T08:00:41Z" }
]
```

- `last_hit` 为该规则最近一次放行新建连接的时间，RFC 3339 UTC。
- 服务端用它更新自助申请的最近访问时间并续期（5.3 节）。

### 8.3 主机监控

`welcome.metrics_interval_secs` 以及 `metrics_report`、`metrics`、`metrics_interval` 见 `protocol.md` 7.12 与 8.8。间隔存在该客户端上，不在 `config.yaml`。管理页见 4.8 节。

## 9. REST API（只读）

- 前缀 `/api/v1`，认证头 `Authorization: Bearer sk_...`，返回 JSON。
- 只允许 GET。调用身份为 Token 绑定的管理员，每次调用记入审计。

| 方法与路径 | 说明 |
| ---------- | ---- |
| `GET /api/v1/clients` | 客户端列表，字段同 4.1 节 |
| `GET /api/v1/clients/{client_id}` | 单个客户端详情 |
| `GET /api/v1/clients/{client_id}/ports` | 最近一次 `ports_report` |
| `GET /api/v1/clients/{client_id}/ports/{port}` | 端口完整配置，含黑白名单和主机级公共名单（服务端保存的策略） |
| `GET /api/v1/clients/{client_id}/stats?port=&from=&to=` | 统计历史 |
| `GET /api/v1/clients/{client_id}/samples?port=&limit=&offset=&sort=` | 实时向客户端查询采样；客户端离线返回 503 |

网页自身使用的接口放在 `/api/web/`，用会话 Cookie 认证并校验 CSRF，不对 API Token 开放。

## 10. 配置文件 `config.yaml`

```yaml
listen: 127.0.0.1:8080            # HTTP 和 WebSocket 共用
database: ./data/portguard.db
trusted_proxies: [127.0.0.1]      # 只有来自这些地址的请求才采信 X-Forwarded-For
log_level: info

auth:
  admin_itcode: admin              # 初始管理员
  email_domain: example.com        # 邮箱 = itcode@email_domain
  send_code_url: https://mail.example.com/api/send
  code_length: 6
  code_ttl: 5m
  code_resend_interval: 60s
  code_max_attempts: 5
  session_ttl: 168h

self_service:
  renew_period: 8760h              # 续期时长，默认 1 年
  expire_check_interval: 1h
  mac_lookup_interval: 5m
  mac_lookup_max_age: 168h

stats:
  report_interval_secs: 60         # 写入 welcome.stats_interval_secs
  retention: 720h                  # 统计历史保留 30 天

access_events:
  retention: 168h                  # 端口访问采样事件保留 7 天

egress_events:
  retention: 168h                  # 对外异常告警保留 7 天
```

时长用 Go `time.Duration` 格式。配置文件不存放任何 Token。

## 11. 数据存储

使用 SQLite，驱动为纯 Go 实现的 `modernc.org/sqlite`（不依赖 CGO），开启 WAL 模式。原则：**重启后必须保留的数据入库，丢了能自动恢复的放内存。**

### 11.1 SQLite 表

| 表 | 主要字段 |
| -- | -------- |
| `users` | `itcode`（主键）、`is_admin`、`created_at`、`last_login_at`、`last_login_ip` |
| `client_tokens` | `id`、`name`、`token_hash`、`token_plain`（明文，旧 Token 为空）、`status`（enabled / disabled / revoked）、`created_by`、`created_at`、`last_used_at` |
| `address_book` | `id`、`itcode`、`target_type`（ip / mac）、`target_value`、`label`、`created_at`；`(itcode, target_type, target_value)` 唯一 |
| `api_tokens` | `id`、`name`、`token_hash`、`itcode`（绑定用户）、`status`、`expires_at`、`created_at`、`last_used_at` |
| `clients` | 见下 |
| `applications` | `id`、`itcode`、`client_id`、`port`、`target_type`（ip / mac）、`target_value`、`created_at`、`last_hit_at`、`expires_at` |
| `stats` | `client_id`、`port`、`ts`、`boot_id`、`allowed`、`dropped`、`blacklisted`（原始累计值），按保留期清理 |
| `access_events` | 端口访问采样：`client_id`、`port`、`kind`、`ip`、`mac`、`samples`、`sample_rate`、`first_seen`、`last_seen`、`received_at`。`samples` 是限速后的采样次数。按 `access_events.retention` 清理 |
| `access_overflow` | 每个客户端最近一个上报周期因来源已满被丢弃的采样次数 |
| `egress_events` | 对外异常告警：`client_id`、`seq`、`kind`（`ssh_brute_force` / `long_conn`）、`dst`、`dport`、`count`、`duration`、`at`、`received_at`。`seq` 在客户端重启后从 1 重新计数，不能用来去重。按 `egress_events.retention` 清理 |
| `egress_overflow` | 每个客户端最近一个上报周期因本地告警日志已满被淘汰的告警数 |
| `audit_logs` | `id`、`ts`、`actor`（itcode / `system` / `client:<client_ip>`）、`client_id`、`action`、`detail`（JSON）、`ok` |
| `host_metrics` | 每台客户端最新一份主机监控快照：负载、内存、Swap、磁盘、网络、显存合计，以及文件系统、块设备、网卡、GPU 的 JSON |

`clients` 表，一台客户端一行，策略直接存在这一行，不单独建表：

| 字段 | 说明 |
| ---- | ---- |
| `id` | `client_id`，服务端生成 |
| `client_ip` | 唯一索引，客户端标识（8.1 节） |
| `machine_id`、`hostname`、`agent_version`、`kernel` | 最近一次 `hello` |
| `interfaces`、`capabilities`、`protected_ports` | 最近一次 `hello` / `interfaces_changed`，JSON |
| `token_id` | 最近一次连接使用的客户端 Token |
| `remark` | 管理员备注名 |
| `self_service` | 是否允许自助申请，客户端级别开关 |
| `policy` | 服务端权威策略，JSON，结构同 `protocol.md` 5.1 节 |
| `revision` | 服务端策略修订号 |
| `applied_revision` | 客户端最近确认的修订号；与 `revision` 不同即「待同步」 |
| `acked_seq` | 已记录的最大 `op` 序号 |
| `created_at`、`last_seen_at` | 首次接入、最近在线时间 |
| `metrics_interval_secs` | 主机监控主动上报间隔，`0` / `300` / `3600`，默认 `0` |

### 11.2 只放内存的数据

| 数据 | 重启后的影响 |
| ---- | ------------ |
| 登录会话 | 所有用户需要重新登录 |
| 验证码、发码限流计数 | 未使用的验证码失效，重新获取即可 |
| 在线连接、进行中的 `cmd`、会话同步状态 | 客户端自动重连，重新走 `hello` → `sync` |
| 最近一次 `ports_report` | 重连后客户端立即重新上报 |
| `ip → mac` 反查映射 | 下一轮采样轮询后恢复 |
| `is_admin` 查询 | 不缓存，每次请求读库，取消管理员立即生效 |

服务端按单实例运行，不支持多实例共享内存状态。

## 12. 构建与部署

### 12.1 GitHub Actions 打包

- 触发：推送 `v*` 标签时构建并发布 Release；向 `main` 提交和 PR 时只构建和跑测试，不发布。
- 步骤：安装 Node 构建前端 → 产物放入 Go 的 embed 目录 → `CGO_ENABLED=0 go build`，用 `-ldflags` 注入版本号和提交号 → 打包为 `portguard-server_<版本>_<os>_<arch>.tar.gz`，附带 `config.example.yaml` 和 SHA-256 校验文件 → 上传到 GitHub Release。
- 目标平台：`linux/amd64`、`linux/arm64`。

### 12.2 运行

- 前端用 Vue 3 + Vite 构建，产物通过 `go:embed` 打进二进制。部署只需要一个可执行文件和 `config.yaml`。
- 启动：`portguard-server -c config.yaml`。数据库不存在时自动建表，版本升级时自动迁移。
- 默认绑定 `127.0.0.1`，前面由 Nginx 做 HTTPS 和反向代理。Nginx 需要转发 WebSocket 升级头和 `X-Forwarded-For`：

```nginx
location / {
    proxy_pass http://127.0.0.1:8080;
    proxy_http_version 1.1;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection $connection_upgrade;
    proxy_set_header Host $host;
    proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header X-Forwarded-Proto $scheme;
    proxy_read_timeout 120s;
}
```

- 界面只提供中文。

## 13. 安全要求

- API Token 只保存哈希（SHA-256）。客户端 Token 认证用哈希，同时保存明文供管理员再次查看：拿到数据库文件即可冒充客户端，数据库文件权限须保持 0600，每次查看都记入审计。会话和验证码只在内存中；日志中不输出任何 Token、会话 ID 或验证码。
- 网页接口校验 CSRF；所有输入在服务端校验（端口范围、IP / CIDR / MAC 格式、`comment` 不超过 256 字节、单端口名单不超过 10000 条）。
- 普通用户只能看到和操作自己的申请，不能查看其他客户端信息、名单或采样数据。
- 只有来自 `trusted_proxies` 的请求才采信 `X-Forwarded-For`，防止伪造来源 IP 绕过自助申请。
- 远程指令不能绕过客户端本地约束（受保护端口、网关 MAC），服务端在下发前做相同校验并给出明确提示。

## 14. 不在本期范围

- 审批流程（申请即生效）。
- API 写操作。
- IPv6（协议目前只支持 IPv4 / CIDR）。
- 多语言界面。

## 15. 待确认

以下几点需要你确认：

1. **同一个 IP 已被其他用户的申请覆盖时**，按 5.2 节提示「已可以访问」，不生成新申请。那条规则到期或被撤销后，后来的用户会失去访问权限。
2. **MAC 反查的采样轮询**（默认每 5 分钟向所有在线客户端的 monitor 端口拉一次 `samples`），客户端数量多时会增加流量。
3. **以 `client_ip` 作为标识的前提**：所有客户端处在同一个私网地址空间里，不同网段之间没有重复的私网 IP。
4. **初始管理员 `admin`** 的邮箱是 `admin@<email_domain>`，请确认这个邮箱能收信。
