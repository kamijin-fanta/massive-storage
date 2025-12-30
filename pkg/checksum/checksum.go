package checksum

import (
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"hash"
	"hash/crc64"
	"io"
)

// NVMe CRC64 polynomial (0x9A6C9329AC4BC9B5)
// This is the polynomial used in NVMe specification
var crc64NVMETable = crc64.MakeTable(0x9A6C9329AC4BC9B5)

// Calculator provides methods to calculate checksums for data
type Calculator struct {
	md5Hash       hash.Hash
	crc64NVMEHash hash.Hash64
	writer        io.Writer
}

// NewCalculator creates a new checksum calculator
func NewCalculator(algorithms ...string) *Calculator {
	c := &Calculator{}

	var writers []io.Writer

	for _, algo := range algorithms {
		switch algo {
		case "MD5":
			c.md5Hash = md5.New()
			writers = append(writers, c.md5Hash)
		case "CRC64NVME":
			c.crc64NVMEHash = crc64.New(crc64NVMETable)
			writers = append(writers, c.crc64NVMEHash)
		}
	}

	if len(writers) > 0 {
		c.writer = io.MultiWriter(writers...)
	}

	return c
}

// Write implements io.Writer interface
func (c *Calculator) Write(p []byte) (n int, err error) {
	if c.writer == nil {
		return len(p), nil
	}
	return c.writer.Write(p)
}

// MD5Hex returns the MD5 hash as a hex-encoded string
func (c *Calculator) MD5Hex() string {
	if c.md5Hash == nil {
		return ""
	}
	return hex.EncodeToString(c.md5Hash.Sum(nil))
}

// CRC64NVMEBase64 returns the CRC64NVME hash as a base64-encoded string
func (c *Calculator) CRC64NVMEBase64() string {
	if c.crc64NVMEHash == nil {
		return ""
	}
	sum := c.crc64NVMEHash.Sum64()
	// Convert uint64 to 8-byte slice in big-endian order
	bytes := make([]byte, 8)
	bytes[0] = byte(sum >> 56)
	bytes[1] = byte(sum >> 48)
	bytes[2] = byte(sum >> 40)
	bytes[3] = byte(sum >> 32)
	bytes[4] = byte(sum >> 24)
	bytes[5] = byte(sum >> 16)
	bytes[6] = byte(sum >> 8)
	bytes[7] = byte(sum)
	return base64.StdEncoding.EncodeToString(bytes)
}

// CalculateMD5 calculates MD5 hash of data and returns hex-encoded string
func CalculateMD5(data io.Reader) (string, error) {
	h := md5.New()
	if _, err := io.Copy(h, data); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// CalculateCRC64NVME calculates CRC64NVME hash and returns base64-encoded string
func CalculateCRC64NVME(data io.Reader) (string, error) {
	h := crc64.New(crc64NVMETable)
	if _, err := io.Copy(h, data); err != nil {
		return "", err
	}
	sum := h.Sum64()
	bytes := make([]byte, 8)
	bytes[0] = byte(sum >> 56)
	bytes[1] = byte(sum >> 48)
	bytes[2] = byte(sum >> 40)
	bytes[3] = byte(sum >> 32)
	bytes[4] = byte(sum >> 24)
	bytes[5] = byte(sum >> 16)
	bytes[6] = byte(sum >> 8)
	bytes[7] = byte(sum)
	return base64.StdEncoding.EncodeToString(bytes), nil
}

// ValidateMD5 validates that data matches the expected MD5 hash (hex-encoded)
func ValidateMD5(data io.Reader, expectedMD5Hex string) (bool, error) {
	actual, err := CalculateMD5(data)
	if err != nil {
		return false, err
	}
	return actual == expectedMD5Hex, nil
}

// ValidateCRC64NVME validates that data matches expected CRC64NVME (base64-encoded)
func ValidateCRC64NVME(data io.Reader, expectedCRC64Base64 string) (bool, error) {
	actual, err := CalculateCRC64NVME(data)
	if err != nil {
		return false, err
	}
	return actual == expectedCRC64Base64, nil
}
