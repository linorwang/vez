// vez 是命令行入口。第一版用标准库 flag 实现最小子命令结构，
// 不引入第三方框架；后续子命令增多时再评估 cobra。
package main

import (
	"flag"
	"fmt"
	"os"

	"vez/internal/version"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "version":
		version.Print(os.Stdout)
	case "-h", "--help", "help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %q\nrun 'vez help' for usage\n", os.Args[1])
		os.Exit(2)
	}
}

func usage() {
	fmt.Fprintf(flag.CommandLine.Output(), "vez - command line client for the vez daemon\n\nusage:\n  vez <command>\n\ncommands:\n  version    show version information\n  help       show this help\n")
}
