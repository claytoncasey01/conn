package rex

import "github.com/claytoncasey01/conn/internal/termapp"

const MaxClients = maxClients

const MaxServers = maxServers

const MaxTerminals = maxTerminals

const MaxReadCalls = maxReadCalls

const MaxReadBytes = maxReadBytes

func ParseStatus(raw []byte) (*termapp.Status, error) { return parseStatus(raw) }

func ParseEvent(line []byte) (termapp.Event, error) { return parseEvent(line) }

func EventScript() string { return eventScript() }

func StreamCommand(program Program) Streamer { return streamCommand(program) }

func Locate(
	program Program, lookPath func(string) (string, error), executable func(string) bool,
) (string, error) {
	return locate(program, lookPath, executable)
}
