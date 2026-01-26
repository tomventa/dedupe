package deduplicator

import (
	"bufio"
	"container/heap"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tomventa/dedupe/internals/utils"
	"github.com/tomventa/dedupe/models"
)

const (
	targetOutputFileSize = 200 * 1024 * 1024 // 200MB target per output file
	writeBufferSize      = 200 * 1024 * 1024 // 200MB write buffer
	saveStateEveryLines  = 500_000_000       // Save state (checkpoint) every 500M lines
	printStatsEveryLines = 2_000_000         // Print stats every 2M lines
	stateFileName        = "job_resumer.json"
)

// JobState tracks progress for resumability
type JobState struct {
	InputFiles         []string `json:"input_files"`
	OutputDir          string   `json:"output_dir"`
	OutputPrefix       string   `json:"output_prefix"`
	CurrentOutputNum   int      `json:"current_output_num"`
	LastWrittenLine    string   `json:"last_written_line"`
	TotalLinesRead     int64    `json:"total_lines_read"`
	UniqueLinesWritten int64    `json:"unique_lines_written"`
	SkippedLines       int64    `json:"skipped_lines"`
	DuplicatesRemoved  int64    `json:"duplicates_removed"`
	TotalInputSize     int64    `json:"total_input_size"`
	BytesProcessed     int64    `json:"bytes_processed"`
	StartTime          string   `json:"start_time"`
	LastUpdateTime     string   `json:"last_update_time"`
	Completed          bool     `json:"completed"`
}

// fileReader wraps a buffered reader with its current line for the heap
type fileReader struct {
	file        *os.File
	reader      *bufio.Reader
	currentLine string
	filePath    string
	index       int // original index for stable sorting
	exhausted   bool
	lineLength  int // track bytes for progress estimation
}

// minHeap implements heap.Interface for k-way merge
type minHeap []*fileReader

func (h minHeap) Len() int { return len(h) }
func (h minHeap) Less(i, j int) bool {
	if h[i].currentLine == h[j].currentLine {
		return h[i].index < h[j].index // stable sort by index
	}
	return h[i].currentLine < h[j].currentLine
}
func (h minHeap) Swap(i, j int) { h[i], h[j] = h[j], h[i] }

func (h *minHeap) Push(x any) {
	*h = append(*h, x.(*fileReader))
}

func (h *minHeap) Pop() any {
	old := *h
	n := len(old)
	x := old[n-1]
	old[n-1] = nil // avoid memory leak
	*h = old[0 : n-1]
	return x
}

// outputWriter manages writing to output files with automatic rotation
type outputWriter struct {
	outputDir       string
	outputPrefix    string
	currentFile     *os.File
	writer          *bufio.Writer
	currentFileNum  int
	currentFileSize int64
	targetSize      int64
	mu              sync.Mutex
}

func newOutputWriter(outputDir, prefix string, startNum int, targetSize int64) *outputWriter {
	return &outputWriter{
		outputDir:      outputDir,
		outputPrefix:   prefix,
		currentFileNum: startNum,
		targetSize:     targetSize,
	}
}

func (ow *outputWriter) getOutputFilePath() string {
	return filepath.Join(ow.outputDir, fmt.Sprintf("%s_%06d.txt", ow.outputPrefix, ow.currentFileNum))
}

func (ow *outputWriter) ensureOpen() error {
	if ow.currentFile != nil {
		return nil
	}

	path := ow.getOutputFilePath()
	file, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("failed to create output file %s: %w", path, err)
	}

	ow.currentFile = file
	ow.writer = bufio.NewWriterSize(file, writeBufferSize)
	ow.currentFileSize = 0
	return nil
}

func (ow *outputWriter) WriteLine(line string) error {
	ow.mu.Lock()
	defer ow.mu.Unlock()

	if err := ow.ensureOpen(); err != nil {
		return err
	}

	lineBytes := len(line) + 1 // +1 for newline
	_, err := ow.writer.WriteString(line + "\n")
	if err != nil {
		return err
	}

	ow.currentFileSize += int64(lineBytes)

	// Rotate file if it exceeds target size
	if ow.currentFileSize >= ow.targetSize {
		if err := ow.rotateFile(); err != nil {
			return err
		}
	}

	return nil
}

func (ow *outputWriter) rotateFile() error {
	if ow.writer != nil {
		if err := ow.writer.Flush(); err != nil {
			return err
		}
	}
	if ow.currentFile != nil {
		if err := ow.currentFile.Close(); err != nil {
			return err
		}
	}

	ow.currentFileNum++
	ow.currentFile = nil
	ow.writer = nil
	ow.currentFileSize = 0

	return nil
}

func (ow *outputWriter) Close() error {
	ow.mu.Lock()
	defer ow.mu.Unlock()

	if ow.writer != nil {
		if err := ow.writer.Flush(); err != nil {
			return err
		}
	}
	if ow.currentFile != nil {
		return ow.currentFile.Close()
	}
	return nil
}

func (ow *outputWriter) CurrentFileNum() int {
	ow.mu.Lock()
	defer ow.mu.Unlock()
	return ow.currentFileNum
}

// Stats for progress tracking
type progressStats struct {
	totalLinesRead     atomic.Int64
	uniqueLinesWritten atomic.Int64
	duplicatesRemoved  atomic.Int64
	skippedLines       atomic.Int64
	bytesProcessed     atomic.Int64
	totalInputSize     int64
	startTime          time.Time
	lastPrintTime      time.Time
	mu                 sync.Mutex
}

func (ps *progressStats) shouldPrint() bool {
	ps.mu.Lock()
	defer ps.mu.Unlock()

	if time.Since(ps.lastPrintTime) < 2*time.Second {
		return false
	}
	ps.lastPrintTime = time.Now()
	return true
}

func (ps *progressStats) print() {
	linesRead := ps.totalLinesRead.Load()
	uniqueWritten := ps.uniqueLinesWritten.Load()
	duplicates := ps.duplicatesRemoved.Load()
	bytesProc := ps.bytesProcessed.Load()
	skipped := ps.skippedLines.Load()

	elapsed := time.Since(ps.startTime)
	linesPerSec := float64(linesRead) / elapsed.Seconds()

	var duplicatePercent float64
	if linesRead > 0 {
		duplicatePercent = float64(duplicates) / float64(linesRead) * 100
	}

	var progressPercent float64
	var eta string
	if ps.totalInputSize > 0 && bytesProc > 0 {
		progressPercent = float64(bytesProc) / float64(ps.totalInputSize) * 100
		remainingBytes := ps.totalInputSize - bytesProc
		bytesPerSec := float64(bytesProc) / elapsed.Seconds()
		if bytesPerSec > 0 {
			remainingSec := float64(remainingBytes) / bytesPerSec
			eta = formatDuration(time.Duration(remainingSec) * time.Second)
		}
	}

	utils.PrintInfo(
		"[CrossFile] Lines read: %s | Unique: %s | Duplicates: %s (%.2f%%) | Skipped: %s | Progress: %.1f%% | Speed: %s lines/s | Elapsed: %s | ETA: %s",
		utils.GetFormattedNumber(int(linesRead)),
		utils.GetFormattedNumber(int(uniqueWritten)),
		utils.GetFormattedNumber(int(duplicates)),
		duplicatePercent,
		utils.GetFormattedNumber(int(skipped)),
		progressPercent,
		utils.GetFormattedNumber(int(linesPerSec)),
		formatDuration(elapsed),
		eta,
	)
}

func formatDuration(d time.Duration) string {
	if d < time.Second {
		return fmt.Sprintf("%dms", d.Milliseconds())
	}

	hours := int(d.Hours())
	minutes := int(d.Minutes()) % 60
	seconds := int(d.Seconds()) % 60

	if hours > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, minutes, seconds)
	} else if minutes > 0 {
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	}
	return fmt.Sprintf("%ds", seconds)
}

// loadJobState loads existing job state from file
func loadJobState(outputDir string) (*JobState, error) {
	path := filepath.Join(outputDir, stateFileName)
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}

	var state JobState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, err
	}

	return &state, nil
}

// saveJobState saves current job state to file
func saveJobState(state *JobState, outputDir string) error {
	state.LastUpdateTime = time.Now().Format(time.RFC3339)

	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}

	path := filepath.Join(outputDir, stateFileName)
	tempPath := path + ".tmp"

	if err := os.WriteFile(tempPath, data, 0644); err != nil {
		return err
	}

	return os.Rename(tempPath, path)
}

// initializeReaders opens all input files and creates buffered readers
func initializeReaders(inputFiles []string, skipUntil string, crossFileBufferSize int) ([]*fileReader, error) {
	readers := make([]*fileReader, 0, len(inputFiles))

	for i, filePath := range inputFiles {
		file, err := os.Open(filePath)
		if err != nil {
			// Close already opened files
			for _, r := range readers {
				r.file.Close()
			}
			return nil, fmt.Errorf("failed to open %s: %w", filePath, err)
		}

		reader := bufio.NewReaderSize(file, int(crossFileBufferSize))
		fr := &fileReader{
			file:     file,
			reader:   reader,
			filePath: filePath,
			index:    i,
		}

		// Skip lines until we pass the resume point
		if skipUntil != "" {
			for {
				line, err := reader.ReadString('\n')
				if err == io.EOF {
					fr.exhausted = true
					break
				}
				if err != nil {
					file.Close()
					for _, r := range readers {
						r.file.Close()
					}
					return nil, fmt.Errorf("error reading %s: %w", filePath, err)
				}

				line = strings.TrimRight(line, "\n\r")
				if line > skipUntil {
					fr.currentLine = line
					fr.lineLength = len(line) + 1
					break
				}
			}
		} else {
			// Read first line
			line, err := reader.ReadString('\n')
			if err == io.EOF {
				if len(line) > 0 {
					fr.currentLine = strings.TrimRight(line, "\n\r")
					fr.lineLength = len(line)
				} else {
					fr.exhausted = true
				}
			} else if err != nil {
				file.Close()
				for _, r := range readers {
					r.file.Close()
				}
				return nil, fmt.Errorf("error reading %s: %w", filePath, err)
			} else {
				fr.currentLine = strings.TrimRight(line, "\n\r")
				fr.lineLength = len(line)
			}
		}

		if !fr.exhausted {
			readers = append(readers, fr)
		} else {
			file.Close()
		}
	}

	return readers, nil
}

// advanceReader reads the next line from a file reader
func advanceReader(fr *fileReader) error {
	line, err := fr.reader.ReadString('\n')
	if err == io.EOF {
		if len(line) > 0 {
			fr.currentLine = strings.TrimRight(line, "\n\r")
			fr.lineLength = len(line)
		} else {
			fr.exhausted = true
			fr.file.Close()
		}
		return nil
	}
	if err != nil {
		return err
	}

	fr.currentLine = strings.TrimRight(line, "\n\r")
	fr.lineLength = len(line)
	return nil
}

// getTotalInputSize calculates total size of all input files
func getTotalInputSize(inputFiles []string) int64 {
	var total int64
	for _, f := range inputFiles {
		info, err := os.Stat(f)
		if err == nil {
			total += info.Size()
		}
	}
	return total
}

// DeduplicateFiles performs cross-file deduplication using k-way merge
func DeduplicateFiles(inputFiles []string, outputDir string, config models.Config) error {
	if len(inputFiles) == 0 {
		return fmt.Errorf("no input files provided")
	}

	// Ensure output directory exists
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}

	// Check for existing state
	existingState, err := loadJobState(outputDir)
	if err != nil {
		utils.PrintWarning("Failed to load existing state: %v. Starting fresh.", err)
		existingState = nil
	}

	var state *JobState
	var skipUntil string

	if existingState != nil && !existingState.Completed {
		// Validate that input files match
		if len(existingState.InputFiles) != len(inputFiles) {
			utils.PrintWarning("Input files changed since last run. Starting fresh.")
			existingState = nil
		} else {
			for i, f := range inputFiles {
				if existingState.InputFiles[i] != f {
					utils.PrintWarning("Input files changed since last run. Starting fresh.")
					existingState = nil
					break
				}
			}
		}
	}

	if existingState != nil && !existingState.Completed {
		utils.PrintInfo("[CrossFile] Resuming from previous state...")
		utils.PrintInfo("[CrossFile] Last checkpoint: %s unique lines written, %s duplicates removed",
			utils.GetFormattedNumber(int(existingState.UniqueLinesWritten)),
			utils.GetFormattedNumber(int(existingState.DuplicatesRemoved)),
		)

		state = existingState
		skipUntil = existingState.LastWrittenLine

		// Parse original start time
		startTime, _ := time.Parse(time.RFC3339, state.StartTime)
		if startTime.IsZero() {
			startTime = time.Now()
		}

		state.TotalInputSize = getTotalInputSize(inputFiles)
	} else {
		state = &JobState{
			InputFiles:     inputFiles,
			OutputDir:      outputDir,
			OutputPrefix:   "deduped",
			StartTime:      time.Now().Format(time.RFC3339),
			TotalInputSize: getTotalInputSize(inputFiles),
		}
	}

	utils.PrintInfo("[CrossFile] Starting cross-file deduplication")
	utils.PrintInfo("[CrossFile] Input files: %d, Total size: %s",
		len(inputFiles),
		utils.ByteToHumanReadable(state.TotalInputSize),
	)

	// Determine maximum memory for each file reader
	crossFileBufferSize := config.MaxMemoryUsage / uint64(len(inputFiles))
	utils.PrintInfo("[CrossFile] Allocating %s buffer per file reader", utils.ByteToHumanReadable(int64(crossFileBufferSize)))

	// Initialize readers
	readers, err := initializeReaders(inputFiles, skipUntil, int(crossFileBufferSize))
	if err != nil {
		return err
	}

	if len(readers) == 0 {
		utils.PrintInfo("[CrossFile] All input files are empty or fully processed")
		state.Completed = true
		return saveJobState(state, outputDir)
	}

	// Build initial heap
	h := make(minHeap, 0, len(readers))
	for _, r := range readers {
		if !r.exhausted {
			h = append(h, r)
		}
	}
	heap.Init(&h)

	utils.PrintInfo("[CrossFile] Initialized %d file readers in heap", len(h))

	// Initialize output writer
	writer := newOutputWriter(outputDir, state.OutputPrefix, state.CurrentOutputNum, targetOutputFileSize)
	defer writer.Close()

	// Initialize progress stats
	stats := &progressStats{
		totalInputSize: state.TotalInputSize,
		startTime:      time.Now(),
		lastPrintTime:  time.Now(),
	}
	stats.totalLinesRead.Store(state.TotalLinesRead)
	stats.uniqueLinesWritten.Store(state.UniqueLinesWritten)
	stats.duplicatesRemoved.Store(state.DuplicatesRemoved)
	stats.bytesProcessed.Store(state.BytesProcessed)

	// Track last written line for deduplication
	lastWritten := state.LastWrittenLine

	// Line counters for checkpointing
	linesSinceCheckpoint := int64(0)
	linesSinceStatsPrint := int64(0)

	// K-way merge with deduplication
	for h.Len() > 0 {
		// Get minimum element
		minReader := heap.Pop(&h).(*fileReader)
		currentLine := minReader.currentLine
		lineBytes := int64(minReader.lineLength)

		stats.totalLinesRead.Add(1)
		stats.bytesProcessed.Add(lineBytes)
		linesSinceCheckpoint++
		linesSinceStatsPrint++

		// Skip all duplicates of the current line across all files
		isDuplicate := currentLine == lastWritten

		// Skip duplicates from other files with the same line
		for h.Len() > 0 && h[0].currentLine == currentLine {
			dupReader := heap.Pop(&h).(*fileReader)
			stats.totalLinesRead.Add(1)
			stats.duplicatesRemoved.Add(1)
			stats.bytesProcessed.Add(int64(dupReader.lineLength))
			linesSinceCheckpoint++
			linesSinceStatsPrint++

			// Advance this reader
			if err := advanceReader(dupReader); err != nil {
				return fmt.Errorf("error advancing reader for %s: %w", dupReader.filePath, err)
			}
			if !dupReader.exhausted {
				heap.Push(&h, dupReader)
			}
		}

		if isDuplicate {
			stats.duplicatesRemoved.Add(1)
		} else {
			// Stripping
			if config.StripWhitespace {
				currentLine = strings.TrimSpace(currentLine)
			}
			// Skip line
			if config.SkipLongLines && len(currentLine) > config.LongLineThreshold {
				stats.skippedLines.Add(1)
			} else if config.SkipShortLines && len(currentLine) <= config.ShortLineThreshold {
				stats.skippedLines.Add(1)
			} else {
				// Write unique line
				if err := writer.WriteLine(currentLine); err != nil {
					return fmt.Errorf("error writing output: %w", err)
				}
				stats.uniqueLinesWritten.Add(1)
				lastWritten = currentLine
			}
		}

		// Advance the reader we popped
		if err := advanceReader(minReader); err != nil {
			return fmt.Errorf("error advancing reader for %s: %w", minReader.filePath, err)
		}
		if !minReader.exhausted {
			heap.Push(&h, minReader)
		}

		// Print stats periodically
		if linesSinceStatsPrint >= printStatsEveryLines {
			if stats.shouldPrint() {
				stats.print()
			}
			linesSinceStatsPrint = 0
		}

		// Save checkpoint periodically
		if linesSinceCheckpoint >= saveStateEveryLines {
			state.CurrentOutputNum = writer.CurrentFileNum()
			state.LastWrittenLine = lastWritten
			state.TotalLinesRead = stats.totalLinesRead.Load()
			state.UniqueLinesWritten = stats.uniqueLinesWritten.Load()
			state.DuplicatesRemoved = stats.duplicatesRemoved.Load()
			state.BytesProcessed = stats.bytesProcessed.Load()

			if err := saveJobState(state, outputDir); err != nil {
				utils.PrintWarning("Failed to save checkpoint: %v", err)
			}
			linesSinceCheckpoint = 0
		}
	}

	// Close output writer
	if err := writer.Close(); err != nil {
		return fmt.Errorf("error closing output: %w", err)
	}

	// Final stats
	state.CurrentOutputNum = writer.CurrentFileNum()
	state.LastWrittenLine = lastWritten
	state.TotalLinesRead = stats.totalLinesRead.Load()
	state.UniqueLinesWritten = stats.uniqueLinesWritten.Load()
	state.DuplicatesRemoved = stats.duplicatesRemoved.Load()
	state.BytesProcessed = stats.bytesProcessed.Load()
	state.SkippedLines = stats.skippedLines.Load()
	state.Completed = true

	if err := saveJobState(state, outputDir); err != nil {
		utils.PrintWarning("Failed to save final state: %v", err)
	}

	// Print final summary
	elapsed := time.Since(stats.startTime)
	var duplicatePercent float64
	if state.TotalLinesRead > 0 {
		duplicatePercent = float64(state.DuplicatesRemoved) / float64(state.TotalLinesRead) * 100
	}

	utils.PrintSuccess("[CrossFile] Deduplication completed!")
	utils.PrintTable(
		[]string{"Metric", "Value"},
		[][]string{
			{"Input files", fmt.Sprintf("%d", len(inputFiles))},
			{"Output files", fmt.Sprintf("%d", state.CurrentOutputNum+1)},
			{"Total lines read", utils.GetFormattedNumber(int(state.TotalLinesRead))},
			{"Unique lines", utils.GetFormattedNumber(int(state.UniqueLinesWritten))},
			{"Skipped lines", utils.GetFormattedNumber(int(state.SkippedLines))},
			{"Duplicates removed", utils.GetFormattedNumber(int(state.DuplicatesRemoved))},
			{"Duplicate percentage", fmt.Sprintf("%.2f%%", duplicatePercent)},
			{"Total input size", utils.ByteToHumanReadable(state.TotalInputSize)},
			{"Total time", formatDuration(elapsed)},
			{"Avg speed", fmt.Sprintf("%s lines/s", utils.GetFormattedNumber(int(float64(state.TotalLinesRead)/elapsed.Seconds())))},
		},
		"Final Statistics",
	)

	return nil
}
