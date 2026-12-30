package main

import (
	"context"
	"testing"
)

func TestRequiresExplicitDatabase(t *testing.T) {
	for _, dsn := range []string{"", "postgres://server:invalid/db"} {
		if p, e := openDatabase(context.Background(), dsn); e == nil || p != nil {
			t.Fatal("unexpected fallback")
		}
	}
}
