package deduplicator

import (
	"bufio"
	"io"
	"os"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/tomventa/dedupe/internals/utils"
	"github.com/tomventa/dedupe/models"
)

const (
	printProgressEvery = 2_500_000 // lines
	/* Standard sorting uses Go's built-in sort.
	   Disabled in favor of parallel merge sort for large files.
	   Parallel sort has overhead that is not worth it for smaller datasets,
	   for this reason i choose to disable the optimization in files smaller than 1 million lines.
	*/
	forceStandardSorting = false
)

func DeduplicateFile(filePath string, outputFilePath string, config models.Config) error {
	timeStart := time.Now()
	utils.PrintInfo("Deduplicating file: %s", filePath)

	fileInfo, err := os.Stat(filePath)
	if err != nil {
		return err
	}
	fileSize := fileInfo.Size()

	file, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer file.Close()

	reader := bufio.NewReader(file)

	var lines []string
	lineCount := 0
	timeNow := time.Now()

	for {
		line, err := reader.ReadString('\n')
		if err == io.EOF {
			if len(line) > 0 {
				if config.StripWhitespace {
					line = strings.TrimSpace(line)
				}
				lines = append(lines, strings.TrimRight(line, "\n"))
			}
			break
		}
		if err != nil {
			return err
		}

		if config.StripWhitespace {
			line = strings.TrimSpace(line)
		}
		lines = append(lines, strings.TrimRight(line, "\n"))
		lineCount++

		if lineCount%printProgressEvery == 0 {
			utils.PrintInfo("[%s] Processed %s lines...",
				filePath,
				utils.GetFormattedNumber(lineCount),
			)
		}
	}

	utils.PrintDebug(
		"[%s] Total lines read: %s, file size: %s, time taken: %v",
		filePath,
		utils.GetFormattedNumber(lineCount),
		utils.ByteToHumanReadable(fileSize),
		utils.GetFormattedTimeDelta(timeNow),
	)

	// Sorting with parallel merge sort
	if config.SortOutputContent {
		if len(lines) < 1_000_000 || forceStandardSorting {
			utils.PrintInfo("[%s] Sorting lines using standard sort...", filePath)
			timeNow := time.Now()
			sort.Strings(lines)
			utils.PrintInfo(
				"[%s] Sorting completed in %v",
				filePath,
				utils.GetFormattedTimeDelta(timeNow),
			)
		} else {
			utils.PrintInfo("[%s] Sorting lines using %d cores...", filePath, runtime.NumCPU())
			timeNow := time.Now()
			parallelMergeSort(lines, config.Workers)
			utils.PrintInfo(
				"[%s] Sorting completed in %v",
				filePath,
				utils.GetFormattedTimeDelta(timeNow),
			)
		}
	}

	// De-duplication (fast on sorted data)
	timeNow = time.Now()
	utils.PrintInfo("[%s] Deduplicating lines...", filePath)
	uniqueLines := deduplicateSorted(lines, config.SortOutputContent)
	utils.PrintInfo(
		"[%s] Deduplication completed in %v",
		filePath,
		utils.GetFormattedTimeDelta(timeNow),
	)
	utils.PrintInfo(
		"[%s] Lines before: %s, after deduplication: %s",
		filePath,
		utils.GetFormattedNumber(len(lines)),
		utils.GetFormattedNumber(len(uniqueLines)),
	)

	// Save to output file
	timeStartSave := time.Now()
	utils.PrintInfo("[%s] Writing deduplicated content to: %s", filePath, outputFilePath)
	outputFile, err := os.Create(outputFilePath)
	if err != nil {
		return err
	}
	defer outputFile.Close()

	writer := bufio.NewWriter(outputFile)
	for _, line := range uniqueLines {
		_, err := writer.WriteString(line + "\n")
		if err != nil {
			return err
		}
	}
	err = writer.Flush()
	if err != nil {
		return err
	}

	if config.DeleteOriginal {
		err = os.Remove(filePath)
		if err != nil {
			return err
		}
		utils.PrintInfo("[%s] Original file deleted after successful deduplication.", filePath)
	}

	utils.PrintInfo(
		"[%s] Writing completed in %v; total time: %s; removed %s lines",
		filePath,
		utils.GetFormattedTimeDelta(timeStartSave),
		utils.GetFormattedTimeDelta(timeStart),
		utils.GetFormattedNumber(len(lines)-len(uniqueLines)),
	)

	return nil
}
