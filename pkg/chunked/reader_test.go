package chunked

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestChunkedReaderSimple(t *testing.T) {
	// Single chunk with signature
	input := "10;chunk-signature=abc123\r\n" +
		"0123456789abcdef\r\n" +
		"0;chunk-signature=final\r\n" +
		"\r\n"

	reader := NewChunkedReader(strings.NewReader(input))
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read: %v", err)
	}

	expected := "0123456789abcdef"
	if string(data) != expected {
		t.Errorf("Expected %q, got %q", expected, string(data))
	}

	if reader.TotalRead() != 16 {
		t.Errorf("Expected total read 16, got %d", reader.TotalRead())
	}
}

func TestChunkedReaderMultipleChunks(t *testing.T) {
	// Multiple chunks
	input := "5;chunk-signature=sig1\r\n" +
		"Hello\r\n" +
		"6;chunk-signature=sig2\r\n" +
		" World\r\n" +
		"0;chunk-signature=final\r\n" +
		"\r\n"

	reader := NewChunkedReader(strings.NewReader(input))
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read: %v", err)
	}

	expected := "Hello World"
	if string(data) != expected {
		t.Errorf("Expected %q, got %q", expected, string(data))
	}
}

func TestChunkedReaderWithTrailers(t *testing.T) {
	// With trailer headers
	input := "5;chunk-signature=sig1\r\n" +
		"Hello\r\n" +
		"0;chunk-signature=final\r\n" +
		"x-amz-checksum-crc32c:i9aeUg==\r\n" +
		"x-amz-checksum-sha256:LPJNul+wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ=\r\n" +
		"\r\n"

	reader := NewChunkedReader(strings.NewReader(input))
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read: %v", err)
	}

	if string(data) != "Hello" {
		t.Errorf("Expected %q, got %q", "Hello", string(data))
	}

	// Check trailers
	trailers := reader.Trailers()
	if len(trailers) != 2 {
		t.Errorf("Expected 2 trailers, got %d", len(trailers))
	}

	if trailers["x-amz-checksum-crc32c"] != "i9aeUg==" {
		t.Errorf("Unexpected crc32c trailer: %s", trailers["x-amz-checksum-crc32c"])
	}

	if trailers["x-amz-checksum-sha256"] != "LPJNul+wow4m6DsqxbninhsWHlwfp0JecwQzYpOLmCQ=" {
		t.Errorf("Unexpected sha256 trailer: %s", trailers["x-amz-checksum-sha256"])
	}
}

func TestChunkedReaderZeroSizeChunk(t *testing.T) {
	// Only zero-size chunk (empty data)
	input := "0;chunk-signature=final\r\n" +
		"\r\n"

	reader := NewChunkedReader(strings.NewReader(input))
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read: %v", err)
	}

	if len(data) != 0 {
		t.Errorf("Expected empty data, got %d bytes", len(data))
	}
}

func TestChunkedReaderInvalidFormat(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "Invalid hex size",
			input: "XYZ;chunk-signature=abc\r\n",
		},
		{
			name: "Missing chunk data",
			input: "10;chunk-signature=abc\r\n" +
				"short\r\n", // Only 5 bytes instead of 16
		},
		{
			name: "Missing trailing CRLF",
			input: "5;chunk-signature=abc\r\n" +
				"Hello",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := NewChunkedReader(strings.NewReader(tt.input))
			_, err := io.ReadAll(reader)
			if err == nil {
				t.Error("Expected error, got nil")
			}
		})
	}
}

func TestChunkedReaderPartialReads(t *testing.T) {
	// Test reading in small chunks
	input := "10;chunk-signature=abc\r\n" +
		"0123456789abcdef\r\n" +
		"0;chunk-signature=final\r\n" +
		"\r\n"

	reader := NewChunkedReader(strings.NewReader(input))

	// Read 5 bytes at a time
	var result bytes.Buffer
	buf := make([]byte, 5)
	for {
		n, err := reader.Read(buf)
		if n > 0 {
			result.Write(buf[:n])
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("Read error: %v", err)
		}
	}

	expected := "0123456789abcdef"
	if result.String() != expected {
		t.Errorf("Expected %q, got %q", expected, result.String())
	}
}

func TestChunkedReaderLargeChunk(t *testing.T) {
	// Test with a larger chunk (64KB)
	chunkSize := 65536
	chunkData := bytes.Repeat([]byte("a"), chunkSize)

	var input bytes.Buffer
	input.WriteString("10000;chunk-signature=abc\r\n") // 65536 in hex
	input.Write(chunkData)
	input.WriteString("\r\n")
	input.WriteString("0;chunk-signature=final\r\n")
	input.WriteString("\r\n")

	reader := NewChunkedReader(&input)
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read: %v", err)
	}

	if len(data) != chunkSize {
		t.Errorf("Expected %d bytes, got %d", chunkSize, len(data))
	}

	if !bytes.Equal(data, chunkData) {
		t.Error("Data mismatch")
	}
}

func TestChunkedReaderNoSignature(t *testing.T) {
	// Chunks without signature (just size)
	input := "5\r\n" +
		"Hello\r\n" +
		"6\r\n" +
		" World\r\n" +
		"0\r\n" +
		"\r\n"

	reader := NewChunkedReader(strings.NewReader(input))
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read: %v", err)
	}

	expected := "Hello World"
	if string(data) != expected {
		t.Errorf("Expected %q, got %q", expected, string(data))
	}
}

func TestChunkedReaderMultipleTrailers(t *testing.T) {
	// Multiple trailer headers
	input := "5;chunk-signature=sig\r\n" +
		"Hello\r\n" +
		"0;chunk-signature=final\r\n" +
		"x-amz-checksum-crc64nvme:AAAAAAAAAAA=\r\n" +
		"x-amz-checksum-sha1:aaf4c61ddcc5e8a2dabede0f3b482cd9aea9434d\r\n" +
		"x-custom-header:custom-value\r\n" +
		"\r\n"

	reader := NewChunkedReader(strings.NewReader(input))
	data, err := io.ReadAll(reader)
	if err != nil {
		t.Fatalf("Failed to read: %v", err)
	}

	if string(data) != "Hello" {
		t.Errorf("Expected %q, got %q", "Hello", string(data))
	}

	trailers := reader.Trailers()
	if len(trailers) != 3 {
		t.Errorf("Expected 3 trailers, got %d", len(trailers))
	}

	if trailers["x-custom-header"] != "custom-value" {
		t.Errorf("Unexpected custom header: %s", trailers["x-custom-header"])
	}
}
