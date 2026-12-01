package ask_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/js"
)

// The screens in testdata/ask/rex-*.txt are real reads of Claude Code in a Rex block, made the
// way Conn reads one (rex.Ops' Read of askLines lines: block call format, then blob_read). Each
// must read as the matching cmux screen recorded in testdata/answers/ask/ask.json.gz reads, at
// that case's stamp: the same ask, id included, and the same input-box state.
func TestRexScreensReadAsCmuxScreens(t *testing.T) {
	t.Parallel()

	cases := list(get(answers(t), "cases"))

	tests := []struct {
		file string
		// cmuxCase is the index in the recording of the cmux screen with the same prompt.
		cmuxCase int
	}{
		{file: "rex-permission.txt", cmuxCase: 4},
		{file: "rex-question.txt", cmuxCase: 14},
		{file: "rex-idle.txt", cmuxCase: 0},
	}

	for _, test := range tests {
		t.Run(test.file, func(t *testing.T) {
			t.Parallel()

			data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "ask", test.file))
			if err != nil {
				t.Fatal(err)
			}

			screen := string(data)
			recorded := cases[test.cmuxCase]
			stamp, _ := get(recorded, "stamp").(float64)

			got := ask.Parse(screen, stamp)
			if got == nil {
				t.Fatalf("Parse = nil, want %s", js.Stringify(get(recorded, "parse")))
			}

			if !same(t, got, get(recorded, "parse")) {
				t.Errorf("Parse = %s, want %s", js.Marshal(got),
					js.Stringify(get(recorded, "parse")))
			}

			if ask.PromptState(screen) != get(recorded, "prompt") {
				t.Errorf("PromptState = %s, want %v", ask.PromptState(screen),
					get(recorded, "prompt"))
			}
		})
	}
}
