//go:build linux && !android

package main

import (
	"log"
	"os"
	"path/filepath"
)

const vulkanSyncFileEnv = "MYGO_VULKAN_SYNC_FILE"

// configureLinuxVulkanSync disables MyGo's async DMA-BUF sync_file handoff on
// NVIDIA hosts unless the user explicitly configured MYGO_VULKAN_SYNC_FILE.
// On X11 with NVIDIA + GTK 4, GTK can read exported DMA-BUFs before Vulkan
// finishes drawing later batches, causing flickering, horizontal tears, and
// missing overlays during rapid scrolling.
func configureLinuxVulkanSync() {
	if !shouldDisableVulkanSyncFile(os.LookupEnv, "/") {
		return
	}
	if err := os.Setenv(vulkanSyncFileEnv, "0"); err != nil {
		log.Printf("vulkan_sync_file_disable_failed: %v", err)
	}
}

func shouldDisableVulkanSyncFile(lookup func(string) (string, bool), root string) bool {
	if _, set := lookup(vulkanSyncFileEnv); set {
		return false
	}
	for _, rel := range []string{"sys/module/nvidia", "proc/driver/nvidia/version", "dev/nvidiactl"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			return true
		}
	}
	return false
}
