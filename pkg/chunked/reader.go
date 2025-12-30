package chunked

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// ChunkedReader decodes AWS chunked encoding format
// Format: <chunk-size-hex>;chunk-signature=<signature>\r\n<chunk-data>\r\n
type ChunkedReader struct {
	reader       *bufio.Reader
	currentChunk []byte
	currentPos   int
	trailers     map[string]string
	finished     bool
	totalRead    int64
	err          error
}

// NewChunkedReader creates a new reader for aws-chunked encoded data
func NewChunkedReader(r io.Reader) *ChunkedReader {
	return &ChunkedReader{
		reader:   bufio.NewReader(r),
		trailers: make(map[string]string),
	}
}

// Read implements io.Reader interface
func (cr *ChunkedReader) Read(p []byte) (n int, err error) {
	if cr.err != nil {
		return 0, cr.err
	}

	if cr.finished {
		return 0, io.EOF
	}

	// Read from current chunk if available
	if cr.currentPos < len(cr.currentChunk) {
		n = copy(p, cr.currentChunk[cr.currentPos:])
		cr.currentPos += n
		cr.totalRead += int64(n)
		return n, nil
	}

	// Need to read next chunk
	if err := cr.readNextChunk(); err != nil {
		cr.err = err
		if err == io.EOF {
			cr.finished = true
		}
		return 0, err
	}

	// Copy from newly read chunk
	n = copy(p, cr.currentChunk[cr.currentPos:])
	cr.currentPos += n
	cr.totalRead += int64(n)
	return n, nil
}

// readNextChunk reads the next chunk from the underlying reader
func (cr *ChunkedReader) readNextChunk() error {
	// Read chunk size line: <size-hex>;chunk-signature=<signature>\r\n
	line, err := cr.reader.ReadString('\n')
	if err != nil {
		return fmt.Errorf("failed to read chunk size line: %w", err)
	}

	// Remove \r\n
	line = strings.TrimSuffix(line, "\r\n")
	line = strings.TrimSuffix(line, "\n")

	// Parse size and signature
	parts := strings.SplitN(line, ";", 2)
	if len(parts) == 0 {
		return fmt.Errorf("invalid chunk format: empty line")
	}

	// Parse chunk size (hex)
	sizeHex := strings.TrimSpace(parts[0])
	chunkSize, err := strconv.ParseInt(sizeHex, 16, 64)
	if err != nil {
		return fmt.Errorf("invalid chunk size: %s: %w", sizeHex, err)
	}

	// If chunk size is 0, this is the final chunk
	if chunkSize == 0 {
		// Read trailers if any
		if err := cr.readTrailers(); err != nil {
			return fmt.Errorf("failed to read trailers: %w", err)
		}
		return io.EOF
	}

	// Read chunk data
	chunkData := make([]byte, chunkSize)
	if _, err := io.ReadFull(cr.reader, chunkData); err != nil {
		return fmt.Errorf("failed to read chunk data: %w", err)
	}

	// Read trailing \r\n
	trailer := make([]byte, 2)
	if _, err := io.ReadFull(cr.reader, trailer); err != nil {
		return fmt.Errorf("failed to read chunk trailer: %w", err)
	}

	if !bytes.Equal(trailer, []byte("\r\n")) {
		return fmt.Errorf("invalid chunk trailer: expected \\r\\n, got %v", trailer)
	}

	// Set current chunk
	cr.currentChunk = chunkData
	cr.currentPos = 0

	return nil
}

// readTrailers reads trailer headers after the final chunk
func (cr *ChunkedReader) readTrailers() error {
	for {
		line, err := cr.reader.ReadString('\n')
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		// Remove \r\n
		line = strings.TrimSuffix(line, "\r\n")
		line = strings.TrimSuffix(line, "\n")

		// Empty line indicates end of trailers
		if line == "" {
			break
		}

		// Parse header: name:value
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 {
			name := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(parts[1])
			cr.trailers[name] = value
		}
	}

	return nil
}

// Trailers returns the trailer headers (available after EOF)
func (cr *ChunkedReader) Trailers() map[string]string {
	return cr.trailers
}

// TotalRead returns the total number of bytes read (excluding chunk metadata)
func (cr *ChunkedReader) TotalRead() int64 {
	return cr.totalRead
}
