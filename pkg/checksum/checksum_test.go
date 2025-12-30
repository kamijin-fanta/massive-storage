package checksum

import (
	"bytes"
	"strings"
	"testing"
)

func TestCalculateMD5(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "empty string",
			input:    "",
			expected: "d41d8cd98f00b204e9800998ecf8427e",
		},
		{
			name:     "Hello, World!",
			input:    "Hello, World!",
			expected: "65a8e27d8879283831b664bd8b7f0ad4",
		},
		{
			name:     "test data",
			input:    "test data",
			expected: "eb733a00c0c9d336e65691a37ab54293",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := strings.NewReader(tt.input)
			result, err := CalculateMD5(reader)
			if err != nil {
				t.Fatalf("CalculateMD5 failed: %v", err)
			}
			if result != tt.expected {
				t.Errorf("Expected MD5 %s, got %s", tt.expected, result)
			}
		})
	}
}

func TestCalculateCRC64NVME(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "empty string",
			input: "",
		},
		{
			name:  "Hello, World!",
			input: "Hello, World!",
		},
		{
			name:  "test data",
			input: "test data",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reader := strings.NewReader(tt.input)
			result, err := CalculateCRC64NVME(reader)
			if err != nil {
				t.Fatalf("CalculateCRC64NVME failed: %v", err)
			}
			if result == "" {
				t.Error("Expected non-empty CRC64NVME result")
			}
			// Result should be valid base64
			if len(result) != 12 { // 8 bytes base64 encoded = 12 characters (with padding)
				t.Errorf("Expected base64 length 12, got %d", len(result))
			}
		})
	}
}

func TestCalculator(t *testing.T) {
	testData := []byte("Hello, World!")

	t.Run("MD5 only", func(t *testing.T) {
		calc := NewCalculator("MD5")
		calc.Write(testData)

		md5 := calc.MD5Hex()
		if md5 != "65a8e27d8879283831b664bd8b7f0ad4" {
			t.Errorf("Unexpected MD5: %s", md5)
		}

		crc64 := calc.CRC64NVMEBase64()
		if crc64 != "" {
			t.Errorf("Expected empty CRC64NVME, got %s", crc64)
		}
	})

	t.Run("CRC64NVME only", func(t *testing.T) {
		calc := NewCalculator("CRC64NVME")
		calc.Write(testData)

		md5 := calc.MD5Hex()
		if md5 != "" {
			t.Errorf("Expected empty MD5, got %s", md5)
		}

		crc64 := calc.CRC64NVMEBase64()
		if crc64 == "" {
			t.Error("Expected non-empty CRC64NVME")
		}
	})

	t.Run("Both algorithms", func(t *testing.T) {
		calc := NewCalculator("MD5", "CRC64NVME")
		calc.Write(testData)

		md5 := calc.MD5Hex()
		if md5 != "65a8e27d8879283831b664bd8b7f0ad4" {
			t.Errorf("Unexpected MD5: %s", md5)
		}

		crc64 := calc.CRC64NVMEBase64()
		if crc64 == "" {
			t.Error("Expected non-empty CRC64NVME")
		}
	})

	t.Run("No algorithms", func(t *testing.T) {
		calc := NewCalculator()
		n, err := calc.Write(testData)
		if err != nil {
			t.Fatalf("Write failed: %v", err)
		}
		if n != len(testData) {
			t.Errorf("Expected to write %d bytes, got %d", len(testData), n)
		}
	})
}

func TestValidateMD5(t *testing.T) {
	testData := "Hello, World!"
	expectedMD5 := "65a8e27d8879283831b664bd8b7f0ad4"

	t.Run("valid MD5", func(t *testing.T) {
		reader := strings.NewReader(testData)
		valid, err := ValidateMD5(reader, expectedMD5)
		if err != nil {
			t.Fatalf("ValidateMD5 failed: %v", err)
		}
		if !valid {
			t.Error("Expected MD5 to be valid")
		}
	})

	t.Run("invalid MD5", func(t *testing.T) {
		reader := strings.NewReader(testData)
		valid, err := ValidateMD5(reader, "wronghash")
		if err != nil {
			t.Fatalf("ValidateMD5 failed: %v", err)
		}
		if valid {
			t.Error("Expected MD5 to be invalid")
		}
	})
}

func TestValidateCRC64NVME(t *testing.T) {
	testData := "Hello, World!"
	reader1 := strings.NewReader(testData)
	expectedCRC64, err := CalculateCRC64NVME(reader1)
	if err != nil {
		t.Fatalf("Failed to calculate expected CRC64: %v", err)
	}

	t.Run("valid CRC64NVME", func(t *testing.T) {
		reader := strings.NewReader(testData)
		valid, err := ValidateCRC64NVME(reader, expectedCRC64)
		if err != nil {
			t.Fatalf("ValidateCRC64NVME failed: %v", err)
		}
		if !valid {
			t.Error("Expected CRC64NVME to be valid")
		}
	})

	t.Run("invalid CRC64NVME", func(t *testing.T) {
		reader := strings.NewReader(testData)
		valid, err := ValidateCRC64NVME(reader, "AAAAAAAAAAAAA==")
		if err != nil {
			t.Fatalf("ValidateCRC64NVME failed: %v", err)
		}
		if valid {
			t.Error("Expected CRC64NVME to be invalid")
		}
	})
}

func TestCRC64NVMEConsistency(t *testing.T) {
	testData := []byte("Test data for consistency check")

	// Calculate using Calculator
	calc := NewCalculator("CRC64NVME")
	calc.Write(testData)
	result1 := calc.CRC64NVMEBase64()

	// Calculate using standalone function
	result2, err := CalculateCRC64NVME(bytes.NewReader(testData))
	if err != nil {
		t.Fatalf("CalculateCRC64NVME failed: %v", err)
	}

	if result1 != result2 {
		t.Errorf("CRC64NVME results don't match: Calculator=%s, Function=%s", result1, result2)
	}
}
