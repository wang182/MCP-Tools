# MCP-Tools

统一的 MCP 入口。现在只有衣服尺码推荐，后面的工具注册进同一个进程。

服务不保存身体档案。调用方每次把性别、身高、体重和已有围度传进来，缺的围度按身高体重估算，并在结果里标 `estimated`。

## 工具

| 工具 | 作用 |
|---|---|
| `parse_size_chart` | 尺码表文本 → 结构化 JSON（竖线/制表符/多空格，中文表头自动归一化） |
| `recommend_size` | 放量匹配。必填 `gender`、`height_cm`、`weight_kg`，以及 `chart_json` 或 `chart_text`、`category` |

可选身体字段：`chest_cm`、`waist_cm`、`hip_cm`、`shoulder_cm`、`thigh_cm`、`leg_length_cm`、`fit_preference`（`slim` / `regular` / `loose`）。

`leg_length_cm` 按内长口径量：裆底到脚踝。若量成腰线到脚踝，数值偏大时比较内长会自动扣掉一段直裆。

## 运行

```bash
go build -o mcp-tools ./cmd/mcp
```

本机 stdio（默认）：

```json
{
  "mcpServers": {
    "mcp-tools": {
      "command": "/path/to/mcp-tools"
    }
  }
}
```

云端 Streamable HTTP，路径 `/mcp`：

```bash
MCP_AUTH_TOKEN=your-token ./mcp-tools http :8080
```

没设置 `MCP_AUTH_TOKEN` 时不校验令牌，只适合本机。客户端连接 `http://host:8080/mcp`，请求头带 `Authorization: Bearer your-token`。

## 推荐逻辑

合身是确定性计算：放量 = 成衣尺寸 − 身体尺寸。大模型只负责识图和把结构化结果讲成人话。

- 上衣看胸围放量、肩宽余量、衣长落点。肩宽比净肩宽大 4cm 以上视为落肩。
- 裤装看腰围、臀围、大腿围、直裆和内长。大腿围放量低于安全线且非弹力面料会给出卡裆原因。
- 女装放量更窄。`fabric=stretch` 时放量下限放宽。
- 没有成衣尺寸、只有建议身高体重的表会直接报错。
- 胸宽、平铺胸围，或整列胸围都小于 70cm，按半围 ×2。横裆、袖口会忽略。建议体重认「斤 / kg / 公斤」；没写单位时只有 ≥100 才按斤换算。

## 再加工具

在 `internal/<name>` 里实现 `Register(s *server.MCPServer)`，然后在 `cmd/mcp/main.go` 的 `newServer` 里调用。stdio 和 HTTP 共用这一次注册。
