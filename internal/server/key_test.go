package server_test

import (
	"strings"
	"testing"

	"github.com/claytoncasey01/conn/internal/secret"
)

func testKey(t *testing.T) secret.Secret {
	t.Helper()

	key, err := secret.Parse(strings.Repeat("A", 43))
	if err != nil {
		t.Fatal(err)
	}

	return key
}
