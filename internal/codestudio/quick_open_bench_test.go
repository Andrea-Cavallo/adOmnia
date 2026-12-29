package codestudio

import (
	"fmt"
	"runtime"
	"testing"
)

// syntheticPaths imitates a large monorepo: deep folders, repeated file names, some uppercase.
func syntheticPaths(count int) []string {
	paths := make([]string, count)
	for index := range paths {
		paths[index] = fmt.Sprintf("services/svc%03d/src/main/java/com/example/module%02d/feature%02d/Handler%05d.java", index%200, index%37, index%53, index)
	}
	return paths
}

func benchmarkIndex(paths []string) []indexedFile {
	files := make([]indexedFile, 0, len(paths))
	for _, path := range paths {
		files = append(files, newIndexedFile(path))
	}
	return files
}

// BenchmarkQuickOpenIndexMemory reports the heap the index keeps, on top of the paths themselves.
func BenchmarkQuickOpenIndexMemory(b *testing.B) {
	paths := syntheticPaths(100_000)
	var before, after runtime.MemStats
	for b.Loop() {
		runtime.GC()
		runtime.ReadMemStats(&before)
		files := benchmarkIndex(paths)
		runtime.GC()
		runtime.ReadMemStats(&after)
		b.ReportMetric(float64(after.HeapAlloc-before.HeapAlloc)/(1<<20), "MiB-retained")
		runtime.KeepAlive(files)
	}
}

// BenchmarkQuickOpenQuery measures one keystroke on an index that is ready.
func BenchmarkQuickOpenQuery(b *testing.B) {
	for _, size := range []int{20_000, 100_000} {
		manager := NewDocumentManager()
		project := Project{RealPath: "bench-root"}
		manager.files.byRoot[project.RealPath] = benchmarkIndex(syntheticPaths(size))
		for _, query := range []struct{ name, text string }{{"empty", ""}, {"one_letter", "h"}, {"name", "Handler00042"}, {"subsequence", "svc042h99"}, {"none", "zzzqqq"}} {
			b.Run(fmt.Sprintf("files_%d/%s", size, query.name), func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					if _, err := manager.QuickOpen(project, query.text, 100); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}
