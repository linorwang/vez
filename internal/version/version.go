// Package version 保存构建期通过 -ldflags 注入的版本信息。
package version

import (
	"fmt"
	"io"
)

// 这些变量默认是 dev 值，发布构建时通过 linker 覆盖，例如：
//
//	go build -ldflags "-X vez/internal/version.Version=1.0.0 \
//	  -X vez/internal/version.Commit=$(git rev-parse --short HEAD) \
//	  -X vez/internal/version.BuildTime=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
var (
	Version   = "dev"
	Commit    = "none"
	BuildTime = "unknown"
)

// Print 把版本信息写入 w。
func Print(w io.Writer) {
	fmt.Fprintf(w, "version: %s\ncommit:  %s\nbuilt:   %s\n", Version, Commit, BuildTime)
}
