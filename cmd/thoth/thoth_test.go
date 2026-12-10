package main

import (
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/ramblingenzyme/perankh/internal/e2e"
)

func TestMain(m *testing.M) {
	testscript.Main(m, map[string]func(){"thoth": main})
}

func TestScripts(t *testing.T) { e2e.Run(t) }
