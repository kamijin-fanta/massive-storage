package blob

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/kamijin-fanta/massive-storage/pkg/storage/types"
)

// SeaweedFSBlobStore implements BlobStore interface using SeaweedFS File Server API
type SeaweedFSBlobStore struct {
	masterURL  string
	httpClient *http.Client
}

// NewSeaweedFSBlobStore creates a new SeaweedFS blob store
func NewSeaweedFSBlobStore(masterURL string) (*SeaweedFSBlobStore, error) {
	if masterURL == "" {
		return nil, fmt.Errorf("masterURL is required")
	}

	return &SeaweedFSBlobStore{
		masterURL:  strings.TrimSuffix(masterURL, "/"),
		httpClient: &http.Client{},
	}, nil
}

// assignResponse represents the response from /dir/assign endpoint
type assignResponse struct {
	Fid       string `json:"fid"`
	URL       string `json:"url"`
	PublicURL string `json:"publicUrl"`
	Count     int    `json:"count"`
	Error     string `json:"error"`
}

// Put stores a blob and returns its locator (Fid) and ETag
func (s *SeaweedFSBlobStore) Put(ctx context.Context, r io.Reader, size int64, contentType string) (types.BlobLocator, string, error) {
	// Step 1: Assign a file ID from master
	assignURL := fmt.Sprintf("%s/dir/assign", s.masterURL)
	resp, err := s.httpClient.Get(assignURL)
	if err != nil {
		return "", "", fmt.Errorf("failed to assign fid: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", "", fmt.Errorf("assign failed with status: %d", resp.StatusCode)
	}

	var assign assignResponse
	if err := json.NewDecoder(resp.Body).Decode(&assign); err != nil {
		return "", "", fmt.Errorf("failed to decode assign response: %w", err)
	}

	if assign.Error != "" {
		return "", "", fmt.Errorf("assign error: %s", assign.Error)
	}

	// Step 2: Upload the blob to the assigned volume server
	uploadURL := fmt.Sprintf("http://%s/%s", assign.URL, assign.Fid)

	// Read all data into buffer to get content
	data, err := io.ReadAll(r)
	if err != nil {
		return "", "", fmt.Errorf("failed to read data: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", uploadURL, bytes.NewReader(data))
	if err != nil {
		return "", "", fmt.Errorf("failed to create upload request: %w", err)
	}

	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}

	uploadResp, err := s.httpClient.Do(req)
	if err != nil {
		return "", "", fmt.Errorf("failed to upload blob: %w", err)
	}
	defer uploadResp.Body.Close()

	if uploadResp.StatusCode != http.StatusCreated && uploadResp.StatusCode != http.StatusOK {
		body, err := io.ReadAll(uploadResp.Body)
		if err != nil {
			return "", "", fmt.Errorf("upload failed with status %d (failed to read response body: %w)", uploadResp.StatusCode, err)
		}
		return "", "", fmt.Errorf("upload failed with status %d: %s", uploadResp.StatusCode, string(body))
	}

	// Parse response to get ETag
	var uploadResult struct {
		Name  string `json:"name"`
		Size  int64  `json:"size"`
		ETag  string `json:"eTag"`
		Error string `json:"error"`
	}
	if err := json.NewDecoder(uploadResp.Body).Decode(&uploadResult); err != nil {
		// If we can't decode, just use empty ETag
		uploadResult.ETag = ""
	}

	if uploadResult.Error != "" {
		return "", "", fmt.Errorf("upload error: %s", uploadResult.Error)
	}

	// Return Fid as locator
	// Format: "fid@volumeURL" to include volume server URL for retrieval
	locator := fmt.Sprintf("%s@%s", assign.Fid, assign.URL)

	return types.BlobLocator(locator), uploadResult.ETag, nil
}

// Get retrieves a blob by its locator (Fid)
func (s *SeaweedFSBlobStore) Get(ctx context.Context, loc types.BlobLocator) (io.ReadCloser, error) {
	// Parse locator to extract Fid and volume URL
	parts := strings.Split(string(loc), "@")
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid blob locator format: %s", loc)
	}

	fid := parts[0]
	volumeURL := parts[1]

	// Construct download URL
	downloadURL := fmt.Sprintf("http://%s/%s", volumeURL, fid)

	req, err := http.NewRequestWithContext(ctx, "GET", downloadURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create get request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to get blob: %w", err)
	}

	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, fmt.Errorf("blob not found: %s", loc)
	}

	if resp.StatusCode != http.StatusOK {
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("get failed with status %d (failed to read response body: %w)", resp.StatusCode, err)
		}
		return nil, fmt.Errorf("get failed with status %d: %s", resp.StatusCode, string(body))
	}

	return resp.Body, nil
}

// GetRange retrieves a partial blob content
func (s *SeaweedFSBlobStore) GetRange(ctx context.Context, loc types.BlobLocator, rangeInfo *RangeInfo) (io.ReadCloser, error) {
	// Parse locator to extract Fid and volume URL
	parts := strings.Split(string(loc), "@")
	if len(parts) != 2 {
		return nil, fmt.Errorf("invalid blob locator format: %s", loc)
	}

	fid := parts[0]
	volumeURL := parts[1]

	// Construct download URL
	downloadURL := fmt.Sprintf("http://%s/%s", volumeURL, fid)

	req, err := http.NewRequestWithContext(ctx, "GET", downloadURL, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create get request: %w", err)
	}

	// Add Range header if specified
	if rangeInfo != nil {
		rangeHeader := fmt.Sprintf("bytes=%d-%d", rangeInfo.Start, rangeInfo.End)
		req.Header.Set("Range", rangeHeader)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to get blob: %w", err)
	}

	if resp.StatusCode == http.StatusNotFound {
		resp.Body.Close()
		return nil, fmt.Errorf("blob not found: %s", loc)
	}

	// Accept both 200 (full content) and 206 (partial content)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusPartialContent {
		body, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("get failed with status %d (failed to read response body: %w)", resp.StatusCode, err)
		}
		return nil, fmt.Errorf("get failed with status %d: %s", resp.StatusCode, string(body))
	}

	return resp.Body, nil
}

// Delete removes a blob by its locator (Fid)
func (s *SeaweedFSBlobStore) Delete(ctx context.Context, loc types.BlobLocator) error {
	// Parse locator to extract Fid and volume URL
	parts := strings.Split(string(loc), "@")
	if len(parts) != 2 {
		return fmt.Errorf("invalid blob locator format: %s", loc)
	}

	fid := parts[0]
	volumeURL := parts[1]

	// Construct delete URL
	deleteURL := fmt.Sprintf("http://%s/%s", volumeURL, fid)

	req, err := http.NewRequestWithContext(ctx, "DELETE", deleteURL, nil)
	if err != nil {
		return fmt.Errorf("failed to create delete request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to delete blob: %w", err)
	}
	defer resp.Body.Close()

	// Accept both 200 and 404 (already deleted)
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted && resp.StatusCode != http.StatusNotFound {
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			return fmt.Errorf("delete failed with status %d (failed to read response body: %w)", resp.StatusCode, err)
		}
		return fmt.Errorf("delete failed with status %d: %s", resp.StatusCode, string(body))
	}

	return nil
}

// Head retrieves blob metadata without the content
func (s *SeaweedFSBlobStore) Head(ctx context.Context, loc types.BlobLocator) (size int64, err error) {
	// Parse locator to extract Fid and volume URL
	parts := strings.Split(string(loc), "@")
	if len(parts) != 2 {
		return 0, fmt.Errorf("invalid blob locator format: %s", loc)
	}

	fid := parts[0]
	volumeURL := parts[1]

	// Construct head URL
	headURL := fmt.Sprintf("http://%s/%s", volumeURL, fid)

	req, err := http.NewRequestWithContext(ctx, "HEAD", headURL, nil)
	if err != nil {
		return 0, fmt.Errorf("failed to create head request: %w", err)
	}

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("failed to head blob: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return 0, fmt.Errorf("blob not found: %s", loc)
	}

	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("head failed with status: %d", resp.StatusCode)
	}

	return resp.ContentLength, nil
}
