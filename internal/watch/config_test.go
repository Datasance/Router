package watch

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const configFileName = "skrouterd.json"

// kubeVolume writes files the way kubelet updates a mounted ConfigMap: the file is a link into
// ..data, and an update replaces only the ..data link. The file itself gets no event.
type kubeVolume struct {
	t       *testing.T
	dir     string
	current string
}

func newKubeVolume(t *testing.T, content string) *kubeVolume {
	v := &kubeVolume{t: t, dir: t.TempDir()}
	v.update(content)
	if err := os.Symlink(filepath.Join("..data", configFileName), v.configPath()); err != nil {
		t.Fatal(err)
	}
	return v
}

func (v *kubeVolume) configPath() string {
	return filepath.Join(v.dir, configFileName)
}

func (v *kubeVolume) update(content string) {
	v.t.Helper()
	newDir, err := os.MkdirTemp(v.dir, "..2026_")
	if err != nil {
		v.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(newDir, configFileName), []byte(content), 0600); err != nil {
		v.t.Fatal(err)
	}
	tmpLink := filepath.Join(v.dir, "..data_tmp")
	if err := os.Symlink(filepath.Base(newDir), tmpLink); err != nil {
		v.t.Fatal(err)
	}
	if err := os.Rename(tmpLink, filepath.Join(v.dir, "..data")); err != nil {
		v.t.Fatal(err)
	}
	if v.current != "" {
		if err := os.RemoveAll(v.current); err != nil {
			v.t.Fatal(err)
		}
	}
	v.current = newDir
}

// startWatch runs ConfigFile and waits for its first read, so that the watch is in place.
func startWatch(t *testing.T, configPath, want string) <-chan string {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	updates := make(chan string, 10)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ConfigFile(ctx, configPath, func(configJSON string) { updates <- configJSON })
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})
	expectUpdate(t, updates, want)
	return updates
}

func expectUpdate(t *testing.T, updates <-chan string, want string) {
	t.Helper()
	select {
	case got := <-updates:
		if got != want {
			t.Fatalf("update = %q, want %q", got, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("no update, want %q", want)
	}
}

func expectNoUpdate(t *testing.T, updates <-chan string) {
	t.Helper()
	select {
	case got := <-updates:
		t.Fatalf("unexpected update %q", got)
	case <-time.After(3 * configDebounceDuration):
	}
}

func TestConfigFileMountedConfigMap(t *testing.T) {
	volume := newKubeVolume(t, "first")
	updates := startWatch(t, volume.configPath(), "first")
	for _, content := range []string{"second", "third"} {
		volume.update(content)
		expectUpdate(t, updates, content)
	}
}

func TestConfigFilePlainFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), configFileName)
	write := func(path, content string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "first")
	updates := startWatch(t, path, "first")

	write(path, "written")
	expectUpdate(t, updates, "written")

	write(path+".new", "replaced")
	if err := os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	expectUpdate(t, updates, "replaced")

	write(filepath.Join(filepath.Dir(path), "other"), "x")
	expectNoUpdate(t, updates)
}

// A slow update must not run at the same time as the next one, or the older content could win.
func TestConfigFileOneUpdateAtATime(t *testing.T) {
	volume := newKubeVolume(t, "first")
	ctx, cancel := context.WithCancel(context.Background())
	started := make(chan string)
	release := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		ConfigFile(ctx, volume.configPath(), func(configJSON string) {
			started <- configJSON
			<-release
		})
	}()
	expectUpdate(t, started, "first")
	volume.update("second")
	expectNoUpdate(t, started)
	release <- struct{}{}
	expectUpdate(t, started, "second")
	cancel()
	release <- struct{}{}
	<-done
}
