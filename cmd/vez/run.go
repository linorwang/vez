// run.go 实现 run 子命令：装配依赖后交给 lifecycle 管理生命周期。
package main

import (
	"github.com/spf13/cobra"

	"vez/internal/config"
	"vez/internal/lifecycle"
	"vez/internal/logging"
	"vez/internal/service"
)

var runCmd = &cobra.Command{
	Use:   "run",
	Short: "start in resident mode (foreground)",
	Long:  "start vez in resident mode (foreground); stop with Ctrl+C",
	Args:  cobra.NoArgs,
	// 运行期失败不应再刷一遍 usage，故在根命令统一 SilenceUsage。
	RunE: func(cmd *cobra.Command, _ []string) error {
		cfg := config.Load()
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
	rootCmd.AddCommand(runCmd)
}
