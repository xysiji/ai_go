# ai_go

一个用于学习和实践 Go 大模型应用后端核心链路的项目。

当前版本已经完成大模型应用后端主链路，并在阶段 7 基线上接入真实语义 Embedding：后端通过统一 Provider 接口接入 FakeProvider 或 DeepSeek，使用 SSE 增量返回回答；MySQL 保存完整聊天历史与文档元数据，Redis 分别保存有界会话上下文和文档向量；Ollama 在本机运行 `qwen3-embedding:0.6b`，为 RAG 提供 1024 维语义向量。用户通过 `use_rag` 明确选择普通对话或知识库检索增强回答。

## 技术栈

- Go、Gin、GORM；
- MySQL 8.4；
- Redis 8.4 Vector Set；
- Docker Compose；
- SSE；
- DeepSeek OpenAI-compatible API；
- Ollama + qwen3-embedding:0.6b；
- 自研 Provider、上下文裁剪、文档 Chunking、Embedder、Retriever 和 RAG Prompt Builder。

## 当前已实现

- Gin HTTP 服务、健康检查和优雅退出；
- 环境变量配置、必填项校验和结构化日志；
- 统一 Provider、Stream 和 StreamEvent 契约；
- Provider Registry/Factory；
- FakeProvider 本地无成本调试；
- DeepSeek OpenAI-compatible Chat Completions 接入；
- SSE `meta → delta → done/error` 流式响应；
- API 多阶段 Docker 镜像，以及开发/生产两套完整 Compose；
- 版本化 MySQL SQL migration、旧库安全基线和独立回滚命令；
- `/healthz` 存活检查、`/readyz` 依赖就绪检查和 OpenAPI 3.1 契约；
- Session 与完整消息历史持久化；
- assistant `pending/completed/failed/cancelled` 状态流转；
- 同一 Session 的进程内并发生成限制；
- 服务重启后的会话恢复和遗留 pending 消息修复；
- completed 完整轮次过滤、消息窗口和 Token 预算裁剪；
- Redis Cache-Aside、TTL 和 `context_version` 一致性校验；
- Redis 故障时自动回退 MySQL；
- 可注册的文档 Extractor Registry，当前支持 `.txt` 和 `.md`；
- 固定根目录、大小限制、目录穿越与 UTF-8 校验；
- CRLF/BOM/控制字符与连续空行规范化；
- Markdown 标题层级、段落、句子和代码块边界识别；
- rune 安全硬切、Overlap、短尾处理和稳定 Chunk ID；
- 统一 Embedder Factory，可配置 128 维确定性 FakeEmbedder 或 OllamaEmbedder；
- Ollama 原生 `/api/embed` 批量调用、超时取消、响应数量/维度校验和 1024 维真实语义向量；
- Redis 8 原生 Vector Set、HNSW、余弦相似度和 FP32 无量化存储；
- 向量索引配置指纹与 Manifest，隔离不同模型、维度和 Chunk 版本；
- 文档 `processing/ready/failed` 状态、批量向量化和失败清理；
- 本地文件去重保存、重复上传幂等、文档新增/列表/删除接口；
- Query Embedding、Top-K、余弦阈值、去重和相邻 Chunk 扩展；
- 严格知识库与混合回答两种 Prompt 策略，默认使用混合模式；
- RAG 系统指令、资料和问题统一组装，Provider 不感知检索业务；
- RAG 总输入 Token 预算，优先裁剪相邻/低优先级来源和旧历史；
- SSE `sources` 事件、后端来源编号和合法引用 ID 校验；
- 模型 Prompt 与会话记忆隔离，历史中不保存整段检索资料；
- 冻结黄金文档、边界测试和三类 RAG 评测样本；
- 模型成功结束但正文为空时按失败处理，禁止伪成功；
- 每个请求返回 `X-Request-ID`，日志记录请求、会话、Provider、模型、首片段耗时、总耗时、检索耗时和错误层；
- 单元测试、Docker MySQL/Redis 集成测试，以及真实入库到检索的组合集成测试；
- GitHub Actions 格式、模块、竞态、静态检查、构建和真实依赖集成流水线；
- FakeProvider 自动演示普通多轮、RAG、缓存重建和断连取消。

## 调用链

```text
Session API
  → Gin Session Handler
  → Conversation Service
  → Redis Context Cache
      ├─ 版本命中 → 使用有界上下文
      └─ 未命中/故障/版本过期 → MySQL 重建
  → Context Builder（消息窗口 + Token 预算）
  → use_rag=false：直接使用普通消息
  → use_rag=true：
      Query Embedder → Redis Top-K → 阈值/去重/相邻 Chunk
      → Prompt Builder → system + 有界历史 + grounded user message
  → Provider Registry
  → FakeProvider / OpenAI-compatible Provider
  → StreamEvent
  → SSE Response
  → assistant 最终状态写入 MySQL
```

文档入库链路：

```text
Document Upload API
  → 本地内容哈希存储
  → Safe File Loader
  → Extractor Registry
      ├─ .txt → Text Extractor
      ├─ .md  → Markdown Extractor
      └─ 后续可注册 DOCX/PDF Adapter
  → UTF-8 与结构规范化
  → Semantic Chunker
  → Document + []Chunk
  → Embedder Factory
      ├─ FakeEmbedder（零成本确定性测试）
      └─ OllamaEmbedder（本地真实语义向量）
  → Redis 8 Vector Set
  → MySQL document=ready
```

## 本地运行

需要：

- Go 1.24 或兼容版本；
- Docker Desktop 和 Docker Compose。

使用 FakeProvider/FakeEmbedder 一条命令启动 API、MySQL 和 Redis：

```powershell
docker compose up -d --build
docker compose ps
Invoke-RestMethod http://127.0.0.1:8080/readyz
```

开发 Compose 使用明确的本地默认密码，不能作为生产配置。API 契约可从 `http://127.0.0.1:8080/openapi.yaml` 获取。

如果需要在宿主机直接运行 Go 服务，只启动依赖：

```powershell
docker compose up -d mysql redis
```

设置本机 Go 服务使用的环境变量：

```powershell
$env:APP_NAME = "ai_go"
$env:HTTP_PORT = "8080"
$env:AUTH_JWT_SECRET = "replace-with-at-least-32-random-bytes"
$env:AUTH_JWT_ISSUER = "ai_go"
$env:AUTH_TOKEN_TTL = "24h"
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
$env:DOCUMENT_ROOT = "uploads"
$env:DOCUMENT_MAX_FILE_BYTES = "5242880"
$env:DOCUMENT_CHUNK_SIZE = "800"
$env:DOCUMENT_CHUNK_OVERLAP = "120"
$env:DOCUMENT_MIN_CHUNK_SIZE = "120"
$env:DOCUMENT_CHUNK_VERSION = "v1"
$env:EMBEDDING_PROVIDER = "fake"
$env:EMBEDDING_DIMENSION = "128"
$env:EMBEDDING_BATCH_SIZE = "32"
$env:EMBEDDING_TIMEOUT = "30s"
$env:VECTOR_NAMESPACE = "rag"
$env:VECTOR_INDEX_VERSION = "v1"
$env:VECTOR_OPERATION_TIMEOUT = "10s"
$env:VECTOR_EXACT_SEARCH = "true"
$env:RAG_ANSWER_MODE = "mixed"
$env:RAG_CANDIDATE_K = "8"
$env:RAG_TOP_K = "4"
$env:RAG_MIN_SIMILARITY = "0.20"
$env:RAG_NEIGHBOR_WINDOW = "1"
$env:RAG_MAX_SOURCES = "8"
$env:LLM_PROVIDER = "fake"
go run .\cmd\api
```

应用启动时先应用嵌入二进制的版本化 SQL migration，再检查 MySQL 并修复上次异常退出遗留的 pending 消息。Redis 不可用时服务仍可启动并从 MySQL 读取历史，但 `/readyz` 会保持 `503`，因为完整的 RAG 能力尚未就绪。默认使用 FakeProvider，不会产生模型 API 费用。

### 使用 D 盘 Ollama 语义向量

当前开发机采用 `D:\Ollama` 作为程序目录、`D:\ollama_models` 作为模型目录。首次安装可参考 [Ollama Windows 文档](https://docs.ollama.com/windows)；本项目选用的模型是 [qwen3-embedding:0.6b](https://ollama.com/library/qwen3-embedding:0.6b)，大小约 639 MB，默认输出 1024 维向量。启动并检查本地服务：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\start-ollama.ps1
```

切换到真实语义 Embedding：

```powershell
$env:EMBEDDING_PROVIDER = "ollama"
$env:EMBEDDING_BASE_URL = "http://127.0.0.1:11434"
$env:EMBEDDING_MODEL = "qwen3-embedding:0.6b"
$env:EMBEDDING_DIMENSION = "1024"
$env:EMBEDDING_BATCH_SIZE = "32"
$env:EMBEDDING_TIMEOUT = "30s"
$env:RAG_MIN_SIMILARITY = "0.50"
go run .\cmd\api
```

Ollama 只在本机执行向量推理，不会消耗 DeepSeek 额度。切换 Embedding 模型或维度后，索引指纹会自动隔离新旧向量，但已有文档不会在服务启动时自动重建；需要重新上传文档，使其以当前配置重新向量化。日常单元测试仍使用 FakeEmbedder。

当前 Token 数量使用确定性的估算器：CJK 字符按一个 Token 估算，其他 UTF-8 内容按约四字节一个 Token 估算。它用于控制输入上限，不冒充模型的精确 tokenizer。

## 健康检查与可观测性

`GET /healthz` 只检查进程存活。`GET /readyz` 分别检查 MySQL、Redis 和当前配置的向量索引 Manifest/维度：全部正常时返回 `200 ready`，任一依赖异常时返回 `503 not_ready`。MySQL 是事实源，应用启动时连接失败会直接退出；Redis 不可用时普通聊天仍可从 MySQL 重建上下文，RAG 检索返回 `503 RAG_UNAVAILABLE`。

`GET /openapi.yaml` 返回 OpenAPI 3.1 契约，包含鉴权、会话、SSE、文档和运维接口。

所有响应都带有 `X-Request-ID`。客户端可以传入由字母、数字、`-`、`_`、`.` 组成且不超过 128 字符的请求 ID；非法或缺失时由服务端生成。结构化日志至少覆盖：

```text
request_id、session_id、provider、model
first_delta_ms、duration_ms、RAG retrieval duration
error_layer（model/mysql/redis/rag/sse/application）
```

日志不记录 API Key、数据库密码、完整私有文档或无限制的完整 Prompt。

主要错误行为：

| 场景 | 行为 |
| --- | --- |
| MySQL 启动不可用 | 服务启动失败 |
| Redis Context 不可用 | 记录 `redis` 层告警，回退 MySQL |
| Redis 向量检索不可用 | 请求返回 `503 RAG_UNAVAILABLE` |
| 模型非 2xx、流中断、空正文 | assistant 标记为 `failed`，SSE 返回通用 `STREAM_ERROR` |
| 客户端断开或取消 | assistant 标记为 `cancelled`，使用脱离请求的短超时 Context 完成落库 |
| 文件非法、空文件、非 UTF-8 | 返回稳定的 4xx 错误，不进入索引 |
| 文档索引失败 | 清理不完整向量并记录 `failed` 文档状态 |
| 没有检索结果 | 返回空 `retrieved_sources`，Prompt 只说明当前未检索到足够依据 |

## 文档向量入库

`POST /api/v1/documents` 是当前统一入库入口。文件按内容哈希保存到 `DOCUMENT_ROOT`，然后经过 `document.Processor`、当前配置的 Embedder 和 Redis Vector Set；MySQL 记录文档元数据与状态。重复上传完全相同且配置兼容的文档时直接返回已有 `ready` 记录；Embedding 模型或维度变化时则重新向量化。入库失败会清理不完整向量并将文档标为 `failed`。

FakeEmbedder 只用于无成本打通和测试链路，它是确定性的词法哈希向量，不等价于真实语义 Embedding。OllamaEmbedder 通过独立的 Embedding 模型处理文档和问题，不把聊天接口冒充向量接口。固定评测中，真实模型对 RabbitMQ 问题的目标 Chunk 相似度约为 0.80，对 Redis 恢复问题约为 0.63；“作者喜欢喝什么咖啡”在 0.50 阈值下不返回来源。这个结果是当前测试文档上的基线，不代表对任意知识库都适用。

当前边界：

- 只支持 UTF-8 `.txt`、`.md`；
- 默认最大文件大小为 5 MiB；
- Chunk Size、Overlap 和 Min Size 均按 rune 计算；
- 相同来源、规范化内容和参数产生相同 Document/Chunk ID；
- 相同内容位于不同来源路径时保留不同 Document ID；
- 单个代码块超过 Chunk Size 时允许 rune 安全硬切；
- DOCX、PDF 和 OCR 尚未实现。

冻结测试文档位于 [`internal/document/testdata`](./internal/document/testdata)，阶段 6 使用的固定问题位于 [`evals/rag_cases.json`](./evals/rag_cases.json)。本机 `docs/` 仍被忽略，不参与测试和提交。

## API 示例

创建会话：

```powershell
$credentials = @{ username = "alice"; password = "change-this-password" } | ConvertTo-Json -Compress
$auth = Invoke-RestMethod `
  -Method Post `
  -Uri "http://127.0.0.1:8080/api/v1/auth/register" `
  -ContentType "application/json" `
  -Body $credentials
$headers = @{ Authorization = "Bearer $($auth.access_token)" }

$session = Invoke-RestMethod `
  -Method Post `
  -Uri "http://127.0.0.1:8080/api/v1/sessions" `
  -Headers $headers `
  -ContentType "application/json" `
  -Body '{"title":"Go learning"}'
```

流式聊天：

```powershell
$body = @{ question = "Explain Go context briefly." } | ConvertTo-Json -Compress
$body | curl.exe -N `
  -H "Content-Type: application/json" `
  -H "Authorization: Bearer $($auth.access_token)" `
  --data-binary '@-' `
  "http://127.0.0.1:8080/api/v1/sessions/$($session.id)/stream"
```

知识库增强流式回答：

```powershell
$body = @{
  question = "为什么项目不使用 RabbitMQ？"
  use_rag = $true
} | ConvertTo-Json -Compress

$body | curl.exe -N `
  -H "Content-Type: application/json; charset=utf-8" `
  -H "Authorization: Bearer $($auth.access_token)" `
  --data-binary '@-' `
  "http://127.0.0.1:8080/api/v1/sessions/$($session.id)/stream"
```

RAG SSE 顺序为：

```text
meta → sources → delta... → done
```

`sources.retrieved_sources` 由后端根据真实检索结果生成；`done.cited_source_ids` 只保留模型答案中属于本次来源集合的合法 `[KB-n]`。合法 ID 校验不能自动证明引用内容一定支持对应结论，仍需固定评测和人工检查。

查询会话与消息：

```powershell
Invoke-RestMethod "http://127.0.0.1:8080/api/v1/sessions" -Headers $headers
Invoke-RestMethod "http://127.0.0.1:8080/api/v1/sessions/$($session.id)/messages" -Headers $headers
```

上传、查询和删除知识文档：

```powershell
$document = curl.exe -sS `
  -H "Authorization: Bearer $($auth.access_token)" `
  -F "file=@internal/document/testdata/standard_project.md;type=text/markdown" `
  "http://127.0.0.1:8080/api/v1/documents" | ConvertFrom-Json

Invoke-RestMethod "http://127.0.0.1:8080/api/v1/documents" -Headers $headers
Invoke-RestMethod -Method Delete "http://127.0.0.1:8080/api/v1/documents/$($document.id)" -Headers $headers
```

正式接口：

```text
POST /api/v1/auth/register
POST /api/v1/auth/login
GET  /api/v1/sessions
POST /api/v1/sessions
GET  /api/v1/sessions/:id/messages
POST /api/v1/sessions/:id/stream
GET  /api/v1/documents
POST /api/v1/documents
DELETE /api/v1/documents/:id
```

除 `/healthz`、注册和登录外，`/api/v1` 接口都必须携带 `Authorization: Bearer <access_token>`。用户名为 3–32 位小写字母、数字、点、下划线或连字符，密码为 10–72 字节。Session、Document 和 Redis 向量检索均按令牌中的用户 ID 隔离；访问其他用户的资源统一返回“未找到”。

从旧的单用户数据库升级时，临时同时设置 `AUTH_BOOTSTRAP_USERNAME` 和 `AUTH_BOOTSTRAP_PASSWORD`，启动迁移会把无所有者的 Session/Document 归给该用户。旧文档向量不包含用户元数据，因此迁移后文档标为 `failed`，登录该用户后重新上传即可重建隔离向量。如果发现无所有者记录但未配置 bootstrap 用户，服务会拒绝启动，避免把历史数据错误归属给新注册用户。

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

Windows 一键执行格式、模块、单元测试、静态检查和构建：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\verify.ps1
```

Linux/macOS：

```bash
bash ./scripts/verify.sh
```

CI 还会在 Linux 上执行 `go test -race`。单独运行固定 Fake RAG 基线：

```powershell
go test -count=1 -run TestFakeEmbeddingRetrievalBaseline -v ./evals
```

本地 Ollama 接口与真实语义检索评测：

```powershell
$env:OLLAMA_INTEGRATION_TEST = "1"
$env:OLLAMA_BASE_URL = "http://127.0.0.1:11434"
$env:OLLAMA_EMBEDDING_MODEL = "qwen3-embedding:0.6b"
$env:OLLAMA_EMBEDDING_DIMENSION = "1024"
go test -count=1 -run TestOllamaEmbedderAgainstLocalServer -v ./internal/embedding
go test -count=1 -run TestOllamaEmbeddingRetrievalBaseline -v ./evals
```

Docker MySQL 集成测试：

```powershell
$env:MYSQL_INTEGRATION_TEST = "1"
$env:MYSQL_PASSWORD = "ai_go_dev_password"
go test -count=1 -run TestVersionedMigrationsAgainstMySQL -v ./internal/database/mysqlmigration
go test -count=1 -run TestRepositoryAgainstMySQL -v ./internal/store/mysqlstore
go test -count=1 -run TestRepositoryAgainstMySQL -v ./internal/store/mysqldocument
```

Docker Redis 集成测试：

```powershell
$env:REDIS_INTEGRATION_TEST = "1"
$env:REDIS_PASSWORD = "ai_go_redis_dev_password"
go test -count=1 -run TestContextStoreAgainstRedis -v ./internal/store/redisstore
go test -count=1 -run TestStoreAgainstRedisVectorSet -v ./internal/store/redisvector
```

MySQL + Redis 文档入库和检索组合测试：

```powershell
$env:E2E_INTEGRATION_TEST = "1"
go test -count=1 -run TestDocumentIngestionAndRetrievalAgainstDocker -v ./internal/knowledge
```

组合测试使用 FakeEmbedder，不会访问 DeepSeek。它真实验证标准文档上传、本地存储、MySQL 元数据、Redis 向量、RabbitMQ 问题召回、重复上传幂等和删除清理。

将同一组合测试切换为 Ollama 真实向量：

```powershell
$env:E2E_INTEGRATION_TEST = "1"
$env:E2E_EMBEDDING_PROVIDER = "ollama"
go test -count=1 -run TestDocumentIngestionAndRetrievalAgainstDocker -v ./internal/knowledge
```

## 数据库迁移

API 启动时自动执行向上迁移。也可以独立执行：

```powershell
go run .\cmd\migrate up
go run .\cmd\migrate version
```

回滚必须在停服、确认备份后显式执行，例如回滚一个版本：

```powershell
go run .\cmd\migrate down 1
```

容器内对应命令：

```powershell
docker compose run --rm --entrypoint /app/ai-go-migrate api version
docker compose run --rm --entrypoint /app/ai-go-migrate api down 1
```

迁移器支持三种明确状态：全新空库从版本 1 开始；旧单用户完整 Schema 自动基线到版本 3，再增加用户隔离；已经由旧版 GORM 升级完成但没有迁移表的库基线到版本 6。不完整或混合 Schema 会拒绝启动，避免猜测式 DDL。生产回滚前必须先备份 MySQL；涉及所有权列的回滚会暂时使新版本 API 无法启动。

## 生产部署

复制生产环境变量模板并替换所有密码和密钥：

```powershell
Copy-Item .env.production.example .env.production
docker compose --env-file .env.production -f compose.prod.yaml config -q
docker compose --env-file .env.production -f compose.prod.yaml up -d --build
```

生产 Compose 不暴露 MySQL/Redis 端口，API 默认只绑定 `127.0.0.1`，适合由 Nginx 或其他 TLS 反向代理接入。示例 [`deploy/nginx.conf`](./deploy/nginx.conf) 已关闭代理缓冲并提高读写超时，避免 SSE 被攒包或提前断开。正式环境还应使用平台 Secret 管理，而不是把 `.env.production` 分发到不受控主机。

## 自动演示

确保本机 Docker Desktop 已启动后执行：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1
```

脚本会启动并等待 MySQL/Redis，构建一个临时 API 可执行文件，并强制使用 FakeProvider/FakeEmbedder。演示依次覆盖健康检查、普通多轮 SSE、文档上传、RAG 命中、无依据空来源、清空 Redis 后从 MySQL 重建，以及客户端断连后 `cancelled` 状态落库。临时文档、向量、可执行文件和 API 进程会自动清理；演示 Session 保留，便于通过消息查询接口检查结果。整个过程不调用付费模型接口，也不需要手改数据库。

如果已经手动启动了服务，可显式复用：

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File .\scripts\demo.ps1 -UseExistingService
```

复用模式无法替脚本确认现有进程使用的 Provider；如需保证零费用，应优先使用默认模式。

## 设计取舍与已知限制

- FakeEmbedder 是测试用词法基线，部署 RAG 时应使用 OllamaEmbedder；不同模型、维度和 Chunk 版本使用隔离的索引指纹；
- FakeProvider 只验证流式协议和状态机，不代表回答质量；
- `[KB-n]` 合法性校验只能阻止不存在的来源 ID，不能证明资料语义上支持对应结论；
- 同一 Session 的并发限制当前是进程内锁，多副本部署需要重新设计分布式互斥；
- 当前鉴权使用 HS256 access token，尚未实现 refresh token、主动吊销、邮箱验证、找回密码和管理员角色；
- 前端、DOCX/PDF/OCR 和网络搜索尚未实现；
- Ollama 当前只承担 Embedding 推理；聊天生成仍使用 FakeProvider 或 DeepSeek，尚未实现 OllamaChatProvider。

## Docker 数据

停止完整开发栈但保留数据：

```powershell
docker compose down
```

删除容器和 MySQL/Redis volume、彻底清空本项目数据：

```powershell
docker compose down -v
```

## 后续计划

- 评估 Top-K、阈值、Chunk 参数和引用支持性，不默认加入查询改写或重排；
- 主链路完成后按 Extractor 接口增加 DOCX，再评估文本型 PDF；
- 根据需要增加 OllamaChatProvider，使聊天生成也可以完全本地运行。
