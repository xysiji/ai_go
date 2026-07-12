# ai_go

一个用于学习和实践 Go 大模型应用后端核心链路的项目。

当前版本实现了无会话持久化的 AI 临时聊天：后端通过统一 Provider 接口接入 FakeProvider 或 DeepSeek，并使用 SSE 向客户端增量返回模型回答。

## 当前已实现

- Gin HTTP 服务与 `/healthz` 健康检查；
- 环境变量配置、必填项校验和结构化日志；
- 统一的 Provider、Stream 与 StreamEvent 契约；
- Provider Registry/Factory；
- FakeProvider 本地无成本调试；
- DeepSeek OpenAI-compatible Chat Completions 接入；
- SSE `meta → delta → done/error` 流式响应；
- Request Context 取消传递与优雅退出；
- 上游异常流、UTF-8、取消和 SSE 编码测试。

## 当前调用链

```text
POST /api/v1/chat/stream
  → Gin Chat Handler
  → Chat Service
  → Provider Registry
  → FakeProvider / OpenAI-compatible Provider
  → StreamEvent
  → SSE Response
```

## 本地运行

项目需要 Go 1.24 或兼容版本。

默认使用 FakeProvider，不连接真实模型，也不会产生 API 费用：

```powershell
$env:APP_NAME = "ai_go"
$env:HTTP_PORT = "8080"
$env:LLM_PROVIDER = "fake"
go run .\cmd\api
```

检查服务：

```powershell
curl.exe http://127.0.0.1:8080/healthz
```

发起临时聊天：

```powershell
$body = @{ question = "hello" } | ConvertTo-Json -Compress
$body | curl.exe -N `
  -H "Content-Type: application/json" `
  --data-binary '@-' `
  http://127.0.0.1:8080/api/v1/chat/stream
```

Windows PowerShell 直接把中文字符串管道传给原生 `curl.exe` 时可能发生代码页转换。发送中文前应把 JSON 保存为无 BOM 的 UTF-8 文件，再通过 `--data-binary '@request.json'` 发送。

## 使用 DeepSeek

密钥只通过本机环境变量提供，不要写入代码或提交到仓库：

```powershell
$env:LLM_PROVIDER = "deepseek"
$env:LLM_BASE_URL = "https://api.deepseek.com"
$env:LLM_API_KEY = "your-api-key"
$env:LLM_MODEL = "deepseek-v4-flash"
$env:LLM_MAX_TOKENS = "512"
go run .\cmd\api
```

日常开发建议切回 `LLM_PROVIDER=fake`，避免无意义的 API 消耗。完整配置参见 [`.env.example`](./.env.example)。

## 测试

```powershell
go test -count=1 ./...
go vet ./...
go build ./...
```

自动测试使用 `httptest.Server` 模拟模型上游，不依赖真实 API Key，也不会访问 DeepSeek。

## 后续计划

- MySQL 会话与完整消息持久化；
- Redis 近期上下文缓存与长度控制；
- TXT、Markdown 文档读取、清洗和 Chunking；
- Embedding、Top-K 检索与 RAG 来源返回；
- 异常处理、Docker Compose 和交付文档；
- 主体完成后增加 Ollama 本地模型配置。
