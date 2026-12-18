# vez

用 Go 编写的单二进制工具：一次性命令与常驻模式通过子命令区分（`vez run` 以前台方式常驻，进程托管交给 systemd / Windows 服务管理器，不自行做 daemon 化）。CLI 基于 cobra，日志与配置基于标准库 `log/slog`，信号驱动优雅退出；常驻业务采用 producer/worker 任务池（`Source` 产出 `Task`，固定数量 worker 经 channel 消费）。

## 环境要求

- Go 1.27.1（使用了标准库 `log/slog`，1.21 及以上即可编译，版本以 `go.mod` 声明为准）

## 目录结构

```
vez/
├── cmd/
│   └── vez/        # 唯一入口：run（常驻模式）、version 等子命令
├── internal/
│   ├── config/     # 配置加载（环境变量 + JSON 作业文件）
│   ├── lifecycle/  # 常驻进程生命周期：信号监听与优雅退出
│   ├── logging/    # 基于 slog 的统一日志
│   ├── service/    # 常驻业务：Task/Source、调度来源、外部命令任务与 worker 池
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
| `vez run -c <path>`，`vez run --config <path>` | 指定 JSON 作业配置文件（环境变量 `VEZ_CONFIG`） |

```powershell
.\bin\vez.exe --version
.\bin\vez.exe run --log-level DEBUG
.\bin\vez.exe run -l INFO
.\bin\vez.exe run --config .\jobs.json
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

#### 任务池模型

常驻业务在 `internal/service` 内以 producer/worker 模型编排，全部基于标准库 channel 与 goroutine：

- `Task` 是最小工作单元（`Do(ctx) error`），`TaskFunc` 让普通函数直接满足该接口；
- `Source` 负责产出任务（`Next(ctx)`），`io.EOF` 表示来源正常耗尽，其他错误视为故障上抛；
- 单个 producer 是 channel 的唯一发送方并负责关闭它，默认 worker 数为 `runtime.NumCPU()`，可经 `WithWorkers` 调整；
- 任务 channel 是长度 128 的有界缓冲（可经 `WithQueueSize` 调整）：worker 全部忙碌时 producer 仍能继续从来源拉取任务，避免慢任务把调度循环反压到停摆；缓冲占满后投递才会自然反压，任务既不丢失也不会无界堆积；
- worker 从 channel 消费，单个任务失败只记日志、不拖垮整个池；ctx 取消后停止投递并把在途任务排空再退出；
- **同一作业默认允许并行（parallel 语义）**：timer 在任务入队时即重置，若某次执行耗时超过 `interval`，该作业的下一次任务可能与上一次在不同 worker 上同时运行。当前不做"运行中跳过"或串行互斥，命令本身需要可重入；若后续需要 skip / queue 策略，应在 `SchedulerSource` 层按作业加状态；
- 优雅退出分两步：producer 退出后统一调用来源的 `Close`（来源实现 `io.Closer` 时，如 `SchedulerSource` 释放全部 timer），再等待在途任务排空。可用 `WithShutdownTimeout` 给收尾设硬上限，超时仍有任务不结束则返回错误并结束进程，避免不尊重 ctx 的任务让进程永远挂在退出阶段；默认不设限。

提供 `--config`（或 `VEZ_CONFIG`）时装配 `SchedulerSource`：每个作业按各自固定间隔到期，产出一个 `ExecTask` 由 worker 执行外部命令；未提供配置文件时回退到周期性心跳来源（`NewPeriodicSource`），用于在无作业时验证整条调度链路。接入其他来源时只需实现 `Source` 并在 `run` 装配处用 `WithSource` 注入，调度逻辑无需改动。

#### 作业配置文件

配置文件为 JSON，顶层是 `jobs` 数组，每个作业字段如下：

| 字段 | 必填 | 说明 |
| --- | --- | --- |
| `name` | 是 | 作业唯一标识，用于日志关联，同文件内不可重名 |
| `interval` | 是 | 两次运行的固定间隔，Go duration 字符串，如 `30s`、`5m`、`1h`，必须为正 |
| `command` | 是 | 要启动的可执行文件（按 `PATH` 查找或绝对路径） |
| `args` | 否 | 命令参数数组 |
| `workdir` | 否 | 子进程工作目录，缺省继承 vez 的当前目录 |
| `timeout` | 否 | 单次执行上限（Go duration）；超时或进程退出会 kill 子进程，缺省不单独限时 |

```json
{
  "jobs": [
    {
      "name": "disk-check",
      "interval": "5m",
      "command": "powershell",
      "args": ["-NoProfile", "-Command", "Get-PSDrive C"],
      "timeout": "30s"
    },
    {
      "name": "hourly-ping",
      "interval": "1h",
      "command": "ping",
      "args": ["-n", "1", "example.com"]
    }
  ]
}
```

配置文件采用严格解析：未知字段、非法 duration、空 `jobs`、重名或缺少必填项都会在加载期报错，`run` 以退出码 `1` 结束而不静默回退。子进程退出码非 0 或超时记为该次作业失败（写入结构化日志），但不会拖垮任务池，后续调度照常进行。

## 配置

缺省值在 `internal/config` 集中维护。日志级别的优先级为：

1. 命令行选项 `vez run --log-level`（非法值直接报错退出，不静默回退）
2. 环境变量 `VEZ_LOG_LEVEL`（非法值静默回退到默认值）
3. 内置默认值 `INFO`

| 变量 | 作用 | 默认值 | 可选值 |
| --- | --- | --- | --- |
| `VEZ_LOG_LEVEL` | 日志最低级别 | `INFO` | `DEBUG` / `INFO` / `WARN` / `ERROR` |
| `VEZ_CONFIG` | JSON 作业配置文件路径，命令行 `--config` 优先于它 | 空（回退心跳来源） | 文件路径 |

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
- **依赖克制**：CLI 基于 cobra/pflag 管理子命令与选项；日志（`log/slog`）、配置（`encoding/json`）、调度（`time`/`reflect`）、子进程（`os/exec`）全部使用标准库；引入第三方库前需说明标准库方案为何不够，新增依赖须同步更新本节。
- **接口与实现分离**：常驻逻辑实现 `lifecycle.Service` 接口；任务来源与工作单元分别抽象为 `Source`/`Task`，调度器来源只负责按时产出 `ExecTask`，未来接入其他来源（队列、HTTP、Named Pipe）时只替换 Source，不影响进程生命周期与池调度。
- **配置依赖单向**：`internal/config` 只持有配置 DTO 与校验，不依赖 `internal/service`；JSON 到 `JobSpec` 的映射在 `cmd/vez` 装配处完成。
- **channel 所有权清晰**：任务 channel 只有 producer 一个发送方，关闭责任归发送方；worker 经 `range` 消费，杜绝多处关闭或向已关闭 channel 发送。
- **单二进制、前台常驻**：不自行做 Unix daemon 化，托管职责交给外部服务管理器。

## 后续规划

1. 更多任务来源（目录投递、HTTP 轮询等，实现 `Source` 即可接入）；按需把 worker 数提升为 `--workers` 选项与 `VEZ_WORKER_COUNT` 环境变量
2. 配置文件的各平台惯例路径搜索（`%APPDATA%` / `XDG_CONFIG_HOME`），当前仅支持显式 `--config`/`VEZ_CONFIG`
3. 单实例保证
4. 服务托管配置（Linux systemd unit / Windows Service）
