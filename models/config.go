package models

type Config struct {
	// Input file/directory path
	InputFile string
	// Indicates if the input path is a directory or a file
	InputIsDir bool
	// Overwrite original files with deduplicated versions
	OverwriteOriginal bool
	// Output directory for deduplicated files, if not overwriting originals
	OutputDir string
	// Enable verbose logging like progress and logo
	Verbose bool
	// Number of concurrent workers for processing (eg. sorting), default is number of CPU cores
	Workers int
	// Size of chunks to process files in bytes (default 32MB)
	ChunkSize uint64
	// Maximum total memory usage in bytes (default 1GB)
	MaxMemoryUsage uint64
	// Sort output file content alphabetically
	SortOutputContent bool
	// Recursive processing of directories
	Recursive bool
	// NoLogo disables printing the logo
	NoLogo bool
	// Delete original file after successful deduplication
	DeleteOriginal bool
	// Cross-file deduplication mode
	CrossFileDeduplication bool
	// Strip whitespace from lines before processing
	StripWhitespace bool
}
