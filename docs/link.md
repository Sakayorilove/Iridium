# Link（服务端之间的连接）

一台机器上的 agent 只由那台机器自己的 Iridium 驱动：会话、审批、模型、用量、额度都归它（kumo，2026-12-04）。别的 Iridium 要用它：它的 Iridium（A）以 Satori 应用的身份连**出去**到那个 Iridium（B），agent 在 B 的频道里是成员。一条连接是单向的；配对一次建两条，两边互为对方的应用（见“双向”，kumo，2026-12-05）。实现在 `internal/link`，server 侧的接线和路由在 `internal/server/links.go`。

## 配置（A 上）

- 一条连接：B 的地址、A 的应用在 B 的 TOKEN、提供哪些 agent（`offered`）。存在 A 的状态目录 `links.json`（0600）；TOKEN 不从任何接口给出，也不打印，A 显示的文字里按凭据打码（`[secret:LINK_<ID>]`）。
- 路由：`GET`、`POST /v1/internal/serverlinks`，`POST /v1/internal/serverlinks/{id}/pair`，`DELETE /v1/internal/serverlinks/{id}`。只有主机或非访客的网页登录本人（同公网入口），agent 的 `ir` 和应用都不行。同一份列表也在 `GET /v1/internal/apps` 的 `links` 里（给能建的人），变了走 hub 的 `terminals`。
- `POST {url, offered: [{login, role | agent, cwd?}], name?, as?, token?}`：每项是 A 的应用在 B 的一个登录（`login` 是它在 B 的 ID 和名字，不给时用角色名或 agent 种类），背后是 A 的一个角色（ID 或名字），没有角色就是一种 agent（`claude`、`codex`…）。不是某个会话：B 的频道成员要比 A 的任何一个会话活得久。
- 列表里每项带连接是否在线、每个登录在 B 的状态（`ok`、`pending` 等 B 的人批准）、配对的状态，和已有的镜像频道。删掉一条：断开、连同 TOKEN 忘掉；A 上建的频道和 B 的应用留着。

## 建立

- 不抄 TOKEN（kumo，2026-12-04）：`POST` 不带 `token` 就是配对。A 向 B 的 `POST /v1/internal/pair` 申请（名字 `as`，不给时是 A 的公网地址的主机名，没有公网地址用机器名；类型 `iridium`；`logins` 是要提供的登录），B 回配对码；A 的列表里这条 `pairing: "pending"`、`code` 是配对码。B 的人在“请求”里看到同一个码和带来的登录，允许一次：应用建好、这些登录一并批准，A 轮询（2 秒一次）拿到 TOKEN 存下，接着连。
- 配对请求的 `request`（凭它取 TOKEN）只存在 `links.json`，不从接口给出；A 重启后接着问。
- 没成：`pairing` 是 `denied`（B 拒绝）、`expired`（10 分钟没人管）或 `refused`（B 不收，`error` 是原因，如名字不合法）。停在那里，`POST …/{id}/pair` 再申请一次（新的码）。B 连不上、待批太多时自己退避重试，`pairing: "asking"`。
- B 上已有同名的应用（同一个 A 再配一次）：B 的人看到的是“更新”那张卡，允许后旧 TOKEN 作废。
- 带 `token` 的照旧：B 上手工建一个应用（管理 → Link → 新建 → Bot），把 TOKEN 给 A；这时每个登录第一次说话（`login.get`）在 B 是新登录，`login_pending`，B 的人各批准一次。
- 界面：A 的管理 → Link → 新建 → Iridium，填地址、勾要提供的 agent 种类（不列角色，kumo，2026-12-05；接口仍收 `role`）；这条连接是 Link 组里的一行（配对码、已连接、已拒绝…），B 在 A 上的那个应用不另占一行。

## 双向

配对一次，两边各有一条连到对方的连接（kumo，2026-12-05）。每条都是普通的 Satori 连接，互不依赖。

1. A 的配对请求带 `back`：A 自己的公网地址（`public.origin`；没有就不带，这次只能单向）。
2. B 的人在请求卡片上勾“提供给对方的 Agent”，点允许：`POST internal/needs/{id} {allow, offered}`。不勾就是不提供，只有 A → B 一条。
3. A 取 TOKEN 时（`GET /v1/internal/pair/{request}`）同时拿到 `back`：B 要提供过来的登录。A 把 B 做成自己这里的一个应用（已有的换新 TOKEN）、批准这些登录，再用刚拿到的 TOKEN 调 B 的 `POST /v1/internal/pair/back {token}`，把 B 在 A 这里的 TOKEN 交过去。
4. B 收到后建自己的连接：地址是配对请求里的 `back`，提供的是第 2 步勾的。B 上原来连到这个应用的连接被换掉。
- B 记着“欠 A 一条回连”只在内存里，10 分钟；A 交不过去（B 连不上）下次拨号再交，B 说没有这回事（B 重启过）就算了，剩单向。
- 不套娃：A 为 B 的频道建的镜像频道，B 连回来的那条连接听不到（`satoriBackend.Member`，`link.Manager.PeerOf`）。否则 B 会给“自己频道的镜像”再建镜像。
- 页面上两边各是 Link 组里的一行，对方在这里的那个应用不另占一行。
- 另一台 Iridium 的登录各按自己的名字叫（`@claude`），不套“应用只有一个登录时按应用名叫”那条（`shownNames`）：否则刚配对完只有一个登录时 `@claude` 叫不到它。

## 头像

连接把头像带过去、带过来（kumo，2026-12-05）：

- A 自己的头像（设置里那个服务器头像，`server:face`）是 A 的应用在 B 的头像：连上后 `PUT /v1/internal/me/profile`。
- A 提供的角色的头像是那个登录在 B 的头像：`PUT /v1/internal/me/logins/{login}/avatar`（应用用自己的 TOKEN 给自己的登录）。agent 种类没有头像，B 按应用的头像画。
- B 自己的头像是它在 A 这里那个应用的头像：连上时取 `GET /v1/internal/face`；B 换头像时给 Iridium 类型的应用发 `login-updated`，A 再取一次。
- B 那边说话的人：第一次听到他说话时问 B（`user.get`），头像存成他在 A 这里那个登录的头像；一小时后再问一次。
- 每样只在变了的时候传（按内容记着上次传的，不落盘：重启后各传一次）。A 这边头像变了（`facesChanged`）立刻再传。

## B 那边

- 把登录写进 B 的频道的人里（`应用/登录`，或 `应用/*`），它才听得见那个频道（B 的固定规则：应用只在写了它的频道里读、说、听）。B 上按登录的名字点它（`@helper`）：手工建的应用自己带一个以应用名命名的登录，连接的登录是另一个，显示成 `应用名·登录名`（测试实例实跑，2026-12-04）。

## 对应

- 连接：`/v1/events`，带 TOKEN，IDENTIFY 带存下的上一个 `sn`（重启、重连接着补），每 10 秒 PING，断了退避重连，跟守护进程一起停。
- 镜像频道：A 每听到一个（B 的频道 C，提供的登录 L）就有一个 A 自己的频道 M：由 A 以主机身份建（应用不能建频道），名字同 C，无 agent，人里是默认的加上 B 的应用（`B应用/*`），成员是 L 背后角色或 agent 的一个会话，唤醒是 `[]`（只有被 @）。
- B 在 A 上是一个应用（类型 `iridium`，TOKEN 不给任何人）。B 那边说话的人成了它的登录（ID 同 B 的用户 ID，`/` 换成 `:`；名字同 B）。
- B → A：C 里的 `message-created`（人说的、B 的 agent 说的）写进 M，作者是 `B应用/那个人`。`<at id="L"/>` 换成 `@成员的称呼`，照 A 自己的规则叫起它；别的 `<at>`、文字里的 `@称呼`、`@全体成员`、`@全体Agent` 写成全角 `＠`，不叫任何人：没点 L 的话只是上下文。附件只写名字。
- A → B：M 里 agent 的消息从开始写就是 C 里 L 的一条消息（见“实时”）；去掉 A 自己的元素和引用。报错、Iridium 自己的行不发。A 听 M 是进程内的（`satori.Service.Follow`，同带 `_live` 的应用事件流，不经自己的 socket）。
- 不回声：B 来的事件里作者是 A 的应用自己的登录的，不收；M 里 B 来的话不发回去。去重：每个镜像记着写进来的 B 的最后编号、发出去的 M 的最后编号，只往上涨；重连、重启补发的不会写两遍。
- 从 B 开始的回合在 A 上就是应用开始的回合：它的 agent 的 `ir` 同访客的 agent（不能建频道等），用量记在 `B应用/那个人`（经 B 应用）。

## 实时

B 给应用的登录加了三样（`internal/satori/applive.go`），A 用它们把 M 里 agent 的每条消息原样带过去：

- `message.create` 带 `_data.writing: true`：一条正在写的消息，内容是已写出的字（可以没有），后面可跟 `<iridium:work steps running tool agents at ms/>`。存进 C、推给带 `_live` 的连接（网页），不交给 C 里的 agent，也不发给不带 `_live` 的连接。只有应用的登录能这样发。
- `message.update`：带 `_data.writing: true` 是又写了一些（整份内容，不存字，只存步骤）；不带就是写完了：这时才算发出，照这个登录平常说话那样交给 C 里它点到的 agent，还是这一条，不另建。写完后同样的字再 `message.update`，只改它带的步骤。没有字的：做过事就留下一条只有步骤的，没做过就拿掉。
- `message.delete` 一条还在写的：直接拿掉，不算撤回。
- 应用三分钟没再改、或它的连接断了 20 秒：正在写的按当时的样子留下（没字没步骤的拿掉）。
- 这样的消息带 `_data.far`，网页照 agent 的话画（Markdown、边写边出、下面一行步骤），不画成气泡。步骤只有数目、最近的工具、用时；每一步的内容在 A 的记录里，B 点不开。

停止：网页在这样一条消息还在写或还在干活时画停止键，按下是 `POST /v1/internal/button {id: "far:<频道>:<消息>:stop"}`；B 把它作为 `interaction/button`（`button.id` 是 `stop`，带消息、按的人）只发给那个应用、那个登录。A 收到后停掉 M 里的 agent：只有这一轮是他叫起来的那个人才停得了（`origin.go` 记的回合来源）。

## 提问

M 里 agent 的提问（提问、计划、要批的一步）也带到 C：

- A 在 C 里以那个登录 `message.create`，带 `_data.ask`（提问本身，`api.Ask`）、`_data.asked`（问了什么，结束后留着）、`_data.for`（这一轮是 B 的谁叫起来的，B 的用户 ID；不是 B 的人触发的就不带）。B 存成一条带 `_data.far` 的消息，网页画成原生的提问卡片；不交给 C 里的 agent。
- 谁能答按 A 自己的规矩：B 的人在 A 是访客，只能答自己叫起来的那一轮里的“提问”；计划和要批的一步归 A 的人，B 的卡片上不出键，写“等待对方批准”。不是自己触发的提问写“等待其他成员回答”。
- 在 B 答：`POST /v1/internal/button {id: "far:<频道>:<消息>", option|choices|words}`，不是 `_data.for` 那个人 403；B 作为 `interaction/button`（`button.id` 是 `answer`，答案在 `_data.answer`）发给那个应用、那个登录，A 以 B 那个人的登录按自己的规矩去答。
- 结束（答了、或那一轮先结束）：A `message.update` 那条消息，带 `_data.answer`（谁答的、选了什么，可以稍后再补一次）；B 的卡片变成一行。应用的连接断了 20 秒，开着的提问在 B 也按结束算。

## 还没做

- A 的出错和 Iridium 的提示行不过去。
- 界面上改一条连接提供的 agent（现在删了重建）、看镜像频道。
- 附件、表情、撤回、编辑不过去。

## v0.2.98（kumo，2026-12-05）

- 配对一律双向：两边什么都不共享也各建一条连接；同地址重连替换旧连接、认回旧应用。
- 名字不用网址：这台在对方那里叫建 Link 的人的名字，对方在这里叫点允许的人的名字（`PairState.name`）；没有人名（本机窗口、`ir`）时用机器名。
- 界面：管理页 Link 组只放 Iridium，Bot 在 Satori 组；共享哪些 Agent 的那一栏标题是「共享」，每行打勾，默认不勾；请求详情页也有这一栏；频道 + 面板顶上每个连上的 Iridium 一个标签，下面直接是它共享的 Agent。

## 无转发（在做，kumo 2026-12-05 定；做完后本文件“对应”“实时”“B 那边”三节和 `internal/link` 的镜像频道整个删掉）

别的 Iridium 的 agent 加进频道，和本机的 agent 是同一种成员：频道所在的 Iridium（下称 B）有它的会话，成员 ID 是 `agent:<会话ID>`，称呼、唤醒、标题、消息、上下文拼装全用本机 agent 那一套代码，不另写。跑 agent 的那台（下称 A）只做驱动：进程、权限规则、模型、用量、会话记录在 A。A 上不建频道，不存 B 的消息，不改写 @。

接在驱动这一层（`agent.Driver`），不接在频道这一层：

- B 的会话是一个普通的托管会话，agent 种类是 `link`（`internal/agent/far`，名字待改）。它的“进程”是本机的 `iridium link-agent <会话>`：标准输入收命令行，标准输出出事件行，由 hold 照常托管，所以重启接续、回放、排队都不用改。
- 行的格式是 `internal/agent/wire`：一行一个 JSON。A→B 是 `agent.Event`（`{"t":"TextDelta","e":{…}}`，全部事件类型，含 `RecordLines`，见下“记录缓存”）；B→A 是命令（`send`、`interrupt`、`answer`、`model`、`mode`）。
- `link-agent` 进程连本机守护进程的 socket；守护进程把这个会话的行和 A 对接。A 在 Link 连上后另拨一条 WebSocket 到 B（`/v1/internal/link/agents`，带应用 TOKEN），一条连接上按会话 ID 分帧：`{s, open}`、`{s, line}`、`{s, close}`。
- A 这边：收到 `open {共享的登录, 会话ID?, 称呼}` 就按那个共享项（角色或种类）新建或接上 A 自己的一个真会话，不放进任何频道；把它的 `agent.Event`（`session.Manager` 的 `OnEvent`）编码成行发给 B；B 来的命令调 `Send`、`Interrupt`、`Answer`。这些会话不进侧边栏，列在 Link 页那台 Iridium 下面（标题“会话”）。
- 加入：B 的 `POST /v1/internal/channels/{id}/members {agent:"link", app, login, nick?, on?}`，和加本机 agent 同一条路由。移出也同。
- 审批和提问：A 的 `AskOpen` 事件到 B，B 照本机 agent 画卡片，叫起它的人在 B 的频道里答，答案作为 `answer` 命令回 A。
- 不兼容旧版：对方没有 `/v1/internal/link/agents` 时显示“对方版本过旧”。
- 现有的镜像频道归档。v0.2.101 里临时给登录另造身份的做法（`internal/link/seat.go`、`internal/server/far.go`、`…/channels/{id}/far`、`me/far`）随这一版删除，不要再用。


### 记录缓存（kumo，2026-12-05）

记录只有 A 上那一份。B 上这个会话读的是它的缓存（会话目录里的 `far-record`，`far-record.json` 记着到了 A 的哪个位置、A 记录开头 4096 字节的哈希、Agent 的种类），用那个种类自己的解析器读，所以 B 往上的页面、频道、Satori 不分本机和远端（`session/farrecord.go`）。

- A 每发一个事件之前、A 的记录变长时，先把记录新长出来的整行（一次约 1 MB，长行整行）作为事件 `RecordLines{At, Len, Head, Data, Reset, Kind}` 发出：`At`、`Len` 是在 A 原文件里的位置和长度，`Data` 按 A 的凭证打过码（B 不知道 A 的凭证；长度可能变，位置一律用 A 的）。它和别的事件走同一条线，所以总在它之后的事件之前到，B 重启照样回放（`server/farrecord.go`）。
- B 只在 `At` 正好是缓存到的位置时追加，重复的、回放的不写两遍；`Reset` 从头再来。
- 打开、重连：`open` 带 `have`、`head`。A 记录开头的哈希对得上、长度够，从 `have` 接着发；否则从头发、带 `Reset`。
- 是缓存：随时可以删，删了下次打开从头再收；只有 A 往里写。B 自己不再记这个会话的记录（`Record` 事件对它不写）。
- 已知：B 的 `out.log` 里也有一份这些行（同事件一起），第一次接上一个长记录时 B 的磁盘占用翻倍。


### 模型和思考强度（kumo，2026-12-05）

B 的人给这个成员选模型、思考强度，和本机 Agent 一样：B 记在自己的设置里，进程在时作为命令 `{"model":…}`、`{"effort":…}` 发给 A，A 用自己的 `SetModel`、`SetEffort` 设；不在时随下次 `open`（`model`、`effort`）带过去。审批模式是 A 的主人的，B 设不了，B 的状态里也不列。A 打开时另发一个事件 `Offered{Kind, Models}`：Agent 的种类（B 按它列思考强度、读记录缓存）和 A 那边的模型列表（B 的选择器用）。

临时做法：这些是转发驱动（`agent/far`）逐个转的，下一步改成依赖注入（设计中）。

## 复活（kumo，2026-12-05；`internal/revive`，所有实例升级后整个删掉）

12-04 以前，B 可以把 Agent 放到接入的电脑上跑（执行端）；之后不行了，那些会话在 B 上“照旧列着、能读，不能再启动”。如果那台电脑上现在跑着一个 Iridium（A），并且 A 和 B 之间有 Link，这些会话就原地改成由 A 驱动：会话 ID、频道成员、名字、头像、频道里的历史都不变。

- A 连 B 时带头 `X-Iridium-Machine`（`machineid.Hash()`）。B 找出当年在机器标识相同的电脑上跑过、种类在这条 Link 的共享里（登录名等于种类，如 `claude`）的会话，改成种类 `link`，以前镜像下来的记录直接成为记录缓存（`Manager.Relink`，`server/revive.go`）。
- B 打开它时 `open.resume` 带会话 ID。A 只在这个会话的托管目录确实在“替 B 跑过”的执行端目录里（`<join 状态>/<B 的主机>/holds/iridium-hold-<ID>-*`，`revive.RanFor`）时接上本机这个会话，否则照常新建，所以 B 不能点名接走 A 的其他会话。接上后它对 A 是一个被驱动的会话，不在 A 的侧边栏里。
- 镜像和 A 的原文件按字节一致，位置对得上：频道里以前那些话下面的步骤照样能展开。

进度（2026-12-05）：

- 已通（试验台实跑）：加成员（`POST …/channels/{id}/members {agent:"link", app, login, nick?, on?}`）、一轮对话、回答直接是 B 频道里那个成员的消息、A 不建频道、A 的会话不进侧边栏（`session.DrivenKey`）。实现：`internal/agent/wire`、`internal/agent/far`、`internal/link/agents.go`、`internal/link/pipe.go`、`internal/server/direct.go`、`internal/session/watch.go`。
- 已删：v0.2.101 给登录另造身份的代码和路由；镜像频道不再建、不再收发（`heard` 删了，`follow`、`pressed` 不再被调用）。
- 未做：
  1. 删掉不再被调用的镜像代码：`link.go` 的 `follow`、`pressed`、`asked`、`Mirror`/`Speak`/`Stop`/`Answer`/`Follow` 这些接口，`satori/applive.go` 里只为它服务的部分，`Link.Mirrors`；旧镜像频道归档；本文件“对应”“实时”“B 那边”三节删掉。
  2. 审批和提问没有实跑过（事件会到 B，答案走 `answer` 命令；A 自己的规则也会先答一遍，谁先谁后没验）。
  3. B 上这个成员的头像、模型名：现在画方形 Ir 标、名字是称呼；共享的角色的头像没带过来。
  4. Link 页的“会话”（A 为对方跑着的会话，`drives:` 记录）、连上之后改共享。
  5. 这种成员没有能到 B 的 `ir`（它的 `ir` 连的是 A）：B 给它的上下文里不提 `ir`（`HasIR` 为否），所以它不能自己读频道历史、改称呼、起标题。要有的话得让 A 上的 `ir` 经这条连接转到 B。
  6. `internal/server` 里没有这条路的自动测试（旧的转发测试删了）。
