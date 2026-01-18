package deduplicator

import (
	"runtime"
	"sort"
	"sync"
)

func parallelMergeSort(lines []string, maxCores int) {
	// Determine number of CPU cores to use
	var numCPU int = 1
	if maxCores > 1 {
		numCPU = maxCores
	} else {
		numCPU = runtime.NumCPU()
	}

	// If data size is small or only one core, use standard sort
	if len(lines) < 10000 || numCPU == 1 {
		sort.Strings(lines)
		return
	}

	// Split into chunks for parallel sorting
	chunkSize := (len(lines) + numCPU - 1) / numCPU
	chunks := make([][]string, 0, numCPU)

	for i := 0; i < len(lines); i += chunkSize {
		end := min(i+chunkSize, len(lines))
		chunks = append(chunks, lines[i:end])
	}

	// Sort chunks in parallel
	var wg sync.WaitGroup
	for i := range chunks {
		wg.Add(1)
		go func(chunk []string) {
			defer wg.Done()
			sort.Strings(chunk)
		}(chunks[i])
	}
	wg.Wait()

	// Need temporary buffer for merge to avoid overwriting source data
	temp := make([]string, len(lines))
	kWayMerge(temp, chunks)
	copy(lines, temp)
}

func kWayMerge(dst []string, chunks [][]string) {
	indices := make([]int, len(chunks))
	pos := 0

	for {
		minIdx := -1
		var minVal string

		// Find minimum across all chunks
		for i, chunk := range chunks {
			if indices[i] < len(chunk) {
				if minIdx == -1 || chunk[indices[i]] < minVal {
					minVal = chunk[indices[i]]
					minIdx = i
				}
			}
		}

		if minIdx == -1 {
			break
		}

		dst[pos] = minVal
		pos++
		indices[minIdx]++
	}
}

func deduplicateSorted(lines []string, sorted bool) []string {
	if len(lines) == 0 {
		return lines
	}

	if sorted {
		// O(n) deduplication on sorted data
		uniqueLines := make([]string, 0, len(lines))
		uniqueLines = append(uniqueLines, lines[0])

		for i := 1; i < len(lines); i++ {
			if lines[i] != lines[i-1] {
				uniqueLines = append(uniqueLines, lines[i])
			}
		}
		return uniqueLines
	}

	// Fallback for unsorted
	seen := make(map[string]struct{}, len(lines))
	uniqueLines := make([]string, 0, len(lines))

	for _, line := range lines {
		if _, exists := seen[line]; !exists {
			seen[line] = struct{}{}
			uniqueLines = append(uniqueLines, line)
		}
	}
	return uniqueLines
}
