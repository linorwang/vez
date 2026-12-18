// file.go 负责从 JSON 配置文件加载作业定义。
// config 包只持有配置侧的 DTO 与校验逻辑，不依赖 service；
// 到 service.JobSpec 的映射在 cmd/vez 装配处完成，保持依赖方向单向。
package config

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"time"
)

// JobConfig 是单个作业的配置侧描述，时间字段用字符串以便人工书写（如 "5m"）。
type JobConfig struct {
	// Name 是作业唯一标识，用于日志关联，不可为空且在同一文件内唯一。
	Name string `json:"name"`
	// Interval 是两次运行之间的固定间隔，必填且必须为正的 Go duration（如 "30s"、"1h"）。
	Interval string `json:"interval"`
	// Command 是要启动的可执行文件（PATH 查找或绝对路径），必填。
	Command string `json:"command"`
	// Args 是传给 Command 的参数，可为空。
	Args []string `json:"args,omitempty"`
	// WorkDir 是子进程工作目录，为空时继承 vez 进程的当前目录。
	WorkDir string `json:"workdir,omitempty"`
	// Timeout 是单次执行上限，为空表示不单独限时（仅受进程退出 context 约束）。
	Timeout string `json:"timeout,omitempty"`
}

// File 是配置文件的顶层结构。
type File struct {
	Jobs []JobConfig `json:"jobs"`
}

// LoadFile 读取并严格解析 path 指向的 JSON 配置文件。
// 未知字段、非法 duration、重名作业等一律返回错误，不做静默回退。
func LoadFile(path string) (File, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return File{}, fmt.Errorf("read config file %q: %w", path, err)
	}

	var f File
	dec := json.NewDecoder(bytes.NewReader(raw))
	// 拒绝未知字段，让拼写错误的键在加载期暴露，而不是被静默忽略。
	dec.DisallowUnknownFields()
	if err := dec.Decode(&f); err != nil {
		return File{}, fmt.Errorf("parse config file %q: %w", path, err)
	}
	if err := f.validate(); err != nil {
		return File{}, fmt.Errorf("invalid config file %q: %w", path, err)
	}
	return f, nil
}

// validate 集中校验跨字段与整表约束。
func (f File) validate() error {
	if len(f.Jobs) == 0 {
		return fmt.Errorf("at least one job is required")
	}

	seen := make(map[string]struct{}, len(f.Jobs))
	for i, job := range f.Jobs {
		if job.Name == "" {
			return fmt.Errorf("jobs[%d]: name is required", i)
		}
		if _, dup := seen[job.Name]; dup {
			return fmt.Errorf("jobs[%d]: duplicate job name %q", i, job.Name)
		}
		seen[job.Name] = struct{}{}

		if job.Command == "" {
			return fmt.Errorf("job %q: command is required", job.Name)
		}
		interval, err := job.IntervalDuration()
		if err != nil {
			return fmt.Errorf("job %q: %w", job.Name, err)
		}
		if interval <= 0 {
			return fmt.Errorf("job %q: interval must be positive", job.Name)
		}
		if job.Timeout != "" {
			timeout, err := job.TimeoutDuration()
			if err != nil {
				return fmt.Errorf("job %q: %w", job.Name, err)
			}
			if timeout <= 0 {
				return fmt.Errorf("job %q: timeout must be positive when set", job.Name)
			}
		}
	}
	return nil
}

// IntervalDuration 解析间隔字符串。校验通过后调用不会再失败。
func (j JobConfig) IntervalDuration() (time.Duration, error) {
	d, err := time.ParseDuration(j.Interval)
	if err != nil {
		return 0, fmt.Errorf("invalid interval %q: %w", j.Interval, err)
	}
	return d, nil
}

// TimeoutDuration 解析超时时长；空字符串表示不设单任务超时。
func (j JobConfig) TimeoutDuration() (time.Duration, error) {
	if j.Timeout == "" {
		return 0, nil
	}
	d, err := time.ParseDuration(j.Timeout)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout %q: %w", j.Timeout, err)
	}
	return d, nil
}
