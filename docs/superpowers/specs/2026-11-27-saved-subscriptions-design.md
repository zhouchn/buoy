# 订阅随连接保存，可暂停 / 恢复

## 为什么

连接页的订阅现在只有「×」：向 broker 退订并把这一行删掉，主题、QoS、条数、
按订阅筛选都没了；想再订得重新手打（`devices/+/status` 这种通配符最容易打错）。
订阅也不随连接保存，关掉应用、改天再连，整张订阅表要从头来。

用户要的是：**暂时不想收某个主题，但以后还要收**——而且「以后」包括重启之后。

## 目标 / 非目标

- 目标：订阅是保存的连接的一部分；每条可以暂停、恢复、删除；连上时自动订上没暂停的。
- 非目标：用例（plan/case）运行不读这些订阅；不做订阅分组、排序、批量操作。
- 反目标：出现「改了订阅但没存」的中间状态；暂停后看起来和订阅中分不清。

## 方案取舍

| 方案 | 取舍 | 结论 |
|---|---|---|
| A. 订阅表就是存档，每次改动当场写盘 | 每点一下写一次 `connections.yaml`，和改名、改参数一样 | **选定** |
| B. 会话里改，点「保存连接」才落盘 | 多一个「未保存」状态，忘点就丢，违背「暂停是为了以后还在」 | 否 |
| C. 断开时自动记住这次的订阅 | 没有暂停的概念，不要的只能删，回到原问题 | 否 |

为什么改现有结构而不另加：订阅本来就是 `session.Stream` 里的 `SubRow`，连接本来就是
`config.Connection`。直接在这两处加字段/状态，不造一份「保存的订阅」平行列表去同步。

## 设计

### 存储（core/config）

`Connection` 加：

```yaml
subscriptions:
  - topic: devices/+/status
    qos: 0
  - topic: devices/+/config
    qos: 1
    paused: true
```

`Subscription{Topic string; QoS byte; Paused bool}`，`yaml:"subscriptions,omitempty"`。
和 `autoReconnect` 一样是工作台状态，不进 `ConnectParams`。Validate：主题非空、QoS 0–2、主题不重复。

### 会话（core/session）

- `SubState` 加 `SubPaused`：用户的意图，不是 broker 的结果。
- `Stream` 加 `PauseSub(topic)`（→ `SubPaused`）和 `ResumeSub(topic)`（→ `SubPending`，等 SubAck）。
- 暂停的行保留条数（已收的消息还在流里），点这一行照样按它筛选。

### 桌面（desktop）

- 打开一条已保存的连接：订阅表从 `Connection.Subscriptions` 来（首次连接前就用它建，替代现在的 `wantSubs` 的角色）。
- 连上 / 重连：只订没暂停的（`sessionOptions` 里跳过 `SubPaused`）。
- 订阅、暂停、恢复、×：改 `Stream`，同时对 live session 订阅/退订；连接已保存就当场写盘。
  写盘失败：会话里的改动保留，顶栏说一句「订阅没存进连接文件：…」。
- 未保存的连接：订阅只在内存里；「保存连接」（`saveConn` / `commitNaming`）时一并写入。
- 编辑连接参数再保存（`keep`）**不得**丢掉已存的订阅。订阅不放进 `connParams`：
  那是表单，`form != liveForm` 靠它可比较，订阅也不是表单编辑的东西。

### 订阅行

```
devices/+/status        🔔  ×      ← 订阅中：铃铛强调色
QoS 0 · 28 条

devices/+/config        🔕  ×      ← 已暂停：主题变灰，铃铛带斜杠、灰色
已暂停 · 12 条
```

- 铃铛 IconButton：提示「订阅中，点击暂停」/「已暂停，点击恢复」。
- 断开时铃铛也能点（只改存档和表，不发包），× 同理——断开时也能整理订阅。
- 恢复时 broker 会重推 retained 消息，流里照常显示（带 retain 标记），不过滤。

## 我替你定的（可改）

- 「工作台复现」预填的那条订阅，连上后和手动订阅一样会存进连接。
- broker 拒绝的订阅（SubDenied）也照存，原因照常显示，要不要由用户删。
- 断开状态下允许暂停/恢复/删除订阅。

## 留给实现

图标 SVG 的具体画法；写盘失败提示的位置沿用顶栏 `note`；测试覆盖存取往返、重连跳过暂停、编辑连接不丢订阅、写盘失败回显。
