// run.go 实现 run 子命令：装配依赖后交给 lifecycle 管理生命周期。
package main

import (
	"log/slog"
	"os"

	"github.com/spf13/cobra"

	"vez/internal/config"
	"vez/internal/lifecycle"
	"vez/internal/logging"
	"vez/internal/service"
)

// logLevelValue 把 slog.Level 适配为 pflag.Value：
// 非法值在 flag 解析期直接返回错误，满足"命令行选项严格报错、不静默回退"；
// 未显式传入时 String 返回空串，避免帮助文本打印误导性默认值
// （未传时的级别由环境变量与内置默认值决定，见 config.Load）。
type logLevelValue struct {
	level slog.Level
	set   bool
}

func (v *logLevelValue) String() string {
	if !v.set {
		return ""
	}
	return v.level.String()
}

func (v *logLevelValue) Set(s string) error {
	if err := v.level.UnmarshalText([]byte(s)); err != nil {
		return err
	}
	v.set = true
	return nil
}

func (v *logLevelValue) Type() string {
	return "level"
}

var runLogLevel logLevelValue

// runConfigPath 承载 --config/-c；为空时回退到环境变量 VEZ_CONFIG。
var runConfigPath string

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "start in resident mode (foreground)",
	Long:  "start vez in resident mode (foreground); stop with Ctrl+C",
	Args:  cobra.NoArgs,
	// 运行期失败不应再刷一遍 usage，故在根命令统一 SilenceUsage。
	RunE: func(cmd *cobra.Command, _ []string) error {
		cfg := config.Load()
		// 显式传入 --log-level 时覆盖环境变量；合法性已在 pflag 解析期校验。
		if cmd.Flags().Changed("log-level") {
			cfg.LogLevel = runLogLevel.level
		}
		log := logging.New(cfg.LogLevel, "vez")

		src, err := buildServiceOptions(log)
		if err != nil {
			return &exitError{code: 1}
		}

		var opts []service.Option
		if src != nil {
			opts = append(opts, service.WithSource(src))
		}
		svc := service.New(log, opts...)
		code := lifecycle.Run(log, svc)
		if code != 0 {
			return &exitError{code: code}
		}
		return nil
	},
}

// buildServiceOptions 根据配置文件决定任务来源。
// 显式 --config 优先；未传时宽容回退到 VEZ_CONFIG；两者都没有则返回 nil，
// 由 service.New 装配默认心跳来源。
// 配置文件存在但非法属于运行期错误，记录后返回错误以退出码 1 结束，不静默回退。
func buildServiceOptions(log *slog.Logger) (service.Source, error) {
	path := runConfigPath
	if path == "" {
		path = os.Getenv("VEZ_CONFIG")
	}
	if path == "" {
		return nil, nil
	}

	file, err := config.LoadFile(path)
	if err != nil {
		log.Error("load config failed", slog.Any("err", err))
		return nil, err
	}

	specs := make([]service.JobSpec, 0, len(file.Jobs))
	for _, job := range file.Jobs {
		interval, err := job.IntervalDuration()
		if err != nil {
			log.Error("invalid job interval", slog.String("job", job.Name), slog.Any("err", err))
			return nil, err
		}
		timeout, err := job.TimeoutDuration()
		if err != nil {
			log.Error("invalid job timeout", slog.String("job", job.Name), slog.Any("err", err))
			return nil, err
		}
		specs = append(specs, service.JobSpec{
			Name:     job.Name,
			Interval: interval,
			Timeout:  timeout,
			Command:  job.Command,
			Args:     job.Args,
			WorkDir:  job.WorkDir,
		})
	}

	log.Info("scheduler source loaded", slog.Int("jobs", len(specs)), slog.String("config", path))
	return service.NewSchedulerSource(log, specs), nil
}

func init() {
	runCmd.Flags().VarP(&runLogLevel, "log-level", "l", "override log level: DEBUG/INFO/WARN/ERROR")
	runCmd.Flags().StringVarP(&runConfigPath, "config", "c", "", "path to JSON job config file (env: VEZ_CONFIG)")
	rootCmd.AddCommand(runCmd)
}
