# AGENTS.md

`md-server` 是一个本机运行的 Markdown 文档服务，基于 `zvec-go` 提供全文（BM25 + jieba）与向量/混合搜索，并通过 **MCP** 与 **Web UI** 提供远程浏览、创建、编辑和检索能力。

## 架构总览

```text
               ┌──────────────────────────────┐
               │   HTTP Server (single bin)   │
               │  - /mcp      MCP Streamable  │
               │  - /api/*    REST API        │
               │  - /         Embedded Web UI │
               └──────────────┬───────────────┘
                              │ (或 --transport stdio)
                              ▼
                  ┌───────────────────────┐
                  │   internal/service    │  统一业务层（读写、编辑、检索）
                  └─────┬───────────┬─────┘
                        │           │
            同步落盘(真源)│           │异步防抖队列 / 查询
                        ▼           ▼
          ┌──────────────────┐   ┌──────────────────────────┐
          │ internal/storage │   │ internal/index (zvec-go) │
          │  磁盘 .md 目录    │   │  - FTS (BM25 + jieba)    │
          └──────────────────┘   │  - HNSW Vector + RRF     │
                                 └────────────┬─────────────┘
                                              │
                                              ▼
                                 ┌──────────────────────────┐
                                 │ internal/embedding       │
                                 │ OpenAI 兼容 /embeddings   │
                                 └──────────────────────────┘
```

## 目录结构

| 路径 | 职责 |
|---|---|
| `cmd/md-server/main.go` | 程序入口：配置解析、组件装配、HTTP（MCP + Web）或 Stdio MCP 启动与优雅关闭 |
| `internal/config` | `.env` 文件、环境变量与 CLI 参数配置（优先级：CLI 参数 > 系统环境变量 > 当前目录 `.env` > 默认值） |
| `internal/storage` | 磁盘 `.md` 文件 CRUD、目录遍历、路径穿越防护 |
| `internal/chunker` | Markdown 语义块解析与智能切块（标题回溯切分，表格/代码块/列表尽量保持完整，注入文档标题与章节前缀） |
| `internal/embedding` | OpenAI 兼容 `/embeddings` HTTP 客户端 |
| `internal/rerank` | OpenAI 兼容 `/reranks` HTTP 客户端（DashScope 文本排序模型），search 返回前对召回候选重排 |
| `internal/index` | 索引抽象接口、`zvec-go` 封装、链表式 chunk 增量 Diff、两级向量复用、并发全量同步与异步防抖 Worker |
| `internal/service` | 业务编排层（MCP 与 Web 共用） |
| `internal/mcpserver` | MCP Server（官方 `modelcontextprotocol/go-sdk`，支持 Streamable HTTP 与 Stdio） |
| `internal/web` | REST API 与静态前端服务（优先 serve 编译后的 `MD_WEB_DIR` 静态目录，缺失时回退内嵌 `embed.FS` 页面） |
| `web/` | React 19 + Vite + TypeScript 7 + Tailwind CSS v4 + coss ui + BlockNote 前端项目（编译输出到 `web/dist`） |

## 核心设计约束（修改代码时务必遵守）

1. **磁盘 `.md` 是唯一真源（Source of Truth）**
   - Zvec 索引只作为可重建的派生视图；写操作必须先成功落盘 `.md`，再异步更新索引。
   - 不允许只写 Zvec 不写磁盘文件。
2. **默认 `CGO_ENABLED=0`（purego 运行时 FFI）**
   - `zvec-go` v0.8.0 在 `CGO_ENABLED=0` 下通过 `purego` 动态加载 `libzvec_c_api.so`/`.dylib`，编译无需 C 编译器。
   - 运行真实 Zvec 引擎前需确保动态库已下载到 `./lib` 或通过 `ZVEC_LIBRARY_PATH` 指定。
3. **严格释放 Zvec 原生资源**
   - `zvec-go` 包装了 C++ 对象，不受 Go GC 管理。凡创建 `Doc`、`SearchQuery`、`MultiQuery`、`SubQuery`、`FTS`、`CollectionSchema`、`FieldSchema`、`IndexParams` 或收到查询返回的 `[]*zvec.Doc`，必须配对调用 `Destroy()` / `zvec.FreeDocs()`。
4. **单进程写入与并发控制**
   - Zvec 对 collection 目录持有进程级写锁；同一索引目录只能由单个 `md-server` 实例打开。
   - 进程内通过 `sync.RWMutex` 保护写操作与关闭生命周期。
5. **路径安全**
   - 所有来自 MCP 或 Web 的文档路径必须经 `storage.Store` 规范化并校验：强制相对路径、禁止 `..` 逃逸出 `DOCS_DIR`、限定 `.md` 扩展名。
6. **无 Embedding 时优雅降级**
   - 未配置 `EMBEDDING_API_KEY` 时，服务仍可正常启动、读写文件并执行全文检索（FTS）；向量与混合检索会明确提示或降级为全文检索。
7. **重排为可选增强，失败必须降级**
   - 未配置 `RERANK_API_KEY` 且未配置 `EMBEDDING_API_KEY` 时不启用重排，search 直接返回 zvec 召回结果。
   - 重排调用失败（超时、额度耗尽、模型名错误等）时**不得**让 search 失败：必须降级返回未经重排的原始召回结果，并在 `notice` 中说明原因。
   - `RERANK_MIN_SCORE` 阈值**仅在重排生效时**过滤。原始 score 是 RRF 融合分或 BM25 原始分，与重排的 0–1 相关性分量纲不同，不可混用阈值。
7. **业务逻辑收敛在 `internal/service`**
   - MCP tool 与 Web REST API 禁止直接操作 `storage` 或 `index`，统一调用 `service.Service`。

## 常用命令

```bash
# 下载当前平台的 zvec C-API 动态库到 ./lib
make fetch-lib

# 构建前端静态资源到 ./web/dist
make web-build

# 纯 Go 编译（无需 gcc）
make build

# 同时编译前端与后端
make build-all

# 编译最新版本并连同依赖（zvec 动态库、web/dist）安装到 /usr/local/md-server/
# 编译阶段以当前用户执行，仅在写入目标目录无权限时自动使用 sudo
make install

# 仅复制已编译产物到目标目录（不触发重新编译）
make install-only

# 运行单元测试（不依赖原生动态库）
make test

# 启动服务（HTTP: Web UI + /api + /mcp）
./bin/md-server --docs-dir ./data/docs --index-dir ./data/index --addr :8080

# 仅以 Stdio 模式作为本地 MCP Server 运行
./bin/md-server --transport stdio --docs-dir ./data/docs --index-dir ./data/index
```

## 环境变量（支持 `.env` 文件）

启动时会自动读取当前工作目录下的 `.env` 文件（不存在则跳过，也可通过 `--env-file <path>` 指定路径或 `--env-file=""` 禁用）。
配置优先级：`CLI 参数 > 系统环境变量 > .env 文件 > 默认值`。

| 变量 | 默认值 | 说明 |
|---|---|---|
| `MD_ADDR` | `:8080` | HTTP 监听地址（提供 Web UI、`/api/*`、`/mcp`） |
| `MD_TRANSPORT` | `http` | 运行模式：`http` 或 `stdio` |
| `MD_DOCS_DIR` | `./data/docs` | Markdown 文档根目录 |
| `MD_INDEX_DIR` | `./data/index` | Zvec 索引目录 |
| `MD_WEB_DIR` | `./web/dist` | 编译后的前端静态目录（存在 `index.html` 时优先 serve，否则回退内置页面） |
| `MD_AUTH_TOKEN` | _(空)_ | 可选 Bearer Token，配置后保护 `/api/*` 与 `/mcp` |
| `ZVEC_LIBRARY_PATH` | 自动探测 `./lib` | `libzvec_c_api.so`/`.dylib` 路径 |
| `EMBEDDING_BASE_URL` | `https://api.openai.com/v1` | OpenAI 兼容接口地址（如 Ollama 为 `http://localhost:11434/v1`） |
| `EMBEDDING_API_KEY` | _(空)_ | API Key（为空时禁用向量化，仅启用全文检索） |
| `EMBEDDING_MODEL` | `text-embedding-3-small` | Embedding 模型名 |
| `EMBEDDING_DIM` | `1536` | 向量维度（需与模型一致，变更维度需清空索引目录重建） |
| `RERANK_BASE_URL` | 回退到 `EMBEDDING_BASE_URL` | OpenAI 兼容重排接口地址（仅在显式设置 `RERANK_API_KEY` 时生效），请求 `POST {base}/reranks`。DashScope 的 embedding 前缀 `/compatible-mode/v1` 会自动改写为重排前缀 `/compatible-api/v1`，否则返回 404 |
| `RERANK_API_KEY` | _(空)_ | 重排 API Key；为空时回退复用 `EMBEDDING_API_KEY`，两者都为空则禁用重排 |
| `RERANK_MODEL` | `qwen3-rerank` | 重排模型名。OpenAI 兼容 `/reranks` 仅支持 `qwen3-rerank` 与 `qwen3.7-text-rerank`；`gte-rerank-v2` 不支持（会返回 `model_not_supported`） |
| `RERANK_TOP_K` | `30` | 送入重排模型的召回候选数（search 会按此值扩大召回池） |
| `RERANK_MIN_SCORE` | `0` | 相关性阈值（0–1）；重排后得分低于该值的 chunk 被丢弃，`0` 表示不过滤。仅在重排生效时生效 |
| `RERANK_TIMEOUT` | `15s` | 重排请求超时 |
| `MD_INDEX_DEBOUNCE` | `1s` | 写入后触发异步建索引的防抖时间 |
| `MD_SYNC_CONCURRENCY` | `4` | 启动与手动全量同步的并发 worker 数 |
| `MD_CHUNK_MAX_CHARS` | `1000` | 单个 chunk 的最大字符数（含标题/章节前缀） |
| `MD_CHUNK_OVERLAP_BLOCKS` | `1` | 无标题边界强制切分时向前重叠的短文本块数 |

## 测试约定

- 单元测试通过 `index.Engine` 接口注入内存替身，确保 `CGO_ENABLED=0 go test ./...` 在未安装动态库的 CI/开发机上也可独立运行。
- 需要真实 `libzvec_c_api` 的集成测试请加 `//go:build integration` 标签。
