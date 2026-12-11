// Package config 负责加载运行配置。
// 第一版只支持环境变量，后续可扩展为配置文件 + 环境变量覆盖。
package config

import (
	"log/slog"
	"os"
)

// Config 是进程运行所需的全部配置。
type Config struct {
	// LogLevel 是结构化日志的最低输出级别。
	LogLevel slog.Level
}

// Load 从环境变量加载配置，缺省值在这里集中维护。
func Load() Config {
	return Config{
		LogLevel: ParseLevel(os.Getenv("VEZ_LOG_LEVEL"), slog.LevelInfo),
	}
}

// ParseLevel 解析日志级别字符串，失败时返回 fallback。
// 环境变量与命令行 --log-level 选项共用这一套解析逻辑。
func ParseLevel(s string, fallback slog.Level) slog.Level {
	var lvl slog.Level
	if err := lvl.UnmarshalText([]byte(s)); err != nil {
		return fallback
	}
	return lvl
}
