# vez

用 Go 编写的命令行工具（`vez`）与常驻守护进程（`vezd`）。当前处于骨架阶段：双入口、统一配置与结构化日志、信号驱动的优雅退出，零第三方依赖。

## 环境要求

- Go 1.27.1（使用了标准库 `log/slog`，1.21 及以上即可编译，版本以 `go.mod` 声明为准）

## 目录结构

```
vez/
├── cmd/
│   ├── vez/        # CLI 入口（一次性命令）
│   └── vezd/       # 守护进程入口（常驻服务）
├── internal/
│   ├── config/     # 配置加载（环境变量）
│   ├── daemon/     # 进程生命周期：信号监听与优雅退出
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
go build -o bin/vez.exe  ./cmd/vez
go build -o bin/vezd.exe ./cmd/vezd
```

## 使用

### CLI：vez

```powershell
.\bin\vez.exe version   # 查看版本信息
.\bin\vez.exe help      # 查看帮助
```

未知命令会返回退出码 `2`。

### 守护进程：vezd

```powershell
.\bin\vezd.exe
```

启动后输出 JSON 结构化日志到 stderr，收到终止信号时通过 `context.Context` 通知所有后台任务收尾后退出：

- Linux / macOS：`SIGINT`（Ctrl+C）、`SIGTERM`（systemd / kill）
- Windows：Ctrl+C、Ctrl+Break

## 配置

当前仅支持环境变量，缺省值在 `internal/config` 集中维护：

| 变量 | 作用 | 默认值 | 可选值 |
| --- | --- | --- | --- |
| `VEZ_LOG_LEVEL` | 日志最低级别 | `INFO` | `DEBUG` / `INFO` / `WARN` / `ERROR` |

```powershell
$env:VEZ_LOG_LEVEL = "DEBUG"
.\bin\vezd.exe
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

- **手工依赖装配，不使用 DI 框架**：所有组件在 `cmd/*/main.go` 中通过构造函数显式组装，依赖流向可读；业务包内部不创建全局单例。
- **零第三方依赖**：CLI 子命令基于标准库 `flag`，日志基于 `log/slog`，待子命令或协议复杂度上来后再评估 cobra 等框架。
- **接口与实现分离**：常驻逻辑实现 `daemon.Service` 接口，未来接入通信层（HTTP / Named Pipe）时不影响进程生命周期管理。

## 后续规划

1. CLI 与 daemon 的通信层（`internal/server` 与 `internal/client`）
2. 配置文件支持与各平台惯例路径（`%APPDATA%` / `XDG_CONFIG_HOME`）
3. daemon 单实例保证
4. 服务托管（Linux systemd / Windows Service）
