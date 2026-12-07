package toolchain

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestExtractEmbeddedFilesRepairsCache(t *testing.T) {
	cacheDir := filepath.Join(t.TempDir(), "tools")
	if err := extractEmbeddedFiles(cacheDir); err != nil {
		t.Fatal(err)
	}

	corruptFile := filepath.Join(cacheDir, "libc", "linux_amd64", "libm.a")
	if err := os.WriteFile(corruptFile, []byte("corrupt"), 0644); err != nil {
		t.Fatal(err)
	}
	missingFile := filepath.Join(cacheDir, "libc", "linux_amd64", "crt1.o")
	if err := os.Remove(missingFile); err != nil {
		t.Fatal(err)
	}
	extraFile := filepath.Join(cacheDir, "libc", "windows_arm64", "ctor.o")
	if err := os.WriteFile(extraFile, []byte("stale"), 0644); err != nil {
		t.Fatal(err)
	}

	if err := extractEmbeddedFiles(cacheDir); err != nil {
		t.Fatal(err)
	}
	matches, err := cacheMatches(cacheDir)
	if err != nil {
		t.Fatal(err)
	}
	if !matches {
		t.Fatal("cache does not match the embedded files after repair")
	}
}

func TestEvictCacheKeepsFiveMostRecentGenerations(t *testing.T) {
	root := t.TempDir()
	generations := createTestCacheGenerations(t, root, 7)

	if err := evictCache(root, generations[6]); err != nil {
		t.Fatal(err)
	}
	for i, generation := range generations {
		_, err := os.Stat(generation)
		if i < 2 && !os.IsNotExist(err) {
			t.Errorf("old generation %s was not evicted", generation)
		}
		if i >= 2 && err != nil {
			t.Errorf("recent generation %s was evicted: %v", generation, err)
		}
	}
}

func TestEvictCachePreservesGenerationInUseByAnotherProcess(t *testing.T) {
	root := t.TempDir()
	generations := createTestCacheGenerations(t, root, 6)
	lockDir := filepath.Join(root, ".locks")
	if err := os.MkdirAll(lockDir, 0700); err != nil {
		t.Fatal(err)
	}
	activeLock, acquired, err := acquireCacheFileLock(
		filepath.Join(lockDir, filepath.Base(generations[0])+".lock"), false, false,
	)
	if err != nil {
		t.Fatal(err)
	}
	if !acquired {
		t.Fatal("failed to acquire shared cache lock")
	}
	t.Cleanup(func() {
		if err := activeLock.Close(); err != nil {
			t.Error(err)
		}
	})

	if err := evictCache(root, generations[5]); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(generations[0]); err != nil {
		t.Fatalf("active generation was evicted: %v", err)
	}
	if _, err := os.Stat(generations[1]); !os.IsNotExist(err) {
		t.Fatalf("expected next-oldest inactive generation to be evicted, got %v", err)
	}
}

func createTestCacheGenerations(t *testing.T, root string, count int) []string {
	t.Helper()
	generations := make([]string, count)
	for i := range generations {
		generations[i] = filepath.Join(root, fmt.Sprintf("generation-%02d", i))
		if err := os.MkdirAll(filepath.Join(generations[i], "tools"), 0755); err != nil {
			t.Fatal(err)
		}
		modTime := time.Unix(int64(i+1), 0)
		if err := os.Chtimes(generations[i], modTime, modTime); err != nil {
			t.Fatal(err)
		}
	}
	return generations
}
