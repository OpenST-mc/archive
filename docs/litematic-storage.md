# Litematic 可逆存储

Git 中保存展开的 NBT 与恢复原 gzip 压缩流所需的信息，让 Git 自己计算二进制增量；工作区和下载产物仍使用逐字节还原的 `.litematic`。原图及图片处理流程不属于这次接入范围。

## 当前状态与启用前提

本地开发分支已添加仅匹配 `.litematic` 的 `.gitattributes` 规则并启用 required 过滤器：82 个 gzip 投影已归一化为 OSTLTM01，1 个世界 ZIP 原样保留。全部 83 个工作区文件仍与转换前的原始 SHA-256 一致。图片没有转换。

网站兼容实现已通过本机当前及历史下载验证。以下前提仍适用于生产发布；本地启用不代表网站已经上线：

1. 网站首次检出 archive 子模块后运行工具安装和工作区还原，再执行数据导入及静态资源复制。
2. 静态发布时排除 `.cache`，只发布还原后的原始投影。
3. 当前及历史下载链路需要返回解码后的字节，不能继续直接将新的 GitHub raw `.litematic` 响应当作原始投影。
4. 下载及 `.meta.json.sha256` 继续使用原始文件的 SHA-256，不能改成存储表示的摘要。

GitHub raw、GitHub 网页和未配置过滤器的检出不会执行本地 smudge。单独添加过滤规则会破坏现有直接读取 Git blob 的下载消费者。

## 工具与验证

工具源码位于 `cmd/litematic/`，使用 Go 1.24+ 标准库，无第三方 Go 模块。CI 使用 Go 1.27 检查格式，并在 Windows/Linux 上运行测试和真实投影还原验证。Go 工具不依赖 Node.js；已有图片构建脚本仍使用 Node.js。

自动安装支持 Windows/Linux x64，使用固定的 Precomp 0.4.7 发布 ZIP，同时检查发布包和选定可执行文件的 SHA-256。文件只写入被忽略的 `.cache/litematic/`，不会安装到系统目录。Precomp 仍是底层原生预处理程序，Go 负责安装、校验、文件格式和 Git 集成。

该发布二进制自标 ALPHA。仓库使用固定格式样例、跨平台 CI 和每次入库前的逐字节还原验证作为启用前的检查；不能跳过这些检查直接用于下载服务。

```sh
# 仅安装工具，不修改 Git 配置
go run ./cmd/litematic install

# 运行兼容性、损坏数据和真实 Git 过滤器集成测试
go test ./...

# 对仓库所有当前投影做逐字节还原验证，不修改投影内容或索引
go run ./cmd/litematic verify
```

离线安装可用 `go run ./cmd/litematic install --archive /path/to/precomp.zip`。其他平台可设置 `OPENST_PRECOMP_BIN` 指向自行构建的 Precomp 0.4.7；编解码时仍检查工具版本并验证恢复字节。

已有 npm 命令作为 Go 命令别名保留；`npm test` 会先执行 `install`。也可运行 `go build -o .cache/bin/ ./cmd/litematic` 生成独立可执行文件：Windows 为 `.cache/bin/litematic.exe`，Linux 为 `.cache/bin/litematic`，后续可直接调用而不需要 Go 工具链。Shell 只需编排这些命令，不承担二进制解析或还原逻辑。

Precomp 是原生编解码工具；输入文件和发布的存储表示需要来自经过审查的仓库。工具调用有超时和文件大小限制，本实现不是面向任意上传内容的在线解码服务。

## 消费端就绪后的启用步骤

```sh
# 仅修改当前仓库的过滤器配置，不写全局 Git 配置
go run ./cmd/litematic setup
```

之后在根 `.gitattributes` 添加：

```gitattributes
*.litematic filter=openst-litematic -text -merge
```

确认工作区没有待合并的个人修改，再将当前版本转为新的存储表示：

```sh
git add --renormalize -- ':(glob)**/*.litematic'
```

工作区文件仍为原始 gzip。后续 `git add` 自动预处理，检出自动还原；缺少工具或校验失败时，已配置的 required 过滤器会让操作失败，不会悄悄把错误输出写入 Git。

所有命令从目标仓库根目录运行。首次 clone 没有本地过滤器配置，需要运行 setup；它会先准备工具，将当前 Go 可执行文件复制到稳定的 `.cache/litematic/bin/`，配置过滤器并还原工作区里识别到的存储表示。过滤器直接调用该二进制，不会在每次入库时调用 `go run` 或重新编译。仓库移动路径或更新工具源码后重新运行 setup。GitHub 网页上传的原始 gzip 文件也需要由启用过滤器的受控流程归一化入库。

不需要改写既有提交。旧提交保存原始 gzip，新提交可以保存 OSTLTM01，历史导出同时支持两者。首个转换提交不保证缩小当前仓库；收益主要来自后续同一投影的相似修订。

## 构建和历史导出

网站构建应从仓库根目录执行 `go run ./cmd/litematic prepare`。它准备 Precomp、还原当前投影、导出所有可达历史，并校验工作区投影与当前固定提交一致，不配置 Git 过滤器。浅克隆会被拒绝，消费端必须先获取完整历史。

历史产物位于 `.cache/litematic/downloads/`：`manifest.json` 将提交及文件路径映射到原始字节摘要，`assets/<sha256>` 保存去重后的原始内容。只发布清单引用的 assets，不能复制整个 `.cache`。`history` 命令可单独导出这些历史产物，保留旧 gzip、OSTLTM01 和 ZIP 例外的兼容性。

本仓库 `npm run build` 在原有构建脚本前准备工具并还原当前投影；CI 先配置 required 过滤器并归一化受控上传，再生成原始字节的元数据摘要。图片构建参数和流程保持原样。

```sh
# 已准备工具的构建环境中，还原当前工作区的存储表示
go run ./cmd/litematic restore

# 导出特定提交的原始投影，不依赖该提交是否已有过滤器规则
go run ./cmd/litematic export --rev HEAD --path '分类/稿件/文件.litematic' --output restored.litematic

# 还原单个下载得到的存储文件
go run ./cmd/litematic decode --input stored.litematic --output restored.litematic
```

省略 `--output` 时向标准输出写二进制；日志和错误写标准错误。指定输出文件时拒绝覆盖已有文件。Windows PowerShell 的旧版文本重定向可能改变二进制内容，应优先使用 `--output`。

`restore` 只替换经校验的存储表示，不改动索引；不配置 Git 过滤器的环境适合将其用于发布前的工作区物化。这样的工作区会被 Git 视为与存储内容不同，不应把物化结果无过滤地提交回来。

## OSTLTM01 格式

每个存储 blob 独立、自包含：

| 字节偏移 | 内容 |
|---|---|
| 0–7 | ASCII `OSTLTM01`，同时标识协议版本 |
| 8–15 | 原始 gzip 文件长度，unsigned 64-bit big-endian |
| 16–47 | 原始 gzip 文件的 SHA-256，32 字节 |
| 48 起 | Precomp 0.4.7 PCF；固定命令 `-cn -t+g -d0 -pfverify+` |

预处理输入名固定为 `input.litematic`，与实际路径、操作系统临时目录或修订号无关。clean 在输出存储表示前额外解码一次，要求与输入逐字节一致。smudge 验证长度和 SHA-256 后才输出原始字节。已编码输入通过验证后保持不变，满足过滤器幂等要求。

当前处理上限为文件 128 MiB、展开 NBT 256 MiB。gzip 内容必须以 NBT 根复合标签开始。仓库现有那个扩展名为 `.litematic`、实际为世界 ZIP 的文件按 ZIP 原样保留，不自动改名或转换。

测试中的冻结样例固定了原始 gzip 和完整存储字节，用于 Windows/Linux CI 检查跨平台输出一致性。升级编解码工具或协议前必须验证旧存储表示的兼容性，不可直接替换版本号。

从早期 JS 工具迁移到 Go 时保持了上述格式和冻结样例的完整字节，不需要重编码存储表示。早期 JS 工具尚未在本仓库启用；如果其他测试工作区已配置旧 JS 过滤器，运行 Go 版 setup 即可替换本地命令。
