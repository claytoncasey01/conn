// Package testtime stretches the time limits tests wait for, so a slow machine gets more time.
package testtime

import (
	"os"
	"strconv"
	"time"
)

const scaleVariable = "CONN_TEST_TIME_SCALE"

// Scaled is limit stretched by CONN_TEST_TIME_SCALE, or limit when it is unset or not above 1.
func Scaled(limit time.Duration) time.Duration {
	value, ok := os.LookupEnv(scaleVariable)
	if !ok {
		return limit
	}

	factor, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return limit
	}

	if factor <= 1 {
		return limit
	}

	return time.Duration(float64(limit) * factor)
}
