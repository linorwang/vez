// run.go 实现 run 子命令：装配依赖后交给 lifecycle 管理生命周期。
package main

import (
	"log/slog"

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

		svc := service.New(log)
		code := lifecycle.Run(log, svc)
		if code != 0 {
			return &exitError{code: code}
		}
		return nil
	},
}

func init() {
	runCmd.Flags().VarP(&runLogLevel, "log-level", "l", "override log level: DEBUG/INFO/WARN/ERROR")
	rootCmd.AddCommand(runCmd)
}
