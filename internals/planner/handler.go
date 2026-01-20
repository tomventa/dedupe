package planner

import (
	"fmt"

	"github.com/tomventa/dedupe/internals/deduplicator"
	"github.com/tomventa/dedupe/internals/utils"
	"github.com/tomventa/dedupe/models"
)

func HandleDeduplication(
	config models.Config,
	files []string,
	directories []string,
	totalSize int64,
) error {
	utils.PrintStartStats(len(files), len(directories), totalSize)

	if config.CrossFileDeduplication {
		utils.PrintInfo("Cross-file deduplication mode enabled.")
		outputFilePath := utils.NormalizePath(config.OutputDir)
		err := deduplicator.DeduplicateFiles(files, outputFilePath, config)
		if err != nil {
			return fmt.Errorf("error in cross-file deduplication: %v", err)
		}
	} else {
		for _, filePath := range files {
			var outputFilePath string
			if config.OverwriteOriginal {
				outputFilePath = filePath
			} else if config.OutputDir != "" {
				// Todo: preserve directory structure
				outputFilePath = config.OutputDir + string(utils.GetPathSeparator()) + utils.GetFileName(filePath)
			} else {
				outputFilePath = filePath + ".deduped"
			}

			filePath = utils.NormalizePath(filePath)
			outputFilePath = utils.NormalizePath(outputFilePath)

			err := deduplicator.DeduplicateFile(filePath, outputFilePath, config)
			if err != nil {
				return fmt.Errorf("error deduplicating file %s: %v", filePath, err)
			}
		}
	}

	return nil
}
