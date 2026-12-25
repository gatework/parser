# parser

`github.com/gatework/parser` 是用于网络设备 CLI 配置和命令输出的 Go 库。原始采集记录只保存一份，配置树、字段、表格和诊断都能定位到它。模块只依赖标准库，要求 Go 1.26 或更高版本。

**v0.3.0 包含破坏性 API 变更**。从 v0.2.x 升级前请看[迁移指南](docs/migration-v0.3.md)和[变更记录](CHANGELOG.md)。

## 安装与试用

```sh
go get github.com/gatework/parser@v0.3.0
```

在本仓库执行 `go test ./...` 即可运行当前版本的全部示例。需要旧接口时可固定到 `@v0.2.2`。

下面的函数按设备语法构建配置树，再由业务代码决定哪些命令已识别。示例导入 `context`、`github.com/gatework/parser` 和 `github.com/gatework/parser/config`。

```go
func unknown(ctx context.Context, text string) ([]parser.Fragment, error) {
    c, err := parser.New(ctx, text, parser.Limits{})
    if err != nil {
        return nil, err
    }
    tree, _, err := config.Parse(ctx, c.View(), config.Grammar{
        Braces: true,
        Options: parser.Options{Strict: true},
    })
    if err != nil {
        return nil, err
    }
    var pending []parser.Fragment
    for n := range tree.Walk() {
        cmd := n.Statement()
        switch cmd.Header().Text() {
        case "a", "b":
            continue
        default:
            pending = append(pending, cmd.Fragment())
        }
    }
    return pending, nil
}
```

对 `a { b; c; }`，唯一待处理的语句为 `c;`，位于第 1 行的原文字节区间 `[7,9)`。跨多轮识别时用 `view.Coverage()` 记录已处理片段。见[可运行的多轮示例与跨包测试](workflow_test.go)。

## 按场景选择包

| 入口 | 用法 | 可执行示例 |
|---|---|---|
| `parser.New`、`parser.Read` | 原文、摘要、物理行、游标、字节区间 | [原文和游标](example_test.go) |
| `terminal.Clean` | 从采集记录得到可回溯的清洗视图 | [终端](terminal/clean_test.go) |
| `config.Parse` | 缩进、显式开闭、花括号、跨行和原样保留的块 | [配置](config/example_test.go) |
| `field.Split`、`field.Parse` | 带引号的参数、标签别名、重复字段、跨行记录 | [字段](field/example_test.go) |
| `table.Parse` | 表头定位、标尺、指定列起点、空白分列和分页组装 | [表格](table/parse_test.go) |

规则由调用方组合。匹配函数同步运行，应保持快速、确定，解析期间不要并发修改规则。设备语法、业务对象、权限含义和配置是否生效由调用方负责。本模块不连接设备，不依赖厂商 SDK、其他网络框架或防火墙模型。

## 原文、坐标和所有权

`New(ctx, text, limits)` 和 `Read(ctx, r, limits)` 返回 `(Content, error)`。失败时返回零值，调用方必须检查 `err`，因为空输入也合法。`Content` 是不可变值，副本共享存储，可并发读取。相等代表同一份原文实例，跨实例可比较 `Digest()`，精确字节比较用 `Text()`。

| 坐标 | 接口与约定 |
|---|---|
| 物理行 | `Len()` 计数。`Line(n)` 从 1 开始。`Span(first,last)` 返回一基闭区间的原始字符串，含换行。非法查询返回零值和 `false` |
| 原文字节 | `Bytes(start,end)` 和 `Line.Span()` 返回 `Span`。`LineAt(offset)` 按字节二分查行，换行属于它结束的行，EOF 无所属行 |
| 可见字节 | `Content.View()` 无拷贝。`View.Fragment(start,end)` 和相对片段起点的 `Fragment.Slice(start,end)` 均按可见字节取值 |
| 反查 | `Fragment.Spans()` 依序给出一段或多段原文，拼接等于 `Fragment.Text()`。`LineNumber()` 给出起点所在物理行，EOF 返回 0 |

所有字节区间均为零基半开区间，允许合法空区间。`All()` 可重复遍历并支持提前退出。`Content.All()` 返回 `Line`，`View.All()` 返回不含行尾的 `Fragment`。`Lines()` 分配独立切片。`Line.Raw()` 保留行尾，`Line.Text()` 只去掉行尾。LF、CRLF、CR 可混用，跨分块的 CRLF 仍算一个行尾。空文本零行，`"a\n\n"` 两行。BOM、NUL、缩进、尾空格和无效 UTF-8 均按字节保留。拼接所有 `Raw()` 可还原输入，`Digest()` 为全量原文字节的 SHA-256。

`Content.Exclude` 接受同源、有序、互不重叠的非空区间，复制排除记录并生成视图。`View.Exclusions()` 返回独立副本。尽量保留片段到业务识别结束。行、片段、解析结果和诊断可能持有整份输入。只需长期保存少量值时用 `strings.Clone`。

## 两种独立的解析标记

- `Content.Cursor()` 以物理行为单位，每行一位。`Next`、`Peek`、`NextUnparsed` 均返回 `(Line, bool)`。读取和预览不会标记。`Peek` 不移动，`NextUnparsed` 跳过已有标记，空行照常返回。
- `Position()` 是下一行的零基索引。`Seek` 接受 `[0,Len()]`，非法位置保持原状。`Prev` 回退一行，`Rewind` 回到开头。`Checkpoint` 只记录位置，`Restore` 仅接受同一游标创建的检查点，可重复使用，保留当前标记。
- `SetParsed(number, parsed)` 和 `SetParsedRange(first, last, parsed)` 使用一基行号和闭区间。先校验再修改，重复设置无副作用。`IsParsed` 查询一行，`UnparsedCount` 常数时间计数。撤销已越过的行后需回退或重新定位。
- `Unparsed()` 依次遍历未解析行，循环中修改后续行会影响本轮结果。`UnparsedLines()` 返回当前快照，`UnparsedText()` 按原顺序拼接未处理行的全部字节。三者都独立于读取位置。
- `View.Coverage()` 以可见字节为单位，按需分配每字节一位。`Mark`、`Unmark`、`IsMarked` 只接受同一视图的片段。`RemainingBytes` 常数时间计数。`Remaining()` 遍历连续未标记区间，保留未标记的空白和分隔符。只需要未识别命令时，遍历树并查询 `IsMarked(n.Statement().Fragment())`。

`Cursor` 和 `Coverage` 零值为空，开始使用后不要复制或并发操作。每个 goroutine 应创建独立状态。任一解析器都不会自动设置行或字节标记。

## 解析规则与恢复

**终端**　显式调用 `terminal.Clean` 才会去掉 ANSI SGR 颜色并应用退格。退格删除本行前一个 UTF-8 字符或一个无效字节。可选 `StripNUL`、首个非空行的 `Echo`、末个非空行的 `Prompt` 和非空 `Pager` 正则。行内仅去除翻页标记，整行标记连同行尾去除。未知转义保留并诊断。此功能不模拟屏幕重绘，不解码设备字符集。

**配置**　`config.Grammar{}` 按行解析。`Indent` 按前导空格和制表符的字节数分层，可组合 `Pairs`，例如 `[]config.Pair{{Open: "edit", Close: "next"}}`。进入词匹配首词，退出词匹配整条命令。`Braces` 单独启用花括号和分号语法。单、双引号可跨行，`Escape` 默认关闭。语句边界按 `Reset`、`Skip`、`Opaque` 顺序判断。`Opaque` 返回结束判定函数，可完整包住 banner 或证书。缺失退出符的显式子树会被舍弃并诊断。`Statement.Header()` 用于识别，`Statement.Fragment()` 包含本条命令的语法，`Node.Fragment()` 覆盖整棵子树，`Closing()` 单独给出退出语句。

**字段**　`field.Split` 按引号外的 ASCII 空白切分，保留空参数、原始拼写和转义信息。`field.SplitLabel` 在首个字面分隔符处切分。`field.Compile` 对标签做 ASCII 大小写折叠和横向空白归一化，冲突返回 `*field.ConflictError`。`field.Parse` 默认以冒号分隔，空行分组，额外缩进且没有标签的行作为续行。`Start` 指定新记录的首字段。`Continue` 可处理含分隔符的续行。重复字段保序，`Lookup` 返回首次出现的值。

**表格**　`Headers` 为有序的候选表头。默认按表头推导列起点，也可在 `Ruler`、`Starts`、`Fields` 中选择一种。`Fields` 的末列保留余下内容。定宽布局默认按字节，`Width` 可提供每个 rune 的显示宽度。无法对齐、切入宽字符或显示模式遇到无效 UTF-8 时跳过对应行并诊断。同一表头重现时重算列位置，新的已知布局或默认的空行分开表格。首列标题相同但其余标题未知时暂停该页，首列也会变化时可用 `IsHeader` 识别。`Continuation` 返回目标列和匹配结果，允许跨重复表头续写。归属不明的续行不会猜配。`Parts()` 和 `Lines()` 保留来源，`Text()` 提供组装值。

## 限制、错误与日志

| 情况 | 处理方式 |
|---|---|
| 正常或可恢复的结构错误 | 默认返回可靠部分、`Report` 和 `nil` 错误。逐阶段检查 `Complete()` 和 `Diagnostics()`，每条记录含稳定的 `Code`、原始 `Line` 与 `At` 片段。结构完整与业务是否识别相互独立 |
| `Options{Strict:true}` | 该阶段出现任一诊断即返回空结果、诊断和 `ErrIncomplete`。清洗与后续解析分别设置 |
| 输入或资源失败 | 始终丢弃本次结果。`Limits{}` 默认 16 MiB、200,000 行。`Options{}` 默认每次解析 1,000,000 项和 1,000 条诊断。`config.Grammar.MaxDepth` 默认 64 层，根计一层。零选默认值，正数覆盖，负数无效 |
| 错误分支 | 用 `errors.Is` 匹配 `ErrLimit`、`ErrInvalidLimits`、`ErrInvalidRules`、`ErrInvalidReader`、`ErrSourceRange`、`ErrLineRange`、`ErrCheckpoint` 或底层原因。`errors.AsType[*parser.LimitError]` 提供 `Resource`、`Limit`、`Observed`，提前退出时观察值可能只是下界 |

`Read` 最多读取 `MaxBytes + 1` 字节。单次读取最多 32 KiB，不限制为 64 KiB 单行。发现超出行数的起始字节后停止读取。只有直接返回的 `io.EOF` 表示成功，包装后的 EOF 仍属失败。连续 100 次无进展可匹配 `io.ErrNoProgress`。原始读取错误、同期观察到的限制和取消错误可沿错误链检查。`ctx` 必须非空。取消为协作式，无法中断已经阻塞的读取或用户回调。调用方负责 Reader 的关闭和超时。

库不自行打印日志。默认格式化原文和来源对象只提供元数据，读取错误的外层消息隐藏底层文本。显式解包的错误、`Text`、`Raw`、`Value`、`Name`、`Path`、`UnparsedText` 以及业务回调可能包含凭据。只在受控位置使用这些值。自定义诊断代码和排除原因应使用固定常量。

## 验证与设计记录

```sh
make check
make fuzz
```

`make check` 包含共享规范、格式、依赖、vet、lint、架构、竞态和漏洞检查。`make fuzz` 覆盖原文、游标、映射、字节标记与四个 CLI 子包，每个目标运行 10 秒。测试使用合成文本，无需联网设备。

[术语](GLOSSARY.md) · [架构决策](docs/adr/0001-source-and-cli.md) · [性能记录](docs/performance.md) · [发布流程](docs/releasing.md) · [MIT 许可证](LICENSE)
