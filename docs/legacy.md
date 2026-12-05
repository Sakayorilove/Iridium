# 旧接口

0.1 的 `/api/*` 在 0.2 删了。现在的接口见 `docs/api.md`（`/v1/internal/*`）和 `docs/satori.md`。这里只记还留着什么、删了什么。

`/api/*` 一律 404，unix socket 上也是（`internal/server/legacy.go`）。

## 已删

- `POST /api/pair`、`GET /api/pair/{请求}`、`GET /api/exec`、`POST /api/cli`（v0.2.109）：只有 v0.2.1 之前的执行端、`ir join` 和 dsh 插件还在用，现在没有了。
- 其余 `/api/*`：同名搬到 `/v1/internal/*`。
- `GET /api/events`（SSE）：网页改用 `/v1/events` 的 WATCH 和 STATE。
- 聊天层（`/api/chat/*`、`/api/bot`、跟随、聊天指针）：应用改用 Satori with ir。
- `ir token`、`/api/exec/pair`：配对是唯一入口。
