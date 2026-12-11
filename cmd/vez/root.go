// root.go 定义根命令与进程退出码映射。
// 子命令在各自文件中通过 init() 挂载到 rootCmd。
package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"vez/internal/version"
)

// errMissingSubcommand 表示未提供任何子命令，对应旧实现的"打印 usage + 退出码 2"。
var errMissingSubcommand = errors.New("missing subcommand")

// rootVersion 承载根命令的 -v/--version 选项。
var rootVersion bool

// rootCmd 是命令树的根，本身不执行业务，只负责挂载子命令。
var rootCmd = &cobra.Command{
	Use:           "vez",
	Short:         "resident task runner",
	Long:          "vez - resident task runner",
	Args:          cobra.NoArgs,
	SilenceUsage:  true,
	SilenceErrors: true,
	// 无子命令时保持旧语义：向 stderr 打印 usage 并以退出码 2 结束；
	// 显式 --version 时输出版本信息并正常退出，输出与 version 子命令一致。
	RunE: func(cmd *cobra.Command, _ []string) error {
		if rootVersion {
			version.Print(cmd.OutOrStdout())
			return nil
		}
		fmt.Fprint(cmd.ErrOrStderr(), cmd.UsageString())
		return errMissingSubcommand
	},
}

func init() {
	rootCmd.Flags().BoolVarP(&rootVersion, "version", "v", false, "show version information")
}

// exitError 携带显式进程退出码，供需要自定义退出码的子命令使用。
type exitError struct {
	code int
}

func (e *exitError) Error() string {
	return fmt.Sprintf("exit status %d", e.code)
}

// execute 运行命令树并把 cobra 的错误模型映射为进程退出码：
// 运行期错误沿用子命令给出的退出码；用法/参数类错误统一为 2。
func execute() int {
	err := rootCmd.Execute()
	if err == nil {
		return 0
	}

	var ee *exitError
	if errors.As(err, &ee) {
		return ee.code
	}
	if errors.Is(err, errMissingSubcommand) {
		return 2
	}

	fmt.Fprintf(os.Stderr, "Error: %s\nrun 'vez help' for usage\n", err)
	return 2
}
