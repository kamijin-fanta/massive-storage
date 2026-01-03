package storage

import (
	"context"
	"fmt"
	"io"

	"github.com/kamijin-fanta/massive-storage/pkg/storage/blob"
	"github.com/kamijin-fanta/massive-storage/pkg/storage/meta"
)

const (
	defaultPartBatchLimit = 100
)

// multipartBlobReader streams data from multiple parts by fetching batches from MetaStore
type multipartBlobReader struct {
	ctx       context.Context
	metaStore meta.MetaStore
	blobStore blob.BlobStore
	bucket    string
	key       string
	versionID string

	// Reading state
	startOffset int64 // Overall start offset for the entire request
	endOffset   int64 // Overall end offset (inclusive)
	currOffset  int64 // Current absolute offset in the object

	// Parts buffer
	parts      []meta.ObjectPartInfo
	partsIndex int
	hasMore    bool

	// Current part reader
	currentReader io.ReadCloser
}

// newMultipartBlobReader creates a new reader for multipart objects
func newMultipartBlobReader(ctx context.Context, ms meta.MetaStore, bs blob.BlobStore, bucket, key, versionID string, start, end int64) *multipartBlobReader {
	return &multipartBlobReader{
		ctx:         ctx,
		metaStore:   ms,
		blobStore:   bs,
		bucket:      bucket,
		key:         key,
		versionID:   versionID,
		startOffset: start,
		endOffset:   end,
		currOffset:  start,
		hasMore:     true,
	}
}

func (r *multipartBlobReader) Read(p []byte) (int, error) {
	if r.currOffset > r.endOffset {
		return 0, io.EOF
	}

	for {
		// 1. If we don't have a reader, get the next part
		if r.currentReader == nil {
			if err := r.prepareNextReader(); err != nil {
				return 0, err
			}
		}

		// 2. Read from current part
		n, err := r.currentReader.Read(p)
		if n > 0 {
			r.currOffset += int64(n)
			return n, nil
		}

		if err == io.EOF {
			// Current part finished, move to next
			r.currentReader.Close()
			r.currentReader = nil
			if r.currOffset > r.endOffset {
				return 0, io.EOF
			}
			continue
		}

		return n, err
	}
}

func (r *multipartBlobReader) prepareNextReader() error {
	// If parts buffer is empty, fetch next batch
	if r.partsIndex >= len(r.parts) {
		if !r.hasMore && r.partsIndex != 0 {
			return io.EOF
		}

		parts, hasMore, err := r.metaStore.GetObjectParts(r.ctx, r.bucket, r.key, r.versionID, r.currOffset, defaultPartBatchLimit)
		if err != nil {
			return fmt.Errorf("failed to get object parts: %w", err)
		}
		if len(parts) == 0 {
			return io.EOF
		}

		r.parts = parts
		r.partsIndex = 0
		r.hasMore = hasMore
	}

	part := r.parts[r.partsIndex]
	r.partsIndex++

	// Calculate range within this part
	partStart := r.currOffset - part.ByteOffset
	partEnd := part.Size - 1

	// If this is the last part of the requested range, cap it
	if part.ByteOffset+part.Size-1 > r.endOffset {
		partEnd = r.endOffset - part.ByteOffset
	}

	// Open blob reader for this part
	rangeInfo := &blob.RangeInfo{
		Start: partStart,
		End:   partEnd,
	}

	reader, err := r.blobStore.GetRange(r.ctx, part.BlobLocator, rangeInfo)
	if err != nil {
		return fmt.Errorf("failed to get part blob: %w", err)
	}

	r.currentReader = reader
	return nil
}

func (r *multipartBlobReader) Close() error {
	if r.currentReader != nil {
		return r.currentReader.Close()
	}
	return nil
}
