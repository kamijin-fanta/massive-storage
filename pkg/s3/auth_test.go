package s3

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/kamijin-fanta/massive-storage/pkg/storage"
)

func TestSignatureVerification(t *testing.T) {
	accessKey := "AKIAIOSFODNN7EXAMPLE"
	secretKey := "wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY"
	region := "us-east-1"

	// Create handler with auth enabled
	tmpDir, err := os.MkdirTemp("", "auth-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	store, err := storage.NewLocalFS(tmpDir)
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}

	handler := NewHandlerWithAuth(store, accessKey, secretKey)

	t.Run("Missing Authorization Header", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusBadRequest {
			t.Errorf("Expected status 400, got %d", w.Code)
		}

		body := w.Body.String()
		if !strings.Contains(body, "MissingSecurityHeader") {
			t.Errorf("Expected MissingSecurityHeader error, got: %s", body)
		}
	})

	t.Run("Invalid Access Key", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		timestamp := time.Now().UTC().Format(timestampFormat)

		req.Header.Set("X-Amz-Date", timestamp)
		req.Header.Set("Authorization", fmt.Sprintf(
			"AWS4-HMAC-SHA256 Credential=WRONGKEY/%s/%s/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=invalid",
			timestamp[:8], region,
		))
		req.Header.Set("Host", "localhost:8080")

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("Expected status 403, got %d", w.Code)
		}

		body := w.Body.String()
		// After security fix: invalid access key returns SignatureDoesNotMatch to prevent information leakage
		if !strings.Contains(body, "SignatureDoesNotMatch") {
			t.Errorf("Expected SignatureDoesNotMatch error, got: %s", body)
		}
	})

	t.Run("Request Time Too Skewed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		// Use timestamp from 20 minutes ago
		timestamp := time.Now().UTC().Add(-20 * time.Minute).Format(timestampFormat)

		req.Header.Set("X-Amz-Date", timestamp)
		req.Header.Set("Authorization", fmt.Sprintf(
			"AWS4-HMAC-SHA256 Credential=%s/%s/%s/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=invalid",
			accessKey, timestamp[:8], region,
		))
		req.Header.Set("Host", "localhost:8080")

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("Expected status 403, got %d", w.Code)
		}

		body := w.Body.String()
		if !strings.Contains(body, "RequestTimeTooSkewed") {
			t.Errorf("Expected RequestTimeTooSkewed error, got: %s", body)
		}
	})

	t.Run("Invalid Signature", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		timestamp := time.Now().UTC().Format(timestampFormat)

		req.Header.Set("X-Amz-Date", timestamp)
		req.Header.Set("Authorization", fmt.Sprintf(
			"AWS4-HMAC-SHA256 Credential=%s/%s/%s/s3/aws4_request, SignedHeaders=host;x-amz-date, Signature=invalidsignature",
			accessKey, timestamp[:8], region,
		))
		req.Header.Set("Host", "localhost:8080")
		req.Header.Set("X-Amz-Content-Sha256", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855") // empty body hash

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusForbidden {
			t.Errorf("Expected status 403, got %d", w.Code)
		}

		body := w.Body.String()
		if !strings.Contains(body, "SignatureDoesNotMatch") {
			t.Errorf("Expected SignatureDoesNotMatch error, got: %s", body)
		}
	})

	t.Run("Valid Signature - ListBuckets", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		timestamp := time.Now().UTC().Format(timestampFormat)
		date := timestamp[:8]

		req.Host = "localhost:8080"
		req.Header.Set("X-Amz-Date", timestamp)
		req.Header.Set("X-Amz-Content-Sha256", "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")

		// Calculate signature
		signature := calculateTestSignature(req, accessKey, secretKey, region, date, timestamp)

		req.Header.Set("Authorization", fmt.Sprintf(
			"AWS4-HMAC-SHA256 Credential=%s/%s/%s/s3/aws4_request, SignedHeaders=host;x-amz-content-sha256;x-amz-date, Signature=%s",
			accessKey, date, region, signature,
		))

		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d. Body: %s", w.Code, w.Body.String())
		}
	})
}

// calculateTestSignature calculates AWS Signature V4 for testing
func calculateTestSignature(req *http.Request, accessKey, secretKey, region, date, timestamp string) string {
	// Canonical request
	canonicalHeaders := fmt.Sprintf("host:%s\nx-amz-content-sha256:%s\nx-amz-date:%s\n",
		req.Host,
		req.Header.Get("X-Amz-Content-Sha256"),
		timestamp,
	)
	signedHeaders := "host;x-amz-content-sha256;x-amz-date"

	canonicalRequest := fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s",
		req.Method,
		req.URL.Path,
		"", // query string
		canonicalHeaders,
		signedHeaders,
		req.Header.Get("X-Amz-Content-Sha256"),
	)

	hasher := sha256.New()
	hasher.Write([]byte(canonicalRequest))
	canonicalRequestHash := hex.EncodeToString(hasher.Sum(nil))

	// String to sign
	credentialScope := fmt.Sprintf("%s/%s/s3/aws4_request", date, region)
	stringToSign := fmt.Sprintf("AWS4-HMAC-SHA256\n%s\n%s\n%s",
		timestamp,
		credentialScope,
		canonicalRequestHash,
	)

	// Signing key
	kDate := hmacSHA256([]byte("AWS4"+secretKey), []byte(date))
	kRegion := hmacSHA256(kDate, []byte(region))
	kService := hmacSHA256(kRegion, []byte("s3"))
	kSigning := hmacSHA256(kService, []byte("aws4_request"))

	// Signature
	signature := hmacSHA256(kSigning, []byte(stringToSign))
	return hex.EncodeToString(signature)
}

func hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}

func TestHandlerWithoutAuth(t *testing.T) {
	tmpDir, err := os.MkdirTemp("", "no-auth-test-*")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	store, err := storage.NewLocalFS(tmpDir)
	if err != nil {
		t.Fatalf("Failed to create storage: %v", err)
	}

	handler := NewHandler(store)

	t.Run("Anonymous Access Allowed", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()

		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200 for anonymous access, got %d", w.Code)
		}
	})

	t.Run("Create and List Buckets Without Auth", func(t *testing.T) {
		// Create bucket
		req := httptest.NewRequest(http.MethodPut, "/test-bucket", nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d", w.Code)
		}

		// List buckets
		req = httptest.NewRequest(http.MethodGet, "/", nil)
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d", w.Code)
		}

		body := w.Body.String()
		if !strings.Contains(body, "test-bucket") {
			t.Error("Expected to find test-bucket in response")
		}
	})

	t.Run("Put and Get Object Without Auth", func(t *testing.T) {
		// Ensure bucket exists
		store.CreateBucket("test-bucket")

		// Put object
		content := "test content"
		req := httptest.NewRequest(http.MethodPut, "/test-bucket/test.txt", bytes.NewReader([]byte(content)))
		req.Header.Set("Content-Type", "text/plain")
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d", w.Code)
		}

		// Get object
		req = httptest.NewRequest(http.MethodGet, "/test-bucket/test.txt", nil)
		w = httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Errorf("Expected status 200, got %d", w.Code)
		}

		if w.Body.String() != content {
			t.Errorf("Expected content %q, got %q", content, w.Body.String())
		}
	})
}
