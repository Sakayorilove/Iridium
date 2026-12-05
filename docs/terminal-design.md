# 终端：脱离频道、给 agent 用、用量（设计）

2026-12-06（kumo 提的四件事）。现状见 `term.md`；本文只写要改的。

kumo 定了（2026-12-06）：

- 没有“允许 agent 输入”：agent 能往人开的 shell 里输入、能结束它（下面“三”里那条作废）。
- agent 的上下文里不告诉它有哪些终端：人叫它去看，它才 `ir sh`（“一”里那条改成不给）。
- 主机能用别人电脑上的终端：照现在的代码，`term.md` 以后改。
- 先做“六”（已做，见“六”的“做了什么”）；“一”“二”“三”等别的分支合进去再做。
- 2026-12-06 又定：“二”的侧栏键不做，入口改在文件浏览器“在此新建”左边（在那个文件夹里开 shell）；“三”的“允许 agent 输入”不做（不隔离）；主机能用别人电脑上的终端，`term.md` 已照此写。

### “一”“三”做了什么（2026-12-06，分支 `noown-termdir`）

- 删了 `term.Info.Channel`、`api.Term.channel`、`api.NewTerm.channel`、`termMeta.Channel`（执行端存的旧 `meta` 里的 `channel` 不读，不需要升级步骤：终端不入库）、`termOpen` 的 `channel` 参数和 `termRun` 里的 `hereOf`。
- 删了给 agent 的终端列表：`termsFor`、`termsEnded`、`relay.Host.Terms`/`TermsEnded`、`assemble.ChannelTerm`、`Channel.Terms`/`TermsEnded`、`Record.Terms`（库里旧注入单的 `terms` 键不读）、`channel.context.terms*` 两段提示。
- 网页：删 `tty/menu.tsx`（⋯ 里的“终端”）、`termsAhead`；`openShell(computer, cwd?)` 不再带频道；文件浏览器“在此新建”左边加终端键。
- `ir sh --mine`（`GET internal/terms?mine`）、`ir sh <id> --tail N`（`GET terms/{id}/screen?tail=N`）。`Kind`、`share`/`not_shared`、`IRIDIUM_AGENT` 没做。

## 现状

- 一种东西：`internal/term`（`Terminal`、`Registry`，屏幕 `screen.go`，历史 10000 行，字节留 1 MB），本机 `internal/pty`，别的电脑经执行端 `term.*`（`internal/remote/executor/term.go`）。路由全在 `internal/server/terms.go`：`GET/POST internal/terms`、`POST internal/terms/run`、`GET terms/{id}/screen`、`POST terms/{id}/input`、`DELETE terms/{id}`、`GET terms/{id}/ws`（只给网页）。
- `ir sh`（`internal/cli/shcp.go`）就走这些路由：每条命令开一个终端（`terms/run`），不带参数列出、按编号读（`--full` 是全部历史）、输入、`--keys`、`--stop`。所以“agent 列出、读历史、操作终端”今天已经有，人开的 shell 也在其中（列表里写 `(a shell)`）。老的 `run`（管道、跑到结束）只在 Windows 和旧执行端上兜底（`runPlain`）。
- 和频道绑在三处：`term.Info.Channel`（人从 ⋯ 开的记那个频道；`ir sh` 开的记 `hereOf`，agent 当时的频道）；频道上下文 `channel.context.terms`（`server/channels.go` 调 `termsFor`：它自己开的和这个频道的）；网页 ⋯ 里的“终端”（`web/src/tty/menu.tsx`，`openShell` 带 `channel`）。执行端存的 `termMeta` 也有 `Channel`。
- 谁能用：`termsAt`。Iridium 这台：管理者和他们回合里的 agent；别的电脑：`usesComputer`，即主人，**加上主机**（`owncomputer.go` 第一行 `c.Host()` 放行；`term.md` 写的是只有主人，两者不一致，要定）。应用和它的登录一概 403。
- 编号 `t-` 加四位十六进制，结束后留十分钟，之后可能被新终端重用：输入有“先读后输入”挡着，`--stop` 没有。

## 一、终端不再属于频道

- 删 `Term.Channel`、`NewTerm.channel`、`termMeta.Channel`（老执行端存的照收、不用）、`termRun` 里的 `hereOf`。
- 终端只记：在哪台电脑、谁开的（`By` 是显示名，另加 `Opener`：开它的登录的 ID，人开的是人，agent 开的是它回合的登录）、哪个会话开的（`Session`，agent 的）、是人开的 shell 还是 agent 的命令（`Kind`：`shell` / `command`）。
- agent 的上下文：不再给 `channel.context.terms`（kumo 定：人叫它去看，它才 `ir sh`）。
- 网页：⋯ 里的“终端”删掉（`tty/menu.tsx`、`chat/chat.tsx` 那一行）；电脑详情里的“终端”一栏、`ir sh` 那一步下面的键照旧。新开的 shell 起在那台电脑的家目录。

## 二、侧栏的终端键

- 位置：侧栏顶上右边那组键（`sidebar.tsx` `HeadKeys`）最前面，搜索键左边：[终端] [搜索] [文件]。竖屏底部面板顶上右边同一组（`app.tsx` 也用 `HeadKeys`），不另做。图标 `SquareTerminal`，提示“终端”。
- 只给能有终端的（`termUser`：主机、ir_web 的登录，访客有自己的电脑）；没有终端、也没有能开 shell 的地方时不画这个键（数据在页面起来时就有：`apps`、`me`，不会蹦出来）。
- 按下：`PopSurface` popover，从键展开（`前端设计规范.md`“复用”）。内容是一列，不加小标题：
  1. 在跑的终端：人开的 shell 全列；agent 的命令只列还在跑的（留下的那些），结束的不列（一回合几十条）。一行：终端图标、名字（`termName`）、右边淡色写电脑名（Iridium 这台写 Iridium）。不是自己开的，名字前加开它的头像（小）。
  2. 十分钟内结束的人开的 shell，淡色，右边写状态（`termState`）。
  3. 能新开 shell 的地方，前面 +：Iridium（管理者）、自己的电脑（在线、开了命令行、不是 Windows），同 `mayShell`。
- 点一行：`showTerm`（同一个窗口 `tty/window.tsx`）；点 +：`openShell(电脑)`，不带频道。
- 数据：列表 `termsQ`，页面空闲时 `termsAhead`，指到、按下键时 `termAhead`（连窗口代码）；变动靠 hub 键 `terms`。打开就是完整的。
- 竖屏：同一个 popover；面板里也是这个键。

## 三、agent 的 `ir`：沿用 `ir sh`，不另起命令

命令（已有的不变，加的标“新”）：

```
ir sh                                  列出：在跑的、十分钟内结束的；人开的 shell 标 shell 和谁开的
ir sh --mine                           新：只列自己（这个会话）开的
ir sh <id>                             读当前屏幕（安静了才回）
ir sh <id> --full                      读全部历史（最多 10000 行，太长留头尾）
ir sh <id> --tail <N>                  新：最后 N 行（历史加屏幕）
ir sh <id> -- <文字>                   输入加回车（先读后输入，不然 77）
ir sh <id> --keys <键>...              按键
ir sh <id> --stop                      结束
ir sh <电脑>[:目录] [-- 命令]          开（同今天）
```

路由不变：`GET internal/terms`（新参数 `?mine`）、`GET terms/{id}/screen?full&tail=N`、`POST terms/{id}/input`、`DELETE terms/{id}`。`ir term` 不加：一个命令一套说法，提示词已经教的是 `ir sh`。

权限：

- 列出、读：同今天（`termsAt`：能在那台电脑执行命令的）。读得到人开的 shell 的全部历史，里面可能有人打印过的口令，这一点写进帮助。
- 输入、`--stop`：agent 自己会话开的随便；**人开的 shell，开它的人在窗口顶上打开“允许 agent 输入”后才行**（新：`PUT internal/terms/{id} {share}`，只给开它的人；默认关；否则 403 `not_shared`）。理由：人的 shell 里可能已经 `sudo -s`、`ssh` 到别处、开着自己的 Claude，agent 往里打字拿到的是这些，不只是那台电脑的同一个用户。也顺带挡住编号重用后 `--stop` 停错。
- 主机能进个人电脑这一条（上面“不一致”）：建议照 `term.md` 改成只有主人；主人以外要用，由主人在那台电脑的详情里给。

## 四、`ir sh` 留在终端上，还是回到直接跑命令

**建议：留在终端上（同一套机器），在“谁的、谁看得到、谁能打字”上和人的终端分开**，不回到老的 `run`。

| | 留在终端（建议） | 回到 `run`（管道，跑到结束） |
| --- | --- | --- |
| 交互（`sudo` 密码、`y/N`、REPL、`ssh`） | 能：exit 75 留着，按编号读、输入 | 不能，卡到超时被停 |
| 长时间的（开发服务器、构建） | 留着跑，之后读、结束 | 超时就停，或只能 `nohup` 自己管 |
| 输出 | 屏幕的字：进度条、`\r` 已折好，颜色去掉 | 原始字节，进度条刷一大片 |
| 和人的终端 | 一套代码：人能在网页上看、接手 agent 的命令 | 两套；人看不到 agent 在跑什么 |
| 代价 | 每条命令一个终端，列表要分开（上面“二”只列在跑的 agent 命令）；本机终端随服务端重启结束 | 删掉 `term.md` 的大半，提示词和帮助重写，已有的 exit 75/77 语义作废 |
| Windows | 照旧退回 `run` | 同 |

“分开”具体是：`Kind` 区分；网页列表不列结束的 agent 命令；agent 的上下文只告诉它自己的；输入别人（人）的 shell 要人放开。

### 安全：终端里的 `ir` 是那台电脑的主人

- 终端里跑的 `ir` 走那台电脑的 Unix socket（`internal/cli/client.go`），服务端把 socket 当主机（`server/access.go` `socketHandler`）。伪终端的 stdin/stdout 是终端，环境里没有 `CLAUDECODE`、`IRIDIUM_SESSION`，`runByAgent()` 为假，于是不带 `X-Iridium-Agent`：`caller.machine()` 成立，等于主机本人坐在那里（秘密不经确认就给、`PUT public`、建应用、GitHub）。
- 所以 `ir sh host -- ir secret get X` 今天就绕过了“agent 拿不到秘密”；`ir sh <别的电脑> -- ir …`，那台电脑若自己也跑着 Iridium（`ir start`、桌面应用），agent 就是那个 Iridium 的主人：能用那边的 agent 和登录、花那边的额度。加上主机能进个人电脑（上面；那台开着命令行即可，默认开），主机回合里的 agent 能当任何接入者电脑上那个 Iridium 的主人。
- 这不是一道真墙：有 shell 就能直接读同一用户的状态目录。但该把“agent 的 `ir` 不拿秘密、不答审批”这条软规矩在终端里也守住：
  1. agent 开的终端（`term.Env(agent=true)`，执行端 `term.open` 的 `agent`）环境里加 `IRIDIUM_AGENT=1`；`runByAgent()` 认它。老执行端不加，帮助里写明。
  2. 每个终端都加 `IRIDIUM_TERM=<编号>`（用量要用，见下）。
  3. 人开的 shell 不加 `IRIDIUM_AGENT`：agent 往里打字时 `ir` 仍是人。这正是“允许 agent 输入”要人放开的原因之一。

## 五、用量：终端里跑的 Claude Code、Codex 能不能算

能算个大概，事后算，管不了。

已有的：

- 托管的会话：驱动每回合报用量，`session/hosted.go` `recordUsage` 写 `usage` 表（付费者 `terminal`=登录 ID、`via`、`session`、`machine`、`channel`、`agent`、`model`、四种 token、`cost_usd`；没给价的按 `internal/pricing` 定价）。只有这一条入口。
- 账号窗口：`session/carry.go` `refreshQuota` 问 agent 自己（`Driver.Quota`），存 `quota.json`。这是账号级的：Iridium 这台终端的环境就是 agent 的环境（`ShellEnv` = `agentEnv`，带 `CLAUDE_CONFIG_DIR`），终端里起的 Claude 用的是同一个登录，额度条**已经**把它算进去了，只是分不出是谁。
- 发现：`internal/discover/running.go` `scanProcs` 每次扫这个用户的进程，认出 claude、codex 进程和它们的会话 ID，还读它们的环境（`IRIDIUM_SESSION`、`launchVars`）。终端里起的 Claude 会作为“发现的会话”出现在侧栏。

能做的：

- 归属：终端环境里有 `IRIDIUM_TERM`，`scanProcs` 读到它，就知道这个会话是哪个终端起的，进而是谁（`Opener`）、哪台电脑。
- token：读这个会话的记录，只读新增部分（按文件记偏移）。Claude：`~/.claude/projects/<目录>/<会话>.jsonl`（Iridium 这台是 `CLAUDE_CONFIG_DIR` 下），`type=assistant` 行的 `message.model`、`message.usage`（`input_tokens`、`cache_creation_input_tokens`、`cache_read_input_tokens`、`output_tokens`）；同一条消息分几行写，按 `message.id` 去重、取最后一行；子代理在 `subagents/` 下，一并算给它。Codex：`~/.codex/sessions/…/rollout-*.jsonl` 的 `event_msg` `token_count`，`info.last_token_usage` 逐条加（`input_tokens` 含缓存，减掉 `cached_input_tokens`，同 `agent/codex` 的 `breakdown.tokens`）；同一行的 `rate_limits` 顺带刷新账号窗口。pi 的记录每条消息带 `usage`，连价钱（`cost.total`）一起。
- 记账：写进同一张 `usage` 表，标成 CLI 来的，算给在终端里打字的人；托管的会话跳过。具体见“六”。
- 时机：发现已经在盯记录文件的变化，跟着它走，晚几秒。悄悄记，不打扰。

不能做的：

- 控制：不能在用之前拦（不能限额、不能改模型、不能挡 Claude 的 opus），AGENTS.md 的“只用最便宜的模型”在终端里管不住。事后最多提醒，或按规则结束终端（太粗，不建议）。
- 实时：一回合写完记录才有数；没有每分钟的上限。
- 漏的：活得比扫描间隔还短的进程（`claude -p` 一下就完）看不到环境，归不了属（可退一步：终端在跑期间、它目录下新出的记录算给它）；终端里 `CLAUDE_CONFIG_DIR` 被改、换了账号、`ssh` 到别处跑的，看不到。
- 别的电脑：发现只在 Iridium 这台跑（12-04 起 agent 只在这台）。要算得让执行端（就是这个二进制）自己扫进程和记录，报回 token（新能力，比如 `usage.scan`）；那里用的是主人自己的账号，算了也只是看看。建议第一版只做 Iridium 这台。
- 价钱：Claude、Codex 的记录里没有价，按 `internal/pricing` 的公开价折算；订阅账号不按 token 付钱，这只是“值多少”。

## 六、CLI 补发统计（kumo，2026-12-06：要做）

网页终端里人跑的 Claude Code、Codex、pi，事后读它的记录，按人记进 `usage`。一个小包 `internal/cliusage`，只走网页终端这条路；不拦、不限，只记。第一版只做 Iridium 这台（`machine` 为空），别的电脑见末尾。

### 谁：按谁在终端里打字

钩子：

- 人键入：`internal/server/terms.go` `termSocket` 读循环里的 `t.Typed(data)` 改成 `t.Typed(data, c.ID())`（`c := callerOf(r)`，ir_web 的登录或主机）。
- agent 键入：`termInput` 里的 `t.Type(rd, …)` 同样带上 `c.ID()`（它回合所为的登录）。
- 记在 `internal/term/term.go` `Terminal` 上：`typed []Typing`（环形，留最近 256 次）。只记带回车（`\r`）的那一下：交出一行的才算发话的人。

```go
// internal/term
type Typing struct {
	Who string    // gate ID: the login (ir_web's, the host), or the login an agent's turn is for
	At  time.Time // when the Enter went in
	Agent bool    // typed by an agent (ir sh <id> -- …), not by hand
}
func (t *Terminal) Typed(p []byte, who string) error        // a person's (the page)
func (t *Terminal) Type(reader, who string, p []byte) (bool, error) // an agent's
func (t *Terminal) WhoTyped(at time.Time) (Typing, bool)     // the last Enter at or before at
func (t *Terminal) Pid() int                                 // its program's (local only; 0 else)
```

一回合算给谁：这一回合的用户输入（Claude 记录里 `type=user` 且不是 `tool_result` 的那一行；Codex 的 `event_msg` `user_message`）的时间戳往前，最后一次回车的人（容 2 秒误差：回车先于记录落盘）。找不到（`claude -p "…"` 从命令行带着话起、没人打过字）：算给开终端的人（`Opener`）。

### 哪个会话：终端 → 进程 → 记录

在 `internal/discover/running.go` `scanProcs`（每 3 秒）里，对每个 claude/codex/pi 进程依次试：

1. 环境 `IRIDIUM_TERM=<编号>`（每个终端都设，见“四”）：最准，`setsid`、`nohup`、重挂父进程都还在。
2. 进程树：沿 `PPid` 往上，碰到某个终端的 `Pid()`（本机终端的 shell）。没有这个环境变量的老终端靠它。
3. 都不中，不算（不猜 cwd）。

进程到会话 ID 是发现已有的（Claude 的 `sessions/<pid>.json`、`--resume`、开着的文件；Codex 开着的 rollout）；会话到记录文件用 `Index.Found(id)`。`Index` 新开一个出口：

```go
// internal/discover
type CLI struct {
	Session string    // the agent's own session id
	Agent   api.Agent
	Path    string    // its transcript
	Term    string    // t-xxxx
	PID     int
	Started time.Time // the process's start: lines before it are not this run's
}
func (x *Index) SetOnCLI(f func([]CLI)) // each scan: the agent processes in web terminals now
```

终端那头由服务端注入：`discover.Options.TermOf func(pid int, env map[string]string) string`（查 `terms.Registry`）。

### 怎么数：增量读记录

- 只读被上面连上的文件，从记下的偏移读到最后一个整行；文件变了（发现已经在看 `touched`）就再读。进程没了，文件读到底再停。
- 跳过时间早于进程启动（`Started`）的行：`claude --resume` 一个老会话，老的回合不算。
- Claude：`type=assistant` 行，`message.model`、`message.id`、`message.usage`（`input_tokens`、`output_tokens`、`cache_read_input_tokens`、`cache_creation_input_tokens`）。同一个 `message.id` 分几行写：记下上一个 id 和它已记的用量，同 id 再来只补差（`output_tokens` 会长）。子代理的记录（`<会话>/subagents/*.jsonl`）算给同一个终端。
- Codex：`event_msg` `token_count` 的 `info.total_token_usage`，和上次记下的总数取差（重复行、断点续读都不会多算）；`input_tokens` 含缓存，减 `cached_input_tokens`（同 `agent/codex` `breakdown.tokens`）。模型从 `turn_context` 行取。`rate_limits` 交给额度那边刷新窗口。
- pi：`message` 的 `usage`（`input`、`output`、`cacheRead`、`cacheWrite`），价钱 `cost.total` 直接用。
- dsh、agy：第一版不做（记录格式各异，终端里少见）。
- 定价同托管：Claude、Codex 写 `cost_usd` 为 NULL，查询时 `s.Prices` 按模型公开价折算（`UsageBy` 的 `price`）；pi 写它自己的价。
- 一行 `usage` 一个回合一个模型（同托管的粒度），回合按用户输入切；回合还没完就先记已到的部分，下一次补差，不等回合结束。

### 存什么

`usage` 表加两列（迁移 66；别的分支先占了就顺延）：

```sql
ALTER TABLE usage ADD COLUMN source TEXT NOT NULL DEFAULT '';  -- '' through Iridium; 'cli': a CLI in a web terminal
ALTER TABLE usage ADD COLUMN term TEXT NOT NULL DEFAULT '';    -- its terminal, t-xxxx
```

一行 CLI 用量：`terminal`=打字的人（上面），`via`=''（人自己的，不经应用），`session`=CLI 自己的会话 ID，`machine`=电脑（第一版 ''），`channel`=''，`agent`、`model`、四种 token、`cost_usd`，`source`='cli'，`term`。

增量的状态（迁移 66 同一步）：

```sql
CREATE TABLE cli_cursor (
	path TEXT PRIMARY KEY,         -- the transcript file
	session TEXT NOT NULL,
	agent TEXT NOT NULL,
	term TEXT NOT NULL,
	machine TEXT NOT NULL DEFAULT '',
	who TEXT NOT NULL DEFAULT '',  -- the last typist: lines read after the terminal is gone (a restart)
	since INTEGER NOT NULL,        -- the process's start (ms): older lines are not counted
	offset INTEGER NOT NULL,       -- bytes read, whole lines only
	head TEXT NOT NULL,            -- sha256 of its first 4 KB: another file under the path starts over at since
	last TEXT NOT NULL DEFAULT '', -- Claude: the last message id and its usage counted; Codex: the last total and model (JSON)
	at INTEGER NOT NULL            -- last read (ms); a cursor not read for 30 days is dropped
);
```

`api.UsageRow` 加 `CLI bool \`json:"cli,omitempty"\``；`UsageBy` 的 `SELECT`、分组带上 `source`（同一天、同一人、同一模型，经 Ir 的和 CLI 的是两行）。

### 不和托管的重算

托管的会话也有记录，也在同一个 `~/.claude/projects`。三道：

1. 只读连到网页终端的进程的记录；托管的进程不在终端里（`hold` 起的，父进程是 Iridium 或托管进程）。
2. 连上的会话若是 Iridium 托管的（进程环境有 `IRIDIUM_SESSION`，即 `running.ours`；或会话 ID 经 `aliasOf` 对上一个托管会话），整份不算，日志记一行：人在终端里 `claude --resume <托管会话>` 时，那些回合不算（宁少不重）。
3. `recordUsage` 永远写 `source=''`，CLI 补发永远写 `'cli'`；同一个 `session` 不会两种都有。

### 用量页

- “模型”表（`web/src/usage.tsx` `ModelTable`、`ModelLine`，列 命中 / Token / 费用）：经 Ir 的行照旧。某个模型有 CLI 用量时，紧挨着它下面再一行同名的，只是 CLI 那部分；它的模型图标（`Logo`）右下角一个小终端角标（`SquareTerminal`，约 8px，带一圈底色描边，同头像上的小标）。只有 CLI 用量的模型，按它自己的数排进去，照样带角标。
- 实现：`modelKey` 加第三段（`agent\0model\0cli`）；`isModel` 照旧（含 `\0`）；`ModelSum` 加 `cli`。排序先按经 Ir 的排，CLI 行跟在同模型后面。
- 图（柱子）：不拆，CLI 的算进同一个模型的颜色里（`modelKey` 去掉第三段再分色），图只看总量。
- 来源：CLI 行的 `terminal` 就是打字的人，`via` 空，按现有规则落在 Iridium 组下面那个人的一行里；那个人的模型弹层（`Models`）里同样分两行、带角标。来源行本身不另标。
- 电脑视图：`machine` 同托管，第一版都在 Iridium 这台。
- 文案：角标的提示“终端”；不加说明文字。

### 边角

- 一个终端两个人用：按回合切，各回合算给那一回合按回车的人。两个人在同一回合里都打过字：算给交出用户输入那一下（时间戳前最后一次回车）。
- agent 用 `ir sh <id> -- …` 往终端里的 Claude 打字：算给那个 agent 回合所为的登录，仍是 `cli`（钱花在终端里的 CLI 上，不是托管的回合）。
- 不在网页终端里起的 CLI（ssh 进来、桌面上的终端、cron）：不算，这个包只管网页终端。它们照样在账号额度窗口里，只是分不到人。以后要的话加一个“终端外”来源（`source='cli'`、`terminal=''`），现在不做。
- 一个 CLI 在终端里起，终端关了它还在跑（`nohup`、`setsid`）：靠 `IRIDIUM_TERM` 还认得；终端没了查不到打字的人，算给 `cli_cursor.who`。
- tmux/screen：会话里起的进程父进程是 tmux 服务端，不在终端的进程树下；`IRIDIUM_TERM` 跟着第一次起 tmux 的那个终端走，可能算错终端。接受，帮助里不提。
- 服务端重启：本机终端随之结束（`term.md`），CLI 进程多半也收到挂断；`cli_cursor` 在库里，重启后发现再看到这个文件（进程还在，或文件又变了）就从偏移接着读，算给 `who`。重启期间写下的行不丢。
- 记录被改写（Claude 的 `/compact` 不改写，迁移、手动删可能）：`head` 对不上，从 `since` 起重读；已经记过的回合靠 `last` 去不了重，会多算一次，记日志。少见，接受。
- 短命进程（`claude -p` 不到 3 秒就完）：扫不到进程，连不上，不算。可以加一条：终端在跑期间新出现、没人认领的记录，第一行的 `cwd` 等于这个终端 shell 当时的 `cwd`（`/proc/<pid>/cwd`）就算它的。第一版不做。
- 账号窗口：不受影响，本来就含这些。

### 别的电脑（第二版）

打字的钩子在这边，归属不用变；记录在那边。执行端（就是这个二进制）加能力 `cli`：这边发 `cli.watch {term}`，执行端在那台电脑上做同样的进程树和记录增量，事件 `cli.usage {term, session, agent, model, input, output, cacheRead, cacheWrite, cost?, at, turnAt}` 回来，这边按 `turnAt` 查 `WhoTyped`、写行（`machine`=那台电脑）。偏移存在执行端（它重连时从断点补发）。那里用的是主人自己的账号。

### 会碰的文件

- `internal/term/term.go`（`Typing`、`Typed`/`Type` 带人、`WhoTyped`、`Pid`）、`internal/term/local.go`（`IRIDIUM_TERM`）。
- `internal/server/terms.go`（`termSocket`、`termInput` 传人）；服务端接线：建 `cliusage.Counter`，`discover.Options.TermOf`、`SetOnCLI`。
- `internal/discover/running.go`、`discover.go`（`CLI`、`SetOnCLI`、`TermOf`）。
- 新包 `internal/cliusage`：读 Claude、Codex、pi 的增量，回合切分，补差，写行；测试用 `internal/transcript/testdata`、`internal/agent/codex/testdata` 和 Rhodium 的 fixtures，外加两人一个终端、重启接续、托管排除的用例。
- `internal/store/store.go`（迁移 66：`usage.source`、`usage.term`、`cli_cursor`；`AddUsage`、`UsageBy` 带 `source`）、`internal/api/usage.go`（`UsageRow.CLI`）、`web/src/api/types.gen.ts`。
- `web/src/usage.tsx`（`summarize`、`modelKey`、`ModelTable`、`ModelLine`、`Models`）、`web/src/logos.ts` 或 `Logo` 加角标、i18n、`web/test/`（用量页的新用例）。
- `docs/term.md`、`docs/前端设计规范.md`（用量页一条）。

工作量约 3 天（其中网页半天）。

### 做了什么（2026-12-06，分支 `noown-term`）

照上面做的，和设计不同的地方：

- 发现那头不是 `Options.TermOf` + `SetOnCLI`，是一个 `Index.SetCLI(termPIDs func() map[int]string, onCLI func([]CLI))`：服务端给本机各终端程序的进程，发现每次看进程后把在终端里的 CLI 一并告诉它（没有也给空的，好知道哪个停了）。认法：环境里的 `IRIDIUM_TERM`，否则往上找到某个终端的进程。`running.ours`（`IRIDIUM_SESSION` 对上）的不报。
- 托管的判断：`session.Manager.Hosts(id)`（Iridium 的 ID，或经 `byAgentID` 对上的 agent 自己的 ID）。
- 进程起始时间不准（按开机时间推的），`since` 往前放 2 秒；不知道起始时间的，取一分钟前。
- Codex 的回合起点是 `task_started`（`turn_started`），`user_message` 只在这一回合还没起点时才算（录下来的 rollout 里没有 `user_message`）。
- Claude 子代理的记录是一个回合，起点是它的第一条任务（`isSidechain` 的 user 行）。
- 写行和挪偏移在同一个事务里（`SetCLICursor(cursor, rows...)`）：一行要么记了、要么没记。同一回合分几次读到的，按（会话、回合时间、模型、终端）合进同一行，算给第一次记它的人；所以 `Turns` 还是一回合一行。
- 重启：`cli_cursor` 48 小时内读过的，启动时读到底一次（没有进程也读）；30 天没读过的删掉。
- 记了是不是 agent 打的回车（`Typing.Agent`），行上不分。
- 用量页：角标没有悬停提示（不是键），`aria-label` 是“终端”（`usage.cli`）。

签名和表（之前 → 之后）：

- `term.Env(env, agent)` → `term.Env(env, id, agent)`：每个终端设 `IRIDIUM_TERM=<编号>`（本机，和执行端 `term.open`），继承来的去掉。
- `(*term.Terminal).Typed(p)` → `Typed(p, who)`；`Type(reader, p)` → `Type(reader, who, p)`；新 `WhoTyped(at) (Typing, bool)`、`Pid() int`；`term.Info` 加 `Opener`（执行端的 `meta` 里也存）。
- `store.Usage` 加 `Source`、`Term`；`store.UsageDay` 加 `Source`（`UsageBy` 按它分开）；新 `store.SourceCLI = "cli"`、`CLICursor`、`CLICursors`、`SetCLICursor`、`DropCLICursors`。
- 迁移 66：`usage` 加 `source`、`term` 两列和索引 `usage_cli`；新表 `cli_cursor`。
- `api.UsageRow` 加 `cli`；`GET internal/usage` 的行据此分开，路由不变。
- 新包 `internal/cliusage`（`Counter`：`New`、`Seen`、`Run`、`Pass`）；服务端 `startCLIUsage`（`Serve` 里，有发现时）。
- 网页：`usage.tsx` 的 `summarize` 按 `cli` 分行（图不分），`withCLIUnder` 排序，`ModelLine` 画角标（`styles.css` `.cli-mark`）。

## 工作量和会碰的文件

1. 脱离频道 + 侧栏键（约 1 天）：`internal/term/term.go`（`Info` 去 `Channel`，加 `Opener`、`Kind`）、`internal/server/terms.go`、`internal/api`（`Term`、`NewTerm`，再生成 `web/src/api/types.gen.ts`）、`internal/relay/deliver.go`（`Host.Terms` 那几行）、`internal/ctx/assemble/channel.go`、`internal/prompts/texts/channel.context.terms.md`、`web/src/tty/`（新 `key.tsx`，删 `menu.tsx`，`open.ts` 的 `openShell` 去 `channel`）、`web/src/sidebar.tsx`（`HeadKeys` 加一个键）、`web/src/chat/chat.tsx`（删 `TermMenu`）、i18n、`docs/term.md`、`docs/前端设计规范.md`（177–179 条）、测试（`server/terms_test.go`、`web/test/tty.test.ts`、`popdata`）。
2. agent 一侧（约 1 天）：`internal/cli/shcp.go`（`--mine`、`--tail`、列表的列）、`client.go`（`runByAgent` 认 `IRIDIUM_AGENT`）、`internal/term/local.go`（`Env`）、`internal/remote/executor/term.go`（同样的环境）、`terms.go`（`share`、`not_shared`、`tail`）、`internal/irhelp/api.txt`、`tty/window.tsx`（“允许 agent 输入”）、`access_table_test.go`；`owncomputer.go` 主机进个人电脑一条要先定。
3. CLI 补发统计（约 3 天）：见“六”末尾的文件。

和“会话不是频道”（`docs/route.md`，已合进来）的关系：

- 方向一致：终端去掉频道、上下文按会话给，正合“agent 不知道频道”。
- 频道的中间层在 `internal/relay`；给 agent 的终端列表从它的 `Host.Terms` 回到 `server/terms.go` 的 `termsFor`，只删 `ch` 参数。
- `web/src/sidebar.tsx`：键单独放在 `tty/key.tsx`，`HeadKeys` 只多一行。
- `chat/chat.tsx` 的 ⋯：删 `TermMenu` 那一行。
