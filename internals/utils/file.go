package utils

import (
	"os"
)

func IsPathDirectory(path string) (bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	return info.IsDir(), nil
}

func GetFileSize(path string) (int64, error) {
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func GetDirectoryEntries(path string, recursive bool) (
	files []string,
	directories []string,
	totalSize int64,
	err error,
) {
	entries, err := os.ReadDir(path)
	if err != nil {
		// if it's a file, return it as a single file entry
		isDir, statErr := IsPathDirectory(path)
		if statErr != nil {
			return nil, nil, 0, statErr
		}
		if !isDir {
			size, sizeErr := GetFileSize(path)
			if sizeErr != nil {
				return nil, nil, 0, sizeErr
			}
			return []string{path}, []string{}, size, nil
		}
		return nil, nil, 0, err
	}

	for _, entry := range entries {
		fullPath := path + string(os.PathSeparator) + entry.Name()
		if entry.IsDir() {
			directories = append(directories, fullPath)
			if recursive {
				subFiles, subDirs, subSize, subErr := GetDirectoryEntries(fullPath, true)
				if subErr != nil {
					return nil, nil, 0, subErr
				}
				files = append(files, subFiles...)
				directories = append(directories, subDirs...)
				totalSize += subSize
			}
		} else {
			// .knodel -> github.com/tomventa/knodelgrep temporary files, skip them
			if len(entry.Name()) >= 7 && entry.Name()[len(entry.Name())-7:] == ".knodel" {
				continue
			}
			files = append(files, fullPath)
			size, sizeErr := GetFileSize(fullPath)
			if sizeErr != nil {
				return nil, nil, 0, sizeErr
			}
			totalSize += size
		}
	}

	return files, directories, totalSize, nil
}

func GetPathSeparator() rune {
	return os.PathSeparator
}

func GetFileName(path string) string {
	info, err := os.Stat(path)
	if err != nil {
		return ""
	}
	return info.Name()
}
