package main

import (
	"testing"

	"go-spring.org/spring/gs"
)

func TestWiring(t *testing.T) {
	if err := gs.Validate(); err != nil {
		t.Fatal(err)
	}
}
