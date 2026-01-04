package s3

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

const (
	authorizationHeader = "Authorization"
	dateHeader          = "X-Amz-Date"
	contentSha256Header = "X-Amz-Content-Sha256"
	algorithm           = "AWS4-HMAC-SHA256"
	serviceName         = "s3"
	timestampFormat     = "20060102T150405Z"
	shortDateFormat     = "20060102"
	maxTimeDrift        = 15 * time.Minute
	// maxBodySizeForSignature limits body size during signature verification to prevent resource exhaustion
	maxBodySizeForSignature = 10 * 1024 * 1024 // 10MB
)

// SignatureVerifier handles AWS Signature V4 verification
type SignatureVerifier struct {
	accessKey string
	secretKey string
}

// NewSignatureVerifier creates a new signature verifier
func NewSignatureVerifier(accessKey, secretKey string) *SignatureVerifier {
	return &SignatureVerifier{
		accessKey: accessKey,
		secretKey: secretKey,
	}
}

// VerifyRequest verifies the AWS Signature V4 of an HTTP request
func (sv *SignatureVerifier) VerifyRequest(r *http.Request) error {
	// Get authorization header
	authHeader := r.Header.Get(authorizationHeader)
	if authHeader == "" {
		return fmt.Errorf("missing authorization header")
	}

	// Parse authorization header
	creds, signedHeaders, providedSignature, err := sv.parseAuthHeader(authHeader)
	if err != nil {
		return err
	}

	// Verify access key
	if creds.AccessKey != sv.accessKey {
		return fmt.Errorf("invalid access key")
	}

	// Verify timestamp
	timestamp := r.Header.Get(dateHeader)
	if timestamp == "" {
		return fmt.Errorf("missing x-amz-date header")
	}

	requestTime, err := time.Parse(timestampFormat, timestamp)
	if err != nil {
		return fmt.Errorf("invalid timestamp format")
	}

	if time.Since(requestTime).Abs() > maxTimeDrift {
		return fmt.Errorf("request time too skewed")
	}

	// Calculate expected signature
	expectedSignature, err := sv.calculateSignature(r, creds, signedHeaders)
	if err != nil {
		return err
	}

	// Compare signatures using constant-time comparison to prevent timing attacks
	if subtle.ConstantTimeCompare([]byte(expectedSignature), []byte(providedSignature)) != 1 {
		return fmt.Errorf("signature does not match")
	}

	return nil
}

// Credentials holds parsed AWS credentials
type Credentials struct {
	AccessKey string
	Date      string
	Region    string
	Service   string
}

// parseAuthHeader parses the Authorization header
// Format: AWS4-HMAC-SHA256 Credential=AKIAIOSFODNN7EXAMPLE/20130524/us-east-1/s3/aws4_request, SignedHeaders=host;range;x-amz-date, Signature=...
func (sv *SignatureVerifier) parseAuthHeader(authHeader string) (*Credentials, []string, string, error) {
	if !strings.HasPrefix(authHeader, algorithm+" ") {
		return nil, nil, "", fmt.Errorf("invalid algorithm")
	}

	authHeader = strings.TrimPrefix(authHeader, algorithm+" ")

	// Split by comma and trim spaces from each part
	// This handles both "Credential=..., SignedHeaders=..., Signature=..." (AWS SDK)
	// and "Credential=...,SignedHeaders=...,Signature=..." (MinIO SDK) formats
	parts := strings.Split(authHeader, ",")

	var credentialStr, signedHeadersStr, signature string

	for _, part := range parts {
		// Trim any leading/trailing whitespace from each part
		part = strings.TrimSpace(part)
		if strings.HasPrefix(part, "Credential=") {
			credentialStr = strings.TrimPrefix(part, "Credential=")
		} else if strings.HasPrefix(part, "SignedHeaders=") {
			signedHeadersStr = strings.TrimPrefix(part, "SignedHeaders=")
		} else if strings.HasPrefix(part, "Signature=") {
			signature = strings.TrimPrefix(part, "Signature=")
		}
	}

	if credentialStr == "" || signedHeadersStr == "" || signature == "" {
		return nil, nil, "", fmt.Errorf("invalid authorization header format")
	}

	// Parse credential: access_key/date/region/service/aws4_request
	credParts := strings.Split(credentialStr, "/")
	if len(credParts) != 5 {
		return nil, nil, "", fmt.Errorf("invalid credential format")
	}

	creds := &Credentials{
		AccessKey: credParts[0],
		Date:      credParts[1],
		Region:    credParts[2],
		Service:   credParts[3],
	}

	signedHeaders := strings.Split(signedHeadersStr, ";")

	return creds, signedHeaders, signature, nil
}

// calculateSignature calculates the expected AWS Signature V4
func (sv *SignatureVerifier) calculateSignature(r *http.Request, creds *Credentials, signedHeaders []string) (string, error) {
	// Step 1: Create canonical request
	canonicalRequest, err := sv.createCanonicalRequest(r, signedHeaders)
	if err != nil {
		return "", err
	}

	// Debug logging (commented out for production)
	// fmt.Printf("=== Debug Canonical Request ===\n%s\n=== End ===\n", canonicalRequest)

	// Step 2: Create string to sign
	timestamp := r.Header.Get(dateHeader)
	credentialScope := fmt.Sprintf("%s/%s/%s/aws4_request", creds.Date, creds.Region, creds.Service)

	hasher := sha256.New()
	hasher.Write([]byte(canonicalRequest))
	canonicalRequestHash := hex.EncodeToString(hasher.Sum(nil))

	stringToSign := fmt.Sprintf("%s\n%s\n%s\n%s",
		algorithm,
		timestamp,
		credentialScope,
		canonicalRequestHash,
	)

	// Debug logging (commented out for production)
	// fmt.Printf("=== Debug String to Sign ===\n%s\n=== End ===\n", stringToSign)

	// Step 3: Calculate signing key
	signingKey := sv.getSigningKey(creds.Date, creds.Region, creds.Service)

	// Step 4: Calculate signature
	mac := hmac.New(sha256.New, signingKey)
	mac.Write([]byte(stringToSign))
	signature := hex.EncodeToString(mac.Sum(nil))

	return signature, nil
}

// createCanonicalRequest creates the canonical request string
func (sv *SignatureVerifier) createCanonicalRequest(r *http.Request, signedHeaders []string) (string, error) {
	// HTTP Method
	method := r.Method

	// Canonical URI
	// The path is already URL-decoded by Go's http package, so we need to
	// re-encode it according to AWS Signature V4 requirements
	canonicalURI := r.URL.EscapedPath()
	if canonicalURI == "" {
		canonicalURI = "/"
	}

	// Canonical Query String
	canonicalQueryString := sv.getCanonicalQueryString(r)

	// Canonical Headers
	canonicalHeaders := sv.getCanonicalHeaders(r, signedHeaders)

	// Signed Headers
	signedHeadersStr := strings.Join(signedHeaders, ";")

	// Payload Hash
	payloadHash := r.Header.Get(contentSha256Header)
	if payloadHash == "" {
		// If not provided, calculate from body
		if r.Body != nil {
			// Limit body reading to prevent resource exhaustion
			limitedReader := io.LimitReader(r.Body, maxBodySizeForSignature)
			bodyBytes, err := io.ReadAll(limitedReader)
			if err != nil {
				return "", err
			}
			r.Body = io.NopCloser(bytes.NewReader(bodyBytes))

			hasher := sha256.New()
			hasher.Write(bodyBytes)
			payloadHash = hex.EncodeToString(hasher.Sum(nil))
		} else {
			// Empty body
			hasher := sha256.New()
			payloadHash = hex.EncodeToString(hasher.Sum(nil))
		}
	} else if payloadHash == "UNSIGNED-PAYLOAD" { //nolint:staticcheck // SA9003: intentionally empty - UNSIGNED-PAYLOAD is used as-is
		// If the client explicitly sets UNSIGNED-PAYLOAD, we must use it as-is
		// This is common with streaming uploads where the body can't be read twice
		// The payload hash should remain "UNSIGNED-PAYLOAD" for signature verification
	}

	canonicalRequest := fmt.Sprintf("%s\n%s\n%s\n%s\n%s\n%s",
		method,
		canonicalURI,
		canonicalQueryString,
		canonicalHeaders,
		signedHeadersStr,
		payloadHash,
	)

	return canonicalRequest, nil
}

// getCanonicalQueryString creates the canonical query string
func (sv *SignatureVerifier) getCanonicalQueryString(r *http.Request) string {
	if r.URL.RawQuery == "" {
		return ""
	}

	queryParams := r.URL.Query()
	var keys []string
	for k := range queryParams {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var pairs []string
	for _, k := range keys {
		values := queryParams[k]
		sort.Strings(values) // Sort values as well
		for _, v := range values {
			// URL encode both key and value according to AWS Signature V4 spec
			// Use QueryEscape which is compatible with AWS signing requirements
			encodedKey := url.QueryEscape(k)
			encodedValue := url.QueryEscape(v)
			pairs = append(pairs, fmt.Sprintf("%s=%s", encodedKey, encodedValue))
		}
	}

	return strings.Join(pairs, "&")
}

// getCanonicalHeaders creates the canonical headers string
func (sv *SignatureVerifier) getCanonicalHeaders(r *http.Request, signedHeaders []string) string {
	headers := make(map[string][]string)

	for _, h := range signedHeaders {
		headerName := strings.ToLower(h)

		// Special handling for Host header which may not be in r.Header
		if headerName == "host" {
			if r.Host != "" {
				headers[headerName] = []string{r.Host}
				continue
			}
		}

		// Get all values for this header (case-insensitive lookup)
		var values []string
		for k, v := range r.Header {
			if strings.ToLower(k) == headerName {
				values = v
				break
			}
		}

		if len(values) > 0 {
			// Trim whitespace and collapse multiple spaces
			trimmed := make([]string, len(values))
			for i, v := range values {
				// Trim leading/trailing whitespace and collapse internal whitespace
				trimmed[i] = strings.Join(strings.Fields(v), " ")
			}
			headers[headerName] = trimmed
		}
	}

	var keys []string
	for k := range headers {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var canonicalHeaders string
	for _, k := range keys {
		// Join multiple values with comma
		headerValue := strings.Join(headers[k], ",")
		canonicalHeaders += fmt.Sprintf("%s:%s\n", k, headerValue)
	}

	return canonicalHeaders
}

// getSigningKey derives the signing key
func (sv *SignatureVerifier) getSigningKey(date, region, service string) []byte {
	kDate := sv.hmacSHA256([]byte("AWS4"+sv.secretKey), []byte(date))
	kRegion := sv.hmacSHA256(kDate, []byte(region))
	kService := sv.hmacSHA256(kRegion, []byte(service))
	kSigning := sv.hmacSHA256(kService, []byte("aws4_request"))
	return kSigning
}

// hmacSHA256 calculates HMAC-SHA256
func (sv *SignatureVerifier) hmacSHA256(key, data []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(data)
	return mac.Sum(nil)
}
