package s3

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

var (
	ErrInvalidRange        = errors.New("invalid range")
	ErrRangeNotSatisfiable = errors.New("range not satisfiable")
)

// ParseRange parses HTTP Range header value
// Returns start and end positions (both inclusive, 0-based)
func ParseRange(rangeHeader string, objectSize int64) (start, end int64, err error) {
	if objectSize <= 0 {
		return 0, 0, ErrRangeNotSatisfiable
	}

	// "bytes=" prefix を確認
	if !strings.HasPrefix(rangeHeader, "bytes=") {
		return 0, 0, ErrInvalidRange
	}

	// "bytes=" を除去
	rangeSpec := strings.TrimPrefix(rangeHeader, "bytes=")

	// マルチパート範囲は未サポート
	if strings.Contains(rangeSpec, ",") {
		return 0, 0, ErrInvalidRange
	}

	parts := strings.Split(rangeSpec, "-")
	if len(parts) != 2 {
		return 0, 0, ErrInvalidRange
	}

	startStr, endStr := parts[0], parts[1]

	// Case 1: bytes=-suffix (最後の N バイト)
	if startStr == "" && endStr != "" {
		suffix, err := strconv.ParseInt(endStr, 10, 64)
		if err != nil || suffix <= 0 {
			return 0, 0, ErrInvalidRange
		}
		if suffix > objectSize {
			suffix = objectSize
		}
		return objectSize - suffix, objectSize - 1, nil
	}

	// Case 2: bytes=start- (start から最後まで)
	if startStr != "" && endStr == "" {
		start, err := strconv.ParseInt(startStr, 10, 64)
		if err != nil || start < 0 {
			return 0, 0, ErrInvalidRange
		}
		if start >= objectSize {
			return 0, 0, ErrRangeNotSatisfiable
		}
		return start, objectSize - 1, nil
	}

	// Case 3: bytes=start-end (明示的な範囲)
	if startStr != "" && endStr != "" {
		start, err1 := strconv.ParseInt(startStr, 10, 64)
		end, err2 := strconv.ParseInt(endStr, 10, 64)
		if err1 != nil || err2 != nil || start < 0 || end < 0 {
			return 0, 0, ErrInvalidRange
		}
		if start >= objectSize {
			return 0, 0, ErrRangeNotSatisfiable
		}
		if end >= objectSize {
			end = objectSize - 1
		}
		if start > end {
			return 0, 0, ErrInvalidRange
		}
		return start, end, nil
	}

	return 0, 0, ErrInvalidRange
}

// FormatContentRange formats the Content-Range header value
func FormatContentRange(start, end, total int64) string {
	return fmt.Sprintf("bytes %d-%d/%d", start, end, total)
}
