// version.go 实现 version 子命令，输出来自 internal/version 的构建期注入信息。
package main

import (
	"github.com/spf13/cobra"

	"vez/internal/version"
)

var versionCmd = &cobra.Command{
	Use:   "version",
	Short: "show version information",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, _ []string) error {
		version.Print(cmd.OutOrStdout())
		return nil
	},
}

func init() {
	rootCmd.AddCommand(versionCmd)
}
