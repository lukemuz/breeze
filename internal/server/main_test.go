package server_test

import (
	"os"
	"testing"

	"github.com/lukemuz/breeze/internal/agents/agentstest"
)

func TestMain(m *testing.M) {
	agentstest.Main()
	os.Exit(m.Run())
}
