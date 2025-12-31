package s3

import (
	"testing"
)

func TestParseRange(t *testing.T) {
	tests := []struct {
		name        string
		rangeHeader string
		objectSize  int64
		wantStart   int64
		wantEnd     int64
		wantErr     bool
		errType     error
	}{
		{
			name:        "valid range - start to end",
			rangeHeader: "bytes=0-1023",
			objectSize:  5242880,
			wantStart:   0,
			wantEnd:     1023,
			wantErr:     false,
		},
		{
			name:        "valid range - from start",
			rangeHeader: "bytes=1024-",
			objectSize:  5242880,
			wantStart:   1024,
			wantEnd:     5242879,
			wantErr:     false,
		},
		{
			name:        "valid range - last N bytes",
			rangeHeader: "bytes=-1024",
			objectSize:  5242880,
			wantStart:   5241856,
			wantEnd:     5242879,
			wantErr:     false,
		},
		{
			name:        "valid range - end beyond file size",
			rangeHeader: "bytes=0-9999999",
			objectSize:  1000,
			wantStart:   0,
			wantEnd:     999,
			wantErr:     false,
		},
		{
			name:        "valid range - suffix larger than file",
			rangeHeader: "bytes=-9999999",
			objectSize:  1000,
			wantStart:   0,
			wantEnd:     999,
			wantErr:     false,
		},
		{
			name:        "invalid range - no bytes prefix",
			rangeHeader: "0-1023",
			objectSize:  5242880,
			wantErr:     true,
			errType:     ErrInvalidRange,
		},
		{
			name:        "invalid range - multipart not supported",
			rangeHeader: "bytes=0-100,200-300",
			objectSize:  5242880,
			wantErr:     true,
			errType:     ErrInvalidRange,
		},
		{
			name:        "invalid range - start beyond file size",
			rangeHeader: "bytes=9999999-",
			objectSize:  1000,
			wantErr:     true,
			errType:     ErrRangeNotSatisfiable,
		},
		{
			name:        "invalid range - start > end",
			rangeHeader: "bytes=100-50",
			objectSize:  5242880,
			wantErr:     true,
			errType:     ErrInvalidRange,
		},
		{
			name:        "invalid range - negative start",
			rangeHeader: "bytes=-100-200",
			objectSize:  5242880,
			wantErr:     true,
		},
		{
			name:        "invalid range - empty",
			rangeHeader: "bytes=-",
			objectSize:  5242880,
			wantErr:     true,
		},
		{
			name:        "invalid range - zero object size",
			rangeHeader: "bytes=0-100",
			objectSize:  0,
			wantErr:     true,
			errType:     ErrRangeNotSatisfiable,
		},
		{
			name:        "invalid range - malformed",
			rangeHeader: "bytes=abc-def",
			objectSize:  5242880,
			wantErr:     true,
			errType:     ErrInvalidRange,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, err := ParseRange(tt.rangeHeader, tt.objectSize)

			if tt.wantErr {
				if err == nil {
					t.Errorf("ParseRange() error = nil, wantErr %v", tt.wantErr)
					return
				}
				if tt.errType != nil && err != tt.errType {
					t.Errorf("ParseRange() error = %v, want %v", err, tt.errType)
				}
				return
			}

			if err != nil {
				t.Errorf("ParseRange() unexpected error = %v", err)
				return
			}

			if start != tt.wantStart {
				t.Errorf("ParseRange() start = %v, want %v", start, tt.wantStart)
			}
			if end != tt.wantEnd {
				t.Errorf("ParseRange() end = %v, want %v", end, tt.wantEnd)
			}
		})
	}
}

func TestFormatContentRange(t *testing.T) {
	tests := []struct {
		name  string
		start int64
		end   int64
		total int64
		want  string
	}{
		{
			name:  "first 1024 bytes",
			start: 0,
			end:   1023,
			total: 5242880,
			want:  "bytes 0-1023/5242880",
		},
		{
			name:  "last 1024 bytes",
			start: 5241856,
			end:   5242879,
			total: 5242880,
			want:  "bytes 5241856-5242879/5242880",
		},
		{
			name:  "middle range",
			start: 1000,
			end:   2000,
			total: 10000,
			want:  "bytes 1000-2000/10000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FormatContentRange(tt.start, tt.end, tt.total)
			if got != tt.want {
				t.Errorf("FormatContentRange() = %v, want %v", got, tt.want)
			}
		})
	}
}
