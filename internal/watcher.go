package internal

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/fsnotify/fsnotify"
)

type Watcher struct {
	syncChan chan SyncEvent
	dirName  string
	watcher  *fsnotify.Watcher
}

// NewWatcher creates a watcher and registers the initial directory tree before
// returning. Startup errors are returned synchronously so callers don't run
// under the assumption that file watching is active when it isn't.
func NewWatcher(syncChan chan SyncEvent, dirName string) (*Watcher, error) {
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}

	resolvedPath, err := filepath.EvalSymlinks(dirName)
	if err != nil {
		_ = watcher.Close()
		return nil, fmt.Errorf("unable to access watcher path %q: %w", dirName, err)
	}

	info, err := os.Stat(resolvedPath)
	if err != nil {
		_ = watcher.Close()
		return nil, fmt.Errorf("unable to access watcher path %q: %w", dirName, err)
	}
	if !info.IsDir() {
		_ = watcher.Close()
		return nil, fmt.Errorf("watcher path %q is not a directory", dirName)
	}

	w := &Watcher{
		syncChan: syncChan,
		dirName:  resolvedPath,
		watcher:  watcher,
	}

	// Register the complete initial tree before reporting success. This lets
	// callers fail startup rather than silently running without file watching.
	if err := w.addRecursively(resolvedPath); err != nil {
		_ = watcher.Close()
		return nil, fmt.Errorf("unable to initialize watcher for %q: %w", dirName, err)
	}

	return w, nil
}

func (watcher *Watcher) addRecursively(rootPath string) error {
	return filepath.WalkDir(rootPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if !d.IsDir() {
			return nil
		}

		if !slices.Contains(watcher.watcher.WatchList(), path) {
			err = watcher.watcher.Add(path)
			if err != nil {
				return fmt.Errorf("failed to watch %s: %w", path, err)
			}
			slog.Debug("Watching path", "path", path)
		}

		return nil
	})
}

func (watcher *Watcher) removeRecursive(path string) {
	for _, watchedPath := range watcher.watcher.WatchList() {
		if watchedPath == path || strings.HasPrefix(watchedPath, path+string(filepath.Separator)) {
			_ = watcher.watcher.Remove(watchedPath)
			slog.Debug("Unwatching path", "path", watchedPath)
		}
	}

}

// sendEvent forwards an event to the sync channel, giving up if the context is
// cancelled first. This keeps Run responsive during shutdown even when the
// receiver has stopped consuming events. It returns false when the send was
// abandoned due to cancellation.
func (watcher *Watcher) sendEvent(ctx context.Context, event SyncEvent) bool {
	select {
	case watcher.syncChan <- event:
		return true
	case <-ctx.Done():
		return false
	}
}

func (watcher *Watcher) handleEvent(ctx context.Context, event fsnotify.Event) {
	switch {
	case event.Has(fsnotify.Create):
		slog.Debug("Created/Moved", "name", event.Name)

		fi, err := os.Stat(event.Name)
		if err == nil && fi.IsDir() {
			if err := watcher.addRecursively(event.Name); err != nil {
				slog.Error("Error adding recursive watches to new dir", "error", err)
			}
		}

		watcher.sendEvent(ctx, SyncEvent{
			Filename: event.Name,
			Type:     SyncEventCreated,
			Origin:   OriginWatcher,
		})
	case event.Has(fsnotify.Remove), event.Has(fsnotify.Rename):
		isWatched := slices.Contains(watcher.watcher.WatchList(), event.Name)
		if isWatched {
			slog.Debug("Removed/Moved Out", "name", event.Name)
			watcher.removeRecursive(event.Name)
		} else {
			slog.Debug("File changed/removed:", "name", event.Name)
		}

		watcher.sendEvent(ctx, SyncEvent{
			Filename: event.Name,
			Type:     SyncEventDeleted,
			Origin:   OriginWatcher,
		})

	case event.Has(fsnotify.Write):
		slog.Debug("Modified file", "name", event.Name)

		watcher.sendEvent(ctx, SyncEvent{
			Filename: event.Name,
			Type:     SyncEventModified,
			Origin:   OriginWatcher,
		})
	}
}

func (watcher *Watcher) Run(ctx context.Context) {
	// Initial recursive watches were installed by NewWatcher, so startup
	// errors are returned synchronously before this event loop is launched.
	// Release the underlying fsnotify watcher (inotify descriptor) on exit;
	// Close also closes the Events channel observed below.
	defer watcher.watcher.Close()

	for {
		select {
		case event, ok := <-watcher.watcher.Events:
			if !ok {
				return
			}
			watcher.handleEvent(ctx, event)

		case err, ok := <-watcher.watcher.Errors:
			if !ok {
				return
			}
			slog.Error("Watcher error", "error", err)

		case <-ctx.Done():
			slog.Info("Watcher Run loop stopped by context", "reason", ctx.Err())
			return
		}
	}
}
