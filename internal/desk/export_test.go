package desk

import "time"

const (
	ProbeEvery       = probeEvery
	MaxProbeFailures = maxProbeFailures
	MaxRestarts      = maxRestartsInARow
	MaxAddressWait   = maxAddressWait
)

var ErrGaveUp = errGaveUp

type Action = action

const (
	Own            = ownAction
	Attach         = attachAction
	WaitForAddress = waitForAddressAction
)

func Decide(running bool, holderURL string) Action {
	return decide(running, holderURL)
}

func AddressWait() time.Duration {
	return time.Duration(addressPolls) * probeEvery
}
