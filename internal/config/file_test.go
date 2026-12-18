// file_test.go 验证配置文件的解析与严格校验：合法配置可加载，各类非法配置在加载期报错。
package config

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// writeTemp 把内容写入临时文件并返回其路径。
func writeTemp(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}
	return path
}

func TestLoadFileValid(t *testing.T) {
	content := `{
		"jobs": [
			{"name": "a", "interval": "5s", "command": "echo", "args": ["hi"], "timeout": "2s"},
			{"name": "b", "interval": "1m", "command": "date", "workdir": "."}
		]
	}`
	f, err := LoadFile(writeTemp(t, content))
	if err != nil {
		t.Fatalf("expected valid config, got %v", err)
	}
	if len(f.Jobs) != 2 {
		t.Fatalf("expected 2 jobs, got %d", len(f.Jobs))
	}
	d, err := f.Jobs[0].IntervalDuration()
	if err != nil || d.Seconds() != 5 {
		t.Fatalf("interval parse = %v, %v", d, err)
	}
	to, err := f.Jobs[0].TimeoutDuration()
	if err != nil || to.Seconds() != 2 {
		t.Fatalf("timeout parse = %v, %v", to, err)
	}
}

func TestLoadFileRejectsInvalid(t *testing.T) {
	cases := map[string]string{
		"empty jobs":      `{"jobs": []}`,
		"missing name":    `{"jobs": [{"interval": "5s", "command": "echo"}]}`,
		"duplicate name":  `{"jobs": [{"name":"a","interval":"5s","command":"x"},{"name":"a","interval":"5s","command":"y"}]}`,
		"missing command": `{"jobs": [{"name": "a", "interval": "5s"}]}`,
		"bad interval":    `{"jobs": [{"name": "a", "interval": "soon", "command": "echo"}]}`,
		"zero interval":   `{"jobs": [{"name": "a", "interval": "0s", "command": "echo"}]}`,
		"bad timeout":     `{"jobs": [{"name": "a", "interval": "5s", "command": "echo", "timeout": "nope"}]}`,
		"unknown field":   `{"jobs": [{"name": "a", "interval": "5s", "command": "echo", "bogus": true}]}`,
		"malformed json":  `{not json`,
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := LoadFile(writeTemp(t, content)); err == nil {
				t.Fatal("expected validation error, got nil")
			}
		})
	}
}

func TestLoadFileMissingPath(t *testing.T) {
	if _, err := LoadFile(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("expected error for missing file, got nil")
	} else if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected os.ErrNotExist wrapped, got %v", err)
	}
}
