# 终端：脱离频道、给 agent 用、用量（设计）

2026-12-06（kumo 提的四件事）。现状见 `term.md`；本文只写要改的。

## 现状

- 一种东西：`internal/term`（`Terminal`、`Registry`，屏幕 `screen.go`，历史 10000 行，字节留 1 MB），本机 `internal/pty`，别的电脑经执行端 `term.*`（`internal/remote/executor/term.go`）。路由全在 `internal/server/terms.go`：`GET/POST internal/terms`、`POST internal/terms/run`、`GET terms/{id}/screen`、`POST terms/{id}/input`、`DELETE terms/{id}`、`GET terms/{id}/ws`（只给网页）。
- `ir sh`（`internal/cli/shcp.go`）就走这些路由：每条命令开一个终端（`terms/run`），不带参数列出、按编号读（`--full` 是全部历史）、输入、`--keys`、`--stop`。所以“agent 列出、读历史、操作终端”今天已经有，人开的 shell 也在其中（列表里写 `(a shell)`）。老的 `run`（管道、跑到结束）只在 Windows 和旧执行端上兜底（`runPlain`）。
- 和频道绑在三处：`term.Info.Channel`（人从 ⋯ 开的记那个频道；`ir sh` 开的记 `hereOf`，agent 当时的频道）；频道上下文 `channel.context.terms`（`server/channels.go` 调 `termsFor`：它自己开的和这个频道的）；网页 ⋯ 里的“终端”（`web/src/tty/menu.tsx`，`openShell` 带 `channel`）。执行端存的 `termMeta` 也有 `Channel`。
- 谁能用：`termsAt`。Iridium 这台：管理者和他们回合里的 agent；别的电脑：`usesComputer`，即主人，**加上主机**（`owncomputer.go` 第一行 `c.Host()` 放行；`term.md` 写的是只有主人，两者不一致，要定）。应用和它的登录一概 403。
- 编号 `t-` 加四位十六进制，结束后留十分钟，之后可能被新终端重用：输入有“先读后输入”挡着，`--stop` 没有。

## 一、终端不再属于频道

- 删 `Term.Channel`、`NewTerm.channel`、`termMeta.Channel`（老执行端存的照收、不用）、`termRun` 里的 `hereOf`。
- 终端只记：在哪台电脑、谁开的（`By` 是显示名，另加 `Opener`：开它的登录的 ID，人开的是人，agent 开的是它回合的登录）、哪个会话开的（`Session`，agent 的）、是人开的 shell 还是 agent 的命令（`Kind`：`shell` / `command`）。
- agent 的上下文：`channel.context.terms` 只列它自己开的、还在跑的（让它记得结束），改成按会话给，不看频道；和 `route.md` 的方向一致（agent 不知道频道）。别人的终端不推给它，要看就 `ir sh`。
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
- 记账：写进同一张 `usage` 表，付费者是开终端的人，`session` 是那个会话，`machine` 是电脑，新加一列 `term`（终端编号，空=托管）。用量页不用改就按人算进去；要的话来源上标“终端”。托管的会话（`running.ours`）跳过，免得算两次。
- 时机：发现已经在盯记录文件的变化，跟着它走，晚几秒。悄悄记，不打扰。

不能做的：

- 控制：不能在用之前拦（不能限额、不能改模型、不能挡 Claude 的 opus），AGENTS.md 的“只用最便宜的模型”在终端里管不住。事后最多提醒，或按规则结束终端（太粗，不建议）。
- 实时：一回合写完记录才有数；没有每分钟的上限。
- 漏的：活得比扫描间隔还短的进程（`claude -p` 一下就完）看不到环境，归不了属（可退一步：终端在跑期间、它目录下新出的记录算给它）；终端里 `CLAUDE_CONFIG_DIR` 被改、换了账号、`ssh` 到别处跑的，看不到。
- 别的电脑：发现只在 Iridium 这台跑（12-04 起 agent 只在这台）。要算得让执行端（就是这个二进制）自己扫进程和记录，报回 token（新能力，比如 `usage.scan`）；那里用的是主人自己的账号，算了也只是看看。建议第一版只做 Iridium 这台。
- 价钱：Claude、Codex 的记录里没有价，按 `internal/pricing` 的公开价折算；订阅账号不按 token 付钱，这只是“值多少”。

## 工作量和会碰的文件

1. 脱离频道 + 侧栏键（约 1 天）：`internal/term/term.go`（`Info` 去 `Channel`，加 `Opener`、`Kind`）、`internal/server/terms.go`、`internal/api`（`Term`、`NewTerm`，再生成 `web/src/api/types.gen.ts`）、`internal/server/channels.go`（`termsFor` 那几行，约 2471）、`internal/ctx/assemble/channel.go`、`internal/prompts/texts/channel.context.terms.md`、`web/src/tty/`（新 `key.tsx`，删 `menu.tsx`，`open.ts` 的 `openShell` 去 `channel`）、`web/src/sidebar.tsx`（`HeadKeys` 加一个键）、`web/src/chat/chat.tsx`（删 `TermMenu`）、i18n、`docs/term.md`、`docs/前端设计规范.md`（177–179 条）、测试（`server/terms_test.go`、`web/test/tty.test.ts`、`popdata`）。
2. agent 一侧（约 1 天）：`internal/cli/shcp.go`（`--mine`、`--tail`、列表的列）、`client.go`（`runByAgent` 认 `IRIDIUM_AGENT`）、`internal/term/local.go`（`Env`）、`internal/remote/executor/term.go`（同样的环境）、`terms.go`（`share`、`not_shared`、`tail`）、`internal/irhelp/api.txt`、`tty/window.tsx`（“允许 agent 输入”）、`access_table_test.go`；`owncomputer.go` 主机进个人电脑一条要先定。
3. 终端里的用量（约 2 天）：`internal/discover/running.go`（读 `IRIDIUM_TERM`）、新包读记录增量（Claude、Codex、pi，用 `internal/transcript` 的解析）、`internal/store`（迁移：`usage.term` 列，各文件的偏移表）、服务端接线、`internal/pricing` 定价、测试用 `internal/transcript/testdata` 和 Rhodium 的 fixtures。

和“会话没有自己的频道”（`drop-own-channel`、`drop-own-channel-ui`）的冲突：

- 方向一致：终端去掉频道、上下文按会话给，正合“agent 不知道频道”。
- `server/channels.go`：第 3 步要整体搬进 `internal/relay`，`termsFor` 那几行会跟着走。先做第 3 步再改，或先改（只是删 `ch` 参数）再让第 3 步带过去；冲突小。
- `web/src/sidebar.tsx`：`drop-own-channel-ui` 和 `noown-search` 都会改侧栏，搜索那边可能动 `HeadKeys`。键单独放在 `tty/key.tsx`，`HeadKeys` 只多一行，等它们合进去再接。
- `chat/chat.tsx` 的 ⋯：去自己频道的网页改动可能也动这个菜单，删 `TermMenu` 那一行顺手。
- 建议顺序：等 `drop-own-channel-ui` 合进 main 后做 1、2；3 和它们无关，可以并行。
