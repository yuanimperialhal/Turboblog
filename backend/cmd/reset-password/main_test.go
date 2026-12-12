package main

import (
	"os"
	"strings"
	"testing"
)

func TestRejectArgumentsAndRedirectedInput(t *testing.T) {
	t.Setenv("ENV_FILE", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("SQLITE_FILE", t.TempDir()+"/missing.sqlite")
	pipe, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer pipe.Close()
	w.Close()
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"private-detail"}, "参数"},
		{nil, "终端"},
	} {
		err := run(tc.args, pipe)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-detail") {
			t.Fatal("command must reject arguments and redirected input without displaying their values")
		}
	}
}
