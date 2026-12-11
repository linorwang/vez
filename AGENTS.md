# AGENTS.md

本文件面向 AI 编码代理与新贡献者，描述 vez 项目的架构决策与编码纪律。修改代码前先读完本文件，**不要引入与本文件冲突的模式**；如果本文件与实际代码不符，以代码为准并同步修订本文件。

## 1. 项目定位

vez 是一个用 Go 编写的**单二进制**工具，同时承担一次性命令与常驻任务：

- 通过子命令区分行为：`vez run` 进入前台常驻模式，其余子命令为一次性命令
- **不做 Unix daemon 化**（不 double-fork、不自建 pid 守护），生产环境的开机启动与异常重启交给 systemd unit / Windows 服务管理器
- 常驻进程内部天然是多 goroutine + channel 协作；进程拓扑与并发模型是两个层级的问题，不要混为一谈
- 当前不存在、也不计划存在第二个可执行文件或 IPC 双进程架构；除非出现明确的跨会话控制需求，不要新建 `cmd/*` 入口

## 2. 目录与包职责

```
cmd/vez/          唯一可执行入口，只做参数解析与依赖装配，不放业务逻辑
internal/
  config/         配置加载与解析；环境变量宽容回退，命令行选项严格报错
  lifecycle/      常驻进程生命周期：信号 -> context 取消 -> 优雅退出，返回退出码
  logging/        基于 log/slog 的统一日志构造
  service/        常驻业务逻辑，实现 lifecycle.Service 接口
  version/        构建期 ldflags 注入的版本字段
```

新增包的规则：

- 不对外暴露的实现一律放 `internal/`；只有确有外部引用需求时才建 `pkg/`
- 包名用单数小写单词，包内文件按职责拆分而非按类型堆叠
- 每个包必须有包注释（`// Package xxx ...`）说明职责边界

## 3. 依赖与装配

- **依赖保持克制**。CLI 层已采用 cobra/pflag（见 `go.mod`），日志、配置、并发仍只用标准库（`log/slog`、`context` 等）；再引入任何第三方依赖前，必须先说明标准库方案为何不够
- **手工依赖装配，不使用 wire/fx 等 DI 框架**。所有组件在 `cmd/vez` 各子命令（当前为 `run.go` 的 `RunE`）通过构造函数显式 new 出来并串联，`main.go` 只负责启动命令树
- 构造函数统一签名 `func NewX(dep Dep, ...) *X`；依赖接口而非具体类型；可选配置用 functional options，不要巨型 config struct
- 业务包内部禁止创建全局单例或在包级 `init` 里做有副作用的事
- 保持"可注入性"：即使将来引入代码生成器，也应只需给现有构造函数加声明即可迁移

## 4. CLI 命令行纪律

这是强约束，评审时逐条核对。CLI 层统一使用 cobra/pflag，禁止绕过框架手工解析 `os.Args`：

- **子命令**是不带横杠的单词（`run`、`version`、`help`），每个子命令一个文件，通过 `init()` 挂载到 `rootCmd`
- **选项**用 pflag 注册到对应命令（`cmd.Flags()`），长选项 `--xxx` 与短选项 `-x` 必须成对注册；自定义取值类型实现 `pflag.Value`，让非法值在解析期直接报错
- 所有命令统一 `SilenceUsage`/`SilenceErrors`，错误到退出码的映射只在 `execute` 一处处理：用法/参数类错误返回 `2`，运行期错误通过 `exitError` 携带退出码（当前为 `1`），不让 cobra 自行 `os.Exit`
- **输出流**：帮助与正常结果写 stdout，用法错误写 stderr
- **退出码**：`0` 成功，`2` 用法错误（未知命令、未知选项、非法参数值）；运行期错误用 `1`
- 显式传入的选项值必须严格校验并报错，不得静默回退默认值（环境变量才允许宽容回退，见第 5 节）
- 新增子命令时同步更新根帮助、该子命令帮助、README 的命令表三处

## 5. 日志与配置

- 日志只用 `log/slog`，经 `internal/logging.New` 构造，JSON 格式输出到 stderr，必须带 `service` 字段；禁止 `fmt.Println` 式调试输出留在提交里
- 日志级别优先级：命令行 `--log-level` > 环境变量 `VEZ_LOG_LEVEL` > 默认 `INFO`
- 环境变量统一以 `VEZ_` 为前缀；解析非法值时宽容回退，命令行选项非法值时严格报错
- 新增配置项时同步更新 `internal/config`、README 配置表，并明确默认值与优先级

## 6. 生命周期与并发

- 常驻逻辑实现 `lifecycle.Service` 接口：`Run(ctx context.Context) error`，`ctx.Done()` 后必须尽快收尾返回
- 所有后台 goroutine 都要能被同一个 context 取消；启动 goroutine 的地方要能说清它何时退出
- channel 用于 goroutine 间传值，不要用全局变量共享可变状态；关闭 channel 的责任归发送方
- 信号监听只在 `internal/lifecycle` 一处处理（`os.Interrupt` + `SIGTERM`，兼容 Windows 与 Linux/macOS），业务代码不直接监听信号

## 7. 测试与验证

每次提交前必须本地跑通：

```powershell
gofmt -w <改动的 .go 文件>
go vet ./...
go build ./...
go test ./...
```

- 业务逻辑通过构造函数注入依赖，保持可单测；涉及信号、定时器的行为优先用 context 取消写单测，而不是依赖真实进程信号
- 测试文件与被测文件同包，命名 `xxx_test.go`

## 8. 提交与文档

- 提交信息用 Conventional Commits：`feat:` / `fix:` / `refactor:` / `docs:` / `chore:` / `test:`，主题行简短，正文说明"为什么"
- 一次提交只做一件事；架构调整与格式/文档改动分开提交
- 架构决策、命令面、配置项的变化必须同步更新 `README.md`
- 不提交构建产物（`bin/` 已在 `.gitignore`）、本地环境文件或 IDE 配置
