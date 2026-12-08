# API 参考：Orion NS-SK 知识库接口

## 适用范围

NS-SK 鉴权不局限于本文的两个知识库接口：**当前所有可用 API Key 访问的 `/api/v1` 接口，都可以用 NS-SK 访问**，权限等价于空间级 full-access API Key。本文的接口路径与请求示例仅针对 Orion 知识库列表和文件上传；鉴权、缓存和错误码说明对全部 NS-SK 接口通用。

平台级 `/system/admin/*` 和显式拒绝 API Key 的路由不会因 NS-SK 自动开放，除非 Orion 用户被映射为 `IsSystemAdmin`。

## 接口

### POST /api/v1/orion/knowledge-bases/:id/knowledge/file

用途：上传文件创建知识条目。该接口注册在全局 JWT/API Key 鉴权之前，由 `middleware.OrionSKAuth` 自行鉴权，并复用现有知识上传 handler 和 KB 权限守卫。

经 Orion 网关转发时：

- 对外路径：`http://192.168.2.23:9298/lolr-knowledge/api/v1/orion/knowledge-bases/:id/knowledge/file`
- 网关会剥离 `/lolr-knowledge` 前缀，再转发到 WeKnora 的 `/api/v1/orion/...`。

如果直接访问 WeKnora 服务，则不要带 `/lolr-knowledge` 前缀。

### GET /api/v1/orion/knowledge-bases

用途：获取当前用户可访问的知识库列表，返回 `id`、`name`、`description` 等信息。该接口复用现有 `GET /api/v1/knowledge-bases` 的 handler 和过滤逻辑：管理员看到当前工作空间全部知识库，非管理员看到自己创建或被显式授权的知识库。

经 Orion 网关转发时：

- 对外路径：`http://192.168.2.23:9298/lolr-knowledge/api/v1/orion/knowledge-bases`
- 网关会剥离 `/lolr-knowledge` 前缀，再转发到 WeKnora 的 `/api/v1/orion/...`。

查询参数（均可选，与现有列表接口一致）：

| 参数 | 类型 | 说明 |
| --- | --- | --- |
| `agent_id` | string | 传入共享智能体 ID 时，返回该智能体配置的知识库范围 |
| `creator` | string | `mine` / `others`，按创建者过滤 |
| `permission` | string | `all` / `editor`；不传或 `all` 返回全部可见 KB，`editor` 只返回当前用户有文档上传权限的 KB（`my_permission` 为 `owner` / `admin` / `editor`） |

响应：

```json
{
  "success": true,
  "data": [
    {
      "id": "3e64474f-94ae-437f-bbf8-3f3514d61b06",
      "name": "产品文档",
      "description": "产品说明与操作手册",
      "type": "document",
      "tenant_id": 42,
      "my_permission": "owner",
      "knowledge_count": 12
    }
  ]
}
```

字段与现有列表接口一致，除上面示例字段外还包含 `creator_id`、`creator_name`、`visibility`、`is_pinned`、`created_at`、`updated_at`、分块/处理计数、向量存储展示字段等。权限：Viewer+。

```bash
NS_SK='sk-你的NS-SK'

curl 'http://192.168.2.23:9298/lolr-knowledge/api/v1/orion/knowledge-bases' \
  -H "NS-SK: ${NS_SK}"

# 只取可上传文档的知识库
curl 'http://192.168.2.23:9298/lolr-knowledge/api/v1/orion/knowledge-bases?permission=editor' \
  -H "NS-SK: ${NS_SK}"
```

以下鉴权、缓存和错误码说明同时适用于上面两个接口；路径参数、请求体、上传 curl 示例仅针对上传接口。

## 鉴权方式

任选一种凭据携带方式，优先级如下：

| 请求头 | 说明 |
| --- | --- |
| `NS-SK` | 推荐，Orion License SK |
| `NS-APIKEY` | 旧头名，兼容保留 |
| `X-Orion-Api-Key` | Orion 旧头名，兼容保留 |
| `Authorization: Bearer <NS-SK>` | 仅当 Bearer 值符合 SK 格式时接受；WeKnora JWT/端点 token 不会被转发到 Orion |

显式携带上表任一 Orion 头时，NS-SK 身份优先于 WeKnora JWT；没有显式头时 JWT 优先，JWT 校验失败且 Bearer 值符合 `sk-...` 形状时按 NS-SK 处理。

服务端解析流程：

1. 从请求头提取 NS-SK。
2. 用 NS-SK 的 SHA-256 摘要查共享缓存。
3. 命中缓存：直接取缓存中的 userID，再重新读取本地用户；本地用户不存在则删除缓存条目并重新解析。
4. 未命中：调用 Orion `/orion/v1/iam/me` 校验身份、创建或同步本地用户和租户，并把 userID 写入缓存。
5. 校验用户状态、租户状态、租户成员角色；通用 `/api/v1` 接口按空间 full-access API Key 等价权限继续处理，本文两个 Orion 专用接口沿用其原有 KB 权限守卫。
6. SK 校验失败直接返回 401，不回落到 `X-API-Key`。

缓存是进程内缓存，当前 TTL 为 **30 分钟**，容量上限 2048；多副本各自独立。缓存键只保存 SK 摘要，不保存 SK 明文。本地用户不存在时缓存条目会被删除并重新解析。

## 上传接口路径参数

| 参数 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `id` | string | 是 | 目标知识库 ID |

## 上传接口请求体

`Content-Type: multipart/form-data`

| 字段 | 类型 | 必填 | 说明 |
| --- | --- | --- | --- |
| `file` | file | 是 | 上传文件 |
| `fileName` | string | 否 | 自定义文件名或相对目录路径，如 `docs/spec/design.md`；目录部分用于归类 |
| `metadata` | JSON 字符串 | 否 | 自定义元数据 |
| `enable_multimodel` | bool | 否 | 多模态处理开关 |
| `tag_ids` | string | 否 | 逗号分隔标签 ID |
| `channel` | string | 否 | 摄取渠道 |
| `process_config` | JSON 字符串 | 否 | 解析配置覆盖，字段与现有上传接口一致；其中 `auto_parse=false` 可跳过自动解析 |

文件大小上限由部署期环境变量 `MAX_FILE_SIZE_MB` 控制，默认 100 MB。`process_config.auto_parse` 默认为 `true`，上传成功后文档解析异步执行；只有显式传 `{"auto_parse":false}` 时，接口只保存文件和知识条目，返回 `parse_status=unparsed`（未解析），不入队解析任务，之后可通过重解析接口补做。

```bash
curl -X POST "$BASE/api/v1/orion/knowledge-bases/$KB_ID/knowledge/file" \
  -H "NS-SK: ${NS_SK}" \
  -F 'file=@./manual.pdf' \
  -F 'process_config={"auto_parse":false}'
```

## 上传接口权限

沿用现有上传接口的权限矩阵：

- KB 创建者，或 Admin+；
- 对目标 KB 有 write 权限；
- 非成员、工作空间停用、Orion 账号停用均会被拒绝。

该接口不使用 API Key 能力策略；即使请求中携带 `X-API-Key`，也不会参与鉴权。

## 上传接口响应

成功：

```json
{
  "success": true,
  "data": {
    "id": "knowledge-id",
    "title": "HH_merged.pdf"
  }
}
```

重复文件返回 409，并在 `data` 中给出已存在的 Knowledge 条目。

## 错误码

| 状态码 | 说明 |
| --- | --- |
| 400 | 缺少 `file`、文件过大、表单字段格式错误 |
| 401 | 缺少 NS-SK、SK 无效、Orion 账号不可用 |
| 403 | 工作空间不可用、非成员、对 KB 无写权限 |
| 409 | 重复文件 |
| 503 | Orion 身份服务不可用 |
| 500 | 服务端内部错误 |

认证失败时会返回 `WWW-Authenticate: Bearer realm="weknora-orion"`。

## 上传 curl 示例

通过 Orion 网关上传：

```bash
NS_SK='sk-你的NS-SK'

curl -X POST \
  'http://192.168.2.23:9298/lolr-knowledge/api/v1/orion/knowledge-bases/3e64474f-94ae-437f-bbf8-3f3514d61b06/knowledge/file' \
  -H "NS-SK: ${NS_SK}" \
  -F 'file=@/home/cube/HH_merged.pdf;type=application/pdf' \
  -F 'fileName=HH_merged.pdf'
```

使用 Bearer 形式：

```bash
curl -X POST \
  'http://192.168.2.23:9298/lolr-knowledge/api/v1/orion/knowledge-bases/3e64474f-94ae-437f-bbf8-3f3514d61b06/knowledge/file' \
  -H "Authorization: Bearer ${NS_SK}" \
  -F 'file=@/home/cube/HH_merged.pdf;type=application/pdf'
```

上传到知识库中的指定目录：

```bash
curl -X POST \
  'http://192.168.2.23:9298/lolr-knowledge/api/v1/orion/knowledge-bases/3e64474f-94ae-437f-bbf8-3f3514d61b06/knowledge/file' \
  -H "NS-SK: ${NS_SK}" \
  -F 'file=@/home/cube/HH_merged.pdf;type=application/pdf' \
  -F 'fileName=docs/reports/HH_merged.pdf'
```

## 实现位置

- Orion 专用路由：`internal/router/routes_orion_upload.go`
- 全局 NS-SK 认证通道：`internal/middleware/auth.go`、`internal/router/router.go`
- NS-SK 鉴权与共享身份解析：`internal/middleware/orion_identity.go`
- 用户/租户自动同步：`internal/application/service/user_orion.go`
- 公共 TTL 缓存：`internal/cache/ttl.go`
- 上传 handler：`internal/handler/knowledge.go`
- 知识库列表 handler：`internal/handler/knowledgebase.go`
