package ask_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/claytoncasey01/conn/internal/ask"
	"github.com/claytoncasey01/conn/internal/js"
)

func TestRexScreensReadAsCmuxScreens(t *testing.T) {
	t.Parallel()

	cases := list(get(answers(t), "cases"))

	tests := []struct {
		file     string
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
