# 从 v0.2.2 迁移到 v0.3.0

模块路径和最低 Go 版本保持不变。v0.3.0 面向投产前的调用方，直接替换原有构造和行访问接口。已有逐行识别程序可以只迁移根包，按需求引入新的子包。

## 编译期改动

| v0.2.x | v0.3.0 |
|---|---|
| `parser.New(text, limits)`、`parser.NewWithContext(ctx, text, limits)` | `parser.New(ctx, text, limits)` |
| `parser.Read(r, limits)`、`parser.ReadWithContext(ctx, r, limits)` | `parser.Read(ctx, r, limits)` |
| `*parser.Content`、`cursor.Content()` 返回指针 | `parser.Content` 值，可安全传参和保存。按值替换局部变量不会改变既有游标、行、视图或节点 |
| 用 `c == nil` 判断构造失败 | 必须检查 `err != nil`。失败返回零值，空文本也合法。业务上的缺失状态另用 `bool` 等表达 |
| `line.Number`、`line.Text`、`line.Raw` | `line.Number()`、`line.Text()`、`line.Raw()` |
| `line.StartByte`、`line.EndByte` | `line.Span().StartByte()`、`line.Span().EndByte()` |
| 手工填充 `parser.Line{...}` 或直接序列化字段 | 从 `Content.Line`、`All` 或游标取得行。对外传输时显式构造自己的数据结构，选择允许披露的字段 |
| `c.Span(first,last)` | 仍返回 `(string,bool)`，按一基行号闭区间。新增 `c.Bytes(start,end)` 按原文字节半开区间返回 `(parser.Span,bool)` |

没有上游上下文的程序可在调用链入口建立 `context.Background()`。不要传 `nil`，也无需把上下文保存进解析对象。

## 运行时差异

- `Content` 相等代表同一来源。两次独立构造即使字节完全一样，行和片段也属于不同来源。比较输出时选择实际需要的编号、区间、字节或摘要。
- `Line` 字段已封装。默认打印原文、行、片段和解析对象不会直接展示设备文本。需要输出时明确取值并在调用方脱敏。Reader 原始错误仍可通过 `errors.Is`、`errors.AsType` 检查，默认错误消息隐藏底层消息。
- 检查点仍然只记录同一游标内的位置。保存检查点本身不会保留整份原文。零值游标的 `Content()` 返回空值。
- 默认输入上限、混合行尾、无效 UTF-8、空行、EOF、重复读取、逐行标记、区间原子校验和 Reader 所有权保持原契约。`Read` 的分块大小可变化，调用方不能依赖固定的 `Read` 调用次数。
- 新增视图按可见字节定位。`Fragment.StartByte()` 不能直接索引清洗前的字符串。用 `Spans()` 逐段取原文字节。仅在整行都已识别时更新 `Cursor`。一行内有多条语句时改用 `Coverage`。

## 迁移核对

1. 替换构造器并传递上下文，迁移 `Content`、`Line` 字段和所有零值检查。
2. 用 [Go 示例](../example_test.go)核对逐行扫描和源字节重组。把旧测试中对不同来源的 `Line` 直接比较改为检查内容及坐标。
3. 逐步接入 [CLI 示例](../workflow_test.go)。分别检查清洗与解析的诊断，合规要求完整时为每个阶段启用严格模式。遇到资源限制应停止本次业务处理。
4. 在调用方执行 `go test -race ./...` 并复查日志序列化路径。已有 `netops/parse` 项目不会自动切换到本模块。

## Perl Content 功能映射

参考实现是 `Firewall::Config::Content::{Role,Static}`。本库保留其读取、标记、
回退和多轮扫描能力，接口按 Go 的所有权模型组织。

| Perl 功能 | Go 用法 |
|---|---|
| `config` / `confContent` | `Content.Lines()` / `Content.Text()`，保留原始换行 |
| `cursor` / `nextLine` / `prevLine` | `Position()` / `Next()` / `Prev()` |
| `goToHead` | `Rewind()` |
| `nextUnParsedLine` | `NextUnparsed()`，解析成功后调用 `SetParsed` |
| `backtrack` | `Prev()`；需要撤销标记时另调 `SetParsed(number, false)` |
| `ignore` | 保持未解析并继续扫描；后续 `Rewind()` 可再次读取 |
| `lineParsedFlags` / 标记查询与设置 | `IsParsed` / `SetParsed` |
| `getUnParsedLines` | `UnparsedText()` 或 `UnparsedLines()` |
| `confSign` | 原始字节的 `Digest()`，采用 SHA-256 |
| `fwId` / `fwName` / `fwType` / `timestamp` | 调用方自己的业务元数据 |

Perl 的读取即标记、隐式空行消费、UTF-8 解码和 MD5 签名格式不作为兼容接口。
本模块没有厂商解析器、业务结果事务或 Firemon 依赖，也不会修改其他模块。
