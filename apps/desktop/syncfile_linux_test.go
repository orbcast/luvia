//go:build linux && !android

package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestShouldDisableVulkanSyncFile(t *testing.T) {
	noEnv := func(string) (string, bool) { return "", false }

	t.Run("non-nvidia host keeps sync_file enabled", func(t *testing.T) {
		root := t.TempDir()
		if shouldDisableVulkanSyncFile(noEnv, root) {
			t.Fatal("expected sync_file to stay enabled without nvidia markers")
		}
	})

	for _, rel := range []string{"sys/module/nvidia", "proc/driver/nvidia/version", "dev/nvidiactl"} {
		t.Run("nvidia marker "+rel+" disables sync_file", func(t *testing.T) {
			root := t.TempDir()
			p := filepath.Join(root, rel)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, nil, 0o644); err != nil {
				t.Fatal(err)
			}
			if !shouldDisableVulkanSyncFile(noEnv, root) {
				t.Fatalf("expected sync_file to be disabled when %s exists", rel)
			}
		})
	}

	t.Run("explicit env wins even on nvidia host", func(t *testing.T) {
		root := t.TempDir()
		p := filepath.Join(root, "dev/nvidiactl")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		for _, val := range []string{"1", "0"} {
			lookup := func(key string) (string, bool) {
				if key == vulkanSyncFileEnv {
					return val, true
				}
				return "", false
			}
			if shouldDisableVulkanSyncFile(lookup, root) {
				t.Fatalf("expected explicit %s=%s to be respected", vulkanSyncFileEnv, val)
			}
		}
	})
}
