package utils

import (
	"fmt"
	"time"
)

const (
	WarningColor   = "\033[33m"
	SuccessColor   = "\033[32m"
	ErrorColor     = "\033[31m"
	InfoColor      = "\033[34m"
	ResetColor     = "\033[0m"
	WarningSymbol  = "[!]"
	SuccessSymbol  = "[v]"
	ErrorSymbol    = "[x]"
	QuestionSymbol = "[?]"
	InfoSymbol     = ""
)

// ----------------------------------------------------------------------------
// Print functions with colors and symbols
// ----------------------------------------------------------------------------
func PrintWarning(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if WarningSymbol == "" {
		fmt.Printf("%s\n", message)
		return
	}
	fmt.Printf("%s%s%s %s\n", WarningColor, WarningSymbol, ResetColor, message)
}

func PrintSuccess(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if SuccessSymbol == "" {
		fmt.Printf("%s\n", message)
		return
	}
	fmt.Printf("%s%s%s %s\n", SuccessColor, SuccessSymbol, ResetColor, message)
}

func PrintError(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if ErrorSymbol == "" {
		fmt.Printf("%s\n", message)
		return
	}
	fmt.Printf("%s%s%s %s\n", ErrorColor, ErrorSymbol, ResetColor, message)
}

func PrintInfo(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if InfoSymbol == "" {
		fmt.Printf("%s\n", message)
		return
	}
	fmt.Printf("%s%s%s %s\n", InfoColor, InfoSymbol, ResetColor, message)
}

func PrintDebug(format string, args ...any) {
	message := fmt.Sprintf(format, args...)
	if InfoSymbol == "" {
		fmt.Printf("%s\n", message)
		return
	}
	fmt.Printf("%s%s%s %s\n", InfoColor, InfoSymbol, ResetColor, message)
}

// ----------------------------------------------------------------------------
// Table printing functions
// ----------------------------------------------------------------------------

func PrintTable(headers []string, rows [][]string, title string) {
	if title != "" {
		fmt.Println(title)
	}

	// Calculate column widths
	colWidths := make([]int, len(headers))
	for i, header := range headers {
		colWidths[i] = len(header)
	}
	for _, row := range rows {
		for i, col := range row {
			if i < len(colWidths) && len(col) > colWidths[i] {
				colWidths[i] = len(col)
			}
		}
	}

	// Add padding
	for i := range colWidths {
		colWidths[i] += 2
	}

	// Print top border
	fmt.Print("┌")
	for i, width := range colWidths {
		fmt.Print(repeatString("─", width))
		if i < len(colWidths)-1 {
			fmt.Print("┬")
		}
	}
	fmt.Println("┐")

	// Print headers
	fmt.Print("│")
	for i, header := range headers {
		fmt.Printf(" %-*s│", colWidths[i]-1, header)
	}
	fmt.Println()

	// Print separator
	fmt.Print("├")
	for i, width := range colWidths {
		fmt.Print(repeatString("─", width))
		if i < len(colWidths)-1 {
			fmt.Print("┼")
		}
	}
	fmt.Println("┤")

	// Print rows
	for _, row := range rows {
		fmt.Print("│")
		for i, col := range row {
			if i < len(colWidths) {
				fmt.Printf(" %-*s│", colWidths[i]-1, col)
			}
		}
		fmt.Println()
	}

	// Print bottom border
	fmt.Print("└")
	for i, width := range colWidths {
		fmt.Print(repeatString("─", width))
		if i < len(colWidths)-1 {
			fmt.Print("┴")
		}
	}
	fmt.Println("┘")
}

func repeatString(s string, count int) string {
	result := ""
	for range count {
		result += s
	}
	return result
}

// ----------------------------------------------------------------------------
// Specialized print functions
// ----------------------------------------------------------------------------

func PrintStartStats(numFiles int, numDirs int, totalSize int64) {
	avgFileSize := int64(0)
	if numFiles > 0 {
		avgFileSize = totalSize / int64(numFiles)
	}
	PrintTable(
		[]string{"Stat", "Value"},
		[][]string{
			{"Number of files", fmt.Sprintf("%d", numFiles)},
			{"Number of directories", fmt.Sprintf("%d", numDirs)},
			{"Avg file size", ByteToHumanReadablePrecise(avgFileSize, 2)},
			{"Total size", ByteToHumanReadablePrecise(totalSize, 2)},
		},
		"",
	)
}

func GetFormattedNumber(n int) string {
	// place a . every 3 digits
	str := fmt.Sprintf("%d", n)
	result := ""
	count := 0
	for i := len(str) - 1; i >= 0; i-- {
		result = string(str[i]) + result
		count++
		if count%3 == 0 && i != 0 {
			result = "." + result
		}
	}
	return result
}

func GetFormattedTimeDelta(before time.Time) string {
	after := time.Now()
	duration := after.Sub(before)
	hours := int(duration.Hours())
	minutes := int(duration.Minutes()) % 60
	seconds := int(duration.Seconds()) % 60

	if hours > 0 {
		return fmt.Sprintf("%dh %dm %ds", hours, minutes, seconds)
	} else if minutes > 0 {
		if seconds > 2 {
			return fmt.Sprintf("%dm %ds", minutes, seconds)
		} else {
			return fmt.Sprintf("%dm", minutes)
		}
	} else if seconds > 2 {
		return fmt.Sprintf("%ds", seconds)
	} else {
		milliseconds := int(duration.Milliseconds()) % 1000
		return fmt.Sprintf("%dms", milliseconds)
	}
}
