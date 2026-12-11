// vez 是唯一的可执行入口：一次性命令与常驻模式都通过子命令区分。
// CLI 层基于 cobra，本文件只负责启动命令树并把执行结果映射为进程退出码。
package main

import "os"

func main() {
	os.Exit(execute())
}
