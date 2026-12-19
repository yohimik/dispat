package models

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

const (
	percentUnit          = "%"
	invalidPhysicalLimit = "invalid quantity %q, expected a positive whole number and an explicit unit"
	decimalDigits        = "0123456789"
)

// isUnsignedDecimal guards strconv, which would also take a leading sign.
func isUnsignedDecimal(value string) bool {
	return value != "" && strings.Trim(value, decimalDigits) == ""
}

// ParseCPUPercent reads a CPU limit where 100% is one logical CPU. It sets no
// ceiling: Docker refuses more CPUs than the machine has when a task starts.
func ParseCPUPercent(value string) (int, error) {
	number, found := strings.CutSuffix(value, percentUnit)
	n, err := strconv.Atoi(number)
	if err != nil || n <= 0 || !found || !isUnsignedDecimal(number) {
		return 0, fmt.Errorf(invalidPhysicalLimit, value)
	}
	return n, nil
}

// ParseBytes reads a size with a decimal (KB) or binary (KiB) unit.
func ParseBytes(value string) (int64, error) {
	for _, unit := range []struct {
		name  string
		scale int64
	}{
		{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10},
		{"TB", 1e12}, {"GB", 1e9}, {"MB", 1e6}, {"KB", 1e3}, {"B", 1},
	} {
		if !strings.HasSuffix(value, unit.name) {
			continue
		}
		number := strings.TrimSuffix(value, unit.name)
		n, err := strconv.ParseInt(number, 10, 64)
		if err == nil && n > 0 && n <= math.MaxInt64/unit.scale && isUnsignedDecimal(number) {
			return n * unit.scale, nil
		}
		break
	}
	return 0, fmt.Errorf(invalidPhysicalLimit, value)
}
