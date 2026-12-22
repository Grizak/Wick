package toolchain

import (
	"bytes"
	"embed"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// maxCacheGenerations bounds the number of versioned tools caches retained.
const maxCacheGenerations = 5
const cacheRepairLockWait = 5 * time.Second

//go:embed libc
var embeddedLibc embed.FS

//go:embed runtime
var embeddedRuntime embed.FS

//go:embed std
var embeddedStdlib embed.FS

var (
	cacheOnce sync.Once
	cacheWg   sync.WaitGroup
	cacheDir  string
	cacheErr  error
	// Keep the current generation locked for this process's lifetime.
	cacheUsageLock *cacheFileLock

	embeddedRuntimeDirs = []string{
		"runtime-linux-amd64", "runtime-linux-arm64",
		"runtime-darwin-amd64", "runtime-darwin-arm64",
		"runtime-windows-amd64", "runtime-windows-arm64",
	}
)

func CacheDirRoot() (string, error) {
	return os.UserCacheDir()
}

func CacheRoot() (string, error) {
	root, err := CacheDirRoot()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "wick"), nil
}

// CacheDir returns this build's extracted tools directory, e.g.
// ~/.cache/wick/3f2a9c1d0b7e4a55/tools. On first use in a process it extracts
// or repairs the embedded files in the cache.
func CacheDir() (string, error) {
	Init()
	cacheWg.Wait()
	return cacheDir, cacheErr
}

// LibcCacheDir returns e.g. ~/.cache/wick/tools/libc/linux_amd64
func LibcCacheDir(platform string) (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "libc", platform), nil
}

// RuntimeCacheDir returns e.g. ~/.cache/wick/tools/runtime/linux_amd64
func RuntimeCacheDir(platform string) (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "runtime", platform), nil
}

// LibcDir is what Link() should call.
// platform is your existing style: linux_amd64, darwin_arm64, windows_amd64, etc.
func LibcDir(platform string) (string, error) {
	return LibcCacheDir(platform)
}

func RuntimeDir(platform string) (string, error) {
	return RuntimeCacheDir(platform)
}

func RuntimeLibPath(platform string) (string, error) {
	dir, err := RuntimeDir(platform)
	if err != nil {
		return "", err
	}
	libPath := filepath.Join(dir, "lib")
	return libPath, nil
}

func RuntimeIncludePath(platform string) (string, error) {
	dir, err := RuntimeDir(platform)
	if err != nil {
		return "", err
	}
	includePath := filepath.Join(dir, "include")
	return includePath, nil
}

func RuntimeLibFile(platform string) (string, error) {
	dir, err := RuntimeLibPath(platform)
	if err != nil {
		return "", err
	}
	libFile := filepath.Join(dir, "libwick_runtime.a")
	return libFile, nil
}

func StdlibPath() (string, error) {
	dir, err := CacheDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "std"), nil
}

// Init initializes the cache directory and validates or extracts the embedded files.
// It does this asynchronously, so callers should call CacheDir() to wait for initialization.
// Should look like this:
// ~/.cache/wick/<hash>/tools/
// ├── libc
// │   ├── darwin_amd64
// │   │   ├── libSystem.B.tbd
// │   │   └── libSystem.tbd
// │   ├── darwin_arm64
// │   │   ├── libSystem.B.tbd
// │   │   └── libSystem.tbd
// │   ├── linux_amd64
// │   │   ├── crt1.o
// │   │   ├── crti.o
// │   │   ├── crtn.o
// │   │   ├── libc.a
// │   │   └── libm.a
// │   ├── linux_arm64
// │   │   ├── crt1.o
// │   │   ├── crti.o
// │   │   ├── crtn.o
// │   │   ├── libc.a
// │   │   └── libm.a
// │   ├── windows_amd64
// │   │   ├── crt2.o
// │   │   ├── crtend.o
// │   │   ├── libgcc.a
// │   │   ├── libkernel32.a
// │   │   ├── libmingw32.a
// │   │   ├── libmingwex.a
// │   │   ├── libmsvcrt.a
// │   │   └── libucrt.a
// │   └── windows_arm64
// │       ├── crt2.o
// │       ├── crtend.o
// │       ├── libgcc.a
// │       ├── libkernel32.a
// │       ├── libmingw32.a
// │       ├── libmingwex.a
// │       ├── libmsvcrt.a
// │       └── libucrt.a
// ├── runtime
// │   ├── linux_amd64
// │   │   ├── include
// │   │   │   └── runtime.h
// │   │   └── lib
// │   │       └── libwick_runtime.a
// │   ├── linux_arm64
// │   │   ├── include
// │   │   │   └── runtime.h
// │   │   └── lib
// │   │       └── libwick_runtime.a
// │   ├── darwin_amd64
// │   │   ├── include
// │   │   │   └── runtime.h
// │   │   └── lib
// │   │       └── libwick_runtime.a
// │   ├── darwin_arm64
// │   │   ├── include
// │   │   │   └── runtime.h
// │   │   └── lib
// │   │       └── libwick_runtime.a
// │   ├── windows_amd64
// │   │   ├── include
// │   │   │   └── runtime.h
// │   │   └── lib
// │   │       └── libwick_runtime.a
// │   └── windows_arm64
// │       ├── include
// │       │   └── runtime.h
// │       └── lib
// │           └── libwick_runtime.a
// └── std
//
//	└── fmt
//	    └── fmt.wk
//
// 29 directories, 43 files
func Init() {
	cacheOnce.Do(func() {
		cacheWg.Add(1)
		go func() {
			defer cacheWg.Done()
			cacheDir, cacheErr = initCache()
		}()
	})
}

func initCache() (string, error) {
	hash, err := binaryHash()
	if err != nil {
		return "", err
	}
	root, err := CacheRoot()
	if err != nil {
		return "", err
	}
	generationDir := filepath.Join(root, hash)
	if err := os.MkdirAll(generationDir, 0755); err != nil {
		return "", err
	}
	lockDir := filepath.Join(root, ".locks")
	if err := os.MkdirAll(lockDir, 0700); err != nil {
		return "", err
	}
	lockPath := filepath.Join(lockDir, hash+".lock")
	cacheDir := filepath.Join(generationDir, "tools")

	// Fast path: if the cache is already valid, a shared lock is enough.
	// Taking the exclusive lock here would block until every other Wick
	// process using this generation exits (e.g. a running LSP server),
	// even though no repair is needed.
	usageLock, acquired, err := acquireCacheFileLock(lockPath, false, false)
	if err != nil {
		return "", err
	}
	if !acquired {
		return "", fmt.Errorf("failed to acquire cache use lock for %s", generationDir)
	}

	matches, err := cacheMatches(cacheDir)
	if err != nil {
		if closeErr := usageLock.Close(); closeErr != nil {
			return "", fmt.Errorf("%w; failed to release cache use lock: %v", err, closeErr)
		}
		return "", err
	}

	if !matches {
		// Cache needs repair. Release the shared lock first: flock locks
		// on separate fds conflict even within the same process, so we
		// cannot upgrade in place while holding it.
		if err := usageLock.Close(); err != nil {
			return "", fmt.Errorf("failed to release cache use lock: %w", err)
		}

		// Serialize repair independently from lifetime usage. A process that
		// arrives after another process repaired the files can then recheck and
		// take a shared usage lock even while that process is still running.
		repairLock, acquired, err := acquireCacheFileLock(filepath.Join(lockDir, hash+".repair.lock"), true, false)
		if err != nil {
			return "", err
		}
		if !acquired {
			return "", fmt.Errorf("failed to acquire cache repair lock for %s", generationDir)
		}

		// Protect the generation while validating it. Eviction takes the
		// exclusive usage lock and could otherwise remove files mid-walk.
		usageLock, acquired, err = acquireCacheFileLock(lockPath, false, false)
		if err != nil {
			if closeErr := repairLock.Close(); closeErr != nil {
				return "", fmt.Errorf("%w; failed to release cache repair lock: %v", err, closeErr)
			}
			return "", err
		}
		if !acquired {
			if closeErr := repairLock.Close(); closeErr != nil {
				return "", fmt.Errorf("failed to release cache repair lock: %w", closeErr)
			}
			return "", fmt.Errorf("failed to acquire cache use lock for %s", generationDir)
		}
		matches, err = cacheMatches(cacheDir)
		if err != nil {
			usageCloseErr := usageLock.Close()
			if closeErr := repairLock.Close(); closeErr != nil {
				return "", fmt.Errorf("%w; failed to release cache use lock: %v; failed to release cache repair lock: %v", err, usageCloseErr, closeErr)
			}
			if usageCloseErr != nil {
				return "", fmt.Errorf("%w; failed to release cache use lock: %v", err, usageCloseErr)
			}
			return "", err
		}
		if !matches {
			// Drop the shared lock before requesting exclusive access for repair.
			if err := usageLock.Close(); err != nil {
				if closeErr := repairLock.Close(); closeErr != nil {
					return "", fmt.Errorf("failed to release cache use lock: %v; failed to release cache repair lock: %w", err, closeErr)
				}
				return "", fmt.Errorf("failed to release cache use lock: %w", err)
			}
			usageLock = nil
			initLock, acquired, err := acquireCacheUsageExclusiveWithTimeout(lockPath)
			if err != nil {
				if closeErr := repairLock.Close(); closeErr != nil {
					return "", fmt.Errorf("%w; failed to release cache repair lock: %v", err, closeErr)
				}
				return "", err
			}
			if !acquired {
				if closeErr := repairLock.Close(); closeErr != nil {
					return "", fmt.Errorf("failed to release cache repair lock: %w", closeErr)
				}
				return "", fmt.Errorf("timed out after %s waiting for active users of mismatched cache %s; cache repair was not performed", cacheRepairLockWait, generationDir)
			}
			if err := extractEmbeddedFiles(cacheDir); err != nil {
				closeErr := initLock.Close()
				repairCloseErr := repairLock.Close()
				if closeErr != nil || repairCloseErr != nil {
					return "", fmt.Errorf("%w; failed to release cache locks: usage=%v repair=%v", err, closeErr, repairCloseErr)
				}
				return "", err
			}
			if err := initLock.Close(); err != nil {
				if closeErr := repairLock.Close(); closeErr != nil {
					return "", fmt.Errorf("failed to release cache initialization lock: %v; failed to release repair lock: %w", err, closeErr)
				}
				return "", fmt.Errorf("failed to release cache initialization lock: %w", err)
			}
		}
		if err := repairLock.Close(); err != nil {
			return "", fmt.Errorf("failed to release cache repair lock: %w", err)
		}

		if usageLock == nil {
			// Hold a shared lock while this process uses the repaired cache.
			usageLock, acquired, err = acquireCacheFileLock(lockPath, false, false)
			if err != nil {
				return "", err
			}
			if !acquired {
				return "", fmt.Errorf("failed to acquire cache use lock for %s", generationDir)
			}
		}
	}

	cacheUsageLock = usageLock
	releaseCacheLock := func(cause error) (string, error) {
		if err := usageLock.Close(); err != nil {
			cacheUsageLock = nil
			return "", fmt.Errorf("%v; failed to release cache use lock: %w", cause, err)
		}
		cacheUsageLock = nil
		return "", cause
	}

	now := time.Now()
	if err := os.Chtimes(generationDir, now, now); err != nil {
		return releaseCacheLock(err)
	}
	if err := evictCache(root, generationDir); err != nil {
		return releaseCacheLock(err)
	}
	return cacheDir, nil
}

func acquireCacheUsageExclusiveWithTimeout(lockPath string) (*cacheFileLock, bool, error) {
	deadline := time.Now().Add(cacheRepairLockWait)
	for {
		lock, acquired, err := acquireCacheFileLock(lockPath, true, true)
		if err != nil || acquired {
			return lock, acquired, err
		}
		if time.Now().After(deadline) {
			return nil, false, nil
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func binaryHash() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	return hashFile(exe)
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := fnv.New64a()
	_, err = io.Copy(h, f)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%x", h.Sum64()), nil
}

// ExtractEmbeddedFiles extracts or repairs the embedded files in the cache directory.
func extractEmbeddedFiles(cacheDir string) error {
	matches, err := cacheMatches(cacheDir)
	if err != nil {
		return err
	}
	if matches {
		return nil
	}
	parent := filepath.Dir(cacheDir)
	if err := os.MkdirAll(parent, 0755); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(parent, "tools-tmp-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	// The embed paths include the directory name, so the runtime files live at
	// "runtime/runtime-linux-amd64/...". fs.Sub gives us a view rooted at that
	// subdirectory, so only its contents are copied.
	for _, dir := range embeddedRuntimeDirs {
		platform := strings.ReplaceAll(strings.TrimPrefix(dir, "runtime-"), "-", "_")
		src, err := fs.Sub(embeddedRuntime, "runtime/"+dir)
		if err != nil {
			return err
		}
		if err := copyFS(src, filepath.Join(tmp, "runtime", platform)); err != nil {
			return err
		}
	}

	for _, efs := range []embed.FS{embeddedLibc, embeddedStdlib} {
		if err := copyFS(efs, tmp); err != nil {
			return err
		}
	}

	if err := replaceCache(tmp, cacheDir); err != nil {
		return fmt.Errorf("failed to move tools into cache: %w", err)
	}
	return nil
}

func cacheMatches(cacheDir string) (bool, error) {
	info, err := os.Stat(cacheDir)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.IsDir() {
		return false, nil
	}

	actual := make(map[string]bool)
	err = filepath.WalkDir(cacheDir, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == cacheDir || entry.IsDir() {
			return nil
		}
		relative, err := filepath.Rel(cacheDir, path)
		if err != nil {
			return err
		}
		actual[filepath.ToSlash(relative)] = entry.Type().IsRegular()
		return nil
	})
	if err != nil {
		return false, err
	}

	expected := make(map[string]struct{})
	matches := true
	checkFS := func(src fs.FS, dest string) error {
		return fs.WalkDir(src, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() {
				return err
			}

			relative := filepath.ToSlash(filepath.Join(dest, filepath.FromSlash(path)))
			expected[relative] = struct{}{}
			if !actual[relative] {
				matches = false
				return nil
			}

			want, err := fs.ReadFile(src, path)
			if err != nil {
				return err
			}
			got, err := os.ReadFile(filepath.Join(cacheDir, filepath.FromSlash(relative)))
			if err != nil {
				if os.IsNotExist(err) {
					matches = false
					return nil
				}
				return err
			}
			if !bytes.Equal(got, want) {
				matches = false
			}
			return nil
		})
	}

	for _, dir := range embeddedRuntimeDirs {
		platform := strings.ReplaceAll(strings.TrimPrefix(dir, "runtime-"), "-", "_")
		src, err := fs.Sub(embeddedRuntime, "runtime/"+dir)
		if err != nil {
			return false, err
		}
		if err := checkFS(src, filepath.Join("runtime", platform)); err != nil {
			return false, err
		}
	}
	for _, efs := range []embed.FS{embeddedLibc, embeddedStdlib} {
		if err := checkFS(efs, "."); err != nil {
			return false, err
		}
	}

	if len(actual) != len(expected) {
		matches = false
	}
	return matches, nil
}

func replaceCache(tmp, cacheDir string) error {
	parent := filepath.Dir(cacheDir)
	backup, err := os.MkdirTemp(parent, "tools-old-*")
	if err != nil {
		return err
	}
	if err := os.Remove(backup); err != nil {
		return err
	}

	if err := os.Rename(cacheDir, backup); err != nil {
		if os.IsNotExist(err) {
			installErr := os.Rename(tmp, cacheDir)
			if installErr == nil {
				return nil
			}
			matches, checkErr := cacheMatches(cacheDir)
			if checkErr != nil {
				return fmt.Errorf("cache installation failed (%v), and checking the concurrent cache failed: %w", installErr, checkErr)
			}
			if matches {
				return nil
			}
			return installErr
		}
		return err
	}

	if err := os.Rename(tmp, cacheDir); err != nil {
		if matches, checkErr := cacheMatches(cacheDir); checkErr == nil && matches {
			if cleanupErr := os.RemoveAll(backup); cleanupErr != nil {
				return cleanupErr
			}
			return nil
		}
		if restoreErr := os.Rename(backup, cacheDir); restoreErr != nil {
			return fmt.Errorf("cache replacement failed (%v), and restoring the previous cache failed: %w", err, restoreErr)
		}
		return err
	}

	return os.RemoveAll(backup)
}

// evictCache prunes least-recently-used inactive generations toward the configured
// limit. Generations in use by another process are skipped.
func evictCache(root, currentGeneration string) error {
	entries, err := os.ReadDir(root)
	if err != nil {
		return err
	}

	type generation struct {
		path    string
		name    string
		modTime time.Time
	}
	generations := make([]generation, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || entry.Name() == ".locks" {
			continue
		}
		path := filepath.Join(root, entry.Name())
		toolsInfo, err := os.Stat(filepath.Join(path, "tools"))
		if os.IsNotExist(err) || (err == nil && !toolsInfo.IsDir()) {
			continue
		}
		if err != nil {
			return err
		}
		info, err := entry.Info()
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		generations = append(generations, generation{
			path:    path,
			name:    entry.Name(),
			modTime: info.ModTime(),
		})
	}
	if len(generations) <= maxCacheGenerations {
		return nil
	}

	sort.Slice(generations, func(i, j int) bool {
		return generations[i].modTime.Before(generations[j].modTime)
	})
	lockDir := filepath.Join(root, ".locks")
	if err := os.MkdirAll(lockDir, 0700); err != nil {
		return err
	}
	remaining := len(generations)
	for _, candidate := range generations {
		if remaining <= maxCacheGenerations {
			break
		}
		if candidate.path == currentGeneration {
			continue
		}
		lock, acquired, err := acquireCacheFileLock(
			filepath.Join(lockDir, candidate.name+".lock"), true, true,
		)
		if err != nil {
			return err
		}
		if !acquired {
			continue
		}
		removeErr := os.RemoveAll(candidate.path)
		unlockErr := lock.Close()
		if removeErr != nil {
			return removeErr
		}
		if unlockErr != nil {
			return unlockErr
		}
		remaining--
	}
	return nil
}

// copyFS copies every file in src into dst, preserving relative paths.
func copyFS(src fs.FS, dst string) error {
	return fs.WalkDir(src, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(src, path)
		if err != nil {
			return err
		}
		dest := filepath.Join(dst, path)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			return err
		}
		return os.WriteFile(dest, data, 0644)
	})
}
