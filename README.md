# vez

用 Go 编写的单二进制工具：一次性命令与常驻模式通过子命令区分（`vez run` 以前台方式常驻，进程托管交给 systemd / Windows 服务管理器，不自行做 daemon 化）。当前处于骨架阶段：CLI 基于 cobra，日志与配置基于标准库 `log/slog`，信号驱动优雅退出。

## 环境要求

- Go 1.27.1（使用了标准库 `log/slog`，1.21 及以上即可编译，版本以 `go.mod` 声明为准）

## 目录结构

```
vez/
├── cmd/
│   └── vez/        # 唯一入口：run（常驻模式）、version 等子命令
├── internal/
│   ├── config/     # 配置加载（环境变量）
│   ├── lifecycle/  # 常驻进程生命周期：信号监听与优雅退出
│   ├── logging/    # 基于 slog 的统一日志
│   ├── service/    # 常驻业务逻辑（当前为占位实现）
│   └── version/    # 构建期注入的版本信息
└── go.mod
```

## 构建

```powershell
# 编译全部包
go build ./...

# 输出可执行文件到 bin/
go build -o bin/vez.exe ./cmd/vez
```

## 使用

### 命令行规范

- **子命令**：不带横杠的单词，如 `run`、`version`、`help`
- **选项**：通过 cobra/pflag 注册到对应命令，长选项 `--xxx` 与短选项 `-x` 成对提供
- **输出流**：帮助与正常结果写 stdout；用法错误写 stderr
- **退出码**：`0` 成功，`2` 用法错误（未知命令/选项、非法参数）

### 命令与选项一览

| 命令 / 选项 | 作用 |
| --- | --- |
| `vez -h`，`vez --help` | 查看根帮助 |
| `vez -v`，`vez --version` | 查看版本信息 |
| `vez help` | 查看根帮助（子命令形式） |
| `vez version` | 查看版本信息（子命令形式），支持 `-h/--help` |
| `vez completion <shell>` | 生成 shell 自动补全脚本（cobra 内置，支持 bash/zsh/fish/powershell） |
| `vez run` | 进入常驻模式，支持下列选项 |
| `vez run -h`，`vez run --help` | 查看 run 的帮助 |
| `vez run -l <level>`，`vez run --log-level <level>` | 覆盖日志级别：`DEBUG`/`INFO`/`WARN`/`ERROR` |

```powershell
.\bin\vez.exe --version
.\bin\vez.exe run --log-level DEBUG
.\bin\vez.exe run -l INFO
```

非法选项或非法级别值都会以退出码 `2` 报错，例如：

```text
$ vez run --log-level BOGUS
Error: invalid argument "BOGUS" for "-l, --log-level" flag: slog: level string "BOGUS": unknown name
run 'vez help' for usage
```

### 常驻模式：vez run

```powershell
.\bin\vez.exe run
```

以前台方式常驻，输出 JSON 结构化日志到 stderr；收到终止信号时通过 `context.Context` 通知所有后台 goroutine 收尾后退出：

- Linux / macOS：`SIGINT`（Ctrl+C）、`SIGTERM`（systemd / kill）
- Windows：Ctrl+C、Ctrl+Break

进程本身不做 daemon 化，生产环境由 systemd unit 或 Windows 服务管理器负责开机启动与异常重启。

## 配置

缺省值在 `internal/config` 集中维护。日志级别的优先级为：

1. 命令行选项 `vez run --log-level`（非法值直接报错退出，不静默回退）
2. 环境变量 `VEZ_LOG_LEVEL`（非法值静默回退到默认值）
3. 内置默认值 `INFO`

| 变量 | 作用 | 默认值 | 可选值 |
| --- | --- | --- | --- |
| `VEZ_LOG_LEVEL` | 日志最低级别 | `INFO` | `DEBUG` / `INFO` / `WARN` / `ERROR` |

```powershell
$env:VEZ_LOG_LEVEL = "DEBUG"
.\bin\vez.exe run
```

## 版本信息注入

`internal/version` 中的字段默认是 `dev` 占位值，发布构建时通过 `-ldflags` 覆盖：

```powershell
go build -ldflags "-X vez/internal/version.Version=1.0.0 -X vez/internal/version.Commit=abc1234 -X vez/internal/version.BuildTime=2026-12-11T00:00:00Z" -o bin/vez.exe ./cmd/vez
```

## 测试与检查

```powershell
go vet ./...     # 静态检查
go test ./...    # 单元测试
```

## 设计约定

- **手工依赖装配，不使用 DI 框架**：所有组件在 `cmd/vez` 各子命令（当前为 `run.go`）中通过构造函数显式组装，依赖流向可读；业务包内部不创建全局单例。
- **依赖克制**：CLI 基于 cobra/pflag 管理子命令与选项，日志与配置基于标准库 `log/slog`；引入第三方库前需说明标准库方案为何不够，新增依赖须同步更新本节。
- **接口与实现分离**：常驻逻辑实现 `lifecycle.Service` 接口，未来在 `run` 内接入通信层（HTTP / Named Pipe）时不影响进程生命周期管理。
- **单二进制、前台常驻**：不自行做 Unix daemon 化，托管职责交给外部服务管理器。

## 后续规划

1. 常驻模式内的 goroutine 任务编排（worker pool + channel）
2. 配置文件支持与各平台惯例路径（`%APPDATA%` / `XDG_CONFIG_HOME`）
3. 单实例保证
4. 服务托管配置（Linux systemd unit / Windows Service）
