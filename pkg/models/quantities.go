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
)

func ParseCPUPercent(value string) (int, error) {
	n, err := strconv.Atoi(strings.TrimSuffix(value, percentUnit))
	if err != nil || n <= 0 || !strings.HasSuffix(value, percentUnit) {
		return 0, fmt.Errorf(invalidPhysicalLimit, value)
	}
	return n, nil
}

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
		n, err := strconv.ParseInt(strings.TrimSuffix(value, unit.name), 10, 64)
		if err == nil && n > 0 && n <= math.MaxInt64/unit.scale {
			return n * unit.scale, nil
		}
		break
	}
	return 0, fmt.Errorf(invalidPhysicalLimit, value)
}
