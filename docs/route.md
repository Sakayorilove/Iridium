# 话往哪去

会话没有自己的频道（kumo，2026-12-06：频道 ID 等于会话 ID 的那个，一个字都不留）。agent 不知道频道，Iridium 只记三样：

1. 成员：`channel_members`，谁在哪个频道。
2. 叫起：表 `calls`，每次叫醒一行：哪个会话、哪个回合收下的、哪个频道的哪条消息、哪个 Iridium。取代 `meta` 的 `calls:<会话>`（迁移 65 搬过来）、孪生、`said_in`、`channel_sync`。
3. 话往哪去：驱动的每个通知带着它的回合；`route.Of(回合)` 给出频道，话直接写在那里。没有叫起的回合，话只在 agent 的记录里。

老的数据：会话 ID 下的旧消息留在库里，没人读；第 3 步的升级清掉。

## 一条路

驱动通知 → `sessions.Watch`（`session.Notice`，会话层盖上回合）→ `route.Router.Watch`（收下的输入绑到回合）→ `satori` 的 `Notice` → `Routes(会话, 回合)` → 写进那个频道。

- 开叫起：`deliverAs` 先 `Add`，再交给 agent（`SendAs`）；交不上就 `Drop`。收下（`taken`）在 `Add` 之前到的，记在一边，`Add` 时补上回合。
- 边写边说：回合的第一段话在频道里开一条（`writing`），写完定稿；工具调用挂在这条上（`work`）。插话被 agent 收下（`user_recorded`）时这条在那一行收住，后面的开在插话下面。
- 写完的一段：`Stretch` 给它记录里的那一段（`from`–`to`），叫起记成说过；之后 `routeSaid`：已读位置挪过它自己的话，按点名递给别人，回合的最后一段（`final`）叫醒接收集里的。
- 回合结束：`route.Ended` 关掉它收下的叫起（后台任务还在跑的留着，`held`），没说话的记一行（`silent`）。
- 重启：开着的叫起从表里读回，输入已交出的算旧的；`missed` 从记录里找它最后说的话补说，再关掉。
- 在干什么（`Doing`）：读记录的尾巴，不再存。

## 接口

```go
// internal/session
type Notice struct { …; Turn string } // 新：回合 ID，会话层盖的
type Turns struct{ … }
func (t *Turns) Stamp(n *Notice)    // 收下（回合间）是下一个回合的；没开回合先来的话自开一个
func NewTurnID() string

// internal/store：表 calls（迁移 65）
type Call struct {
	ID                            int64
	Session, Turn, Input, Ir, Channel string
	Seq, Line                     int64 // Line：叫起时记录写到哪一行
	React, Spoke, Held            bool
	Tasks                         []string
	Open                          bool
	At                            int64
}
func (s *Store) AddCall(c Call) (int64, error)
func (s *Store) SetCall(c Call) error // 关了的每个会话留最近 200 行
func (s *Store) DropCall(id int64) error
func (s *Store) OpenCalls() ([]Call, error)
func (s *Store) TurnCalls(session, turn string) ([]Call, error)

// internal/route：注入 server，测试用假的 Store
type Store interface {
	AddCall(c Call) (int64, error)
	SetCall(c Call) error
	DropCall(id int64) error
	OpenCalls() ([]Call, error)
	TurnCalls(session, turn string) ([]Call, error)
	InputOf(id string) (session, state string, ok bool)
}
func New(st Store) *Router
func (r *Router) Watch(n session.Notice)
func (r *Router) Add(c Call) (Call, error)
func (r *Router) Drop(c Call)
func (r *Router) Of(session, turn string, running func() []string) (Call, bool)
func (r *Router) Working(session string) (Call, bool)
func (r *Router) Spoke(session, turn, channel string, to int64) (from *int64)
func (r *Router) Ended(session, turn string, running []string, background bool) (over []Call, wait bool)
func (r *Router) Close(session string, closes func(Call) bool) []Call
// 还有 CloseOld、CloseAnswered、Lapsed、Sweep、Stale、Missed、Olds、Holds、Queued、Current、In、Open

// internal/session：叫起随输入一起交给会话
type Call struct {
	Ir      string // 叫起来自哪个 Iridium（""：本机；替别人跑的会话上，是到那个 Iridium 的连接 ID）
	Channel string
	Seq     int64
	From    string // 话的来源标签（session.From）
}
func FromTag(from string) Call
func (m *Manager) SendAs(ctx, id, want, text string, call Call, steer bool, images ...agent.Image) (string, bool, error)

// internal/satori
func (s *Service) Routes(f func(session, turn string) string)
func (s *Service) Stretch(f func(m channel.Message, turn string) channel.Message)
func (s *Service) OnTurnStart(f func(session, turn string))
func (s *Service) OnTurnEnd(f func(session, turn, reply string, waiting []string, background bool, failed string))
func (s *Service) Said(ch, session, text, origin string, d channel.Data) (channel.Message, bool)

// internal/channel
func (s *Service) Begin(ch, session, text string, writing bool, pre int64) (Message, error)
func (s *Service) BeginWork(ch, session string, w Work) (Message, error)
func (s *Service) Doing(session string) activity.Activity // 读记录
```

`agent.Driver` 不变。

`Of` 的顺序：这个回合收下的最近一个叫起（开着或关了）；这个进程之前就在跑的回合，取旧叫起里最近的；agent 自己开的回合（没收下输入：后台任务结束、它定的闹钟），取它在汇报的 `held` 叫起，没有就是为它开的那个频道（`Home`）。都没有：话只在记录里。

## 接缝

### 会话：`sessions.Sessions.SendAs`

```go
// 之前
SendAs(ctx, id, want, text, from string, steer bool, images ...agent.Image) (string, bool, error)
// 现在
SendAs(ctx, id, want, text string, call session.Call, steer bool, images ...agent.Image) (string, bool, error)
```

- 本机：`deliverAs` 先 `route.Add`（`Ir` 空），再 `SendAs(Call{Channel, Seq, From})`。
- 连接：B 的 `Remote.SendAs` 把 `Call` 原样发给 A（`Ir` 清空）；A 的 `Serve` 自己填 `From`（`Peer.From()`）和 `Ir`（`Peer.Ir()`，连接 ID）。A 的 `localSessions.SendAs` 看到 `Ir` 非空，在自己的 `route` 里也记一条（`Ir` 是 B），话还是 B 写；A 这边 `routeOf`、`closeCalls`、`missed` 都跳过 `Ir` 非空的叫起。
- 兼容：`Call` 的 JSON 也收一个字符串（0.2.109 及以前发的 `from`）；老的 A 收到对象时照旧用自己的 `from` 盖掉这个参数。

### agent 的 `ir` 去叫起它的 Iridium

```go
// internal/sessions：B 在 Sub 之后发一个 Hello，说它收什么；老的 A 不看
type Hello struct { Methods []string; Version string; Takes []string }
const TakesIr = "ir"
type Peer interface { …; Ir() string; Greeted(h Hello) } // 新：Ir、Greeted
type Remote struct { …; Takes []string }

// internal/server：注入，测试可换
type irAt interface {
	Serve(w http.ResponseWriter, r *http.Request, ir, session string) bool // false：在本机答
}

// internal/link
const HeaderSession = "X-Iridium-Session"
func (m *Manager) Forward(w http.ResponseWriter, r *http.Request, id, session string) bool
```

- A：agent 的 Satori 调用（`/v1/` 下，`/v1/internal/` 除外），回合的叫起（`route.Working`）`Ir` 非空、B 说过 `TakesIr`：带 A 给 B 的 TOKEN 和 `X-Iridium-Session: <B 的会话 ID>` 转给 B，只带 `Content-Type`、`Accept`、`Accept-Encoding`、`Satori-Platform`、`Satori-User-ID`。
- B：`withAgent` 里，连接 Iridium 的 TOKEN 加这个头，且 `farOf(会话).App` 是这个 app：当成这个会话的 agent（身份是那个 app，不是本机），能做什么看它在哪些频道里。
- 老 B 不发 `Takes`：A 不转，照旧在本机答。

### 三层（目标，第 3 步）

kumo（2026-12-06）：中间拆成三层，各自注入，服务端只接线。

```go
// 1. Satori 层：只认频道，不见会话 ID
package satori
type Identity interface { // 已拆出（Backend 内嵌）
	Who(r *http.Request) (Caller, bool)
	AppByToken(r *http.Request, tok string) (Caller, bool)
	Logins(app string) []LoginInfo
	Track(r *http.Request, app string, closeFn func()) (untrack func())
	User(id string) (User, bool)
}
type Channels interface { // 待做
	List(c Caller) ([]store.Channel, error)
	Get(ch string) (store.Channel, bool)
	Messages(ch string, before, after int64) ([]channel.Message, error)
	Post(c Caller, ch string, m channel.Message) (channel.Message, error)
	Members(ch string) ([]channel.Member, error)
}
// 会话的读（block.list 等）走 sessions.Sessions。

// 2. 中间层：现在 server/channels.go 里的
package relay
type Relay interface { // 待做
	Posted(ch string, m channel.Message) // 叫谁、ctx/assemble 拼输入、按 agent.Caps 排队或插话、route.Add、SendAs(Call)
	Notice(n session.Notice)             // 回来的路：route.Of → Channels 写 → Satori 事件
}

// 3. 驱动层：agent.Driver，不变。
```

之前 → 之后：

| 现在 | 之后 |
| --- | --- |
| `satori.Backend`（约 35 个方法，会话和频道混在一起） | `Identity`（已拆）+ `Channels` + `sessions.Sessions` |
| `satori.Service.Routes`、`Stretch`、`OnSaid`、`OnAsk`、`OnTurnStart`、`OnTurnEnd` | 没有：`Relay.Notice` 收通知，写进 `Channels` |
| `satoriBackend.Send` → `sendAs` → `deliverTo` | `Channels.Post` 写下 → `Relay.Posted` 叫人 |
| `server/channels.go`（约 3000 行） | `internal/relay` |

## 第 2、3 步

- 第 2 步（已做）：权限就是成员关系；成员不再造假行；Satori 和 `ir` 里会话 ID 不当频道（`channel.list` 只列频道，`message.*` 对会话 ID 给 422 `no_such_channel`，会话列表改用 `GET internal/sessions`）；提示词删掉“自己的频道”；`SendAs` 带 `Call`；agent 的 `ir` 去叫起它的 Iridium；Satori 的 `Identity` 拆出。
- 第 3 步：三层拆完；`TurnFor`、资料卡、头像、`/clear`、网页；升级（`internal/upgrade`）清掉会话 ID 下的旧消息和 `channel_members`、`said_in`、`channel_sync`、`own:` 这些旧东西。
