# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## 项目愿景

将 Cursor Web 聊天接口反向代理为 OpenAI `chat/completions` 兼容 API，使第三方应用（如 ChatGPT Next Web、Lobe Chat、Kilo Code 等）能够透明接入 Cursor 支持的 AI 模型。

## 架构总览

单体 Go 服务，基于 Gin 框架，采用经典分层架构。请求经 middleware 鉴权/CORS/错误处理后，由 handler 路由到 service 层；service 层负责将 OpenAI 格式请求转换为 Cursor 私有协议、发起 HTTP 请求并将 SSE 流式响应解析回 OpenAI 格式。

```
Client (OpenAI format)
  |
  v
[Gin Router] -- middleware: CORS, Auth, ErrorHandler
  |
  v
[handlers/handler.go] -- 请求校验、路由分发
  |
  v
[services/cursor.go] -- 构建 Cursor 请求、HTTP 调用、SSE 消费
  |    |
  |    +-- [services/cursor_protocol.go] -- 协议转换（消息格式、工具桥接、thinking 模式）
  |    +-- [utils/cursor_protocol.go] -- 流式文本解析器（thinking/tool_call 事件提取）
  |
  v
[Cursor Web API] (https://cursor.com/api/chat)
```

### 核心数据流

1. **请求入口**: OpenAI `ChatCompletionRequest` -> 模型校验 -> max_tokens 调整
2. **协议转换**: OpenAI messages -> Cursor messages（含 system prompt 注入、工具桥接协议、thinking hint）
3. **反拒绝机制**: 注入 reframing system prompt + 首条用户消息前缀，清洗历史中的 Cursor 拒绝痕迹
4. **上游调用**: 伪装浏览器指纹（动态 User-Agent、sec-ch-ua 等），附带随机 x-is-human token
5. **响应解析**: SSE 流 -> `CursorProtocolParser` 提取 text/thinking/tool_call 事件 -> OpenAI stream/non-stream 格式输出

## 构建/运行/测试命令

```bash
# 依赖
go mod tidy

# 运行（开发）
go run main.go

# 编译
go build -o cursor2api-go

# 运行编译产物
./cursor2api-go

# 测试
go test ./...

# 代码检查
go vet ./...
gofmt -s -l .

# Docker 构建与运行
docker build -t cursor2api-go .
docker run -d -p 8002:8002 -e API_KEY=your-key cursor2api-go

# Docker Compose
docker-compose up -d

# 启动脚本（含环境检查）
./start.sh                # Linux/macOS
start-go.bat              # Windows cmd
start-go-utf8.bat         # Windows Terminal / Git Bash
```

### 环境要求

- Go 1.24+
- Node.js 18+（运行时依赖，用于 jscode/ 中的 JavaScript 执行）

## 项目结构

```
cursor2api-go-reverse/
  main.go                    # 入口：配置加载、路由注册、优雅关闭
  config/config.go           # 环境变量配置加载与校验
  handlers/handler.go        # HTTP 处理器：ListModels、ChatCompletions、ServeDocs
  services/
    cursor.go                # 核心服务：Cursor API 调用、SSE 消费、非流式收集与工具重试
    cursor_protocol.go       # 协议转换：消息构建、工具桥接、thinking 模式、反拒绝处理
  models/
    models.go                # OpenAI/Cursor 数据结构、消息转换
    model_config.go          # 模型配置注册表（provider/max_tokens/cursor_model 映射）
    model_capabilities.go    # 模型能力解析：thinking 后缀派生、模型列表扩展
  middleware/
    auth.go                  # Bearer token 认证
    cors.go                  # CORS 跨域
    error.go                 # 统一错误处理（CursorWebError、RequestValidationError 等）
  utils/
    utils.go                 # 通用工具：随机字符串、SSE 读写、流式包装、Node.js 执行
    headers.go               # 动态浏览器指纹生成器（HeaderGenerator）
    cursor_protocol.go       # CursorProtocolParser：流式文本中提取 thinking/tool_call 事件
  jscode/                    # JavaScript 代码（由 Node.js 执行，用于 Cursor 脚本处理）
  static/docs.html           # API 文档页面
```

## 关键配置（环境变量）

| 变量 | 默认值 | 说明 |
|------|--------|------|
| `PORT` | `8002` | 服务端口 |
| `DEBUG` | `false` | 调试模式 |
| `API_KEY` | `0000` | 认证密钥 |
| `MODELS` | `anthropic/claude-sonnet-4.6,...` | 基础模型列表，逗号分隔；自动派生 `-thinking` 变体 |
| `TIMEOUT` | `60` | 请求超时（秒） |
| `MAX_INPUT_LENGTH` | `200000` | 最大输入长度 |
| `KILO_TOOL_STRICT` | `false` | Kilo Code 兼容：强制工具调用 |
| `SYSTEM_PROMPT_INJECT` | 空 | 额外注入的 system prompt |
| `SCRIPT_URL` | Cursor 脚本 URL | 用于 x-is-human token 生成（当前已改为随机生成） |
| `USER_AGENT` | Chrome UA | 浏览器指纹 |
| `UNMASKED_VENDOR_WEBGL` | `Google Inc. (Intel)` | WebGL 指纹 |
| `UNMASKED_RENDERER_WEBGL` | ANGLE 渲染器 | WebGL 指纹 |

配置通过 `.env` 文件或环境变量加载（`godotenv`）。

## API 路由

| 方法 | 路径 | 鉴权 | 说明 |
|------|------|------|------|
| GET | `/` | 否 | API 文档页面 |
| GET | `/health` | 否 | 健康检查 |
| GET | `/v1/models` | 否 | 模型列表 |
| POST | `/v1/chat/completions` | Bearer token | 聊天完成（流式/非流式） |

## 关键模式与约定

### 模型派生

基础模型自动生成 `-thinking` 变体（如 `claude-sonnet-4.6` -> `claude-sonnet-4.6-thinking`）。`-thinking` 模型启用 `<thinking>` 标签解析。所有模型别名最终映射到 `CursorModel` 字段定义的 Cursor API 模型名。

### 工具桥接协议

由于 Cursor API 不原生支持 OpenAI tool calling，服务通过 system prompt 注入文本桥接协议：
- 生成随机 trigger signal（`<<CALL_xxxx>>`）
- 工具调用格式：`<invoke name="fn">{args}</invoke>`
- 工具结果格式：`<tool_result id="..." name="...">content</tool_result>`
- `CursorProtocolParser` 从流式文本中实时提取工具调用事件

### 反拒绝机制（Reframing）

Cursor 系统提示可能限制模型只回答文档相关问题。服务通过以下方式绕过：
1. 在 system 消息中注入 reframing 指令
2. 在首条用户消息前注入认知重构前缀
3. 检测并清洗历史消息中的拒绝痕迹（`isCursorRefusal`）

### 浏览器指纹伪装

`HeaderGenerator` 根据运行平台随机生成 Chrome 浏览器指纹（User-Agent、sec-ch-ua、platform 等），403 错误时自动刷新指纹并重试。

### Kilo Code 兼容

`KILO_TOOL_STRICT=true` 时，当请求包含 tools 且 `tool_choice=auto`，自动提升为 `required`。非流式模式下，如果首次未产出 tool_calls，会注入强制工具调用指令后重试一次。

### 错误处理

统一错误类型体系：`CursorWebError`（上游错误）、`RequestValidationError`（请求参数错误）、`AuthenticationError`、`RateLimitError`。所有错误经 `middleware.HandleError` 转换为 OpenAI 兼容错误响应格式。

### 流式处理

`SafeStreamWrapper` 先读取 channel 第一个元素判断是否为错误，若正常则设置 SSE headers 并开始流式输出。`CursorProtocolParser` 采用增量解析，处理标签跨 chunk 的边界情况（`partialStartKeep`）。

## 编码规范

- 遵循 Go Code Review Comments
- 使用 `gofmt` 格式化
- 使用 `go vet` 静态检查
- 代码注释使用中文
- 提交信息遵循 Conventional Commits 规范
- 日志使用 `logrus`，区分 Debug/Info/Warn/Error 级别

## CI/CD

- GitHub Actions: push/PR 到 main/develop 时运行 test -> build -> release
- GoReleaser: 交叉编译 windows/darwin/linux (amd64/arm64)
- Docker 多阶段构建：golang:1.24-alpine 编译 + alpine 运行

## 测试

```bash
go test ./...
go test -v ./...    # 详细输出
```

测试文件分布：
- `config/config_test.go`
- `models/models_test.go`
- `services/cursor_protocol_test.go`
- `utils/cursor_protocol_test.go`
