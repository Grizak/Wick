package toolchain

import (
	"embed"
	"fmt"
	"hash/fnv"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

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
// the embedded files if they aren't already present.
func CacheDir() (string, error) {
	if err := Init(); err != nil {
		return "", err
	}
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

// Init initializes the cache directory and extracts the embedded libc and runtime files to it.
// It does this asynchronously, so callers should call CacheDir() to wait for the extraction to complete.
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
func Init() error {
	cacheOnce.Do(func() {
		cacheWg.Add(1)
		go func() {
			defer cacheWg.Done()
			cacheDir, cacheErr = initCache()
		}()
	})
	return cacheErr
}

func initCache() (string, error) {
	hash, err := binaryHash()
	if err != nil {
		return "", err
	}
	cacheDir, err := CacheRoot()
	if err != nil {
		return "", err
	}
	cacheDir = filepath.Join(cacheDir, hash, "tools")
	// populate the cache directory with the embedded files if they aren't already present
	if err := extractEmbeddedFiles(cacheDir); err != nil {
		return "", err
	}
	return cacheDir, nil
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

// ExtractEmbeddedFiles extracts the embedded libc and runtime files to the given cache
// directory atomically. If the files are already present, it does nothing.
func extractEmbeddedFiles(cacheDir string) error {
	if _, err := os.Stat(cacheDir); err == nil {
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
	embeddedRuntimeDirs := []string{
		"runtime-linux-amd64", "runtime-linux-arm64",
		"runtime-darwin-amd64", "runtime-darwin-arm64",
		"runtime-windows-amd64", "runtime-windows-arm64",
	}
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

	if err := os.Rename(tmp, cacheDir); err != nil {
		// Another process may have won the race; that's fine.
		if _, statErr := os.Stat(cacheDir); statErr == nil {
			return nil
		}
		return fmt.Errorf("failed to move tools into cache: %w", err)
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
