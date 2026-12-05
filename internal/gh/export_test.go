package gh

import "github.com/claytoncasey01/conn/internal/run"

func ErrorOf(result run.Result) *Error { return errorOf(result) }
