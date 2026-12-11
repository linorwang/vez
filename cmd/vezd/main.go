// vezd 是 vez 的常驻守护进程入口。
package main

import (
	"os"

	"vez/internal/config"
	"vez/internal/daemon"
	"vez/internal/logging"
	"vez/internal/service"
)

func main() {
	cfg := config.Load()
	log := logging.New(cfg.LogLevel, "vezd")

	svc := service.New(log)
	os.Exit(daemon.Run(log, svc))
}
