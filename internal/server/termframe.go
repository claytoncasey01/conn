package server

import (
	"encoding/json/v2"
	"errors"
	"strconv"
)

const (
	typeInput  = "input"
	typeResize = "resize"

	replayEndText   = `{"t":"replay-end"}`
	pasteClosedText = `{"t":"paste-closed"}`
	exitTextPrefix  = `{"t":"exit","code":`
	exitTextSuffix  = `}`
)

// It never says what the frame held, which is keystrokes.
var errMalformedFrame = errors.New("malformed terminal frame")

type frameKind int

const (
	frameInput frameKind = iota + 1
	frameResize
)

type clientFrame struct {
	kind    frameKind
	data    []byte
	columns uint16
	rows    uint16
}

type wireFrame struct {
	Type    *string `json:"t"`
	Data    *string `json:"d"`
	Columns *uint16 `json:"cols"`
	Rows    *uint16 `json:"rows"`
}

func parseClientFrame(text []byte) (clientFrame, error) {
	if len(text) > maxFrameBytes {
		return clientFrame{}, errMalformedFrame
	}

	var wire wireFrame

	// encoding/json/v2 refuses duplicate names and invalid UTF-8, and matches names exactly.
	err := json.Unmarshal(text, &wire, json.RejectUnknownMembers(true))
	if err != nil {
		return clientFrame{}, errMalformedFrame
	}

	if wire.Type == nil {
		return clientFrame{}, errMalformedFrame
	}

	switch *wire.Type {
	case typeInput:
		return inputFrame(wire)
	case typeResize:
		return resizeFrame(wire)
	default:
		return clientFrame{}, errMalformedFrame
	}
}

func inputFrame(wire wireFrame) (clientFrame, error) {
	if wire.Data == nil {
		return clientFrame{}, errMalformedFrame
	}

	if wire.Columns != nil {
		return clientFrame{}, errMalformedFrame
	}

	if wire.Rows != nil {
		return clientFrame{}, errMalformedFrame
	}

	if len(*wire.Data) == 0 {
		return clientFrame{}, errMalformedFrame
	}

	if len(*wire.Data) > maxInputFrameBytes {
		return clientFrame{}, errMalformedFrame
	}

	return clientFrame{kind: frameInput, data: []byte(*wire.Data), columns: 0, rows: 0}, nil
}

func resizeFrame(wire wireFrame) (clientFrame, error) {
	if wire.Data != nil {
		return clientFrame{}, errMalformedFrame
	}

	if wire.Columns == nil {
		return clientFrame{}, errMalformedFrame
	}

	if wire.Rows == nil {
		return clientFrame{}, errMalformedFrame
	}

	return clientFrame{
		kind: frameResize, data: nil, columns: *wire.Columns, rows: *wire.Rows,
	}, nil
}

func (frame clientFrame) cost() inputCost {
	return inputCost{bytes: len(frame.data), resize: frame.kind == frameResize}
}

func exitText(code int) []byte {
	return []byte(exitTextPrefix + strconv.Itoa(code) + exitTextSuffix)
}
