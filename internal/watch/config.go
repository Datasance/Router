package watch

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/fsnotify/fsnotify"
)

const configDebounceDuration = 500 * time.Millisecond

// kubeDataLink is the link in a mounted ConfigMap or Secret that Kubernetes replaces when the content
// changes. The files in the volume are links into it, so they get no event of their own.
const kubeDataLink = "..data"

// ConfigFile watches the config file at configPath for changes. When it starts and after each change
// (after debounce), it reads the file and calls onUpdate with the content. The calls never overlap.
// Loop prevention is the caller's responsibility: compare content with last applied and
// skip calling UpdateRouter if unchanged. Runs until ctx is canceled.
func ConfigFile(ctx context.Context, configPath string, onUpdate func(configJSON string)) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("ERROR: Failed to create fsnotify watcher for config file: %v", err)
		return
	}
	defer watcher.Close()

	dir := filepath.Dir(configPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		log.Printf("ERROR: Failed to create config dir %s: %v", dir, err)
		return
	}
	if err := watcher.Add(dir); err != nil {
		log.Printf("ERROR: Failed to add watch on %s: %v", dir, err)
		return
	}
	configPath = filepath.Clean(configPath)
	dataLink := filepath.Join(dir, kubeDataLink)

	// The first read finds a change that was made before the watch started.
	debounce := time.NewTimer(configDebounceDuration)
	defer debounce.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-debounce.C:
			if content := readConfigFile(configPath); content != "" {
				onUpdate(content)
			}
		case event, ok := <-watcher.Events:
			if !ok {
				return
			}
			// We watch the directory; only react to changes to our config file
			if name := filepath.Clean(event.Name); name != configPath && name != dataLink {
				continue
			}
			if event.Op&(fsnotify.Create|fsnotify.Write) != 0 {
				debounce.Reset(configDebounceDuration)
			}
		case err, ok := <-watcher.Errors:
			if !ok {
				return
			}
			log.Printf("ERROR: Config file watcher error: %v", err)
		}
	}
}

// readConfigFile returns the content of the config file, or "" when there is nothing to apply.
func readConfigFile(configPath string) string {
	data, err := os.ReadFile(configPath)
	if err != nil && !os.IsNotExist(err) {
		log.Printf("ERROR: Failed to read config file %s: %v", configPath, err)
	}
	if err != nil {
		return ""
	}
	return string(data)
}
