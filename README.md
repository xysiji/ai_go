# ai_go

一个用于学习和实践 Go 大模型应用后端核心链路的项目。

当前版本实现了可持久化的多会话聊天：后端通过统一 Provider 接口接入 FakeProvider 或 DeepSeek，使用 SSE 增量返回回答；MySQL 保存完整历史，Redis 缓存经过窗口和 Token 预算裁剪的近期上下文。

## 当前已实现

- Gin HTTP 服务、健康检查和优雅退出；
- 环境变量配置、必填项校验和结构化日志；
- 统一 Provider、Stream 和 StreamEvent 契约；
- Provider Registry/Factory；
- FakeProvider 本地无成本调试；
- DeepSeek OpenAI-compatible Chat Completions 接入；
- SSE `meta → delta → done/error` 流式响应；
- Docker Compose + MySQL 8.4 + Redis 8.4；
- Session 与完整消息历史持久化；
- assistant `pending/completed/failed/cancelled` 状态流转；
- 同一 Session 的进程内并发生成限制；
- 服务重启后的会话恢复和遗留 pending 消息修复；
- completed 完整轮次过滤、消息窗口和 Token 预算裁剪；
- Redis Cache-Aside、TTL 和 `context_version` 一致性校验；
- Redis 故障时自动回退 MySQL；
- 单元测试以及 Docker MySQL/Redis 集成测试。

## 调用链

```text
Session API
  → Gin Session Handler
  → Conversation Service
  → Redis Context Cache
      ├─ 版本命中 → 使用有界上下文
      └─ 未命中/故障/版本过期 → MySQL 重建
  → Context Builder（消息窗口 + Token 预算）
  → Provider Registry
  → FakeProvider / OpenAI-compatible Provider
  → StreamEvent
  → SSE Response
  → assistant 最终状态写入 MySQL
```

## 本地运行

需要：

- Go 1.24 或兼容版本；
- Docker Desktop 和 Docker Compose。

启动 MySQL 和 Redis：

```powershell
docker compose up -d
docker compose ps
```

设置本机 Go 服务使用的环境变量：

```powershell
$env:APP_NAME = "ai_go"
$env:HTTP_PORT = "8080"
$env:MYSQL_HOST = "127.0.0.1"
$env:MYSQL_PORT = "3306"
$env:MYSQL_DATABASE = "ai_go"
$env:MYSQL_USER = "ai_go"
$env:MYSQL_PASSWORD = "ai_go_dev_password"
$env:REDIS_HOST = "127.0.0.1"
$env:REDIS_PORT = "6379"
$env:REDIS_PASSWORD = "ai_go_redis_dev_password"
$env:CONTEXT_MAX_HISTORY_MESSAGES = "20"
$env:CONTEXT_MAX_INPUT_TOKENS = "4096"
$env:LLM_PROVIDER = "fake"
go run .\cmd\api
```

应用启动时会检查 MySQL、自动创建当前版本所需表，并修复上次异常退出遗留的 pending 消息。Redis 不可用时服务仍可启动并从 MySQL 读取历史。默认使用 FakeProvider，不会产生模型 API 费用。

当前 Token 数量使用确定性的估算器：CJK 字符按一个 Token 估算，其他 UTF-8 内容按约四字节一个 Token 估算。它用于控制输入上限，不冒充模型的精确 tokenizer。

## API 示例

创建会话：

```powershell
$session = Invoke-RestMethod `
  -Method Post `
  -Uri "http://127.0.0.1:8080/api/v1/sessions" `
  -ContentType "application/json" `
  -Body '{"title":"Go learning"}'
```

流式聊天：

```powershell
$body = @{ question = "Explain Go context briefly." } | ConvertTo-Json -Compress
$body | curl.exe -N `
  -H "Content-Type: application/json" `
  --data-binary '@-' `
  "http://127.0.0.1:8080/api/v1/sessions/$($session.id)/stream"
```

查询会话与消息：

```powershell
Invoke-RestMethod "http://127.0.0.1:8080/api/v1/sessions"
Invoke-RestMethod "http://127.0.0.1:8080/api/v1/sessions/$($session.id)/messages"
```

正式接口：

```text
GET  /api/v1/sessions
POST /api/v1/sessions
GET  /api/v1/sessions/:id/messages
POST /api/v1/sessions/:id/stream
```

旧的 `/api/v1/chat/stream` 临时接口已移除。

Windows PowerShell 直接把中文字符串管道传给原生 `curl.exe` 时可能发生代码页转换。发送中文时建议使用 UTF-8 字节请求或无 BOM 的 UTF-8 JSON 文件。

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

日常开发建议使用 `LLM_PROVIDER=fake`。完整配置参见 [`.env.example`](./.env.example)。

## 测试

不连接外部服务的测试：

```powershell
go test -count=1 ./...
go vet ./...
go build ./...
```

Docker MySQL 集成测试：

```powershell
$env:MYSQL_INTEGRATION_TEST = "1"
$env:MYSQL_PASSWORD = "ai_go_dev_password"
go test -count=1 -run TestRepositoryAgainstMySQL -v ./internal/store/mysqlstore
```

Docker Redis 集成测试：

```powershell
$env:REDIS_INTEGRATION_TEST = "1"
$env:REDIS_PASSWORD = "ai_go_redis_dev_password"
go test -count=1 -run TestContextStoreAgainstRedis -v ./internal/store/redisstore
```

## Docker 数据

停止 MySQL 和 Redis 但保留数据：

```powershell
docker compose down
```

删除容器和 MySQL/Redis volume、彻底清空本项目数据：

```powershell
docker compose down -v
```

## 后续计划

- TXT、Markdown 文档读取、清洗和 Chunking；
- Embedding、Top-K 检索与 RAG 来源返回；
- 异常处理、交付文档和完整端到端测试；
- 主体完成后增加 Ollama 本地模型配置。
